package builtin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/tools/domain"
	"github.com/ecrespo/umbral/internal/tools/ports"
)

type delegateSubagent struct {
	runner ports.SubagentRunner
}

type delegateSubagentInput struct {
	Agent        string `json:"agent,omitempty"`
	Title        string `json:"title,omitempty"`
	Prompt       string `json:"prompt"`
	Cwd          string `json:"cwd,omitempty"`
	Mode         string `json:"mode,omitempty"`
	Model        string `json:"model,omitempty"`
	ModelClass   string `json:"model_class,omitempty"`
	Isolation    string `json:"isolation,omitempty"`
	MaxSteps     int    `json:"max_steps,omitempty"`
	BudgetTokens int64  `json:"budget_tokens,omitempty"`
}

func (delegateSubagent) Spec() domain.Spec {
	return domain.Spec{
		Name:        "delegate_subagent",
		Description: "Delegate a focused sub-task to an isolated child thread or named agent profile with its own provider/model, tool scoping, inherited-or-narrowed permissions, optional git worktree isolation, and bounded budget, returning its distilled summary.",
		Risk:        secdomain.RiskReadOnly,
		InputSchema: object([]string{"prompt"}, map[string]any{
			"agent":         map[string]any{kType: tString, kDescription: "Optional declarative agent profile name (e.g., explorer, coder, reviewer, security-auditor)."},
			fTitle:          map[string]any{kType: tString, kDescription: "Optional short title for the child thread."},
			"prompt":        map[string]any{kType: tString, kDescription: "Self-contained task prompt for the child subagent."},
			"cwd":           map[string]any{kType: tString, kDescription: "Optional working directory for the child thread (must be within the parent directory or an attached workspace root)."},
			"mode":          map[string]any{kType: tString, kEnum: []string{"ask", "normal", "auto-edit"}, kDescription: "Optional narrowed permission mode (cannot widen parent mode)."},
			"model":         map[string]any{kType: tString, kDescription: "Optional canonical provider/model override (e.g., ollama/qwen2.5:7b, anthropic/claude-sonnet-4-6)."},
			"model_class":   map[string]any{kType: tString, kEnum: []string{"fast", "code", "plan"}, kDescription: "Optional model class override (fast, code, or plan)."},
			"isolation":     map[string]any{kType: tString, kEnum: []string{"inherit", "worktree"}, kDescription: "Optional filesystem isolation: inherit (parent dir) or worktree (dedicated git worktree, never auto-merged)."},
			"max_steps":     map[string]any{kType: tInteger, kMinimum: 1, kMaximum: 50, kDescription: "Optional step cap for the child thread."},
			"budget_tokens": map[string]any{kType: tInteger, kMinimum: 100, kDescription: "Optional token budget carved from the parent's remaining budget."},
		}),
	}
}

func (delegateSubagent) Action(env domain.Env, input json.RawMessage) (secdomain.Action, error) {
	var in delegateSubagentInput
	_ = json.Unmarshal(input, &in)
	target := in.Agent
	if target == "" {
		target = in.Title
	}
	if target == "" {
		target = env.ThreadID
	}
	return secdomain.Action{Tool: "delegate_subagent", Risk: secdomain.RiskReadOnly, Target: target}, nil
}

func (delegateSubagent) Summary(input json.RawMessage) string {
	var in delegateSubagentInput
	if err := json.Unmarshal(input, &in); err != nil {
		return "delegate subagent"
	}
	switch {
	case in.Agent != "" && in.Title != "":
		return fmt.Sprintf("delegate @%s: %s", in.Agent, in.Title)
	case in.Agent != "":
		return "delegate @" + in.Agent
	case in.Title != "":
		return "delegate subagent: " + in.Title
	default:
		return "delegate subagent"
	}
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
		Agent:          in.Agent,
		Title:          in.Title,
		Prompt:         in.Prompt,
		Cwd:            in.Cwd,
		Mode:           in.Mode,
		Model:          in.Model,
		ModelClass:     in.ModelClass,
		Isolation:      in.Isolation,
		MaxSteps:       in.MaxSteps,
		BudgetTokens:   in.BudgetTokens,
	})
	if err != nil {
		return domain.Result{}, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "child_thread_id: %s\n", res.ChildThreadID)
	if res.AgentProfile != "" {
		fmt.Fprintf(&b, "agent_profile: %s\n", res.AgentProfile)
	}
	if res.Model != "" {
		fmt.Fprintf(&b, "model: %s\n", res.Model)
	}
	fmt.Fprintf(&b, "stop_reason: %s\ntainted: %t\n", res.StopReason, res.Tainted)
	if res.WorktreeID != "" {
		fmt.Fprintf(&b, "worktree_id: %s\n", res.WorktreeID)
	}
	if res.Branch != "" {
		fmt.Fprintf(&b, "branch: %s\n", res.Branch)
	}
	if len(res.ChangedFiles) > 0 {
		fmt.Fprintf(&b, "changed_files: %s\n", strings.Join(res.ChangedFiles, ", "))
	}
	if res.DiffStat != "" {
		fmt.Fprintf(&b, "diff_stat: %s\n", res.DiffStat)
	}
	fmt.Fprintf(&b, "\n%s", res.Summary)
	return domain.Result{
		Text:    b.String(),
		Summary: fmt.Sprintf("subagent %s (%s)", res.ChildThreadID, res.StopReason),
		Tainted: res.Tainted,
	}, nil
}
