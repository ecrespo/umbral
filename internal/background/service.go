// Package background implements Phase F3a Background Agents: persistent SQLite job queue,
// mandatory git worktree isolation, per-job step/token/cost/timeout budgets, pause/resume/cancel
// lifecycle controls, restart recovery, and sandbox-gated full-auto policy ceiling
// (DD-020, REQ-BKG-001..003).
package background

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/ecrespo/umbral/internal/background/domain"
	"github.com/ecrespo/umbral/internal/background/ports"
)

// Config wires the background job service via its ports.
type Config struct {
	Store            ports.Store
	Runner           ports.Runner
	SandboxEnforcing func() bool
	NewID            func(prefix string) string
	Now              func() time.Time
	MaxConcurrent    int
}

// Service implements ports.Service and manages the background worker pool.
type Service struct {
	cfg     Config
	mu      sync.Mutex
	cancels map[string]context.CancelFunc
	wakeup  chan struct{}
}

var _ ports.Service = (*Service)(nil)

// NewService constructs the background job service.
func NewService(cfg Config) (*Service, error) {
	if cfg.Store == nil {
		return nil, errors.New("background: Store is required")
	}
	if cfg.NewID == nil {
		return nil, errors.New("background: NewID is required")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.MaxConcurrent <= 0 {
		cfg.MaxConcurrent = 2
	}
	return &Service{
		cfg:     cfg,
		cancels: map[string]context.CancelFunc{},
		wakeup:  make(chan struct{}, 1),
	}, nil
}

// Recover marks any jobs left running from a previous daemon crash as paused (REQ-BKG-002).
func (s *Service) Recover(ctx context.Context) (int, error) {
	return s.cfg.Store.RecoverInterrupted(ctx, s.nowMs())
}

// Submit validates budgets, sandbox policy ceiling (REQ-BKG-003), and mandatory git worktree
// eligibility (REQ-BKG-001), then enqueues the job in SQLite.
func (s *Service) Submit(ctx context.Context, p domain.SubmitParams) (domain.Job, error) {
	enforcing := s.cfg.SandboxEnforcing != nil && s.cfg.SandboxEnforcing()
	p, err := p.Validate(enforcing)
	if err != nil {
		return domain.Job{}, err
	}
	if s.cfg.Runner != nil {
		if err := s.cfg.Runner.ValidateWorktreeEligible(ctx, p.CWD); err != nil {
			return domain.Job{}, fmt.Errorf("%w: %w", domain.ErrWorktreeRequired, err)
		}
	}
	now := s.nowMs()
	job := domain.Job{
		ID:              s.cfg.NewID("bgj"),
		Title:           p.Title,
		Prompt:          p.Prompt,
		CWD:             p.CWD,
		WorkspaceID:     p.WorkspaceID,
		Mode:            p.Mode,
		Status:          domain.StatusQueued,
		MaxSteps:        p.MaxSteps,
		BudgetTokens:    p.BudgetTokens,
		MaxCostMicroUSD: *p.MaxCostMicroUSD,
		TimeoutS:        p.TimeoutS,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := s.cfg.Store.Create(ctx, job); err != nil {
		return domain.Job{}, err
	}
	s.notify()
	return job, nil
}

// Get retrieves one background job by ID.
func (s *Service) Get(ctx context.Context, id string) (domain.Job, error) {
	return s.cfg.Store.Get(ctx, id)
}

// List returns persisted background jobs optionally filtered by status.
func (s *Service) List(ctx context.Context, status domain.Status, limit int) ([]domain.Job, error) {
	if limit <= 0 {
		limit = 50
	}
	return s.cfg.Store.List(ctx, status, limit)
}

// Pause transitions a queued or running job to `paused`, cancelling any active turn.
func (s *Service) Pause(ctx context.Context, id string) (domain.Job, error) {
	job, err := s.cfg.Store.Get(ctx, id)
	if err != nil {
		return domain.Job{}, err
	}
	if job.Status != domain.StatusQueued && job.Status != domain.StatusRunning {
		return domain.Job{}, fmt.Errorf("%w: cannot pause job in status %q", domain.ErrConflict, job.Status)
	}
	job.Status = domain.StatusPaused
	job.UpdatedAt = s.nowMs()
	if err := s.cfg.Store.Update(ctx, job); err != nil {
		return domain.Job{}, err
	}
	s.cancelActive(ctx, job)
	return job, nil
}

// Resume moves a paused job back to `queued` and wakes the worker pool.
func (s *Service) Resume(ctx context.Context, id string) (domain.Job, error) {
	job, err := s.cfg.Store.Get(ctx, id)
	if err != nil {
		return domain.Job{}, err
	}
	if job.Status != domain.StatusPaused {
		return domain.Job{}, fmt.Errorf("%w: cannot resume job in status %q", domain.ErrConflict, job.Status)
	}
	// Re-check sandbox ceiling in case sandbox configuration changed while paused.
	if job.Mode == "full-auto" && (s.cfg.SandboxEnforcing == nil || !s.cfg.SandboxEnforcing()) {
		return domain.Job{}, domain.ErrSandboxRequired
	}
	job.Status = domain.StatusQueued
	job.Error = ""
	job.UpdatedAt = s.nowMs()
	if err := s.cfg.Store.Update(ctx, job); err != nil {
		return domain.Job{}, err
	}
	s.notify()
	return job, nil
}

// Cancel transitions any non-terminal job to `cancelled` and stops its running thread.
func (s *Service) Cancel(ctx context.Context, id string) (domain.Job, error) {
	job, err := s.cfg.Store.Get(ctx, id)
	if err != nil {
		return domain.Job{}, err
	}
	if job.Terminal() {
		return domain.Job{}, fmt.Errorf("%w: job %s is already %s", domain.ErrConflict, id, job.Status)
	}
	now := s.nowMs()
	job.Status = domain.StatusCancelled
	job.EndedAt = &now
	job.UpdatedAt = now
	if err := s.cfg.Store.Update(ctx, job); err != nil {
		return domain.Job{}, err
	}
	s.cancelActive(ctx, job)
	return job, nil
}

func (s *Service) cancelActive(ctx context.Context, job domain.Job) {
	s.mu.Lock()
	cancel := s.cancels[job.ID]
	delete(s.cancels, job.ID)
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if job.ThreadID != "" && s.cfg.Runner != nil {
		_ = s.cfg.Runner.CancelThread(ctx, job.ThreadID)
	}
}

func (s *Service) notify() {
	select {
	case s.wakeup <- struct{}{}:
	default:
	}
}

func (s *Service) nowMs() int64 {
	return s.cfg.Now().UnixMilli()
}
