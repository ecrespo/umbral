package triggers

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/triggers/domain"
	"github.com/ecrespo/umbral/internal/triggers/ports"
)

type memTriggerStore struct {
	mu       sync.Mutex
	triggers map[string]domain.Trigger
	runs     []domain.TriggerRun
}

func newMemTriggerStore() *memTriggerStore {
	return &memTriggerStore{triggers: map[string]domain.Trigger{}}
}

func (m *memTriggerStore) CreateTrigger(_ context.Context, t domain.Trigger) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.triggers {
		if existing.Name == t.Name {
			return domain.ErrConflict
		}
	}
	m.triggers[t.ID] = t
	return nil
}

func (m *memTriggerStore) GetTrigger(_ context.Context, idOrName string) (domain.Trigger, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t, ok := m.triggers[idOrName]; ok {
		return t, nil
	}
	for _, t := range m.triggers {
		if t.Name == idOrName {
			return t, nil
		}
	}
	return domain.Trigger{}, domain.ErrNotFound
}

func (m *memTriggerStore) ListTriggers(_ context.Context) ([]domain.Trigger, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.Trigger, 0, len(m.triggers))
	for _, t := range m.triggers {
		out = append(out, t)
	}
	return out, nil
}

func (m *memTriggerStore) SetEnabled(_ context.Context, idOrName string, enabled bool) (domain.Trigger, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, t := range m.triggers {
		if id == idOrName || t.Name == idOrName {
			t.Enabled = enabled
			m.triggers[id] = t
			return t, nil
		}
	}
	return domain.Trigger{}, domain.ErrNotFound
}

func (m *memTriggerStore) DeleteTrigger(_ context.Context, idOrName string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, t := range m.triggers {
		if id == idOrName || t.Name == idOrName {
			delete(m.triggers, id)
			return nil
		}
	}
	return domain.ErrNotFound
}

func (m *memTriggerStore) RecordRun(_ context.Context, run domain.TriggerRun) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.runs = append(m.runs, run)
	return nil
}

func (m *memTriggerStore) ListRuns(_ context.Context, triggerID string, limit int) ([]domain.TriggerRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.TriggerRun
	for i := len(m.runs) - 1; i >= 0; i-- {
		if triggerID != "" && m.runs[i].TriggerID != triggerID {
			continue
		}
		out = append(out, m.runs[i])
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *memTriggerStore) CountLaunchedSince(_ context.Context, triggerID string, sinceMs int64) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, r := range m.runs {
		if r.TriggerID == triggerID && r.Status == domain.RunLaunched && r.CreatedAt >= sinceMs {
			n++
		}
	}
	return n, nil
}

type fakeLauncher struct {
	mu       sync.Mutex
	requests []ports.LaunchRequest
	err      error
	seq      atomic.Int64
}

func (f *fakeLauncher) LaunchTriggeredThread(_ context.Context, req ports.LaunchRequest) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, req)
	if f.err != nil {
		return "", f.err
	}
	return fmt.Sprintf("thr_%026d", f.seq.Add(1)), nil
}

type fakeOffline struct {
	offline  bool
	hasLocal bool
}

func (f *fakeOffline) IsOffline() bool     { return f.offline }
func (f *fakeOffline) HasLocalModel() bool { return f.hasLocal }

// TestTriggersEnforceRateLimitsOfflineCostCapAndPolicyFloor_REQ_TRG_002 verifies REQ-TRG-002:
// 1. Triggers are created disabled by default and never fire while disabled.
// 2. full-auto mode is strictly refused.
// 3. Deduplication drops bursts inside the dedup window.
// 4. Hourly rate limits cap launches and audit excess attempts as rate_limited.
// 5. router.offline = true with no local model records skipped_offline without launching.
// 6. Per-run cost & step caps are enforced and budget breaches audited as budget_exceeded.
func TestTriggersEnforceRateLimitsOfflineCostCapAndPolicyFloor_REQ_TRG_002(t *testing.T) {
	ctx := t.Context()
	st := newMemTriggerStore()
	launcher := &fakeLauncher{}
	off := &fakeOffline{}
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	var seq atomic.Int64

	svc, err := NewService(Config{
		Store:    st,
		Launcher: launcher,
		Offline:  off,
		NewID:    func(p string) string { return fmt.Sprintf("%s_%026d", p, seq.Add(1)) },
		Now:      func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}

	// Policy floor: full-auto MUST be rejected.
	if _, err := svc.Add(ctx, domain.CreateParams{
		Name: "unsafe", Kind: domain.KindBlockFailed, PromptTemplate: "fix {{command}}", Mode: secdomain.ModeFullAuto,
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for full-auto trigger, got %v", err)
	}

	costCap := int64(50000)
	exit1 := 1
	trig, err := svc.Add(ctx, domain.CreateParams{
		Name:            "fix-go-test",
		Kind:            domain.KindBlockFailed,
		Filter:          domain.Filter{ExitCode: &exit1, CommandRegex: `^go test`, DedupWindowS: 30, MaxSteps: 8},
		PromptTemplate:  "Diagnose failed command {{command}} (exit {{exit_code}})",
		Mode:            secdomain.ModeAsk,
		MaxCostMicroUSD: &costCap,
		RateLimitPerHr:  2,
	})
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if trig.Enabled {
		t.Fatalf("expected new trigger to be disabled by default (REQ-TRG-002)")
	}

	ev := domain.Event{Kind: domain.KindBlockFailed, Command: "go test ./...", ExitCode: 1, CWD: "/repo"}

	// Disabled trigger MUST NOT fire.
	runs, err := svc.Evaluate(ctx, ev)
	if err != nil || len(runs) != 0 {
		t.Fatalf("disabled trigger fired: runs=%+v err=%v", runs, err)
	}

	// Enable trigger.
	if _, err := svc.Enable(ctx, trig.Name); err != nil {
		t.Fatalf("Enable: %v", err)
	}

	// 1st firing launches a bounded thread with rendered prompt & caps.
	runs, err = svc.Evaluate(ctx, ev)
	if err != nil || len(runs) != 1 || runs[0].Status != domain.RunLaunched || runs[0].ThreadID == "" {
		t.Fatalf("expected 1 launched run, got %+v err=%v", runs, err)
	}
	if len(launcher.requests) != 1 || launcher.requests[0].MaxSteps != 8 || launcher.requests[0].MaxCostMicroUSD != 50000 ||
		launcher.requests[0].Prompt != "Diagnose failed command go test ./... (exit 1)" {
		t.Fatalf("unexpected launch request: %+v", launcher.requests)
	}

	// Duplicate event within 30s dedup window is suppressed.
	now = now.Add(10 * time.Second)
	runs, err = svc.Evaluate(ctx, ev)
	if err != nil || len(runs) != 0 {
		t.Fatalf("expected dedup suppression inside 30s window, got %+v err=%v", runs, err)
	}

	// Advance past dedup window: 2nd launch succeeds (reaches RateLimitPerHr = 2).
	now = now.Add(35 * time.Second)
	runs, err = svc.Evaluate(ctx, ev)
	if err != nil || len(runs) != 1 || runs[0].Status != domain.RunLaunched {
		t.Fatalf("expected 2nd launch, got %+v err=%v", runs, err)
	}

	// Advance past dedup window again: 3rd attempt in same hour MUST be rate_limited!
	now = now.Add(35 * time.Second)
	runs, err = svc.Evaluate(ctx, ev)
	if err != nil || len(runs) != 1 || runs[0].Status != domain.RunRateLimited {
		t.Fatalf("expected rate_limited on 3rd attempt in hour, got %+v err=%v", runs, err)
	}

	// Offline guard: advance 1h so rate limit resets, enable offline with no local model -> skipped_offline.
	now = now.Add(65 * time.Minute)
	off.offline = true
	off.hasLocal = false
	runs, err = svc.Evaluate(ctx, ev)
	if err != nil || len(runs) != 1 || runs[0].Status != domain.RunSkippedOffline {
		t.Fatalf("expected skipped_offline when router.offline=true and no local model, got %+v err=%v", runs, err)
	}

	// Budget exceeded audit: go back online (or local model available), simulate budget error -> budget_exceeded.
	now = now.Add(35 * time.Second)
	off.hasLocal = true
	launcher.err = ErrBudgetCapExceeded
	runs, err = svc.Evaluate(ctx, ev)
	if err != nil || len(runs) != 1 || runs[0].Status != domain.RunBudgetExceeded {
		t.Fatalf("expected budget_exceeded status, got %+v err=%v", runs, err)
	}
}
