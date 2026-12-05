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

type delegateSubagent struct {
	runner ports.SubagentRunner
}

type delegateSubagentInput struct {
	Title        string `json:"title,omitempty"`
	Prompt       string `json:"prompt"`
	Mode         string `json:"mode,omitempty"`
	MaxSteps     int    `json:"max_steps,omitempty"`
	BudgetTokens int64  `json:"budget_tokens,omitempty"`
}

func (delegateSubagent) Spec() domain.Spec {
	return domain.Spec{
		Name:        "delegate_subagent",
		Description: "Delegate a focused sub-task to an isolated child thread with inherited-or-narrowed permissions and bounded budget, returning its distilled summary.",
		Risk:        secdomain.RiskReadOnly,
		InputSchema: object([]string{"prompt"}, map[string]any{
			fTitle:          map[string]any{kType: tString, kDescription: "Optional short title for the child thread."},
			"prompt":        map[string]any{kType: tString, kDescription: "Self-contained task prompt for the child subagent."},
			"mode":          map[string]any{kType: tString, kEnum: []string{"ask", "normal", "auto-edit"}, kDescription: "Optional narrowed permission mode (cannot widen parent mode)."},
			"max_steps":     map[string]any{kType: tInteger, kMinimum: 1, kMaximum: 50, kDescription: "Optional step cap for the child thread."},
			"budget_tokens": map[string]any{kType: tInteger, kMinimum: 100, kDescription: "Optional token budget carved from the parent's remaining budget."},
		}),
	}
}

func (delegateSubagent) Action(env domain.Env, input json.RawMessage) (secdomain.Action, error) {
	var in delegateSubagentInput
	_ = json.Unmarshal(input, &in)
	target := in.Title
	if target == "" {
		target = env.ThreadID
	}
	return secdomain.Action{Tool: "delegate_subagent", Risk: secdomain.RiskReadOnly, Target: target}, nil
}

func (delegateSubagent) Summary(input json.RawMessage) string {
	var in delegateSubagentInput
	if err := json.Unmarshal(input, &in); err != nil || in.Title == "" {
		return "delegate subagent"
	}
	return "delegate subagent: " + in.Title
}

func (d delegateSubagent) Run(ctx context.Context, env domain.Env, input json.RawMessage) (domain.Result, error) {
	if d.runner == nil {
		return domain.Result{}, errors.New("delegate_subagent: subagent runner is not configured")
	}
	var in delegateSubagentInput
	if err := decode(input, &in); err != nil {
		return domain.Result{}, err
	}
	res, err := d.runner.DelegateSubagent(ctx, ports.SubagentRequest{
		ParentThreadID: env.ThreadID,
		Title:          in.Title,
		Prompt:         in.Prompt,
		Mode:           in.Mode,
		MaxSteps:       in.MaxSteps,
		BudgetTokens:   in.BudgetTokens,
	})
	if err != nil {
		return domain.Result{}, err
	}
	text := fmt.Sprintf("child_thread_id: %s\nstop_reason: %s\ntainted: %t\n\n%s",
		res.ChildThreadID, res.StopReason, res.Tainted, res.Summary)
	return domain.Result{
		Text:    text,
		Summary: fmt.Sprintf("subagent %s (%s)", res.ChildThreadID, res.StopReason),
		Tainted: res.Tainted,
	}, nil
}
