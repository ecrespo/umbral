// Package sdk hosts ACP agents on github.com/coder/acp-go-sdk (REQ-ACP-001, 002, 006, 009):
// one process per thread, launched through its manifest in an isolated home with an
// allowlisted environment, spoken to over stdio, and ended when it exits, stops speaking ACP
// or falls silent.
package sdk

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/acp-go-sdk"

	"github.com/ecrespo/umbral/internal/acp/domain"
	"github.com/ecrespo/umbral/internal/acp/ports"
)

// Config wires the host. Dir and Secrets are required.
type Config struct {
	// Entries are `[[acp.agents]]`, read at start.
	Entries []domain.Entry
	// Manifests are the manifests an entry may name; nil is domain.Builtin().
	Manifests map[string]domain.Manifest
	// Dir is where each thread's isolated home is made: `acp/` in the daemon's runtime
	// directory, so nothing of it outlives the machine's session.
	Dir     string
	Secrets ports.Secrets
	// Files performs the file requests a turn allowed; nil refuses them.
	Files ports.Files
	// Terminals runs the terminals a turn allowed; nil refuses them.
	Terminals ports.Terminals
	// Confiner puts each agent's process in the sandbox; nil launches it unconfined.
	Confiner ports.Confiner
	// Relays serves the model relay of an entry that names one (REQ-SBX-009); nil refuses
	// such an entry.
	Relays ports.Relays
	// NetworkProfile records, at each launch, whether the thread's agent was given a network
	// profile the sandbox enforces (REQ-ACP-007); an error launches nothing. nil records
	// nothing.
	NetworkProfile func(ctx context.Context, threadID string, confined bool) error
	// MaxTerminals is `[acp] max_terminals`; zero is domain.DefaultMaxTerminals.
	MaxTerminals int
	// Pending reports whether an approval of the thread is pending, which pauses the silence
	// timer (REQ-ACP-006); nil is never.
	Pending func(threadID string) bool
	// SilenceTimeout is `[acp] silence_timeout`; zero is domain.DefaultSilenceTimeout.
	SilenceTimeout time.Duration
	// KillAfter is how long a cancelled turn may take to end before the process is killed
	// (REQ-ACP-008); zero is five seconds.
	KillAfter time.Duration
	// Environ is the daemon's environment, which the agent's is filtered from; nil is
	// os.Environ.
	Environ func() []string
	Logger  *slog.Logger
}

// Request names a thread's agent and where it runs: the thread's worktree, or its directory
// without one (REQ-ACP-001).
type Request struct {
	ThreadID string
	Agent    string
	Dir      string
}

// Host is the daemon's ACP client.
type Host struct {
	cfg     Config
	entries map[string]domain.Entry

	mu     sync.Mutex
	closed bool
	agents map[string]*process // thread id → its running agent

	// pids counts, per pid, the agent processes started and not yet ended with their session,
	// whether or not their handshake finished: an agent can dial the daemon before it speaks
	// ACP. A count, because a pid listed until close may be reused by a newer agent before then,
	// and the older one's release must not unlist the newer.
	pidMu sync.Mutex
	pids  map[int]int
	// trees are the agents' process trees from the moment each joins its own, before any
	// handshake: where a tree is a Job Object, membership is what the peer check asks.
	trees map[*tree]int
}

// New builds a host.
func New(cfg Config) (*Host, error) {
	if cfg.Dir == "" {
		return nil, errors.New("acp: a Dir is required")
	}
	if cfg.Secrets == nil {
		return nil, errors.New("acp: Secrets are required")
	}
	if cfg.Manifests == nil {
		cfg.Manifests = domain.Builtin()
	}
	if cfg.MaxTerminals <= 0 {
		cfg.MaxTerminals = domain.DefaultMaxTerminals
	}
	if cfg.Pending == nil {
		cfg.Pending = func(string) bool { return false }
	}
	if cfg.SilenceTimeout <= 0 {
		cfg.SilenceTimeout = domain.DefaultSilenceTimeout
	}
	if cfg.KillAfter <= 0 {
		cfg.KillAfter = 5 * time.Second
	}
	if cfg.Environ == nil {
		cfg.Environ = os.Environ
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	h := &Host{cfg: cfg, entries: map[string]domain.Entry{}, agents: map[string]*process{}, pids: map[int]int{}, trees: map[*tree]int{}}
	for _, e := range cfg.Entries {
		if err := e.Validate(); err != nil {
			return nil, fmt.Errorf("acp: %w", err)
		}
		if _, dup := h.entries[e.Name]; dup {
			return nil, fmt.Errorf("acp: agent %q is listed twice", e.Name)
		}
		h.entries[e.Name] = e
	}
	return h, nil
}

// lookup is an entry and its manifest, or why there is none.
func (h *Host) lookup(agent string) (domain.Entry, domain.Manifest, error) {
	e, ok := h.entries[agent]
	if !ok {
		return domain.Entry{}, domain.Manifest{}, &domain.Refusal{
			Reason: domain.ReasonUnknownAgent,
			Detail: fmt.Sprintf("agent %q is not an [[acp.agents]] entry of config.toml", agent),
		}
	}
	m, ok := h.cfg.Manifests[e.ManifestName()]
	if !ok {
		return domain.Entry{}, domain.Manifest{}, &domain.Refusal{
			Reason: domain.ReasonNoManifest,
			Detail: fmt.Sprintf("agent %q has no manifest that makes it ask before every side effect (manifest %q is unknown)",
				agent, e.ManifestName()),
		}
	}
	return e, m, nil
}

// Check refuses an agent that may not run in dir (REQ-ACP-009): no such entry, no manifest, a
// key of its config the manifest does not allow, or a repository configuration of the agent
// in dir or above it.
func (h *Host) Check(agent, dir string) error {
	e, m, err := h.lookup(agent)
	if err != nil {
		return err
	}
	if _, err := m.Generate(e.Config); err != nil {
		return err
	}
	if e.Relay != "" {
		if _, err := h.relayUpstream(e, m); err != nil {
			return err
		}
	}
	found, err := findProjectConfig(m, dir)
	if err != nil {
		return err
	}
	if found != "" {
		return &domain.Refusal{
			Reason: domain.ReasonProjectConfig,
			Detail: fmt.Sprintf("%s configures the agent from the repository, after Umbral's configuration; remove it or create the thread elsewhere", found),
		}
	}
	return nil
}

// relayUpstream is the base URL of the provider an entry's relay forwards to, once the entry
// is known to be one the relay can serve: a manifest that can be pointed at a relay, a provider
// models.toml has, and an endpoint of the entry's that is that provider's (REQ-ACP-009).
func (h *Host) relayUpstream(e domain.Entry, m domain.Manifest) (string, error) {
	if !m.SupportsRelay() {
		return "", &domain.Refusal{
			Reason: domain.ReasonRelay,
			Detail: fmt.Sprintf("agent %q: manifest %q cannot be pointed at a relay", e.Name, m.Name),
		}
	}
	if h.cfg.Relays == nil {
		return "", &domain.Refusal{
			Reason: domain.ReasonRelay,
			Detail: fmt.Sprintf("agent %q names a relay, and this daemon serves none", e.Name),
		}
	}
	upstream, err := h.cfg.Relays.Upstream(e.Relay)
	if err != nil {
		return "", &domain.Refusal{Reason: domain.ReasonRelay, Detail: fmt.Sprintf("agent %q: relay %q: %v", e.Name, e.Relay, err)}
	}
	// The relay's address is not known yet; any origin shows whether the entry can be pointed.
	if m.Relay != nil && m.PortFlag != "" {
		if _, err := m.Relay(e.Config, upstream, "http://127.0.0.1:1", "x"); err != nil {
			return "", err
		}
	} else if m.RelayEnv != nil {
		if _, err := m.RelayEnv(upstream, "http://127.0.0.1:1", "x"); err != nil {
			return "", err
		}
	}
	return upstream, nil
}

// loopbackPorts are n distinct ports free on the loopback now. They are released before the
// relay and the agent take them, so another process could take one first; either then fails
// to listen, and the launch with it.
func loopbackPorts(ctx context.Context, n int) ([]uint16, error) {
	var lc net.ListenConfig
	out := make([]uint16, 0, n)
	held := make([]net.Listener, 0, n)
	defer func() {
		for _, ln := range held {
			_ = ln.Close()
		}
	}()
	for range n {
		ln, err := lc.Listen(ctx, "tcp4", "127.0.0.1:0")
		if err != nil {
			return nil, fmt.Errorf("acp: find a free loopback port: %w", err)
		}
		held = append(held, ln)
		out = append(out, uint16(ln.Addr().(*net.TCPAddr).Port))
	}
	return out, nil
}

// findProjectConfig returns the first of the manifest's project configuration entries found in
// dir or a directory above it, up to the repository's top — the nearest directory holding a
// `.git` git itself would take for a repository — or, outside a repository, up to the root. ""
// is none. A `.git` git would refuse does not stop the search: the agent, asking git for its
// top, would read on past it.
func findProjectConfig(m domain.Manifest, dir string) (string, error) {
	dir = filepath.Clean(dir)
	for {
		for _, name := range m.ProjectConfig {
			p := filepath.Join(dir, name)
			_, err := os.Lstat(p)
			if err == nil {
				return p, nil
			}
			if !errors.Is(err, os.ErrNotExist) {
				return "", fmt.Errorf("acp: look for %s: %w", p, err)
			}
		}
		if isGitEntry(filepath.Join(dir, ".git")) {
			return "", nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil
		}
		dir = parent
	}
}

// isGitEntry reports whether p is a `.git` git would take for a repository: a gitdir, a symlink
// to one, or a file `gitdir: <dir>` naming one.
func isGitEntry(p string) bool {
	info, err := os.Stat(p)
	if err != nil {
		return false
	}
	if info.IsDir() {
		return isGitDir(p)
	}
	raw, ok := readGitFile(p)
	if !ok {
		return false
	}
	target, ok := strings.CutPrefix(raw, "gitdir: ")
	if !ok || target == "" {
		return false
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(p), target)
	}
	return isGitDir(target)
}

// maxGitFile bounds a `.git` file or a `commondir`: either is one short path.
const maxGitFile = 4096

// readGitFile reads p, trimmed, if it is a regular file of at most maxGitFile bytes. The tree is
// the agent's to write, so p is opened without blocking — a FIFO would wait for a writer for
// good — and its type is checked on the open file, not on a path that could change under it.
func readGitFile(p string) (string, bool) {
	f, err := openNonblocking(p)
	if err != nil {
		return "", false
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxGitFile {
		return "", false
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxGitFile+1))
	if err != nil || len(raw) > maxGitFile {
		return "", false
	}
	return strings.TrimSpace(string(raw)), true
}

// isGitDir reports whether dir is a gitdir as git checks one: `HEAD`, and `objects` and `refs` in
// the directory its `commondir` names — a linked worktree's has no objects of its own — or in
// dir itself.
func isGitDir(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); err != nil {
		return false
	}
	common := dir
	if _, err := os.Lstat(filepath.Join(dir, "commondir")); err == nil {
		c, ok := readGitFile(filepath.Join(dir, "commondir"))
		if !ok || c == "" {
			return false
		}
		if !filepath.IsAbs(c) {
			c = filepath.Join(dir, c)
		}
		common = c
	}
	for _, name := range []string{"objects", "refs"} {
		if _, err := os.Stat(filepath.Join(common, name)); err != nil {
			return false
		}
	}
	return true
}

// Open launches the thread's agent and opens its session, if it is not running already.
func (h *Host) Open(ctx context.Context, req Request) error {
	_, err := h.ensure(ctx, req)
	return err
}

// ensure is the thread's running agent in req.Dir, launched now if there is none: its process
// ended, or it never started in this daemon run. A relaunch starts a new ACP session.
func (h *Host) ensure(ctx context.Context, req Request) (*process, error) {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil, errors.New("acp: the host is closed")
	}
	old := h.agents[req.ThreadID]
	if old != nil && old.alive() && old.dir == req.Dir && old.agent == req.Agent {
		h.mu.Unlock()
		return old, nil
	}
	delete(h.agents, req.ThreadID)
	h.mu.Unlock()
	if old != nil {
		old.kill()
	}

	p, err := h.launch(ctx, req)
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		p.kill()
		return nil, errors.New("acp: the host is closed")
	}
	h.agents[req.ThreadID] = p
	return p, nil
}

// launch starts the agent through its manifest (REQ-ACP-009), then `initialize` and
// `session/new` (REQ-ACP-001). The checks run again at every launch: the agent itself could
// have written a repository configuration since the last one.
func (h *Host) launch(ctx context.Context, req Request) (*process, error) {
	if err := h.Check(req.Agent, req.Dir); err != nil {
		return nil, err
	}
	entry, m, _ := h.lookup(req.Agent)
	config := entry.Config
	argv := append([]string{entry.Command}, entry.Args...)
	var (
		relay    ports.Relay
		network  *domain.Net
		relayEnv map[string]string
	)
	// Whatever fails before the agent is running closes the relay with it.
	launched := false
	defer func() {
		if !launched && relay != nil {
			_ = relay.Close()
		}
	}()
	if entry.Relay != "" {
		upstream, err := h.relayUpstream(entry, m)
		if err != nil {
			return nil, err
		}
		needsOwnPort := m.PortFlag != "" && m.Relay != nil
		portCount := 1
		if needsOwnPort {
			portCount = 2
		}
		pair, err := loopbackPorts(ctx, portCount)
		if err != nil {
			return nil, err
		}
		relayPort := pair[0]
		relay, err = h.cfg.Relays.Start(ctx, req.ThreadID, entry.Relay, relayPort)
		if err != nil {
			return nil, fmt.Errorf("%w: start the relay of %s: %w", domain.ErrAgent, entry.Name, err)
		}
		if needsOwnPort {
			own := pair[1]
			if config, err = m.Relay(entry.Config, upstream, relay.Origin(), relay.Token()); err != nil {
				return nil, err
			}
			argv = append(argv, m.PortFlag, strconv.Itoa(int(own)))
			// Only a network the sandbox enforces is asked for: one it cannot would launch
			// nothing, and the agent would still be better off behind the relay.
			if h.cfg.Confiner != nil && h.cfg.Confiner.ConfinesNetwork() {
				network = &domain.Net{Connect: []uint16{relayPort, own}, Bind: []uint16{own}}
			}
		} else {
			if relayEnv, err = m.RelayEnv(upstream, relay.Origin(), relay.Token()); err != nil {
				return nil, err
			}
			if h.cfg.Confiner != nil && h.cfg.Confiner.ConfinesNetwork() {
				network = &domain.Net{Connect: []uint16{relayPort}}
			}
		}
	}
	generated, err := m.Generate(config)
	if err != nil {
		return nil, err
	}
	refs := map[string]string{}
	for name, raw := range entry.EnvRefs {
		value, err := h.cfg.Secrets.Resolve(ctx, raw)
		if err != nil {
			return nil, fmt.Errorf("acp: agent %q: env_refs.%s: %w", entry.Name, name, err)
		}
		refs[name] = value
	}

	iso := domain.Isolation{Root: filepath.Join(h.cfg.Dir, req.ThreadID)}
	if err := os.RemoveAll(iso.Root); err != nil {
		return nil, fmt.Errorf("acp: clear the agent's home: %w", err)
	}
	for _, d := range iso.Dirs() {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, fmt.Errorf("acp: make the agent's home: %w", err)
		}
	}
	configPath := filepath.Join(iso.Config(), m.ConfigPath)
	if err := os.MkdirAll(filepath.Dir(configPath), 0o700); err != nil {
		return nil, fmt.Errorf("acp: make the agent's config directory: %w", err)
	}
	if err := os.WriteFile(configPath, generated, 0o600); err != nil {
		return nil, fmt.Errorf("acp: write the agent's config: %w", err)
	}

	if h.cfg.Confiner != nil {
		// A sandbox that cannot be set up launches nothing: the agent is never run unconfined
		// because confining it failed (REQ-SBX-001).
		argv, err = h.cfg.Confiner.Confine(domain.Confinement{ThreadID: req.ThreadID, Dir: req.Dir, Root: iso.Root, Net: network}, argv)
		if err != nil || len(argv) == 0 {
			_ = os.RemoveAll(iso.Root)
			return nil, fmt.Errorf("%w: confine %s: %w", domain.ErrAgent, entry.Name, errors.Join(err, errNoCommand(argv)))
		}
	}
	if h.cfg.NetworkProfile != nil {
		if err := h.cfg.NetworkProfile(ctx, req.ThreadID, network != nil); err != nil {
			_ = os.RemoveAll(iso.Root)
			return nil, fmt.Errorf("%w: record the network profile of %s: %w", domain.ErrAgent, entry.Name, err)
		}
	}
	// Not CommandContext: the process outlives the request that launched it, and ends by kill.
	cmd := exec.Command(argv[0], argv[1:]...) //nolint:noctx,gosec // outlives the request; the user's own [[acp.agents]] entry, behind the sandbox's helper
	cmd.Dir = req.Dir
	cmd.Env = domain.EnvironmentWithExtra(h.cfg.Environ(), iso, m, refs, relayEnv)
	// Its own session, and so its own process group: the shells and servers it starts end with
	// it, and a process it leaves behind is still known by its session for REQ-ORC-004.
	if err := isolateTree(cmd); err != nil {
		_ = os.RemoveAll(iso.Root)
		return nil, fmt.Errorf("%w: launch %s: %w", domain.ErrAgent, entry.Name, err)
	}
	p := newProcess(h, req, iso)
	p.relay = relay
	if err := p.start(cmd); err != nil {
		_ = os.RemoveAll(iso.Root)
		return nil, fmt.Errorf("%w: launch %s: %w", domain.ErrAgent, entry.Name, err)
	}
	// From here the process owns the relay: it is closed when the process ends.
	launched = true

	hctx, cancel := context.WithTimeout(ctx, h.cfg.SilenceTimeout)
	defer cancel()
	err = p.call(hctx, func(ctx context.Context) error {
		_, err := p.conn.Initialize(ctx, acp.InitializeRequest{
			ProtocolVersion: acp.ProtocolVersionNumber,
			ClientCapabilities: acp.ClientCapabilities{
				Fs:       acp.FileSystemCapabilities{ReadTextFile: true, WriteTextFile: true},
				Terminal: true,
			},
		})
		if err != nil {
			return replyError("initialize", err)
		}
		sess, err := p.conn.NewSession(ctx, acp.NewSessionRequest{Cwd: req.Dir, McpServers: []acp.McpServer{}})
		if err != nil {
			return replyError("session/new", err)
		}
		p.session = sess.SessionId
		return nil
	})
	if err != nil {
		p.kill()
		return nil, err
	}
	h.cfg.Logger.InfoContext(ctx, "acp agent started", slog.String("thread", req.ThreadID), slog.String("agent", req.Agent),
		slog.Int("pid", cmd.Process.Pid))
	return p, nil
}

// Close stops the thread's agent, if it runs.
func (h *Host) Close(threadID string) {
	h.mu.Lock()
	p := h.agents[threadID]
	delete(h.agents, threadID)
	h.mu.Unlock()
	if p != nil {
		p.kill()
	}
}

// Shutdown stops every agent; the host launches none after it.
func (h *Host) Shutdown() {
	h.mu.Lock()
	h.closed = true
	all := h.agents
	h.agents = map[string]*process{}
	h.mu.Unlock()
	for _, p := range all {
		p.kill()
	}
}

// Running reports whether the thread's agent process is running, for tests and status.
func (h *Host) Running(threadID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.agents[threadID]
	return p != nil && p.alive()
}

// AgentPIDs lists the hosted agents' processes. Each leads its own session, so a client is
// inside a hosted agent when one of these is its process, a parent, or its session's leader:
// the daemon refuses it what it refuses an agent's terminal (REQ-ORC-004, delta
// `2026-10-hosted-agent-peer`).
func (h *Host) AgentPIDs() []int {
	h.pidMu.Lock()
	out := make([]int, 0, len(h.pids))
	for pid := range h.pids {
		out = append(out, pid)
	}
	h.pidMu.Unlock()
	return out
}

// AgentTreeHolding is the pid of the hosted agent whose process tree holds pid, or 0: on Windows
// the agent's Job Object, which keeps what the agent left behind known as the agent's after its
// parent links are gone (REQ-ORC-004, delta `2026-10-windows-port`, decision 10).
func (h *Host) AgentTreeHolding(pid int) int {
	h.pidMu.Lock()
	defer h.pidMu.Unlock()
	for t, agent := range h.trees {
		if t.holds(pid) {
			return agent
		}
	}
	return 0
}

func (h *Host) trackTree(t *tree, agent int, live bool) {
	h.pidMu.Lock()
	defer h.pidMu.Unlock()
	if live {
		h.trees[t] = agent
		return
	}
	delete(h.trees, t)
}

func (h *Host) trackPID(pid int, live bool) {
	h.pidMu.Lock()
	defer h.pidMu.Unlock()
	if live {
		h.pids[pid]++
		return
	}
	if h.pids[pid]--; h.pids[pid] <= 0 {
		delete(h.pids, pid)
	}
}

// errNoCommand is a Confiner that returned no command to run.
func errNoCommand(argv []string) error {
	if len(argv) == 0 {
		return errors.New("the sandbox returned no command")
	}
	return nil
}
