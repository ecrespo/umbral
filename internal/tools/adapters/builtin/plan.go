package builtin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/tools/domain"
	"github.com/ecrespo/umbral/internal/tools/ports"
)

type planUpdate struct {
	plans ports.PlanUpdater
}

type planUpdateInput struct {
	Steps json.RawMessage `json:"steps"`
}

func (planUpdate) Spec() domain.Spec {
	return domain.Spec{
		Name:        "plan_update",
		Description: "Persist and update this thread's structured step-by-step plan checklist (pending, in_progress, done, blocked).",
		Risk:        secdomain.RiskReadOnly,
		InputSchema: object([]string{"steps"}, map[string]any{
			"steps": map[string]any{
				kType:        "array",
				kDescription: "Ordered list of plan steps: [{id, title, status, notes?}]",
				"items": map[string]any{
					kType: tObject,
					kProperties: map[string]any{
						"id":     map[string]any{kType: tString},
						"title":  map[string]any{kType: tString},
						"status": map[string]any{kType: tString, kEnum: []string{"pending", "in_progress", "done", "blocked"}},
						"notes":  map[string]any{kType: tString},
					},
					kRequired: []string{"title", "status"},
				},
			},
		}),
	}
}

func (planUpdate) Action(env domain.Env, _ json.RawMessage) (secdomain.Action, error) {
	return secdomain.Action{Tool: "plan_update", Risk: secdomain.RiskReadOnly, Target: env.ThreadID}, nil
}

func (planUpdate) Summary(input json.RawMessage) string {
	var in struct {
		Steps []struct {
			Title  string `json:"title"`
			Status string `json:"status"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return "update thread plan"
	}
	return fmt.Sprintf("update plan (%d steps)", len(in.Steps))
}

func (t planUpdate) Run(ctx context.Context, env domain.Env, input json.RawMessage) (domain.Result, error) {
	if t.plans == nil {
		return domain.Result{}, errors.New("plan_update: plan persistence is not configured")
	}
	var in planUpdateInput
	if err := decode(input, &in); err != nil {
		return domain.Result{}, err
	}
	if err := t.plans.UpdatePlanJSON(ctx, env.ThreadID, in.Steps); err != nil {
		return domain.Result{}, err
	}
	return domain.Result{
		Text:    "plan updated",
		Summary: t.Summary(input),
	}, nil
}
