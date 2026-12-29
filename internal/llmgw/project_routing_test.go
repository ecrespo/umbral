package llmgw

import (
	"context"
	"testing"

	"github.com/ecrespo/umbral/internal/llmgw/domain"
)

func TestRouterAndAgentsUseIsolatedProjectModels_REQ_CFG_008(t *testing.T) {
	t.Parallel()

	pLocal := &streamProvider{id: "ollama", local: true, scripts: map[string]script{
		"qwen4:35b-a3b": {events: []domain.Event{{Kind: domain.EventTextDelta, Text: "from-ollama"}, {Kind: domain.EventDone, FinishReason: "stop"}}},
	}}
	pRemote := &streamProvider{id: "openrouter", local: false, scripts: map[string]script{
		"moonshotai/kimi-k3.1-pro": {events: []domain.Event{{Kind: domain.EventTextDelta, Text: "from-kimi"}, {Kind: domain.EventDone, FinishReason: "stop"}}},
		"xiaomi/mimo-v2.6-pro":     {events: []domain.Event{{Kind: domain.EventTextDelta, Text: "from-mimo"}, {Kind: domain.EventDone, FinishReason: "stop"}}},
		"anthropic/claude-sonnet":  {events: []domain.Event{{Kind: domain.EventTextDelta, Text: "from-global"}, {Kind: domain.EventDone, FinishReason: "stop"}}},
	}}
	r := newRig(t, false,
		map[string][]string{
			"plan": {"openrouter/anthropic/claude-sonnet"},
			"code": {"openrouter/anthropic/claude-sonnet"},
		},
		[]*streamProvider{pLocal, pRemote},
		[]domain.Model{
			model("ollama", "qwen4:35b-a3b"),
			model("openrouter", "moonshotai/kimi-k3.1-pro"),
			model("openrouter", "xiaomi/mimo-v2.6-pro"),
			model("openrouter", "anthropic/claude-sonnet"),
		},
	)
	r.router.SetPolicy(Policy{Order: PolicyLocalFirst})

	// 1. Project A overrides policy=quality + custom OpenRouter plan/code + roles.
	projA := &domain.ProjectRouting{
		Policy: PolicyQuality,
		Classes: map[string][]string{
			"plan": {"openrouter/moonshotai/kimi-k3.1-pro", "ollama/qwen4:35b-a3b"},
			"code": {"openrouter/xiaomi/mimo-v2.6-pro", "ollama/qwen4:35b-a3b"},
		},
		Roles: map[string]map[string]string{
			"openrouter": {
				"plan": "moonshotai/kimi-k3.1-pro",
				"code": "xiaomi/mimo-v2.6-pro",
			},
		},
	}
	ctxA := domain.WithProjectRouting(t.Context(), projA)
	routeA, err := r.router.Route(ctxA, RouteQuery{Class: "plan"})
	if err != nil || routeA.Policy != PolicyQuality || len(routeA.Candidates) == 0 || routeA.Candidates[0].ModelID != "openrouter/moonshotai/kimi-k3.1-pro" {
		t.Fatalf("Project A plan route = (%+v, %v), want kimi-k3.1-pro first under quality", routeA, err)
	}
	if roleCode := r.router.ResolveProviderRole(ctxA, "openrouter", "code"); roleCode != "openrouter/xiaomi/mimo-v2.6-pro" {
		t.Fatalf("Project A openrouter code role = %q, want openrouter/xiaomi/mimo-v2.6-pro", roleCode)
	}

	// 2. Project B enforces offline=true (local-only Ollama) simultaneously.
	offTrue := true
	projB := &domain.ProjectRouting{
		Offline: &offTrue,
		Classes: map[string][]string{
			"plan": {"openrouter/moonshotai/kimi-k3.1-pro", "ollama/qwen4:35b-a3b"},
		},
	}
	ctxB := domain.WithProjectRouting(t.Context(), projB)
	routeB, err := r.router.Route(ctxB, RouteQuery{Class: "plan"})
	if err != nil || len(routeB.Candidates) == 0 || !routeB.Candidates[0].Kept || routeB.Candidates[0].ModelID != "ollama/qwen4:35b-a3b" {
		t.Fatalf("Project B offline route = (%+v, %v), want ollama kept first", routeB, err)
	}
	for _, c := range routeB.Candidates {
		if c.Provider == "openrouter" && c.Kept {
			t.Fatalf("Project B offline=true must drop remote candidate: %+v", c)
		}
	}

	// 3. Global baseline remains completely untouched.
	routeGlobal, err := r.router.Route(context.Background(), RouteQuery{Class: "plan"})
	if err != nil || routeGlobal.Policy != PolicyLocalFirst || len(routeGlobal.Candidates) != 1 || routeGlobal.Candidates[0].ModelID != "openrouter/anthropic/claude-sonnet" {
		t.Fatalf("global route was mutated: (%+v, %v)", routeGlobal, err)
	}

	// 4. Security boundary: global offline=true cannot be weakened by a project file setting offline=false.
	rOffline := newRig(t, true,
		map[string][]string{"plan": {"ollama/qwen4:35b-a3b"}},
		[]*streamProvider{pLocal, pRemote},
		[]domain.Model{model("ollama", "qwen4:35b-a3b"), model("openrouter", "moonshotai/kimi-k3.1-pro")},
	)
	offFalse := false
	ctxTryOnline := domain.WithProjectRouting(t.Context(), &domain.ProjectRouting{
		Offline: &offFalse,
		Classes: map[string][]string{"plan": {"openrouter/moonshotai/kimi-k3.1-pro"}},
	})
	if rOffline.router.Available(ctxTryOnline, "plan", "") {
		t.Fatal("project offline=false must never bypass global offline=true")
	}

	// 5. Project [classes] MUST beat OpenRouter's Claude Opus/Sonnet heuristics in ResolveProviderRole
	// even when [roles.openrouter] is omitted (preventing silent billing to Claude Opus/Sonnet).
	rClasses := newRig(t, false,
		map[string][]string{"code": {"openrouter/anthropic/claude-sonnet-5.6"}},
		[]*streamProvider{pLocal, pRemote},
		[]domain.Model{
			model("openrouter", "anthropic/claude-opus-5.6"),
			model("openrouter", "anthropic/claude-sonnet-5.6"),
			model("openrouter", "moonshotai/kimi-k3.1-pro"),
			model("openrouter", "xiaomi/mimo-v2.6-pro"),
			model("openrouter", "deepseek/deepseek-v4.1-flash-1214"),
			model("ollama", "qwen4:35b-a3b"),
		},
	)
	projClassesCtx := domain.WithProjectRouting(t.Context(), &domain.ProjectRouting{
		Policy: "quality",
		Classes: map[string][]string{
			"plan": {"openrouter/moonshotai/kimi-k3.1-pro", "ollama/qwen4:35b-a3b"},
			"code": {"openrouter/xiaomi/mimo-v2.6-pro", "openrouter/deepseek/deepseek-v4.1-flash-1214"},
			"fast": {"openrouter/deepseek/deepseek-v4.1-flash-1214"},
		},
	})
	if got := rClasses.router.ResolveProviderRole(projClassesCtx, "openrouter", "plan"); got != "openrouter/moonshotai/kimi-k3.1-pro" {
		t.Fatalf("ResolveProviderRole(plan) = %q, want openrouter/moonshotai/kimi-k3.1-pro (must not fall back to claude-opus)", got)
	}
	if got := rClasses.router.ResolveProviderRole(projClassesCtx, "openrouter", "code"); got != "openrouter/xiaomi/mimo-v2.6-pro" {
		t.Fatalf("ResolveProviderRole(code) = %q, want openrouter/xiaomi/mimo-v2.6-pro (must not fall back to claude-sonnet)", got)
	}
	if got := rClasses.router.ResolveProviderRole(projClassesCtx, "openrouter", "fast"); got != "openrouter/deepseek/deepseek-v4.1-flash-1214" {
		t.Fatalf("ResolveProviderRole(fast) = %q, want openrouter/deepseek/deepseek-v4.1-flash-1214", got)
	}
}
