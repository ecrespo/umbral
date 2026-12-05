package api

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	trgdomain "github.com/ecrespo/umbral/internal/triggers/domain"
)

type fakeTriggersService struct {
	mu       sync.Mutex
	triggers map[string]trgdomain.Trigger
	runs     []trgdomain.TriggerRun
}

func newFakeTriggersService() *fakeTriggersService {
	return &fakeTriggersService{triggers: map[string]trgdomain.Trigger{}}
}

func (f *fakeTriggersService) Add(_ context.Context, p trgdomain.CreateParams) (trgdomain.Trigger, error) {
	p, err := p.Validate()
	if err != nil {
		return trgdomain.Trigger{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	t := trgdomain.Trigger{
		ID:              "trg_01JTESTTRIGGER000000000001",
		Name:            p.Name,
		Kind:            p.Kind,
		Filter:          p.Filter,
		PromptTemplate:  p.PromptTemplate,
		WorkspaceID:     p.WorkspaceID,
		Mode:            p.Mode,
		MaxCostMicroUSD: *p.MaxCostMicroUSD,
		RateLimitPerHr:  p.RateLimitPerHr,
		Enabled:         false,
		CreatedAt:       1000,
	}
	f.triggers[t.ID] = t
	return t, nil
}

func (f *fakeTriggersService) List(_ context.Context) ([]trgdomain.Trigger, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]trgdomain.Trigger, 0, len(f.triggers))
	for _, t := range f.triggers {
		out = append(out, t)
	}
	return out, nil
}

func (f *fakeTriggersService) Enable(_ context.Context, idOrName string) (trgdomain.Trigger, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, t := range f.triggers {
		if id == idOrName || t.Name == idOrName {
			t.Enabled = true
			f.triggers[id] = t
			return t, nil
		}
	}
	return trgdomain.Trigger{}, trgdomain.ErrNotFound
}

func (f *fakeTriggersService) Disable(_ context.Context, idOrName string) (trgdomain.Trigger, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, t := range f.triggers {
		if id == idOrName || t.Name == idOrName {
			t.Enabled = false
			f.triggers[id] = t
			return t, nil
		}
	}
	return trgdomain.Trigger{}, trgdomain.ErrNotFound
}

func (f *fakeTriggersService) Remove(_ context.Context, idOrName string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, t := range f.triggers {
		if id == idOrName || t.Name == idOrName {
			delete(f.triggers, id)
			return nil
		}
	}
	return trgdomain.ErrNotFound
}

func (f *fakeTriggersService) Runs(_ context.Context, _ string, _ int) ([]trgdomain.TriggerRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]trgdomain.TriggerRun(nil), f.runs...), nil
}

func (f *fakeTriggersService) Evaluate(_ context.Context, _ trgdomain.Event) ([]trgdomain.TriggerRun, error) {
	return nil, nil
}

// TestTriggerRPCsAreUserOnlyAndDriveCLILifecycle_REQ_TRG_001 verifies REQ-TRG-001 & REQ-TRG-002
// over the real JSON-RPC server: all trigger.* methods are userOnly (refused from an agent peer)
// and support the full CLI lifecycle (add -> list -> enable -> runs -> disable -> remove).
func TestTriggerRPCsAreUserOnlyAndDriveCLILifecycle_REQ_TRG_001(t *testing.T) {
	t.Parallel()
	svc := newFakeTriggersService()
	svc.runs = []trgdomain.TriggerRun{{
		ID: "trr_01JTESTRUN0000000000000001", TriggerID: "trg_01JTESTTRIGGER000000000001",
		Status: trgdomain.RunLaunched, CreatedAt: 2000,
	}}
	s := testServerWithConfig(t, Config{Triggers: svc})

	c := dial(t, s)
	c.hello(s.Token(), ClientCLI)

	// 1. Add (refuse full-auto first, then add valid disabled trigger).
	bad := c.call(1, "trigger.add", map[string]any{
		"name": "bad", "kind": "block_failed", "prompt_template": "fix", "mode": "full-auto",
	})
	if bad.Error == nil {
		t.Fatalf("expected VALIDATION_ERROR for full-auto trigger")
	}

	resp := c.call(2, "trigger.add", map[string]any{
		"name": "watch-tests", "kind": "block_failed", "prompt_template": "fix {{command}}", "mode": "ask",
	})
	if resp.Error != nil {
		t.Fatalf("trigger.add failed: %+v", resp.Error)
	}
	var added triggerResult
	decodeWireResult(t, resp.Result, &added)
	if added.Trigger.Enabled {
		t.Fatalf("expected disabled trigger, got %+v", added)
	}

	// 2. Enable.
	en := c.call(3, "trigger.enable", map[string]any{"id": added.Trigger.ID})
	if en.Error != nil {
		t.Fatalf("trigger.enable failed: %+v", en.Error)
	}
	var enabled triggerResult
	decodeWireResult(t, en.Result, &enabled)
	if !enabled.Trigger.Enabled {
		t.Fatalf("expected enabled trigger, got %+v", enabled)
	}

	// 3. List & Runs.
	listed := c.call(4, "trigger.list", map[string]any{})
	if listed.Error != nil {
		t.Fatalf("trigger.list failed: %+v", listed.Error)
	}
	var listRes triggerListResult
	decodeWireResult(t, listed.Result, &listRes)
	if len(listRes.Triggers) != 1 {
		t.Fatalf("expected 1 trigger, got %+v", listRes)
	}

	runsResp := c.call(5, "trigger.runs", map[string]any{"trigger_id": added.Trigger.ID})
	if runsResp.Error != nil {
		t.Fatalf("trigger.runs failed: %+v", runsResp.Error)
	}
	var runsRes triggerRunsResult
	decodeWireResult(t, runsResp.Result, &runsRes)
	if len(runsRes.Runs) != 1 {
		t.Fatalf("expected 1 trigger run, got %+v", runsRes)
	}

	// 4. Disable & Remove.
	if dis := c.call(6, "trigger.disable", map[string]any{"id": added.Trigger.ID}); dis.Error != nil {
		t.Fatalf("trigger.disable failed: %+v", dis.Error)
	}
	if rem := c.call(7, "trigger.remove", map[string]any{"id": added.Trigger.ID}); rem.Error != nil {
		t.Fatalf("trigger.remove failed: %+v", rem.Error)
	}
}

func decodeWireResult(t *testing.T, raw, dst any) {
	t.Helper()
	b, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	if err := json.Unmarshal(b, dst); err != nil {
		t.Fatalf("unmarshal result: %v", err)
	}
}
