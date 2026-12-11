package agents

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"strings"
	"sync"
	"testing"

	agentdefsdomain "github.com/ecrespo/umbral/internal/agentdefs/domain"
	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
	llm "github.com/ecrespo/umbral/internal/llmgw/domain"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	toolsports "github.com/ecrespo/umbral/internal/tools/ports"
)

type fakeProfileRegistry struct {
	profiles map[string]agentdefsdomain.Profile
}

func (f *fakeProfileRegistry) Resolve(_ context.Context, name, _ string) (agentdefsdomain.Profile, error) {
	p, ok := f.profiles[name]
	if !ok || !p.Enabled {
		return agentdefsdomain.Profile{}, agentdefsdomain.ErrNotFound
	}
	return p, nil
}

func (f *fakeProfileRegistry) List(_ context.Context, _ agentdefsdomain.ListFilter) ([]agentdefsdomain.Profile, error) {
	out := make([]agentdefsdomain.Profile, 0, len(f.profiles))
	for _, p := range f.profiles {
		if p.Enabled {
			out = append(out, p)
		}
	}
	return out, nil
}

type routingModels struct {
	mu        sync.Mutex
	available map[string]bool
	local     map[string]bool
	failErr   map[string]error
	calls     []ports.ModelCall
	replies   map[string]string
}

func (m *routingModels) Stream(_ context.Context, call ports.ModelCall) (iter.Seq2[llm.Event, error], error) {
	m.mu.Lock()
	m.calls = append(m.calls, call)
	key := call.Model
	if key == "" {
		key = call.Class
	}
	err := m.failErr[key]
	reply := m.replies[key]
	if reply == "" {
		reply = "ok from " + key
	}
	m.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return func(yield func(llm.Event, error) bool) {
		if !yield(llm.Event{Kind: llm.EventTextDelta, Text: reply}, nil) {
			return
		}
		if !yield(llm.Event{Kind: llm.EventUsage, Usage: llm.Usage{
			InputTokens: 40, OutputTokens: 15, Model: call.Model, CostMicroUSD: 12,
		}}, nil) {
			return
		}
		yield(llm.Event{Kind: llm.EventDone, FinishReason: "stop"}, nil)
	}, nil
}

func (m *routingModels) Window(_ context.Context, _, _ string) int64 { return 128000 }

func (m *routingModels) Available(_ context.Context, class, model string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := model
	if key == "" {
		key = class
	}
	return m.available[key]
}

func (m *routingModels) Local(_ context.Context, class, model string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := model
	if key == "" {
		key = class
	}
	return m.local[key]
}

type fakeACPAgents struct {
	mu      sync.Mutex
	checked []string
	opened  []ports.ExternalRequest
	sent    []string
}

func (a *fakeACPAgents) Check(_ context.Context, agent, _ string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.checked = append(a.checked, agent)
	return nil
}

func (a *fakeACPAgents) Open(_ context.Context, req ports.ExternalRequest) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.opened = append(a.opened, req)
	return nil
}

func (a *fakeACPAgents) Prompt(_ context.Context, _ ports.ExternalRequest, prompt string, sink ports.ExternalSink) (domain.StopReason, error) {
	a.mu.Lock()
	a.sent = append(a.sent, prompt)
	a.mu.Unlock()
	if sink != nil {
		_ = sink.Text("acp response")
	}
	return domain.StopEndTurn, nil
}

func (a *fakeACPAgents) Close(string) {}

// TestHeterogeneousProviderAndModelRoutingAcrossOrchestratorAndSubagents_REQ_AGP_002 verifies:
//  1. Primary orchestrator profile selects its own provider/model + reasoning_effort + system prompt.
//  2. Fallback chain fails over cross-provider when primary model is down or errors before emission.
//  3. `local_only: true` strictly refuses remote providers with ErrProviderUnavailable (Art. 4)
//     and routes only to local candidates when present.
//  4. `runtime: acp` profiles route to ExternalAgents (`acp_agent`) cleanly.
func TestHeterogeneousProviderAndModelRoutingAcrossOrchestratorAndSubagents_REQ_AGP_002(t *testing.T) {
	posixLines(t)
	profiles := &fakeProfileRegistry{
		profiles: map[string]agentdefsdomain.Profile{
			"orchestrator": {
				Name:            "orchestrator",
				Mode:            agentdefsdomain.ModeOrchestrator,
				Runtime:         agentdefsdomain.RuntimeNative,
				Model:           "anthropic/claude-opus-4-6",
				ReasoningEffort: "high",
				SystemPrompt:    "You are the multi-agent orchestrator.",
				Enabled:         true,
			},
			"coder-fallback": {
				Name:           "coder-fallback",
				Mode:           agentdefsdomain.ModeAll,
				Runtime:        agentdefsdomain.RuntimeNative,
				Model:          "openai/gpt-5.3-codex",
				FallbackModels: []string{"gemini/gemini-2.5-pro", "ollama/qwen2.5-coder:14b"},
				SystemPrompt:   "You write Go code with TDD.",
				Enabled:        true,
			},
			"local-strict-blocked": {
				Name:           "local-strict-blocked",
				Mode:           agentdefsdomain.ModeAll,
				Runtime:        agentdefsdomain.RuntimeNative,
				Model:          "openai/gpt-5",
				FallbackModels: []string{"anthropic/claude-sonnet-4-6"},
				LocalOnly:      true,
				Enabled:        true,
			},
			"local-fallback-ok": {
				Name:           "local-fallback-ok",
				Mode:           agentdefsdomain.ModeAll,
				Runtime:        agentdefsdomain.RuntimeNative,
				Model:          "openai/gpt-5",
				FallbackModels: []string{"ollama/qwen2.5:7b"},
				LocalOnly:      true,
				Enabled:        true,
			},
			"acp-specialist": {
				Name:     "acp-specialist",
				Mode:     agentdefsdomain.ModeAll,
				Runtime:  agentdefsdomain.RuntimeACP,
				ACPAgent: "claude-code",
				Enabled:  true,
			},
		},
	}

	models := &routingModels{
		available: map[string]bool{
			"anthropic/claude-opus-4-6": true,
			"openai/gpt-5.3-codex":      false, // primary is down -> must fail over to Gemini
			"gemini/gemini-2.5-pro":     true,
			"openai/gpt-5":              true, // available remotely, but MUST be blocked by local_only
			"ollama/qwen2.5:7b":         true,
		},
		local: map[string]bool{
			"ollama/qwen2.5:7b":        true,
			"ollama/qwen2.5-coder:14b": true,
		},
		failErr: map[string]error{
			"openai/gpt-5.3-codex": errors.New("503 overloaded"),
		},
	}
	acp := &fakeACPAgents{}

	r := newRigWith(t, func(cfg *Config) {
		cfg.Profiles = profiles
		cfg.Models = models
		cfg.Agents = acp
	})
	cwd := t.TempDir()

	// 1. Orchestrator runs on Anthropic with reasoning_effort=high and profile system prompt.
	orch, err := r.rt.Create(t.Context(), domain.CreateParams{Cwd: cwd, AgentProfile: "orchestrator"})
	if err != nil {
		t.Fatalf("Create orchestrator: %v", err)
	}
	if orch.Model != "anthropic/claude-opus-4-6" || orch.AgentProfile != "orchestrator" {
		t.Fatalf("orchestrator thread = %+v", orch)
	}
	_, end := r.send(t, orch.ID, "plan the task", "")
	if end.StopReason != domain.StopEndTurn {
		t.Fatalf("orchestrator stop = %s", end.StopReason)
	}

	// 2. Fallback chain fails over from down OpenAI primary to Gemini fallback!
	coder, err := r.rt.Create(t.Context(), domain.CreateParams{Cwd: cwd, AgentProfile: "coder-fallback"})
	if err != nil {
		t.Fatalf("Create coder-fallback: %v", err)
	}
	_, end = r.send(t, coder.ID, "write tests", "")
	if end.StopReason != domain.StopEndTurn {
		t.Fatalf("coder-fallback stop = %s", end.StopReason)
	}

	// 3. local_only profile with only remote models MUST be refused with ErrProviderUnavailable (Art. 4).
	blocked, err := r.rt.Create(t.Context(), domain.CreateParams{Cwd: cwd, AgentProfile: "local-strict-blocked"})
	if err != nil {
		t.Fatalf("Create local-strict-blocked: %v", err)
	}
	if _, err := r.rt.Send(t.Context(), ports.SendParams{ThreadID: blocked.ID, Text: "must not egress"}); !errors.Is(err, domain.ErrProviderUnavailable) {
		t.Fatalf("expected ErrProviderUnavailable for local_only remote-only profile, got %v", err)
	}

	// 4. local_only profile with remote primary + local fallback MUST skip remote and call ONLY local!
	localOK, err := r.rt.Create(t.Context(), domain.CreateParams{Cwd: cwd, AgentProfile: "local-fallback-ok"})
	if err != nil {
		t.Fatalf("Create local-fallback-ok: %v", err)
	}
	_, end = r.send(t, localOK.ID, "scan locally", "")
	if end.StopReason != domain.StopEndTurn {
		t.Fatalf("local-fallback-ok stop = %s", end.StopReason)
	}

	// Verify exact model calls made: zero calls to openai/gpt-5!
	models.mu.Lock()
	calls := append([]ports.ModelCall(nil), models.calls...)
	models.mu.Unlock()
	if len(calls) != 3 {
		t.Fatalf("expected 3 model calls (anthropic, gemini fallback, ollama local), got %d: %+v", len(calls), calls)
	}
	if calls[0].Model != "anthropic/claude-opus-4-6" || calls[0].Request.Reasoning != "high" || !strings.Contains(calls[0].Request.System, "You are the multi-agent orchestrator.") {
		t.Fatalf("orchestrator call mismatch: model=%q reasoning=%q", calls[0].Model, calls[0].Request.Reasoning)
	}
	if calls[1].Model != "gemini/gemini-2.5-pro" {
		t.Fatalf("expected cross-provider fallback to gemini/gemini-2.5-pro, got %q", calls[1].Model)
	}
	if calls[2].Model != "ollama/qwen2.5:7b" {
		t.Fatalf("expected local_only routing to ollama/qwen2.5:7b (skipping openai/gpt-5), got %q", calls[2].Model)
	}

	// 5. ACP profile routes to ExternalAgents.
	acpThread, err := r.rt.Create(t.Context(), domain.CreateParams{Cwd: cwd, AgentProfile: "acp-specialist"})
	if err != nil {
		t.Fatalf("Create acp-specialist: %v", err)
	}
	if acpThread.Agent != "claude-code" || acpThread.EgressVisibility != domain.EgressUnobserved {
		t.Fatalf("acp thread = %+v", acpThread)
	}
	_, end = r.send(t, acpThread.ID, "delegate to acp", "")
	if end.StopReason != domain.StopEndTurn {
		t.Fatalf("acp stop = %s", end.StopReason)
	}
	acp.mu.Lock()
	sentCount := len(acp.sent)
	acp.mu.Unlock()
	if sentCount != 1 {
		t.Fatalf("expected 1 ACP send, got %d", sentCount)
	}
}

// TestContextInspectAndTracesExposeSubagentProfilesAndModels_REQ_AGP_006 verifies that
// `thread.context` and subagent trace spans expose agent_profile, resolved provider/model,
// child token/cost attribution, and worktree_id.
func TestContextInspectAndTracesExposeSubagentProfilesAndModels_REQ_AGP_006(t *testing.T) {
	posixLines(t)
	tracer := &recordingSpanTracer{}
	profiles := &fakeProfileRegistry{
		profiles: map[string]agentdefsdomain.Profile{
			"orchestrator": {
				Name:         "orchestrator",
				Mode:         agentdefsdomain.ModeOrchestrator,
				Runtime:      agentdefsdomain.RuntimeNative,
				Model:        "anthropic/claude-opus-4-6",
				SystemPrompt: "Coordinate subagents carefully.",
				Enabled:      true,
			},
		},
	}
	r := newRigWith(t, func(cfg *Config) {
		cfg.Profiles = profiles
		cfg.Tracer = tracer
	}, answer("child done"))

	cwd := t.TempDir()
	parent, err := r.rt.Create(t.Context(), domain.CreateParams{
		Cwd:          cwd,
		Mode:         secdomain.ModeNormal,
		AgentProfile: "orchestrator",
		BudgetTokens: 10000,
	})
	if err != nil {
		t.Fatalf("Create parent: %v", err)
	}

	res, err := r.rt.DelegateSubagent(t.Context(), toolsports.SubagentRequest{
		ParentThreadID: parent.ID,
		Title:          "explore",
		Prompt:         "inspect repo",
		BudgetTokens:   2000,
	})
	if err != nil {
		t.Fatalf("DelegateSubagent: %v", err)
	}
	if err := r.store.SetWorktree(t.Context(), res.ChildThreadID, "wtr_01TESTWORKTREE", r.rt.now()); err != nil {
		t.Fatalf("SetWorktree: %v", err)
	}

	ctxRes, err := r.rt.InspectContext(t.Context(), parent.ID)
	if err != nil {
		t.Fatalf("InspectContext: %v", err)
	}
	if ctxRes.AgentProfile != "orchestrator" {
		t.Fatalf("AgentProfile = %q, want orchestrator", ctxRes.AgentProfile)
	}
	if len(ctxRes.Subagents) != 1 {
		t.Fatalf("expected 1 subagent in InspectContext, got %d", len(ctxRes.Subagents))
	}
	sub := ctxRes.Subagents[0]
	if sub.ThreadID != res.ChildThreadID || sub.WorktreeID != "wtr_01TESTWORKTREE" || sub.TokensUsed == 0 {
		t.Fatalf("unexpected subagent entry: %+v", sub)
	}
	if sub.Model == "" {
		t.Fatalf("expected resolved model on subagent entry: %+v", sub)
	}

	// Verify trace span includes model and tokens_used.
	var sawSpan bool
	tracer.mu.Lock()
	for _, sp := range tracer.spans {
		if sp.kind == "subagent" && sp.attrs["child_thread_id"] == res.ChildThreadID {
			sawSpan = true
			if fmt.Sprint(sp.attrs["model"]) == "" {
				t.Fatalf("expected model attr on subagent span: %+v", sp.attrs)
			}
		}
	}
	tracer.mu.Unlock()
	if !sawSpan {
		t.Fatalf("expected subagent trace span for %s", res.ChildThreadID)
	}
}
