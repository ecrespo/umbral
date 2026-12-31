package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	agentdefsports "github.com/ecrespo/umbral/internal/agentdefs/ports"
	ctxports "github.com/ecrespo/umbral/internal/context/ports"
	hooksports "github.com/ecrespo/umbral/internal/hooks/ports"
	intports "github.com/ecrespo/umbral/internal/integrations/ports"
	ntfports "github.com/ecrespo/umbral/internal/notify/ports"
	plgports "github.com/ecrespo/umbral/internal/plugins/ports"
	recports "github.com/ecrespo/umbral/internal/recordings/ports"
	secports "github.com/ecrespo/umbral/internal/security/ports"
	semindexports "github.com/ecrespo/umbral/internal/semindex/ports"
	sshports "github.com/ecrespo/umbral/internal/ssh/ports"

	agentsports "github.com/ecrespo/umbral/internal/agents/ports"
	bgports "github.com/ecrespo/umbral/internal/background/ports"
	mcpports "github.com/ecrespo/umbral/internal/mcp/ports"
	waitsports "github.com/ecrespo/umbral/internal/waits/ports"
	wtports "github.com/ecrespo/umbral/internal/worktrees/ports"

	"github.com/ecrespo/umbral/internal/bus"
	"github.com/ecrespo/umbral/internal/config"
	evalports "github.com/ecrespo/umbral/internal/evals/ports"
	remoteports "github.com/ecrespo/umbral/internal/remote/ports"
	sessports "github.com/ecrespo/umbral/internal/sessions/ports"
	trcports "github.com/ecrespo/umbral/internal/traces/ports"
	trgports "github.com/ecrespo/umbral/internal/triggers/ports"
	wsports "github.com/ecrespo/umbral/internal/workspaces/ports"
)

// ClientKind is the caller's role (API Spec §2). It decides which methods are reachable.
type ClientKind string

// The client kinds the daemon serves. `cli` is restricted to the method subset in
// API Spec §2; `desktop` arrives with the Wails client in F2.
const (
	ClientTUI     ClientKind = "tui"
	ClientCLI     ClientKind = "cli"
	ClientDesktop ClientKind = "desktop"
)

// allClientKinds is every kind §2 defines, which is what a method with no restriction is
// published as.
var allClientKinds = []ClientKind{ClientTUI, ClientCLI, ClientDesktop}

// valid reports whether the handshake named a kind the daemon knows.
func (k ClientKind) valid() bool {
	switch k {
	case ClientTUI, ClientCLI, ClientDesktop:
		return true
	default:
		return false
	}
}

// capabilityOf maps a method's prefix to the namespace API Spec §2 advertises it under.
//
// The two are not the same word, and the difference is not cosmetic. §2 enumerates the
// legal entries — `sessions`, `blocks`, `threads`, `mcp`, `models`, `workspaces`,
// `layouts`, … — and a client branching on them looks for those exact strings. The
// workspace tree is three method prefixes and one capability: a daemon that advertised
// `workspace`, `tab` and `pane` would tell such a client the tree is absent while serving
// all seventeen of its methods.
//
// A prefix with no entry here is advertised as itself, which is the safe default for a
// namespace §2 names the same way its methods are named.
const capabilityWorkspaces = "workspaces"

// capabilityGraphics is §9's `graphics`: a client lists it in its hello to receive a pane's
// Kitty graphics escapes, and a daemon that streams panes advertises it (delta
// `2026-10-pane-graphics`).
const capabilityGraphics = "graphics"

var capabilityOf = map[string]string{
	"session": "sessions",
	"block":   "blocks",
	"thread":  "threads",
	// §2 has no `approvals` namespace: answering an approval is part of running a thread.
	"approval":  "threads",
	"model":     "models",
	"workspace": capabilityWorkspaces,
	"tab":       capabilityWorkspaces,
	"pane":      capabilityWorkspaces,
	"layout":    "layouts",
	"wait":      "waits",
	"rule":      "rules",
	"skill":     "skills",
	"worktree":  capabilityWorktrees,
}

// capabilities reports the namespaces this daemon actually serves, which is what the
// handshake advertises (API Spec §2).
//
// It is derived from the method table rather than written by hand, because a hand-written
// list drifts: advertising "sessions" before session.create exists tells a client to take
// a branch that cannot work. "system" is excluded because every client can always call it,
// and so is "api", for the same reason: `api.schema` is how a client finds out what this
// daemon speaks, so it can never be the thing a client has to ask permission for.
//
// A method whose module is not wired in is skipped, which is what keeps the advertisement
// honest now that unserved methods stay in the table to answer NOT_IMPLEMENTED. The grain
// is the namespace, not the method: a namespace appears when at least one of its methods is
// served, and a client that needs to know about a particular one calls it and reads the
// error. Capabilities answer "is this daemon built with the tree?", not "which seventeen
// methods does it have?" — that question has `api.schema`.
func (s *Server) capabilities() []string {
	seen := make(map[string]struct{}, len(s.methods))
	for name, m := range s.methods {
		prefix, _, found := strings.Cut(name, ".")
		if !found || prefix == namespaceSystem || prefix == "api" {
			continue
		}
		if !m.served(s.cfg) {
			continue
		}
		namespace := prefix
		if mapped, ok := capabilityOf[prefix]; ok {
			namespace = mapped
		}
		if m.capability != "" {
			namespace = m.capability
		}
		seen[namespace] = struct{}{}
	}

	// A daemon that streams panes serves `graphics`: a client that asks gets their Kitty
	// graphics escapes, any other a placeholder (REQ-PLG-003).
	if _, ok := seen["sessions"]; ok {
		seen[capabilityGraphics] = struct{}{}
	}
	out := make([]string, 0, len(seen))
	for namespace := range seen {
		out = append(out, namespace)
	}
	sort.Strings(out)
	return out
}

// StatusFunc reports the daemon's state for system.status. The composition root supplies
// it, which is how api avoids importing the modules it reports on.
type StatusFunc func(ctx context.Context) (StatusResult, error)

// Config configures a Server. SocketPath, TokenPath and DaemonVersion are required.
type Config struct {
	SocketPath    string
	TokenPath     string
	DaemonVersion string
	// Status is called by system.status. A nil Status reports an empty daemon, which
	// is what F0 has before sessions exist.
	Status StatusFunc
	// Sandbox is the sandbox's state, fixed at start, which system.status reports and a
	// hosted thread's `sandbox` follows (REQ-SBX-003). The zero value reads `unavailable`.
	Sandbox SandboxStatus
	// Sessions is the terminal module's inbound port. A nil value leaves the session.*
	// methods answering METHOD_NOT_FOUND, which is what the daemon does before T-F0-05
	// is wired in.
	Sessions sessports.Sessions
	// Terminals moves a thread's PTY between the agent and the user, served as
	// thread.take_over and thread.hand_back (REQ-FTU-002). Nil leaves them NOT_IMPLEMENTED.
	Terminals sessports.TerminalOwner
	// Blocks is the history port. A nil value leaves the block.* methods answering
	// METHOD_NOT_FOUND, which is what the daemon does before T-F0-10 is wired in.
	Blocks sessports.Blocks
	// Workspaces is the tree's inbound port. A nil value leaves the workspace.*, tab.*
	// and pane.* methods answering METHOD_NOT_FOUND, which is what the daemon does before
	// T-F0-14 is wired in.
	Workspaces wsports.Workspaces
	// WorkspaceContext serves workspace.context.list|add|remove|clear|set_write_approved
	// for persistent multi-root folders, files, and images (REQ-WS-009, REQ-WS-010).
	WorkspaceContext WorkspaceContextService
	// Recordings serves recording.start|stop|pause|resume|list|get|export|delete (DD-031).
	Recordings recports.Service
	// SSH serves ssh.host.list|discover|add|remove|test|trust_fingerprint (DD-032).
	SSH sshports.Service
	// AgentProfiles serves agent.profile.* (DD-038, REQ-AGP-001..005).
	AgentProfiles agentdefsports.Service
	// Hooks serves hook.* (DD-039, REQ-HOK-001..006).
	Hooks hooksports.Service
	// SemIndex serves index.status|build|search|clear (DD-040, REQ-IDX-005).
	SemIndex semindexports.Service
	// Configuration serves config.get and config.reload. A nil value leaves them answering
	// NOT_IMPLEMENTED.
	Configuration ConfigService
	// Settings serves config.settings.get|update and config.onboarding.complete (DD-041, §5.64).
	Settings SettingsService
	// Auth serves auth.* and provider.test (REQ-SEC-019, REQ-SEC-020, REQ-CLI-010). A nil
	// value leaves them answering NOT_IMPLEMENTED.
	Auth AuthManager
	// Traces serves trace.* (REQ-TRC-001, REQ-TRC-002). A nil value leaves them answering
	// NOT_IMPLEMENTED.
	Traces trcports.Service
	// Evals serves eval.* (REQ-EVL-001…004). A nil value leaves them answering NOT_IMPLEMENTED.
	Evals evalports.Service
	// Triggers serves trigger.* (REQ-TRG-001, REQ-TRG-002). A nil value leaves them answering NOT_IMPLEMENTED.
	Triggers trgports.Service
	// Background serves background.* (REQ-BKG-001..003). A nil value leaves them answering NOT_IMPLEMENTED.
	Background bgports.Service
	// Models serves model.list. A nil value leaves it answering NOT_IMPLEMENTED.
	Models ModelService
	// ModelRoutes is model.route (REQ-RTR-003). A nil value leaves it answering NOT_IMPLEMENTED.
	ModelRoutes ModelRouter
	// Threads is the agent runtime's inbound port, served as thread.*. A nil value leaves
	// those methods answering NOT_IMPLEMENTED.
	Threads agentsports.Threads
	// MCP is the MCP client's inbound port, served as mcp.server.*. A nil value leaves those
	// methods answering NOT_IMPLEMENTED.
	MCP mcpports.Servers
	// Waits is the wait engine, served as thread.wait, block.wait_output and the wait
	// inside thread.send. A nil value leaves them answering NOT_IMPLEMENTED.
	Waits waitsports.Waits
	// Integrations is the integration surface, served as pane.report_state and
	// pane.release_state. A nil value leaves them answering NOT_IMPLEMENTED.
	Integrations intports.Integrations
	// Notifications is the notification sink, served as notification.show. A nil value
	// leaves it answering NOT_IMPLEMENTED.
	Notifications ntfports.Notifier
	// Agents is third-party agent detection, served as agent.explain (REQ-XAG-003). A nil value
	// leaves it answering NOT_IMPLEMENTED.
	Agents intports.Detector
	// PolicyExplain is policy.explain (REQ-SEC-009). A nil value leaves it answering
	// NOT_IMPLEMENTED.
	PolicyExplain secports.Explainer
	// Rules is rules.* (REQ-SEC-011, REQ-SEC-013 to REQ-SEC-016). A nil value leaves them
	// answering NOT_IMPLEMENTED.
	Rules secports.RulesService
	// Skills is skill.* (REQ-SKL-001, REQ-SKL-002, REQ-SKL-006). A nil value leaves them
	// answering NOT_IMPLEMENTED.
	Skills ctxports.Skills
	// Plugins is plugin.* (REQ-PLG-001, REQ-PLG-002). A nil value leaves them answering
	// NOT_IMPLEMENTED.
	Plugins plgports.Plugins
	// Worktrees and WorktreeThreads are worktree.* (REQ-WT-001…007): the engine, and the agent
	// runtime that says when a thread's worktree may change. Either nil leaves them answering
	// NOT_IMPLEMENTED, and thread.create's `worktree` with them.
	Worktrees       wtports.Worktrees
	WorktreeThreads agentsports.WorktreeThreads
	// Remotes is remote.* and the relay to remote hosts' daemons (REQ-RMT-001…003). A nil
	// value leaves remote.* answering NOT_IMPLEMENTED and relays nothing.
	Remotes remoteports.Hosts
	// Usage serves usage.summary over the SQLite usage table (REQ-OBS-006). Nil leaves it
	// answering NOT_IMPLEMENTED.
	Usage UsageReader
	// ConfigVersioning serves strictly local Git config versioning RPCs (config.history,
	// config.diff, config.snapshot, config.rollback; REQ-CFG-001, REQ-CFG-002).
	ConfigVersioning ConfigVersioningService
	// AgentPeer reports whether a process runs inside one of the agent runtime's terminals.
	// A connection it names is refused every userOnly method (REQ-ORC-004). Nil checks
	// nothing.
	AgentPeer func(pid int) bool
	// AgentPeerPane resolves the owning pane ID for an agent-terminal peer PID so state,
	// metadata, explain, and notification RPCs can enforce strict pane binding (REQ-SEC-030).
	// Empty means the agent peer is not bound to a pane.
	AgentPeerPane func(pid int) string
	Bus           *bus.Bus
	Logger        *slog.Logger

	// MaxMessageBytes is the frame limit a connection gets once it completes the handshake
	// (`[api] max_message_bytes`, API Spec §1). Zero means config.DefaultMaxMessageBytes.
	// `limits.set` changes it for later connections.
	MaxMessageBytes int
	// SettingsPath is the settings file `limits.set` rewrites (REQ-CLI-007). Empty leaves
	// `limits.set` answering NOT_IMPLEMENTED: a daemon that cannot persist the limit must
	// not pretend to have raised it.
	SettingsPath string

	// Listener is a socket already bound and listening, inherited from the daemon this one
	// took over (REQ-HND-001): Listen serves it instead of binding SocketPath. Clients that
	// connected during the handoff are waiting in its backlog.
	Listener *net.UnixListener

	// handshakeTimeout replaces HandshakeTimeout. It is unexported because nothing
	// legitimate needs another value (REQ-SEC-017): it exists so a test can measure the
	// deadline on the real clock in milliseconds rather than seconds. Zero means
	// HandshakeTimeout.
	handshakeTimeout time.Duration
}

// HandshakeTimeout is how long a connection has, from accept, to complete `system.hello`
// (REQ-SEC-017, API Spec §2 step 3a). Past it the daemon answers UNAUTHORIZED and closes,
// so a peer that never speaks cannot hold a connection — a file descriptor and a goroutine —
// for the life of the daemon. It is two and a half times the official client's whole DialTimeout, which covers
// connect and handshake together, and it is a constant rather than a setting.
const HandshakeTimeout = 5 * time.Second

// Server accepts client connections on the Unix socket and dispatches JSON-RPC methods.
type Server struct {
	cfg       Config
	token     string
	listener  net.Listener
	startedAt time.Time
	methods   map[string]method

	wg sync.WaitGroup

	// seq numbers the notifications of API Spec §6: one counter for this daemon run,
	// shared by every connection, so the same event carries the same number for everyone.
	// It is not persisted and must not be — it names one run, and a client is told not to
	// carry one across a reconnect.
	seq atomic.Uint64

	mu    sync.Mutex
	conns map[*conn]struct{}
	// activity numbers interactive requests, so the foreground client is the connection
	// holding the highest one. A counter rather than a clock: two requests in the same
	// millisecond still have an order.
	activity atomic.Uint64

	// events is the dispatcher's bus subscription. `Listen` takes it and `Notify` drains
	// it, because `Notify` runs on a goroutine of its own and nothing orders that goroutine
	// against the first event a module publishes: subscribed from inside it, everything
	// published before the scheduler got round to it reached no one.
	events *bus.Subscription

	// observeResult is nil except under test; see resultObserver.
	observeResult resultObserver

	// maxMessageBytes is the limit the next connection will be greeted with. `limits.set`
	// stores it; each handshake reads it once, so a live connection keeps its own.
	maxMessageBytes atomic.Int64
	// frames counts how close traffic comes to the limit this run (REQ-OBS-005).
	frames frameStats
	// settingsMu serialises `limits.set`, so two clients raising the limit at once write
	// the file one after the other and the daemon keeps the value the file ends with.
	settingsMu sync.Mutex

	// suspended is a handoff's hold on the accept loop, nil when there is none,
	// abandoned a server whose socket went to the next daemon (handoff.go), and
	// closing marks shutdown so Serve never calls wg.Add concurrently with Close's
	// wg.Wait. Guarded by mu.
	suspended *suspension
	abandoned bool
	closing   bool
}

// nextSeq hands out the next notification number. Every notification the daemon emits goes
// through here, including the ones a subscription emits on its own goroutine, so that the
// counter has exactly one source.
func (s *Server) nextSeq() uint64 { return s.seq.Add(1) }

// currentSeq reports the highest number handed out so far, which is what `session.snapshot`
// records as the events its result already contains (§5.3).
func (s *Server) currentSeq() uint64 { return s.seq.Load() }

// Listen creates the runtime directory, loads or creates the token and binds the socket
// with mode 0600 (REQ-SEC-007). It does not serve yet; call Serve.
func Listen(ctx context.Context, cfg Config) (*Server, error) {
	if cfg.SocketPath == "" || cfg.TokenPath == "" {
		return nil, errors.New("api: SocketPath and TokenPath are required")
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	if cfg.Bus == nil {
		cfg.Bus = bus.New()
	}
	if cfg.MaxMessageBytes == 0 {
		cfg.MaxMessageBytes = config.DefaultMaxMessageBytes
	}
	if err := config.ValidMaxMessageBytes(cfg.MaxMessageBytes); err != nil {
		return nil, fmt.Errorf("api: %w", err)
	}
	if cfg.handshakeTimeout == 0 {
		cfg.handshakeTimeout = HandshakeTimeout
	}

	token, err := LoadOrCreateToken(cfg.TokenPath)
	if err != nil {
		return nil, err
	}

	ln, err := bind(ctx, cfg)
	if err != nil {
		return nil, err
	}

	s := &Server{
		cfg:       cfg,
		token:     token,
		listener:  ln,
		startedAt: time.Now(),
		conns:     make(map[*conn]struct{}),
		events:    cfg.Bus.SubscribeBuffered(dispatchBuffer, dispatchedKinds...),
	}
	s.maxMessageBytes.Store(int64(cfg.MaxMessageBytes))
	s.methods = s.registry()
	return s, nil
}

// SocketPath reports the bound socket, which is useful when the caller let the server
// choose it.
func (s *Server) SocketPath() string { return s.cfg.SocketPath }

// Token reports the per-installation token. Clients read it from the token file; this
// accessor exists for the composition root and for tests.
func (s *Server) Token() string { return s.token }

// Serve accepts connections until ctx is cancelled or Close is called.
func (s *Server) Serve(ctx context.Context) error {
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		select {
		case <-ctx.Done():
			// Closing the listener stops new connections; closing the live ones unblocks
			// their read loops. Without the second step a client that simply stops talking
			// keeps the daemon from shutting down.
			s.markClosing()
			_ = s.listener.Close()
			s.closeConns()
		case <-stop:
		}
	}()

	for {
		netConn, acceptErr := s.listener.Accept()
		if acceptErr != nil && ctx.Err() == nil {
			if resumed, abandoned := s.parkIfSuspended(); resumed {
				continue
			} else if abandoned {
				s.wg.Wait()
				return nil
			}
		}
		if acceptErr != nil {
			// A closed listener is how Close and context cancellation stop this loop;
			// that is a clean stop, not a failure to report.
			if isShutdown(ctx, acceptErr) {
				s.wg.Wait()
				return nil
			}
			return fmt.Errorf("api: accept: %w", acceptErr)
		}

		c := s.newConn(netConn)
		if !s.trackAndAdd(c) {
			_ = netConn.Close()
			continue
		}
		go func() {
			defer s.wg.Done()
			defer s.untrack(c)
			c.serve(ctx)
		}()
	}
}

// Close stops accepting, closes the dispatcher's bus subscription (which ends `Notify`),
// closes every live connection and removes the socket file.
func (s *Server) Close() error {
	s.markClosing()
	err := s.listener.Close()
	// Also what frees the bus from a server whose `Notify` never ran.
	s.events.Close()

	s.closeConns()
	s.wg.Wait()
	s.mu.Lock()
	abandoned := s.abandoned
	s.mu.Unlock()
	if abandoned {
		// The next daemon serves this path now.
		return nil
	}
	if rmErr := os.Remove(s.cfg.SocketPath); rmErr != nil && !os.IsNotExist(rmErr) {
		return errors.Join(err, fmt.Errorf("api: remove socket: %w", rmErr))
	}
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}

// markClosing records that shutdown has begun so trackAndAdd refuses new connections
// before Close reaches wg.Wait.
func (s *Server) markClosing() {
	s.mu.Lock()
	s.closing = true
	s.mu.Unlock()
}

// trackAndAdd registers c and increments wg under s.mu so Serve can never call wg.Add(1)
// concurrently with or after Close's wg.Wait.
func (s *Server) trackAndAdd(c *conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return false
	}
	s.conns[c] = struct{}{}
	s.wg.Add(1)
	return true
}

// isShutdown reports whether an Accept error means the server is stopping rather than
// failing.
func isShutdown(ctx context.Context, err error) bool {
	return ctx.Err() != nil || errors.Is(err, net.ErrClosed)
}

// closeConns closes every live connection, which unblocks the read loop each one is
// parked in. Safe to call more than once: conn.close goes through a sync.Once.
func (s *Server) closeConns() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns {
		_ = c.close()
	}
}

func (s *Server) untrack(c *conn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.conns, c)
}

// removeStaleSocket deletes a leftover socket file, refusing to touch anything that is
// not a socket so a mistyped path cannot delete a regular file.
func removeStaleSocket(path string) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("api: inspect %s: %w", path, err)
	}
	if info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("api: %s exists and is not a socket; refusing to remove it", path)
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("api: remove the stale socket %s: %w", path, err)
	}
	return nil
}
