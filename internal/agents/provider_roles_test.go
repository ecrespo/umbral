package agents

import (
	"context"
	"strings"
	"testing"

	agentdefsdomain "github.com/ecrespo/umbral/internal/agentdefs/domain"
	"github.com/ecrespo/umbral/internal/agents/domain"
	llm "github.com/ecrespo/umbral/internal/llmgw/domain"
	toolsports "github.com/ecrespo/umbral/internal/tools/ports"
)

type roleAwareModels struct {
	*scripted
	roles map[string]map[string]string
}

func (m *roleAwareModels) ResolveProviderRole(_ context.Context, providerID, role string) string {
	if byRole, ok := m.roles[providerID]; ok {
		return byRole[role]
	}
	return ""
}

// TestSubagentUsesProviderCodeModelWhileOrchestratorUsesPlan_REQ_LLM_013 verifies DD-045:
//  1. A primary thread configured with `default_profile = "orchestrator"` (`model_class: plan`)
//     running on provider `gemini` upgrades to `gemini/gemini-4-neon` (planning model).
//  2. When it delegates work (using `default_subagent_profile = "coder"` or explicit `coder`),
//     the child subagent automatically resolves to `gemini/gemini-4-hydrogen` (coding model)
//     within the same provider instead of inheriting the planning model or jumping providers.
func TestSubagentUsesProviderCodeModelWhileOrchestratorUsesPlan_REQ_LLM_013(t *testing.T) {
	t.Parallel()

	r := newRig(t, answer("subagent coded fix"))
	r.rt.cfg.Models = &roleAwareModels{
		scripted: r.models,
		roles: map[string]map[string]string{
			"gemini": {
				"plan": "gemini/gemini-4-neon",
				"code": "gemini/gemini-4-hydrogen",
				"fast": "gemini/gemini-3.1-flash-lite",
			},
			"anthropic": {
				"plan": "anthropic/claude-opus-4-6",
				"code": "anthropic/claude-sonnet-4-6",
			},
		},
	}
	r.rt.cfg.Profiles = &fakeProfileRegistry{
		profiles: map[string]agentdefsdomain.Profile{
			"orchestrator": {
				Name:           "orchestrator",
				Mode:           agentdefsdomain.ModeOrchestrator,
				Runtime:        agentdefsdomain.RuntimeNative,
				ModelClass:     "plan",
				PermissionMode: "auto-edit",
				Enabled:        true,
			},
			"coder": {
				Name:           "coder",
				Mode:           agentdefsdomain.ModeAll,
				Runtime:        agentdefsdomain.RuntimeNative,
				ModelClass:     "code",
				PermissionMode: "auto-edit",
				Enabled:        true,
			},
		},
	}
	r.rt.SetDefaultProfiles("orchestrator", "coder")

	// 1. Primary thread created on Gemini without explicit AgentProfile adopts default_profile
	// ("orchestrator", model_class=plan) and resolves to Gemini's planning model (Neon).
	parent := r.thread(t, domain.CreateParams{Model: "gemini/gemini-4-hydrogen"})
	if parent.AgentProfile != "orchestrator" {
		t.Fatalf("parent AgentProfile = %q, want orchestrator", parent.AgentProfile)
	}
	if parent.Model != "gemini/gemini-4-neon" {
		t.Fatalf("parent Model = %q, want gemini/gemini-4-neon", parent.Model)
	}

	// 2. Delegating a subagent without explicit `agent` uses default_subagent_profile ("coder")
	// and resolves to Gemini's coding model (Hydrogen) while staying on Gemini.
	res, err := r.rt.DelegateSubagent(t.Context(), toolsports.SubagentRequest{
		ParentThreadID: parent.ID,
		Title:          "Implement session fix",
		Prompt:         "Fix session.py and run pytest",
	})
	if err != nil {
		t.Fatalf("DelegateSubagent: %v", err)
	}
	if res.AgentProfile != "coder" {
		t.Fatalf("subagent profile = %q, want coder", res.AgentProfile)
	}
	if res.Model != "gemini/gemini-4-hydrogen" {
		t.Fatalf("subagent model = %q, want gemini/gemini-4-hydrogen", res.Model)
	}
	if !strings.Contains(res.Summary, "subagent coded fix") {
		t.Fatalf("subagent summary = %q", res.Summary)
	}

	// 3. Same rule works seamlessly on Anthropic (Opus planner -> Sonnet coder).
	r2 := newRig(t, answer("anthropic coder done"))
	r2.rt.cfg.Models = r.rt.cfg.Models
	r2.rt.cfg.Profiles = r.rt.cfg.Profiles
	r2.rt.SetDefaultProfiles("orchestrator", "coder")
	antParent := r2.thread(t, domain.CreateParams{Model: "anthropic/claude-sonnet-4-6"})
	if antParent.Model != "anthropic/claude-opus-4-6" {
		t.Fatalf("anthropic planner = %q, want anthropic/claude-opus-4-6", antParent.Model)
	}
	antSub, err := r2.rt.DelegateSubagent(t.Context(), toolsports.SubagentRequest{
		ParentThreadID: antParent.ID,
		Prompt:         "write unit test",
	})
	if err != nil {
		t.Fatalf("anthropic DelegateSubagent: %v", err)
	}
	if antSub.Model != "anthropic/claude-sonnet-4-6" {
		t.Fatalf("anthropic coder subagent = %q, want anthropic/claude-sonnet-4-6", antSub.Model)
	}
}

// TestProjectClassesOverrideHeuristicsForOrchestratorAndCoder_REQ_CFG_008 verifies that
// when a repository defines `.umbral/models.local.toml` `[classes]` (e.g. Kimi for plan and
// MiMo for code on OpenRouter), neither the primary orchestrator nor delegated coder
// subagents get hijacked to OpenRouter's heuristic Claude Opus/Sonnet models.
func TestProjectClassesOverrideHeuristicsForOrchestratorAndCoder_REQ_CFG_008(t *testing.T) {
	t.Parallel()

	r := newRig(t, answer("subagent coded with project class"))
	r.rt.cfg.Models = &roleAwareModels{
		scripted: r.models,
		roles: map[string]map[string]string{
			// Simulate fallback heuristics trying to push Claude Opus/Sonnet if called.
			"openrouter": {
				"plan": "openrouter/anthropic/claude-opus-5.6",
				"code": "openrouter/anthropic/claude-sonnet-5.6",
			},
		},
	}
	r.rt.cfg.Profiles = &fakeProfileRegistry{
		profiles: map[string]agentdefsdomain.Profile{
			"orchestrator": {
				Name:           "orchestrator",
				Mode:           agentdefsdomain.ModeOrchestrator,
				Runtime:        agentdefsdomain.RuntimeNative,
				ModelClass:     "plan",
				PermissionMode: "auto-edit",
				Enabled:        true,
			},
			"coder": {
				Name:           "coder",
				Mode:           agentdefsdomain.ModeAll,
				Runtime:        agentdefsdomain.RuntimeNative,
				ModelClass:     "code",
				PermissionMode: "auto-edit",
				Enabled:        true,
			},
		},
	}
	r.rt.cfg.ProjectRouting = func(_ string) *llm.ProjectRouting {
		return &llm.ProjectRouting{
			Policy: "quality",
			Classes: map[string][]string{
				"plan": {"openrouter/moonshotai/kimi-k3.1-pro", "ollama/qwen4:35b-a3b"},
				"code": {"openrouter/xiaomi/mimo-v2.6-pro", "openrouter/deepseek/deepseek-v4.1-flash-1214"},
			},
			DefaultProfile: "orchestrator",
		}
	}
	r.rt.SetDefaultProfiles("orchestrator", "coder")

	// Even when the TUI passes EffectiveModel() ("openrouter/moonshotai/kimi-k3.1-pro") on
	// thread.create, the orchestrator thread routes via class "plan" (full project fallback
	// chain) and MUST NOT be overwritten to Claude Opus 5.6.
	parent := r.thread(t, domain.CreateParams{Model: "openrouter/moonshotai/kimi-k3.1-pro"})
	if parent.Model != "" || parent.ModelClass != "plan" {
		t.Fatalf("parent = (model=%q class=%q), want class-routed (model=\"\", class=\"plan\")", parent.Model, parent.ModelClass)
	}

	// Delegating to coder routes via project class "code" (NOT Claude Sonnet 5.6).
	res, err := r.rt.DelegateSubagent(t.Context(), toolsports.SubagentRequest{
		ParentThreadID: parent.ID,
		Title:          "Fix tools.py",
		Prompt:         "Add exponent limits",
	})
	if err != nil {
		t.Fatalf("DelegateSubagent: %v", err)
	}
	if strings.Contains(res.Model, "claude-sonnet") || strings.Contains(res.Model, "claude-opus") {
		t.Fatalf("subagent was hijacked to heuristic model %q instead of project [classes] code", res.Model)
	}
	if reqs := r.models.requests(); len(reqs) == 0 || reqs[0].Class != "code" || reqs[0].Model != "" {
		t.Fatalf("subagent stream request = %+v, want Class=code Model=\"\" (project fallback chain)", reqs)
	}
}
