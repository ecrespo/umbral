// Package ports declares the hexagonal ports of the direct SSH module (DD-032, REQ-RMT-004..009).
package ports

import (
	"context"
	"net"
	"time"

	"github.com/ecrespo/umbral/internal/bus"
	sessports "github.com/ecrespo/umbral/internal/sessions/ports"
	"github.com/ecrespo/umbral/internal/ssh/domain"
)

// Store persists configured SSH hosts in SQLite (`ssh_hosts`, migration 0019).
type Store interface {
	Add(ctx context.Context, h domain.Host) (domain.Host, error)
	Get(ctx context.Context, name string) (domain.Host, error)
	List(ctx context.Context) ([]domain.Host, error)
	Remove(ctx context.Context, name string) (bool, error)
	UpdateFingerprint(ctx context.Context, name, fingerprint string, nowMs int64) (domain.Host, error)
	TouchConnected(ctx context.Context, name string, nowMs int64) error
}

// ConfigDiscoverer reads ~/.ssh/config read-only and returns candidate hosts (REQ-RMT-004).
type ConfigDiscoverer interface {
	Discover() ([]domain.Host, error)
}

// ExecResult holds bounded output and exit status from an SSH exec channel.
type ExecResult struct {
	ExitCode  int
	Output    string
	Truncated bool
}

// DirEntry is one remote directory entry returned over SFTP.
type DirEntry struct {
	Name  string
	IsDir bool
	Size  int64
}

// Client manages authenticated SSH connections, strict known_hosts TOFU verification,
// interactive PTY channels, SSH exec, and pure-Go SFTP file operations.
type Client interface {
	Test(ctx context.Context, host domain.Host) (domain.TestResult, error)
	TrustFingerprint(ctx context.Context, host domain.Host, expectedFingerprint string) (string, error)
	OpenPTY(ctx context.Context, host domain.Host, cols, rows uint16, env map[string]string) (sessports.PTY, error)
	Exec(ctx context.Context, host domain.Host, cwd, command string, timeout time.Duration, maxBytes int) (ExecResult, error)
	ReadFile(ctx context.Context, host domain.Host, path string, maxBytes int64) ([]byte, bool, error)
	WriteFile(ctx context.Context, host domain.Host, path string, data []byte) error
	ListDir(ctx context.Context, host domain.Host, path string, maxEntries int) ([]DirEntry, error)
	DialTCP(ctx context.Context, host domain.Host, addr string) (net.Conn, error)
	Connected(name string) bool
	CloseHost(name string)
	Close() error
}

// Publisher sends ssh.host_state_changed events onto the daemon bus.
type Publisher interface {
	Publish(ev bus.Event)
}

// KindHostStateChanged is the bus.Kind for ssh.host_state_changed notifications.
const KindHostStateChanged bus.Kind = "ssh.host_state_changed"

// HostStateChanged is published whenever a direct SSH host is added, removed, tested,
// trusted, connected, or disconnected (API §6 `ssh.host_state_changed`).
type HostStateChanged struct {
	Name        string
	State       string
	Fingerprint string
	LastError   string
}

// EventKind implements bus.Event.
func (HostStateChanged) EventKind() bus.Kind { return KindHostStateChanged }

// KindForwardChanged is the bus.Kind for ssh.forward_changed notifications (API §6, REQ-RMT-011).
const KindForwardChanged bus.Kind = "ssh.forward_changed"

// ForwardChanged is published whenever a localhost SSH TCP port forward starts, closes, or is removed.
type ForwardChanged struct {
	ID         string
	Host       string
	LocalAddr  string
	RemoteHost string
	RemotePort int
	State      string
}

// EventKind implements bus.Event.
func (ForwardChanged) EventKind() bus.Kind { return KindForwardChanged }

// Service is the inbound port of the direct SSH module used by internal/api and internal/sessions.
type Service interface {
	List(ctx context.Context) ([]domain.Host, error)
	Discover(ctx context.Context) ([]domain.Host, error)
	Add(ctx context.Context, params domain.AddParams) (domain.Host, error)
	Remove(ctx context.Context, name string) (bool, error)
	Test(ctx context.Context, name string) (domain.TestResult, error)
	TrustFingerprint(ctx context.Context, name, fingerprint string) (domain.Host, error)
	Get(ctx context.Context, name string) (domain.Host, error)
	OpenPTY(ctx context.Context, target domain.ExecutionTarget, cols, rows uint16, env map[string]string) (sessports.PTY, error)
	ForwardList(ctx context.Context, host string) ([]domain.Forward, error)
	ForwardAdd(ctx context.Context, params domain.ForwardParams) (domain.Forward, error)
	ForwardRemove(ctx context.Context, id string) (bool, error)
	Close() error
}
