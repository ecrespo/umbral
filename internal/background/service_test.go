package background

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/ecrespo/umbral/internal/background/domain"
	"github.com/ecrespo/umbral/internal/background/ports"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

type memJobStore struct {
	mu   sync.Mutex
	jobs map[string]domain.Job
}

func newMemJobStore() *memJobStore { return &memJobStore{jobs: map[string]domain.Job{}} }

func (m *memJobStore) Create(_ context.Context, j domain.Job) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.jobs[j.ID] = j
	return nil
}

func (m *memJobStore) Get(_ context.Context, id string) (domain.Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	if !ok {
		return domain.Job{}, domain.ErrNotFound
	}
	return j, nil
}

func (m *memJobStore) List(_ context.Context, status domain.Status, _ int) ([]domain.Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.Job
	for _, j := range m.jobs {
		if status != "" && j.Status != status {
			continue
		}
		out = append(out, j)
	}
	return out, nil
}

func (m *memJobStore) Update(_ context.Context, j domain.Job) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.jobs[j.ID]; !ok {
		return domain.ErrNotFound
	}
	m.jobs[j.ID] = j
	return nil
}

func (m *memJobStore) RecoverInterrupted(_ context.Context, now int64) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for id, j := range m.jobs {
		if j.Status == domain.StatusRunning {
			j.Status = domain.StatusPaused
			j.Error = "interrupted by daemon restart"
			j.UpdatedAt = now
			m.jobs[id] = j
			n++
		}
	}
	return n, nil
}

type fakeJobRunner struct {
	worktreeErr error
	runFn       func(ctx context.Context, req ports.ExecutionRequest) ports.ExecutionResult
	cancelled   []string
}

func (f *fakeJobRunner) ValidateWorktreeEligible(_ context.Context, _ string) error {
	return f.worktreeErr
}

func (f *fakeJobRunner) RunJob(ctx context.Context, req ports.ExecutionRequest) ports.ExecutionResult {
	if f.runFn != nil {
		return f.runFn(ctx, req)
	}
	return ports.ExecutionResult{ThreadID: "thr_1", WorktreeID: "wtr_1", StopReason: "end_turn"}
}

func (f *fakeJobRunner) CancelThread(_ context.Context, threadID string) error {
	f.cancelled = append(f.cancelled, threadID)
	return nil
}

// TestBackgroundJobsEnforceWorktreeBudgetAndSandboxPolicyCeiling_REQ_BKG_003 verifies REQ-BKG-001
// and REQ-BKG-003:
// 1. Non-git directory is refused when worktree isolation cannot be established.
// 2. full-auto is refused unless OS sandbox confinement is actively enforcing.
// 3. Budget and timeout bounds are enforced; pause/resume/cancel state machine works cleanly.
func TestBackgroundJobsEnforceWorktreeBudgetAndSandboxPolicyCeiling_REQ_BKG_003(t *testing.T) {
	ctx := t.Context()
	st := newMemJobStore()
	runner := &fakeJobRunner{}
	var sandboxOn atomic.Bool
	var seq atomic.Int64

	svc, err := NewService(Config{
		Store:            st,
		Runner:           runner,
		SandboxEnforcing: sandboxOn.Load,
		NewID:            func(p string) string { return fmt.Sprintf("%s_%026d", p, seq.Add(1)) },
	})
	if err != nil {
		t.Fatal(err)
	}

	repoDir := t.TempDir()
	noGitDir := filepath.Join(t.TempDir(), "nogit")

	// 1. full-auto MUST be refused when sandbox is NOT enforcing (REQ-BKG-003).
	if _, err := svc.Submit(ctx, domain.SubmitParams{
		Prompt: "refactor repo", CWD: repoDir, Mode: secdomain.ModeFullAuto,
	}); !errors.Is(err, domain.ErrSandboxRequired) {
		t.Fatalf("expected ErrSandboxRequired for full-auto without sandbox, got %v", err)
	}

	// 2. Non-git directory MUST be refused when worktree isolation fails (REQ-BKG-001).
	runner.worktreeErr = errors.New("not a git repository")
	if _, err := svc.Submit(ctx, domain.SubmitParams{
		Prompt: "refactor repo", CWD: noGitDir, Mode: secdomain.ModeAutoEdit,
	}); !errors.Is(err, domain.ErrWorktreeRequired) {
		t.Fatalf("expected ErrWorktreeRequired for non-git dir, got %v", err)
	}
	runner.worktreeErr = nil

	// 3. Invalid budget / timeout bounds refused.
	if _, err := svc.Submit(ctx, domain.SubmitParams{
		Prompt: "bad timeout", CWD: repoDir, TimeoutS: 2,
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for timeout_s < 10, got %v", err)
	}

	// 4. auto-edit succeeds without sandbox; lifecycle pause -> resume -> cancel works.
	job, err := svc.Submit(ctx, domain.SubmitParams{
		Prompt: "fix flaky tests", CWD: repoDir, Mode: secdomain.ModeAutoEdit, MaxSteps: 20, BudgetTokens: 50000,
	})
	if err != nil {
		t.Fatalf("Submit auto-edit: %v", err)
	}
	if job.Status != domain.StatusQueued || job.MaxCostMicroUSD != domain.DefaultMaxCostMicroUSD {
		t.Fatalf("unexpected submitted job: %+v", job)
	}
	paused, err := svc.Pause(ctx, job.ID)
	if err != nil || paused.Status != domain.StatusPaused {
		t.Fatalf("Pause: %+v err=%v", paused, err)
	}
	resumed, err := svc.Resume(ctx, job.ID)
	if err != nil || resumed.Status != domain.StatusQueued {
		t.Fatalf("Resume: %+v err=%v", resumed, err)
	}
	cancelled, err := svc.Cancel(ctx, job.ID)
	if err != nil || cancelled.Status != domain.StatusCancelled || cancelled.EndedAt == nil {
		t.Fatalf("Cancel: %+v err=%v", cancelled, err)
	}

	// 5. full-auto IS permitted when OS sandbox IS actively enforcing (REQ-BKG-003).
	sandboxOn.Store(true)
	faJob, err := svc.Submit(ctx, domain.SubmitParams{
		Prompt: "sandboxed full-auto job", CWD: repoDir, Mode: secdomain.ModeFullAuto,
	})
	if err != nil || faJob.Mode != secdomain.ModeFullAuto {
		t.Fatalf("expected full-auto allowed under enforcing sandbox, got %+v err=%v", faJob, err)
	}
	// If sandbox turns off while paused, Resume MUST refuse full-auto!
	if _, err := svc.Pause(ctx, faJob.ID); err != nil {
		t.Fatal(err)
	}
	sandboxOn.Store(false)
	if _, err := svc.Resume(ctx, faJob.ID); !errors.Is(err, domain.ErrSandboxRequired) {
		t.Fatalf("expected ErrSandboxRequired when resuming full-auto after sandbox disabled, got %v", err)
	}
}
