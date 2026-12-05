package builtin

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/ecrespo/umbral/internal/tools/domain"
	"github.com/ecrespo/umbral/internal/tools/ports"
)

type fakePlanUpdater struct {
	threadID string
	raw      json.RawMessage
}

func (f *fakePlanUpdater) UpdatePlanJSON(_ context.Context, threadID string, stepsJSON json.RawMessage) error {
	f.threadID = threadID
	f.raw = append([]byte(nil), stepsJSON...)
	return nil
}

func TestBuiltinPlanUpdateToolDelegatesToPlanUpdater_REQ_HRN_006(t *testing.T) {
	updater := &fakePlanUpdater{}
	tools := All(Config{Plans: updater})
	var tool ports.Tool
	for _, item := range tools {
		if item.Spec().Name == "plan_update" {
			tool = item
			break
		}
	}
	if tool == nil {
		t.Fatalf("expected plan_update tool to be registered when Plans is configured")
	}
	input := json.RawMessage(`{"steps":[{"title":"Step A","status":"in_progress"}]}`)
	res, err := tool.Run(t.Context(), domain.Env{ThreadID: "thr_1"}, input)
	if err != nil {
		t.Fatalf("plan_update Run: %v", err)
	}
	if res.Text != "plan updated" || updater.threadID != "thr_1" || len(updater.raw) == 0 {
		t.Fatalf("unexpected result %+v / updater %+v", res, updater)
	}
}
