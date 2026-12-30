package llmgw

import (
	"testing"

	"github.com/ecrespo/umbral/internal/llmgw/domain"
)

// TestProviderRoleRoutingAndHeuristics_REQ_LLM_013 verifies per-provider role routing
// (`plan`, `code`, `fast`) across Google Gemini, Anthropic, OpenAI, xAI/Grok, OpenRouter, and
// Ollama — both explicit `[providers.roles]` overrides and automatic catalog heuristics.
func TestProviderRoleRoutingAndHeuristics_REQ_LLM_013(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	store := &memStore{rows: map[string]domain.Model{}}
	cat := NewCatalog(store, nil)

	cat.Configure(false, []Entry{
		{ID: "gemini", Provider: &fakeProvider{id: "gemini", models: []string{"gemini-4-neon", "gemini-4-hydrogen", "gemini-3.1-flash-lite"}}, Health: domain.HealthOK},
		{ID: "anthropic", Provider: &fakeProvider{id: "anthropic", models: []string{"claude-opus-4-6", "claude-sonnet-4-6", "claude-haiku-4-5"}}, Health: domain.HealthOK},
		{ID: "openai", Provider: &fakeProvider{id: "openai", models: []string{"gpt-5.2-pro", "gpt-5.2-codex", "gpt-4o-mini"}}, Health: domain.HealthOK},
		{ID: "xai", Provider: &fakeProvider{id: "xai", models: []string{"grok-4", "grok-code-fast-1"}}, Health: domain.HealthOK},
		{ID: "openrouter", Provider: &fakeProvider{id: "openrouter", models: []string{"anthropic/claude-opus-4-6", "qwen/qwen3-coder", "google/gemini-2.5-flash-lite"}}, Health: domain.HealthOK},
		{ID: "ollama", Provider: &fakeProvider{id: "ollama", local: true, models: []string{"qwen3:14b", "qwen2.5-coder:14b", "nomic-embed-text"}}, Health: domain.HealthOK},
	})
	if err := cat.Refresh(ctx); err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	r, err := NewRouter(cat, RouterConfig{
		Redact: func(s string) string { return s },
		Usage:  &memUsage{},
		Tracer: &memTracer{},
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}
	r.SetProviderRoles(map[string]ProviderRoleConfig{
		"gemini":     {Type: "google"},
		"anthropic":  {Type: "anthropic"},
		"openai":     {Type: "openai"},
		"xai":        {Type: "xai"},
		"openrouter": {Type: "openrouter"},
		"ollama":     {Type: "ollama"},
	})

	cases := []struct {
		provider string
		role     string
		want     string
	}{
		{"gemini", "plan", "gemini/gemini-4-neon"},
		{"gemini", "code", "gemini/gemini-4-hydrogen"},
		{"gemini", "fast", "gemini/gemini-3.1-flash-lite"},
		{"anthropic", "plan", "anthropic/claude-opus-4-6"},
		{"anthropic", "code", "anthropic/claude-sonnet-4-6"},
		{"anthropic", "fast", "anthropic/claude-haiku-4-5"},
		{"openai", "plan", "openai/gpt-5.2-pro"},
		{"openai", "code", "openai/gpt-5.2-codex"},
		{"openai", "fast", "openai/gpt-4o-mini"},
		{"xai", "plan", "xai/grok-4"},
		{"xai", "code", "xai/grok-code-fast-1"},
		{"openrouter", "plan", "openrouter/anthropic/claude-opus-4-6"},
		{"openrouter", "code", "openrouter/qwen/qwen3-coder"},
		{"openrouter", "fast", "openrouter/google/gemini-2.5-flash-lite"},
		{"ollama", "plan", "ollama/qwen3:14b"},
		{"ollama", "code", "ollama/qwen2.5-coder:14b"},
	}
	for _, tc := range cases {
		if got := r.ResolveProviderRole(ctx, tc.provider, tc.role); got != tc.want {
			t.Errorf("ResolveProviderRole(%q, %q) = %q, want %q", tc.provider, tc.role, got, tc.want)
		}
	}

	// Explicit [providers.roles] override wins over heuristics (accepting both bare and qualified IDs).
	r.SetProviderRoles(map[string]ProviderRoleConfig{
		"gemini": {
			Type: "google",
			Roles: map[string]string{
				"plan": "gemini-4-neon",
				"code": "gemini/gemini-4-hydrogen",
			},
		},
		"openrouter": {
			Type: "openrouter",
			Roles: map[string]string{
				"plan": "anthropic/claude-opus-4-6",
				"code": "qwen/qwen3-coder",
			},
		},
	})
	if got := r.ResolveProviderRole(ctx, "gemini", "plan"); got != "gemini/gemini-4-neon" {
		t.Fatalf("explicit bare override = %q, want gemini/gemini-4-neon", got)
	}
	if got := r.ResolveProviderRole(ctx, "gemini", "code"); got != "gemini/gemini-4-hydrogen" {
		t.Fatalf("explicit qualified override = %q, want gemini/gemini-4-hydrogen", got)
	}
	if got := r.ResolveProviderRole(ctx, "openrouter", "code"); got != "openrouter/qwen/qwen3-coder" {
		t.Fatalf("explicit openrouter override = %q, want openrouter/qwen/qwen3-coder", got)
	}

	// Verify remote reasoning models receive FirstTokenTimeoutReasoning (180s) while standard
	// remote models keep FirstTokenTimeoutRemote (30s) (REQ-LLM-003).
	remoteProv := &fakeProvider{id: "gemini", local: false}
	localProv := &fakeProvider{id: "ollama", local: true}
	if got := r.firstTokenTimeout(candidate{
		model:    domain.Model{ID: "gemini/gemini-4-neon", Caps: domain.Capabilities{Reasoning: true}},
		provider: remoteProv,
	}, domain.Request{}); got != FirstTokenTimeoutReasoning {
		t.Fatalf("remote reasoning firstTokenTimeout = %v, want %v", got, FirstTokenTimeoutReasoning)
	}
	if got := r.firstTokenTimeout(candidate{
		model:    domain.Model{ID: "gemini/gemini-2.0-flash", Caps: domain.Capabilities{Reasoning: false}},
		provider: remoteProv,
	}, domain.Request{}); got != FirstTokenTimeoutRemote {
		t.Fatalf("remote standard firstTokenTimeout = %v, want %v", got, FirstTokenTimeoutRemote)
	}
	if got := r.firstTokenTimeout(candidate{
		model:    domain.Model{ID: "ollama/qwen3:14b"},
		provider: localProv,
	}, domain.Request{}); got != FirstTokenTimeoutLocal {
		t.Fatalf("local firstTokenTimeout = %v, want %v", got, FirstTokenTimeoutLocal)
	}
	if got := r.firstTokenTimeout(candidate{
		model:    domain.Model{ID: "ollama/qwen4:35b-a3b", Caps: domain.Capabilities{Reasoning: true}},
		provider: localProv,
	}, domain.Request{}); got != FirstTokenTimeoutReasoning {
		t.Fatalf("local reasoning firstTokenTimeout = %v, want %v", got, FirstTokenTimeoutReasoning)
	}
	if got := r.firstTokenTimeout(candidate{
		model:    domain.Model{ID: "ollama/qwen4:35b-a3b", Caps: domain.Capabilities{Reasoning: true}},
		provider: localProv,
	}, domain.Request{Reasoning: "off"}); got != FirstTokenTimeoutLocal {
		t.Fatalf("local reasoning=off firstTokenTimeout = %v, want %v", got, FirstTokenTimeoutLocal)
	}
}
