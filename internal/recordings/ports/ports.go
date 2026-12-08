// Package ports defines the persistence, service, and bus event ports for the
// recordings module (DD-031, REQ-REC-001..005).
package ports

import (
	"context"

	"github.com/ecrespo/umbral/internal/bus"
	"github.com/ecrespo/umbral/internal/recordings/domain"
)

// KindRecordingStateChanged is the bus and wire notification kind for recording transitions (API §6).
const KindRecordingStateChanged bus.Kind = "recording.state_changed"

// StateChanged announces a recording starting, pausing, resuming, stopping, or being deleted.
type StateChanged struct {
	RecordingID  string
	State        domain.State
	Kind         domain.Kind
	SessionID    string
	ThreadID     string
	DurationMS   int64
	BytesWritten int64
	Deleted      bool
}

// EventKind implements bus.Event.
func (StateChanged) EventKind() bus.Kind { return KindRecordingStateChanged }

// Store persists recording rows in SQLite (`recordings`, migration 0018).
type Store interface {
	Insert(ctx context.Context, rec domain.Recording) error
	Get(ctx context.Context, id string) (domain.Recording, error)
	List(ctx context.Context, f domain.ListFilter) ([]domain.Recording, error)
	Update(ctx context.Context, rec domain.Recording) error
	Delete(ctx context.Context, id string) error
	FinalizeOrphans(ctx context.Context, nowMs int64) (int, error)
}

// Service is the inbound port exposed to internal/api (`recording.*`).
type Service interface {
	Start(ctx context.Context, p domain.StartParams) (domain.Recording, error)
	Stop(ctx context.Context, id string) (domain.Recording, error)
	Pause(ctx context.Context, id string) (domain.Recording, error)
	Resume(ctx context.Context, id string) (domain.Recording, error)
	List(ctx context.Context, f domain.ListFilter) ([]domain.Recording, error)
	Get(ctx context.Context, id string) (domain.Recording, error)
	Export(ctx context.Context, p domain.ExportParams) (domain.ExportResult, error)
	Delete(ctx context.Context, id string) error
}
