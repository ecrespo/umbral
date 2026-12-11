// Package ports defines the hexagonal inbound and outbound contracts for Umbral's declarative
// lifecycle hooks engine (DD-039, REQ-HOK-001..006).
package ports

import (
	"context"

	"github.com/ecrespo/umbral/internal/bus"
	"github.com/ecrespo/umbral/internal/hooks/domain"
)

// Bus notification kinds published by the hooks engine (API §6, DD-039).
const (
	KindHookChanged  bus.Kind = "hook.changed"
	KindHookExecuted bus.Kind = "hook.executed"
)

// HookChanged announces a persisted create, update, enable/disable, delete, trust, or held alert.
type HookChanged struct {
	ID         string
	Name       string
	Scope      domain.Scope
	Action     string
	TrustState domain.TrustState
}

// EventKind implements bus.Event.
func (HookChanged) EventKind() bus.Kind { return KindHookChanged }

// HookExecuted announces a completed hook execution (redacted per REQ-HOK-006).
type HookExecuted struct {
	HookID     string
	Name       string
	Event      domain.Event
	ThreadID   string
	Decision   domain.Decision
	DurationMs int64
	Blocked    bool
}

// EventKind implements bus.Event.
func (HookExecuted) EventKind() bus.Kind { return KindHookExecuted }

// Publisher announces persisted hook events on the daemon bus.
type Publisher interface {
	Publish(ev bus.Event)
}

// TrustRecord stores a user-approved canonical SHA-256 pin (`hook_trust` table).
type TrustRecord struct {
	HookID        string
	TrustedSHA256 string
	TrustedAt     int64
}

// Store persists declarative hooks and SHA-256 trust pins in SQLite (`hooks`, `hook_trust`).
type Store interface {
	Upsert(ctx context.Context, h domain.Hook) error
	GetByID(ctx context.Context, id string) (domain.Hook, error)
	GetByKey(ctx context.Context, scope domain.Scope, repoRoot, agentName, name string) (domain.Hook, error)
	List(ctx context.Context) ([]domain.Hook, error)
	SetEnabled(ctx context.Context, id string, enabled bool, now int64) (domain.Hook, error)
	Delete(ctx context.Context, id string) error
	GetTrust(ctx context.Context, hookID string) (TrustRecord, bool, error)
	SetTrust(ctx context.Context, rec TrustRecord) error
	DeleteTrust(ctx context.Context, hookID string) error
}

// ConfigLoader loads/writes `.umbral/hooks.toml` and `$XDG_CONFIG_HOME/umbral/hooks.toml`,
// resolves local script bytes for SHA-256 digesting, and imports foreign hook configs read-only.
type ConfigLoader interface {
	LoadScope(scope domain.Scope, rootDir string) ([]domain.Hook, error)
	SaveScope(scope domain.Scope, rootDir string, hooks []domain.Hook) (filePath string, err error)
	ReadReferencedScript(repoRoot, command string) []byte
	ImportForeign(sourcePath, repoRoot string) ([]domain.Hook, []string, error)
}

// Runner executes a single declarative hook handler (`command`, `prompt`, or `wasm`, REQ-HOK-002/003/006).
type Runner interface {
	Execute(ctx context.Context, h domain.Hook, payload domain.Payload) (domain.ExecResult, error)
}

// Tracer optionally wraps each hook execution in an OpenTelemetry span (`hook.<event>`, Art. 7).
type Tracer interface {
	StartHookSpan(ctx context.Context, h domain.Hook, threadID string) (context.Context, func(res domain.ExecResult, err error))
}

// Dispatcher is the narrow port consumed by internal/harness, internal/agents, and internal/worktrees.
type Dispatcher interface {
	Dispatch(ctx context.Context, event domain.Event, repoRoot, matchTarget string, payload domain.Payload) (domain.DispatchResult, error)
}

// Service is the full CRUD + trust + dry-run test inbound port served by internal/api (`hook.*`).
type Service interface {
	Dispatcher
	List(ctx context.Context, filter domain.ListFilter) ([]domain.HookView, error)
	Get(ctx context.Context, id string) (domain.HookView, error)
	Create(ctx context.Context, p domain.CreateParams) (domain.HookView, error)
	Update(ctx context.Context, p domain.UpdateParams) (domain.HookView, error)
	SetEnabled(ctx context.Context, id string, enabled bool) (domain.HookView, error)
	Trust(ctx context.Context, id, expectedSHA256 string) (domain.HookView, error)
	TestHook(ctx context.Context, id string, payload domain.Payload) (domain.ExecResult, error)
	Delete(ctx context.Context, id string) (bool, error)
	Import(ctx context.Context, p domain.ImportParams) (domain.ImportResult, error)
}
