// Package ports defines the hexagonal boundaries for internal/triggers (REQ-TRG-001, REQ-TRG-002).
package ports

import (
	"context"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/triggers/domain"
)

// Store persists opt-in triggers and their audit trail in SQLite (`triggers`, `trigger_runs`).
type Store interface {
	CreateTrigger(ctx context.Context, t domain.Trigger) error
	GetTrigger(ctx context.Context, idOrName string) (domain.Trigger, error)
	ListTriggers(ctx context.Context) ([]domain.Trigger, error)
	SetEnabled(ctx context.Context, idOrName string, enabled bool) (domain.Trigger, error)
	DeleteTrigger(ctx context.Context, idOrName string) error
	RecordRun(ctx context.Context, run domain.TriggerRun) error
	ListRuns(ctx context.Context, triggerID string, limit int) ([]domain.TriggerRun, error)
	// CountLaunchedSince counts `launched` runs for triggerID with created_at >= sinceMs.
	CountLaunchedSince(ctx context.Context, triggerID string, sinceMs int64) (int, error)
}

// LaunchRequest describes the bounded scoped thread to create and run for a matched trigger.
type LaunchRequest struct {
	TriggerID       string
	TriggerName     string
	WorkspaceID     string
	CWD             string
	Mode            secdomain.Mode
	Prompt          string
	MaxSteps        int
	MaxCostMicroUSD int64
}

// ThreadLauncher creates and sends the initial turn on a scoped thread via internal/agents.
type ThreadLauncher interface {
	LaunchTriggeredThread(ctx context.Context, req LaunchRequest) (threadID string, err error)
}

// OfflinePolicy reports whether `router.offline = true` is currently active and whether a local
// model is available to handle offline execution safely (REQ-TRG-002).
type OfflinePolicy interface {
	IsOffline() bool
	HasLocalModel() bool
}

// Service is the inbound port served by `trigger.*` RPCs and event source adapters.
type Service interface {
	Add(ctx context.Context, p domain.CreateParams) (domain.Trigger, error)
	List(ctx context.Context) ([]domain.Trigger, error)
	Enable(ctx context.Context, idOrName string) (domain.Trigger, error)
	Disable(ctx context.Context, idOrName string) (domain.Trigger, error)
	Remove(ctx context.Context, idOrName string) error
	Runs(ctx context.Context, triggerID string, limit int) ([]domain.TriggerRun, error)
	Evaluate(ctx context.Context, ev domain.Event) ([]domain.TriggerRun, error)
}
