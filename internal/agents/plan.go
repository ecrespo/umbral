package agents

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
)

// Plan reads a thread's persisted checklist (REQ-HRN-006).
func (r *Runtime) Plan(ctx context.Context, threadID string) ([]domain.PlanStep, error) {
	return r.cfg.Store.Plan(ctx, threadID)
}

// SetPlan validates, persists, and announces an updated structured checklist on threadID
// (REQ-HRN-006).
func (r *Runtime) SetPlan(ctx context.Context, threadID string, steps []domain.PlanStep) error {
	for i := range steps {
		if steps[i].ID == "" {
			steps[i].ID = fmt.Sprintf("step-%d", i+1)
		}
	}
	if err := domain.ValidatePlan(steps); err != nil {
		return err
	}
	if err := r.cfg.Store.SetPlan(ctx, threadID, steps, r.now()); err != nil {
		return err
	}
	r.publish(ports.ThreadPlanUpdated{ThreadID: threadID, Steps: append([]domain.PlanStep(nil), steps...)})
	return nil
}

// UpdatePlanJSON adapts the built-in `plan_update` tool (tools/ports.PlanUpdater) to SetPlan.
func (r *Runtime) UpdatePlanJSON(ctx context.Context, threadID string, stepsJSON json.RawMessage) error {
	var steps []domain.PlanStep
	if err := json.Unmarshal(stepsJSON, &steps); err != nil {
		return fmt.Errorf("%w: invalid steps JSON: %w", domain.ErrValidation, err)
	}
	return r.SetPlan(ctx, threadID, steps)
}
