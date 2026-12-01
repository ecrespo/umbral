// Package mcp is the MCP client (REQ-MCP-001…004): it connects the servers the user
// configured, hands their tools to the tool registry, reconnects a server that is lost, and
// serves mcp.server.*. It reaches storage, the SDK and the registry only through its ports,
// which cmd/umbrald wires.
package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ecrespo/umbral/internal/mcp/domain"
	"github.com/ecrespo/umbral/internal/mcp/ports"
)

// Config wires the manager. Every field but the last four is required.
type Config struct {
	Store     ports.Store
	Connector ports.Connector
	Secrets   ports.Secrets
	Sink      ports.ToolSink
	Bus       ports.Publisher
	// NewID makes a type-prefixed ULID (store.NewID).
	NewID func(prefix string) string
	// Redact is the redaction rules (Art. 4): a call to a server off this machine whose
	// arguments they would change is refused.
	Redact func(string) string

	// BackoffBase is the first reconnection wait; zero is one second (REQ-MCP-003).
	BackoffBase time.Duration
	// CallTimeout bounds a connection and a call; zero is domain.CallTimeout.
	CallTimeout time.Duration
	// StableAfter is how long a connection must stay up to reset the reconnection count, so
	// a server that connects and drops at once spends its five attempts (REQ-MCP-003); zero
	// is a minute.
	StableAfter time.Duration
	Now         func() time.Time
	Logger      *slog.Logger
}

// Manager is ports.Servers, and the caller the registry's MCP tools run through.
type Manager struct {
	cfg  Config
	base context.Context
	stop context.CancelFunc

	mu      sync.Mutex
	closed  bool
	servers map[string]*server // by name
	wg      sync.WaitGroup
}

var _ ports.Servers = (*Manager)(nil)

// server is one configured server and its supervisor.
type server struct {
	srv     domain.Server // State, LastError, Trust, Tools and Held change; guarded by Manager.mu
	session ports.Session
	// listing is what the current session offers, shown to the user before trusting the
	// server; guarded by Manager.mu.
	listing domain.Listing
	cancel  context.CancelFunc
	done    chan struct{}
	// trustMu serialises everything that decides what the registry holds for the server and
	// what its trust is: connect's step from the listing to the offer, Trust, lost, and Remove's
	// mark. Without it a trust given while the server reconnects could pin a listing that is no
	// longer the session's, or offer a removed server's tools again (T-HRD-31). Manager.mu is
	// taken inside it, never the other way round.
	trustMu sync.Mutex
	removed bool // guarded by trustMu
}

const prefixServer = "mcp"

// New builds the manager; Start connects the stored servers.
func New(cfg Config) (*Manager, error) {
	switch {
	case cfg.Store == nil, cfg.Connector == nil, cfg.Secrets == nil, cfg.Sink == nil, cfg.Bus == nil:
		return nil, errors.New("mcp: Store, Connector, Secrets, Sink and Bus are required")
	case cfg.NewID == nil || cfg.Redact == nil:
		return nil, errors.New("mcp: NewID and Redact are required")
	}
	if cfg.BackoffBase <= 0 {
		cfg.BackoffBase = time.Second
	}
	if cfg.CallTimeout <= 0 {
		cfg.CallTimeout = domain.CallTimeout
	}
	if cfg.StableAfter <= 0 {
		cfg.StableAfter = time.Minute
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	return &Manager{cfg: cfg, servers: map[string]*server{}}, nil
}

// Start connects every stored server (REQ-MCP-001). The connections run on a context derived
// from ctx; Close stops them.
func (m *Manager) Start(ctx context.Context) error {
	m.base, m.stop = context.WithCancel(context.WithoutCancel(ctx))
	stored, err := m.cfg.Store.List(ctx)
	if err != nil {
		return fmt.Errorf("mcp: list servers: %w", err)
	}
	for _, s := range stored {
		s.Tools = nil
		m.supervise(s) //nolint:contextcheck // a connection outlives Start: it runs on the manager's context
	}
	return nil
}

// Close disconnects every server and waits for their supervisors to end.
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	if m.stop != nil {
		m.stop()
	}
	m.wg.Wait()
}

func (m *Manager) now() int64 { return m.cfg.Now().UnixMilli() }

// List is mcp.server.list: every server, by name, with its live state and tools.
func (m *Manager) List(context.Context) ([]domain.Server, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.Server, 0, len(m.servers))
	for _, s := range m.servers {
		cp := s.srv
		cp.Tools = append([]string(nil), s.srv.Tools...)
		cp.Held = append([]string(nil), s.srv.Held...)
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Add is mcp.server.add (API §5.27): it validates the request, persists the server and starts
// connecting it. A server is always added untrusted, whatever the request says: its tools are
// held until the user has seen them and trusts the server through Trust (T-HRD-31).
func (m *Manager) Add(ctx context.Context, p domain.AddParams) (domain.Server, error) {
	p, err := m.check(ctx, p)
	if err != nil {
		return domain.Server{}, err
	}
	now := m.now()
	s := domain.Server{
		ID: m.cfg.NewID(prefixServer), Name: p.Name, Transport: p.Transport, Command: p.Command,
		Args: p.Args, URL: p.URL, EnvRefs: p.EnvRefs, Trust: domain.TrustUntrusted, State: domain.StateConnecting,
		CreatedAt: now, UpdatedAt: now,
	}
	m.mu.Lock()
	closed := m.closed || m.base == nil
	_, taken := m.servers[s.Name]
	m.mu.Unlock()
	switch {
	case closed:
		return domain.Server{}, errors.New("mcp: the manager is not running")
	case taken:
		return domain.Server{}, fmt.Errorf("%w: %s", domain.ErrConflict, s.Name)
	}
	if err := m.cfg.Store.Insert(ctx, s); err != nil {
		return domain.Server{}, err
	}
	if !m.supervise(s) { //nolint:contextcheck // a connection outlives the request that added it
		return domain.Server{}, errors.New("mcp: the manager closed; the server connects at the next start")
	}
	return s, nil
}

// Check refuses what Add would refuse for the request alone — its fields, a url the redactor
// would change, a secret reference the backend does not accept — and writes nothing. A name
// already taken is not checked: that is Add's, at the moment it adds. The plugin store calls
// it at inspect, so a plugin is refused before it is shown (delta `2026-10-plugins`).
func (m *Manager) Check(ctx context.Context, p domain.AddParams) error {
	_, err := m.check(ctx, p)
	return err
}

func (m *Manager) check(ctx context.Context, p domain.AddParams) (domain.AddParams, error) {
	p, err := p.Validate()
	if err != nil {
		return domain.AddParams{}, err
	}
	if m.cfg.Redact(p.URL) != p.URL {
		return domain.AddParams{}, fmt.Errorf("%w: the url carries what looks like a secret; a server's url is stored in clear (REQ-SEC-004)", domain.ErrConfigInvalid)
	}
	for name, raw := range p.EnvRefs {
		ref, _ := domain.ParseRef(raw)
		if err := m.cfg.Secrets.Accepts(ctx, ref); err != nil {
			return domain.AddParams{}, fmt.Errorf("%w (env_refs.%s)", err, name)
		}
	}
	return p, nil
}

// Remove is mcp.server.remove: the server is disconnected, its tools leave the registry, and
// its row is deleted.
func (m *Manager) Remove(ctx context.Context, name string) error {
	m.mu.Lock()
	s, ok := m.servers[name]
	if ok {
		delete(m.servers, name)
	}
	m.mu.Unlock()
	if !ok {
		return fmt.Errorf("%w: %s", domain.ErrNotFound, name)
	}
	// From here no Trust offers the server's tools again after the Drop below.
	s.trustMu.Lock()
	s.removed = true
	s.trustMu.Unlock()
	s.cancel()
	<-s.done
	m.cfg.Sink.Drop(name)
	return m.cfg.Store.Delete(ctx, name)
}

// Call runs one tool of a connected server. A call the server does not answer within the
// timeout fails and marks the server unavailable, which closes its session and starts the
// reconnection (REQ-MCP-003). A call the caller cancels is not the server's fault.
func (m *Manager) Call(ctx context.Context, name, tool string, args json.RawMessage) (domain.CallResult, error) {
	m.mu.Lock()
	s, ok := m.servers[name]
	var session ports.Session
	var srv domain.Server
	var digest string
	if ok {
		session, srv, digest = s.session, s.srv, s.listing.Digest
	}
	m.mu.Unlock()
	if !ok || session == nil {
		return domain.CallResult{}, fmt.Errorf("%w: %s", domain.ErrUnavailable, name)
	}
	// Only a trusted server's tools, while they are the ones trusted, are offered; a call to
	// another's is not sent either.
	if srv.Trust != domain.TrustTrusted || srv.TrustedDigest != digest {
		return domain.CallResult{}, fmt.Errorf("%w: %s is not trusted (umb mcp trust %s)", domain.ErrRefused, name, name)
	}
	if domain.Remote(srv) && m.cfg.Redact(string(args)) != string(args) {
		return domain.CallResult{}, fmt.Errorf("%w: %s is off this machine and the arguments carry what looks like a secret", domain.ErrRefused, name)
	}

	callCtx, cancel := context.WithTimeout(ctx, m.cfg.CallTimeout)
	defer cancel()
	res, err := session.Call(callCtx, tool, args)
	if err != nil && errors.Is(callCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
		reason := fmt.Sprintf("the server did not respond within %v", m.cfg.CallTimeout)
		m.lost(ctx, s, session, reason)
		return domain.CallResult{}, fmt.Errorf("%w: %s: %s", domain.ErrUnavailable, name, reason)
	}
	return res, err
}

// lost marks a server unavailable for reason and closes its session; the supervisor then
// reconnects it.
func (m *Manager) lost(ctx context.Context, s *server, session ports.Session, reason string) {
	s.trustMu.Lock()
	defer s.trustMu.Unlock()
	m.mu.Lock()
	current := s.session == session
	if current {
		s.session = nil
	}
	m.mu.Unlock()
	if !current {
		return
	}
	m.setState(ctx, s, domain.StateUnavailable, reason)
	_ = session.Close()
}

// supervise registers the server and runs its connection loop until it is removed or the
// manager closes. A closed manager starts nothing, and it reports false.
func (m *Manager) supervise(srv domain.Server) bool {
	ctx, cancel := context.WithCancel(m.base)
	s := &server{srv: srv, cancel: cancel, done: make(chan struct{})}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		cancel()
		return false
	}
	m.servers[srv.Name] = s
	m.wg.Add(1)
	m.mu.Unlock()
	go func() {
		defer m.wg.Done()
		defer close(s.done)
		defer cancel()
		m.run(ctx, s)
	}()
	return true
}

// run connects the server and, each time the connection is lost or fails, waits and tries
// again: BackoffBase, then doubled, MaxReconnects times; after that the server stays
// unavailable (REQ-MCP-003). A connection that stays up StableAfter resets the count; one that
// drops sooner spends an attempt like one that never connected.
func (m *Manager) run(ctx context.Context, s *server) {
	attempt := 0
	for {
		session, err := m.connect(ctx, s)
		if ctx.Err() != nil {
			if session != nil {
				_ = session.Close()
			}
			return
		}
		if err == nil {
			up := time.Now()
			select {
			case <-session.Done():
				if time.Since(up) >= m.cfg.StableAfter {
					attempt = 0
				}
				m.lost(ctx, s, session, "the connection ended")
			case <-ctx.Done():
				_ = session.Close()
				return
			}
		} else {
			m.setState(ctx, s, domain.StateUnavailable, err.Error())
		}
		if attempt >= domain.MaxReconnects {
			m.cfg.Logger.Warn("an MCP server stays unavailable after its last reconnection attempt",
				slog.String("server", s.srv.Name), slog.Int("attempts", attempt))
			return
		}
		select {
		case <-time.After(domain.Backoff(m.cfg.BackoffBase, attempt)):
		case <-ctx.Done():
			return
		}
		attempt++
	}
}

// connect opens a session, lists its tools and hands them to the registry, within the call
// timeout, and marks the server connected.
func (m *Manager) connect(ctx context.Context, s *server) (ports.Session, error) {
	m.mu.Lock()
	srv := s.srv
	m.mu.Unlock()
	env, degraded, err := m.environment(ctx, srv)
	if err != nil {
		return nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, m.cfg.CallTimeout)
	defer cancel()
	session, err := m.cfg.Connector.Connect(cctx, srv, env)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	tools, err := session.Tools(cctx)
	if err != nil {
		_ = session.Close()
		return nil, fmt.Errorf("list tools: %w", err)
	}
	listing := domain.Listing{Digest: domain.ToolsDigest(tools), Tools: tools}
	s.trustMu.Lock()
	defer s.trustMu.Unlock()
	if s.removed {
		_ = session.Close()
		return nil, fmt.Errorf("%w: %s was removed", domain.ErrNotFound, srv.Name)
	}
	// The trust is read again under trustMu: a Trust given while this session was opening is
	// the one to check the listing against, not the snapshot taken before connecting.
	m.mu.Lock()
	srv.Trust, srv.TrustedDigest = s.srv.Trust, s.srv.TrustedDigest
	m.mu.Unlock()
	// Only a trusted server whose tools are the ones the user trusted is offered (T-HRD-31). A
	// trusted server whose tools changed is untrusted again, stored so before anything else.
	changed := srv.Trust == domain.TrustTrusted && srv.TrustedDigest != listing.Digest
	if changed {
		if err := m.cfg.Store.SetTrust(context.WithoutCancel(ctx), srv.ID, domain.TrustUntrusted, "", m.now()); err != nil {
			_ = session.Close()
			return nil, fmt.Errorf("revoke the trust of a server whose tools changed: %w", err)
		}
		srv.Trust, srv.TrustedDigest = domain.TrustUntrusted, ""
	}
	m.mu.Lock()
	s.session, s.listing = session, listing
	s.srv.Trust, s.srv.TrustedDigest = srv.Trust, srv.TrustedDigest
	m.mu.Unlock()
	note := m.offer(s)
	m.setState(ctx, s, domain.StateConnected, joinNotes(degraded, note))
	if srv.Trust != domain.TrustTrusted && len(tools) > 0 {
		m.cfg.Bus.Publish(ports.TrustRequired{Name: srv.Name, Tools: len(tools), Changed: changed})
	}
	return session, nil
}

// offer hands the registry the server's current listing if it is trusted, and nothing
// otherwise, and records what is offered and what is held. It returns the note for last_error.
func (m *Manager) offer(s *server) string {
	m.mu.Lock()
	srv, listing := s.srv, s.listing
	m.mu.Unlock()
	if srv.Trust != domain.TrustTrusted || srv.TrustedDigest != listing.Digest {
		m.cfg.Sink.Sync(srv, nil)
		held := make([]string, 0, len(listing.Tools))
		for _, t := range listing.Tools {
			held = append(held, t.Name)
		}
		m.mu.Lock()
		s.srv.Tools, s.srv.Held = nil, held
		m.mu.Unlock()
		if len(held) == 0 {
			return ""
		}
		return fmt.Sprintf("%d tools held until you trust the server: umb mcp trust %s", len(held), srv.Name)
	}
	skipped := m.cfg.Sink.Sync(srv, listing.Tools)
	names := make([]string, 0, len(listing.Tools))
	for _, t := range listing.Tools {
		if _, bad := skipped[t.Name]; !bad {
			names = append(names, t.Name)
		}
	}
	m.mu.Lock()
	s.srv.Tools, s.srv.Held = names, nil
	m.mu.Unlock()
	return skippedNote(skipped)
}

// Tools is mcp.server.tools: what a connected server offers, for the user to see before trusting
// it. A server not connected has no listing yet.
func (m *Manager) Tools(_ context.Context, name string) (domain.Listing, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.servers[name]
	switch {
	case !ok:
		return domain.Listing{}, fmt.Errorf("%w: %s", domain.ErrNotFound, name)
	case s.session == nil:
		return domain.Listing{}, fmt.Errorf("%w: %s is not connected, so its tools are not known", domain.ErrUnavailable, name)
	}
	return domain.Listing{Digest: s.listing.Digest, Tools: append([]domain.ToolInfo(nil), s.listing.Tools...)}, nil
}

// Trust is mcp.server.trust: the server is trusted, pinned to digest, which must be the digest
// of what it offers now — the listing the user was shown. Its tools are then offered, from the
// next turn of every thread (T-HRD-31).
func (m *Manager) Trust(ctx context.Context, name, digest string) (domain.Server, error) {
	m.mu.Lock()
	s, ok := m.servers[name]
	m.mu.Unlock()
	if !ok {
		return domain.Server{}, fmt.Errorf("%w: %s", domain.ErrNotFound, name)
	}
	// Held to the end: no reconnection, loss or removal can change the session, the listing or
	// the registry between the check and the offer.
	s.trustMu.Lock()
	defer s.trustMu.Unlock()
	m.mu.Lock()
	srv, current, connected := s.srv, s.listing.Digest, s.session != nil
	m.mu.Unlock()
	switch {
	case s.removed:
		return domain.Server{}, fmt.Errorf("%w: %s", domain.ErrNotFound, name)
	case !connected:
		return domain.Server{}, fmt.Errorf("%w: %s is not connected, so its tools are not known", domain.ErrUnavailable, name)
	case digest != current:
		return domain.Server{}, fmt.Errorf("%w: the tools of %s are not the ones shown (digest %s, now %s); look at them again", domain.ErrConflict, name, digest, current)
	}
	if err := m.cfg.Store.SetTrust(ctx, srv.ID, domain.TrustTrusted, digest, m.now()); err != nil {
		return domain.Server{}, err
	}
	m.mu.Lock()
	s.srv.Trust, s.srv.TrustedDigest = domain.TrustTrusted, digest
	m.mu.Unlock()
	note := m.offer(s)
	m.setState(ctx, s, domain.StateConnected, note)
	m.mu.Lock()
	defer m.mu.Unlock()
	out := s.srv
	out.Tools = append([]string(nil), s.srv.Tools...)
	out.Held = append([]string(nil), s.srv.Held...)
	return out, nil
}

// environment resolves a stdio server's env_refs, and notes the ones resolved in a degraded
// mode (REQ-SEC-012). A reference that cannot be resolved is the connection's error, named by
// variable and reason, never by value.
func (m *Manager) environment(ctx context.Context, srv domain.Server) (map[string]string, string, error) {
	env := map[string]string{}
	var degraded []string
	for name, raw := range srv.EnvRefs {
		ref, err := domain.ParseRef(raw)
		if err != nil {
			return nil, "", fmt.Errorf("env_refs.%s: %w", name, err)
		}
		value, why, err := m.cfg.Secrets.Resolve(ctx, ref)
		if err != nil {
			return nil, "", fmt.Errorf("env_refs.%s: %w", name, err)
		}
		if why != "" {
			degraded = append(degraded, name+": "+why)
		}
		env[name] = value
	}
	if len(degraded) == 0 {
		return env, "", nil
	}
	sort.Strings(degraded)
	return env, "degraded: " + strings.Join(degraded, "; "), nil
}

// joinNotes is last_error for a connected server: what is degraded, then what was skipped.
func joinNotes(notes ...string) string {
	var kept []string
	for _, n := range notes {
		if n != "" {
			kept = append(kept, n)
		}
	}
	return strings.Join(kept, ". ")
}

// skippedNote is last_error for a connected server some of whose tools were not registered.
func skippedNote(skipped map[string]string) string {
	if len(skipped) == 0 {
		return ""
	}
	parts := make([]string, 0, len(skipped))
	for name, why := range skipped {
		parts = append(parts, name+": "+why)
	}
	sort.Strings(parts)
	return "tools not offered: " + strings.Join(parts, "; ")
}

// setState persists a server's state, then publishes it (DD-007), on a context the caller's
// cancellation cannot stop. A write that fails is logged and the event still goes out: the
// live state is the manager's.
func (m *Manager) setState(ctx context.Context, s *server, state domain.State, reason string) {
	m.mu.Lock()
	s.srv.State, s.srv.LastError = state, reason
	srv := s.srv
	m.mu.Unlock()
	if err := m.cfg.Store.SetState(context.WithoutCancel(ctx), srv.ID, state, reason, m.now()); err != nil {
		m.cfg.Logger.Error("an MCP server's state could not be written", slog.String("server", srv.Name), slog.Any("error", err))
	}
	m.cfg.Bus.Publish(ports.ServerState{Name: srv.Name, State: state, LastError: reason})
}
