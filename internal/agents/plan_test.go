package agents

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
)

// TestPlanUpdatePersistsChecklistAndPublishesEvent_REQ_HRN_006 verifies REQ-HRN-006:
// structured plans are validated, persisted on the thread, readable via Plan(), and broadcast
// via thread.plan_updated bus events.
func TestPlanUpdatePersistsChecklistAndPublishesEvent_REQ_HRN_006(t *testing.T) {
	r := newRig(t, answer("done"))
	th := r.thread(t, domain.CreateParams{})

	raw := json.RawMessage(`[
		{"title":"Inspect failing tests","status":"done","notes":"found race in worker"},
		{"title":"Patch lock scope","status":"in_progress"},
		{"title":"Re-run test suite","status":"pending"}
	]`)
	if err := r.rt.UpdatePlanJSON(t.Context(), th.ID, raw); err != nil {
		t.Fatalf("UpdatePlanJSON: %v", err)
	}

	got, err := r.rt.Plan(t.Context(), th.ID)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 steps, got %d", len(got))
	}
	if got[0].ID != "step-1" || got[0].Status != "done" || got[0].Notes != "found race in worker" {
		t.Fatalf("unexpected step 0: %+v", got[0])
	}
	if got[1].ID != "step-2" || got[1].Status != "in_progress" {
		t.Fatalf("unexpected step 1: %+v", got[1])
	}

	// Verify thread.plan_updated event was published with the persisted steps.
	var sawEvent bool
	for _, ev := range r.bus.events() {
		if pu, ok := ev.(ports.ThreadPlanUpdated); ok {
			if pu.ThreadID == th.ID && len(pu.Steps) == 3 && pu.Steps[1].Status == "in_progress" {
				sawEvent = true
			}
		}
	}
	if !sawEvent {
		t.Fatalf("expected ThreadPlanUpdated bus event for %s", th.ID)
	}

	// Validation teeth: invalid status and empty title must be rejected without clobbering state.
	if err := r.rt.UpdatePlanJSON(t.Context(), th.ID, json.RawMessage(`[{"title":"Bad","status":"bogus"}]`)); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for invalid status, got %v", err)
	}
	if err := r.rt.UpdatePlanJSON(t.Context(), th.ID, json.RawMessage(`[{"title":"   ","status":"pending"}]`)); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for empty title, got %v", err)
	}

	still, err := r.rt.Plan(t.Context(), th.ID)
	if err != nil || len(still) != 3 {
		t.Fatalf("expected previous valid plan to remain intact, got %+v (err=%v)", still, err)
	}
}
