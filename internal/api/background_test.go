package api

import (
	"context"
	"sync"
	"testing"

	bgdomain "github.com/ecrespo/umbral/internal/background/domain"
)

type fakeBackgroundService struct {
	mu      sync.Mutex
	jobs    map[string]bgdomain.Job
	sandbox bool
}

func newFakeBackgroundService() *fakeBackgroundService {
	return &fakeBackgroundService{jobs: map[string]bgdomain.Job{}}
}

func (f *fakeBackgroundService) Submit(_ context.Context, p bgdomain.SubmitParams) (bgdomain.Job, error) {
	p, err := p.Validate(f.sandbox)
	if err != nil {
		return bgdomain.Job{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	j := bgdomain.Job{
		ID:              "bgj_01JTESTBGJOB00000000000001",
		Title:           p.Title,
		Prompt:          p.Prompt,
		CWD:             p.CWD,
		Mode:            p.Mode,
		Status:          bgdomain.StatusQueued,
		MaxSteps:        p.MaxSteps,
		BudgetTokens:    p.BudgetTokens,
		MaxCostMicroUSD: *p.MaxCostMicroUSD,
		TimeoutS:        p.TimeoutS,
		CreatedAt:       1000,
		UpdatedAt:       1000,
	}
	f.jobs[j.ID] = j
	return j, nil
}

func (f *fakeBackgroundService) Get(_ context.Context, id string) (bgdomain.Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j, ok := f.jobs[id]
	if !ok {
		return bgdomain.Job{}, bgdomain.ErrNotFound
	}
	return j, nil
}

func (f *fakeBackgroundService) List(_ context.Context, _ bgdomain.Status, _ int) ([]bgdomain.Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]bgdomain.Job, 0, len(f.jobs))
	for _, j := range f.jobs {
		out = append(out, j)
	}
	return out, nil
}

func (f *fakeBackgroundService) Pause(_ context.Context, id string) (bgdomain.Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j, ok := f.jobs[id]
	if !ok {
		return bgdomain.Job{}, bgdomain.ErrNotFound
	}
	j.Status = bgdomain.StatusPaused
	f.jobs[id] = j
	return j, nil
}

func (f *fakeBackgroundService) Resume(_ context.Context, id string) (bgdomain.Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j, ok := f.jobs[id]
	if !ok {
		return bgdomain.Job{}, bgdomain.ErrNotFound
	}
	j.Status = bgdomain.StatusQueued
	f.jobs[id] = j
	return j, nil
}

func (f *fakeBackgroundService) Cancel(_ context.Context, id string) (bgdomain.Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j, ok := f.jobs[id]
	if !ok {
		return bgdomain.Job{}, bgdomain.ErrNotFound
	}
	j.Status = bgdomain.StatusCancelled
	f.jobs[id] = j
	return j, nil
}

// TestBackgroundRPCsAreUserOnlyAndDriveLifecycle_REQ_BKG_002 verifies REQ-BKG-002 & REQ-BKG-003
// over the real JSON-RPC server: submit -> list -> get -> pause -> resume -> cancel, and
// sandbox-gated refusal of full-auto.
func TestBackgroundRPCsAreUserOnlyAndDriveLifecycle_REQ_BKG_002(t *testing.T) {
	t.Parallel()
	svc := newFakeBackgroundService()
	s := testServerWithConfig(t, Config{Background: svc})

	c := dial(t, s)
	c.hello(s.Token(), ClientCLI)

	repoDir := t.TempDir()

	// full-auto refused without enforcing sandbox.
	if bad := c.call(1, "background.submit", map[string]any{
		"prompt": "unsafe", "cwd": repoDir, "mode": "full-auto",
	}); bad.Error == nil {
		t.Fatal("expected VALIDATION_ERROR for full-auto without sandbox")
	}

	sub := c.call(2, "background.submit", map[string]any{
		"title": "refactor", "prompt": "clean up module", "cwd": repoDir, "mode": "auto-edit",
	})
	if sub.Error != nil {
		t.Fatalf("background.submit: %+v", sub.Error)
	}
	var submitted bgJobResult
	decodeWireResult(t, sub.Result, &submitted)
	if submitted.Job.Status != bgdomain.StatusQueued {
		t.Fatalf("expected queued job, got %+v", submitted)
	}

	list := c.call(3, "background.list", map[string]any{})
	if list.Error != nil {
		t.Fatalf("background.list: %+v", list.Error)
	}
	var listed bgListResult
	decodeWireResult(t, list.Result, &listed)
	if len(listed.Jobs) != 1 {
		t.Fatalf("expected 1 job, got %+v", listed)
	}

	if got := c.call(4, "background.get", map[string]any{"id": submitted.Job.ID}); got.Error != nil {
		t.Fatalf("background.get: %+v", got.Error)
	}
	if p := c.call(5, "background.pause", map[string]any{"id": submitted.Job.ID}); p.Error != nil {
		t.Fatalf("background.pause: %+v", p.Error)
	}
	if r := c.call(6, "background.resume", map[string]any{"id": submitted.Job.ID}); r.Error != nil {
		t.Fatalf("background.resume: %+v", r.Error)
	}
	if cx := c.call(7, "background.cancel", map[string]any{"id": submitted.Job.ID}); cx.Error != nil {
		t.Fatalf("background.cancel: %+v", cx.Error)
	}
}
