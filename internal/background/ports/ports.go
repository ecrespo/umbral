// Package ports defines the hexagonal boundaries for internal/background (DD-020, REQ-BKG-001..003).
package ports

import (
	"context"

	"github.com/ecrespo/umbral/internal/background/domain"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

// Store persists background jobs in SQLite (`background_jobs`).
type Store interface {
	Create(ctx context.Context, job domain.Job) error
	Get(ctx context.Context, id string) (domain.Job, error)
	List(ctx context.Context, status domain.Status, limit int) ([]domain.Job, error)
	Update(ctx context.Context, job domain.Job) error
	// RecoverInterrupted marks jobs left `running` before a daemon restart as `paused`
	// with a recovery note so nothing silently re-executes unapproved mutations (REQ-BKG-002).
	RecoverInterrupted(ctx context.Context, now int64) (int, error)
}

// ExecutionResult captures the outcome of running a worktree-isolated background job thread.
type ExecutionResult struct {
	ThreadID   string
	WorktreeID string
	StopReason string
	Err        error
}

// ExecutionRequest carries bounded job parameters into the agent+worktree runner.
type ExecutionRequest struct {
	JobID           string
	Title           string
	Prompt          string
	CWD             string
	WorkspaceID     string
	Mode            secdomain.Mode
	MaxSteps        int
	BudgetTokens    int64
	MaxCostMicroUSD int64
}

// Runner creates a worktree-isolated thread and runs one background job turn until completion
// or context cancellation (timeout/pause/cancel).
type Runner interface {
	// ValidateWorktreeEligible confirms cwd sits inside a non-bare git repository so worktree
	// isolation can be enforced before enqueueing (REQ-BKG-001).
	ValidateWorktreeEligible(ctx context.Context, cwd string) error
	// RunJob executes the job inside a freshly created git worktree and returns its thread/worktree IDs.
	RunJob(ctx context.Context, req ExecutionRequest) ExecutionResult
	// CancelThread cancels an actively running job thread if one is running.
	CancelThread(ctx context.Context, threadID string) error
}

// Service is the inbound port served by `background.*` RPCs and the worker loop.
type Service interface {
	Submit(ctx context.Context, p domain.SubmitParams) (domain.Job, error)
	Get(ctx context.Context, id string) (domain.Job, error)
	List(ctx context.Context, status domain.Status, limit int) ([]domain.Job, error)
	Pause(ctx context.Context, id string) (domain.Job, error)
	Resume(ctx context.Context, id string) (domain.Job, error)
	Cancel(ctx context.Context, id string) (domain.Job, error)
}
