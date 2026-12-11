// Package ports defines the inbound and outbound ports of the declarative multi-agent
// profile registry (DD-038, REQ-AGP-001..005).
package ports

import (
	"context"

	"github.com/ecrespo/umbral/internal/agentdefs/domain"
	"github.com/ecrespo/umbral/internal/bus"
)

// KindProfileChanged is `agent.profile_changed` (API §6, DD-038).
const KindProfileChanged bus.Kind = "agent.profile_changed"

// ProfileChanged announces a persisted create, update, enable/disable, delete, or import.
type ProfileChanged struct {
	ID     string
	Name   string
	Scope  domain.Scope
	Action string
}

// EventKind implements bus.Event.
func (ProfileChanged) EventKind() bus.Kind { return KindProfileChanged }

// Publisher announces persisted profile changes on the daemon bus.
type Publisher interface {
	Publish(ev bus.Event)
}

// Store persists profile records and enabled/override metadata in SQLite (`agent_profiles`).
type Store interface {
	Upsert(ctx context.Context, p domain.Profile) error
	GetByID(ctx context.Context, id string) (domain.Profile, error)
	GetByKey(ctx context.Context, scope domain.Scope, repoRoot, name string) (domain.Profile, error)
	List(ctx context.Context) ([]domain.Profile, error)
	SetEnabled(ctx context.Context, id string, enabled bool, now int64) (domain.Profile, error)
	Delete(ctx context.Context, id string) error
}

// FileStore reads and atomically writes canonical `.umbral/agents/<name>.md` and
// `$XDG_CONFIG_HOME/umbral/agents/<name>.md` files, and scans foreign agent directories
// read-only for import (`.claude/agents`, `.gemini/agents`, `.opencode/agents`).
type FileStore interface {
	ScanScope(scope domain.Scope, rootDir string) ([]domain.Profile, error)
	WriteProfile(scope domain.Scope, rootDir string, p domain.Profile) (filePath string, err error)
	DeleteProfile(filePath string) error
	ScanForeignPath(sourcePath string) ([]domain.Profile, []string, error)
}

// Registry is the read/resolve port consumed by `internal/agents` at turn start and
// `delegate_subagent` invocation (DD-038, REQ-AGP-001, REQ-AGP-002).
type Registry interface {
	Resolve(ctx context.Context, name, repoRoot string) (domain.Profile, error)
	List(ctx context.Context, filter domain.ListFilter) ([]domain.Profile, error)
}

// Service is the full CRUD + import inbound port served by `internal/api` (`agent.profile.*`).
type Service interface {
	Registry
	Get(ctx context.Context, id, name, repoRoot string) (domain.Profile, error)
	Create(ctx context.Context, p domain.CreateParams) (domain.Profile, error)
	Update(ctx context.Context, p domain.UpdateParams) (domain.Profile, error)
	SetEnabled(ctx context.Context, id string, enabled bool) (domain.Profile, error)
	Delete(ctx context.Context, id string) (bool, error)
	Import(ctx context.Context, p domain.ImportParams) (domain.ImportResult, error)
}
