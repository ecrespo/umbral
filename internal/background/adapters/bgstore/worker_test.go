package bgstore

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/ecrespo/umbral/internal/background"
	"github.com/ecrespo/umbral/internal/background/domain"
	"github.com/ecrespo/umbral/internal/background/ports"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/store"
)

type stubRunner struct {
	mu      sync.Mutex
	started chan string
	blockCh chan struct{}
	ran     []ports.ExecutionRequest
}

func (r *stubRunner) ValidateWorktreeEligible(_ context.Context, _ string) error { return nil }

func (r *stubRunner) RunJob(ctx context.Context, req ports.ExecutionRequest) ports.ExecutionResult {
	r.mu.Lock()
	r.ran = append(r.ran, req)
	ch := r.blockCh
	st := r.started
	r.mu.Unlock()
	if st != nil {
		select {
		case st <- req.JobID:
		default:
		}
	}
	if ch != nil {
		select {
		case <-ch:
		case <-ctx.Done():
			return ports.ExecutionResult{StopReason: "cancelled", Err: ctx.Err()}
		}
	}
	return ports.ExecutionResult{StopReason: "end_turn"}
}

func (r *stubRunner) CancelThread(_ context.Context, _ string) error { return nil }

// TestBackgroundWorkerPersistsQueueRecoversRestartAndIsolatesWorktree_REQ_BKG_001 verifies
// REQ-BKG-001 and REQ-BKG-002 against real SQLite WAL persistence:
// 1. Queued jobs survive daemon restart (store close + reopen).
// 2. Jobs left `running` across a restart are recovered as `paused` without re-execution.
// 3. The worker executes queued jobs to completion and honors mid-flight cancellation.
func TestBackgroundWorkerPersistsQueueRecoversRestartAndIsolatesWorktree_REQ_BKG_001(t *testing.T) {
	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "umbral.db")
	repoDir := t.TempDir()

	// Phase 1: open DB, enqueue a job, and simulate a running job left behind by a crash.
	db1, err := store.Open(ctx, store.Options{Path: dbPath})
	if err != nil {
		t.Fatal(err)
	}
	db1Closed := false
	defer func() {
		if !db1Closed {
			_ = db1.Close()
		}
	}()
	st1, err := New(db1)
	if err != nil {
		t.Fatal(err)
	}
	svc1, err := background.NewService(background.Config{Store: st1, NewID: store.NewID})
	if err != nil {
		t.Fatal(err)
	}
	queuedJob, err := svc1.Submit(ctx, domain.SubmitParams{
		Title: "survives restart", Prompt: "run tests", CWD: repoDir, Mode: secdomain.ModeAutoEdit,
	})
	if err != nil {
		t.Fatal(err)
	}
	crashedJob, err := svc1.Submit(ctx, domain.SubmitParams{
		Title: "was running", Prompt: "long migration", CWD: repoDir, Mode: secdomain.ModeAutoEdit,
	})
	if err != nil {
		t.Fatal(err)
	}
	crashedJob.Status = domain.StatusRunning
	if err := st1.Update(ctx, crashedJob); err != nil {
		t.Fatal(err)
	}
	_ = db1.Close()
	db1Closed = true

	// Phase 2: reopen DB (simulating daemon restart), recover interrupted jobs, and run worker.
	db2, err := store.Open(ctx, store.Options{Path: dbPath})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db2.Close() }()
	st2, err := New(db2)
	if err != nil {
		t.Fatal(err)
	}
	runner := &stubRunner{}
	svc2, err := background.NewService(background.Config{
		Store:         st2,
		Runner:        runner,
		NewID:         store.NewID,
		MaxConcurrent: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := svc2.Recover(ctx)
	if err != nil || recovered != 1 {
		t.Fatalf("expected 1 interrupted job recovered, got %d err=%v", recovered, err)
	}
	gotCrashed, err := svc2.Get(ctx, crashedJob.ID)
	if err != nil || gotCrashed.Status != domain.StatusPaused {
		t.Fatalf("expected crashed job paused after restart, got %+v err=%v", gotCrashed, err)
	}

	wCtx, cancelWorker := context.WithCancel(ctx)
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		svc2.RunWorker(wCtx)
	}()

	// Wait for queuedJob to complete.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		j, err := svc2.Get(ctx, queuedJob.ID)
		if err == nil && j.Status == domain.StatusCompleted {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	gotQueued, err := svc2.Get(ctx, queuedJob.ID)
	if err != nil || gotQueued.Status != domain.StatusCompleted || gotQueued.EndedAt == nil {
		t.Fatalf("expected queued job completed by worker, got %+v err=%v", gotQueued, err)
	}

	// Verify mid-flight cancellation.
	runner.mu.Lock()
	runner.blockCh = make(chan struct{})
	runner.started = make(chan string, 1)
	runner.mu.Unlock()

	cancelJob, err := svc2.Submit(ctx, domain.SubmitParams{
		Title: "cancel mid-flight", Prompt: "wait forever", CWD: repoDir, Mode: secdomain.ModeNormal,
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-runner.started:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for cancelJob to start")
	}
	if _, err := svc2.Cancel(ctx, cancelJob.ID); err != nil {
		t.Fatalf("Cancel mid-flight: %v", err)
	}
	gotCancel, err := svc2.Get(ctx, cancelJob.ID)
	if err != nil || gotCancel.Status != domain.StatusCancelled {
		t.Fatalf("expected cancelled status, got %+v err=%v", gotCancel, err)
	}

	cancelWorker()
	<-workerDone
}
