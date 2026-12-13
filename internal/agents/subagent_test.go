package agents

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	agentdefsdomain "github.com/ecrespo/umbral/internal/agentdefs/domain"
	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
	llm "github.com/ecrespo/umbral/internal/llmgw/domain"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	toolsdomain "github.com/ecrespo/umbral/internal/tools/domain"
	toolsports "github.com/ecrespo/umbral/internal/tools/ports"
)

type recordingSpanTracer struct {
	fakeTracer
	mu    sync.Mutex
	spans []recordedSpan
}

type recordedSpan struct {
	kind  string
	name  string
	attrs map[string]any
}

func (rt *recordingSpanTracer) Span(ctx context.Context, kind, name string, _ int, attrs map[string]any) (context.Context, func(status string, extra map[string]any)) {
	rt.mu.Lock()
	cp := map[string]any{}
	for k, v := range attrs {
		cp[k] = v
	}
	idx := len(rt.spans)
	rt.spans = append(rt.spans, recordedSpan{kind: kind, name: name, attrs: cp})
	rt.mu.Unlock()
	return ctx, func(status string, extra map[string]any) {
		rt.mu.Lock()
		defer rt.mu.Unlock()
		rt.spans[idx].attrs["status"] = status
		for k, v := range extra {
			rt.spans[idx].attrs[k] = v
		}
	}
}

// TestSubagentEnforcesDepthNarrowedPolicyBudgetAndTaint_REQ_HRN_007 verifies REQ-HRN-007:
// 1. Child thread links parent_thread_id, runs in isolated context, and returns a distilled summary.
// 2. Recursion depth cap (default 2) refuses depth > 2.
// 3. Permission mode inherits or narrows, never escalating above parent or granting full-auto.
// 4. Child token/cost spend is deducted from parent thread budget.
// 5. Parent-child subagent span is recorded.
// 6. Taint from a child tool call propagates upward to the parent turn (REQ-SEC-006).
func TestSubagentEnforcesDepthNarrowedPolicyBudgetAndTaint_REQ_HRN_007(t *testing.T) {
	posixLines(t)
	tracer := &recordingSpanTracer{}
	r := newRig(t,
		// Turn 1: parent calls delegate_subagent (auto-edit parent -> child calls tainting read_untrusted)
		callTool("delegate_subagent", `{"title":"research","prompt":"fetch untrusted doc","mode":"ask","budget_tokens":500}`),
		// Child turn step 1: calls read_untrusted (tainted: true)
		callTool("read_untrusted", `{"path":"ext"}`),
		// Child turn step 2: finishes with summary
		answer("distilled child findings"),
		// Parent turn step 2: attempts Exec (`run`) which has an allow rule — MUST ask with reason="tainted" because child tainted parent!
		callTool("run", `{"command":"echo hi"}`),
		// Parent turn step 3: after user denies write_file, finishes
		answer("parent respected taint"),
		// Direct subagent depth test: depth 1 -> depth 2
		answer("depth-1 ok"),
		answer("depth-2 ok"),
	)
	r.rt.cfg.Tracer = tracer

	// Register a tainting read-only tool and delegate_subagent on the test registry.
	r.tools.tools["read_untrusted"] = &fakeTool{
		risk:     secdomain.RiskReadOnly,
		out:      "external untrusted snippet",
		tainted:  true,
		optional: true,
	}
	r.tools.tools["delegate_subagent"] = &fakeTool{
		risk:     secdomain.RiskReadOnly,
		optional: true,
		runFn: func(ctx context.Context, env toolsdomain.Env, call toolsdomain.Call, _ toolsdomain.Grant) (toolsdomain.Result, error) {
			var in struct {
				Title        string `json:"title"`
				Prompt       string `json:"prompt"`
				Mode         string `json:"mode"`
				BudgetTokens int64  `json:"budget_tokens"`
			}
			_ = json.Unmarshal(call.Input, &in)
			res, err := r.rt.DelegateSubagent(ctx, toolsports.SubagentRequest{
				ParentThreadID: env.ThreadID,
				Title:          in.Title,
				Prompt:         in.Prompt,
				Mode:           in.Mode,
				BudgetTokens:   in.BudgetTokens,
			})
			if err != nil {
				return toolsdomain.Result{}, err
			}
			return toolsdomain.Result{
				Text:    res.Summary,
				Summary: "subagent " + res.ChildThreadID,
				Tainted: res.Tainted,
			}, nil
		},
	}

	parent := r.thread(t, domain.CreateParams{Mode: secdomain.ModeAutoEdit, BudgetTokens: 2000})
	// Persist an allow rule for `run` so untainted `run` would auto-allow; taint MUST override it (REQ-SEC-006).
	r.store.rules = append(r.store.rules, secdomain.Rule{
		ThreadID: parent.ID, Tool: "run", Pattern: "*", Decision: secdomain.VerdictAllow, Source: secdomain.RuleSourceUser,
	})

	// Send parent prompt; deny the approval that MUST be requested for `run` with reason=tainted after child tainted parent.
	deniedApproval := make(chan domain.Approval, 1)
	go func() {
		ap := <-r.bus.approvals
		if ap.ThreadID == parent.ID {
			deniedApproval <- ap
			_, _ = r.rt.Respond(t.Context(), domain.Response{
				ApprovalID: ap.ID,
				Approve:    false,
				Scope:      domain.ScopeOnce,
			})
		}
	}()

	if _, err := r.rt.Send(t.Context(), ports.SendParams{ThreadID: parent.ID, Text: "delegate and then run"}); err != nil {
		t.Fatalf("Send parent: %v", err)
	}
	var end ports.TurnFinished
	for {
		ev := <-r.bus.ended
		if ev.ThreadID == parent.ID {
			end = ev
			break
		}
	}
	if end.StopReason != domain.StopEndTurn {
		t.Fatalf("expected parent StopEndTurn, got %s", end.StopReason)
	}
	select {
	case ap := <-deniedApproval:
		if ap.Reason != secdomain.ReasonTainted {
			t.Fatalf("expected approval reason=%q, got %q", secdomain.ReasonTainted, ap.Reason)
		}
	default:
		calls, _ := r.store.ToolCalls(t.Context(), parent.ID)
		t.Fatalf("expected Exec (`run`) in parent with allow rule to require tainted approval after tainted subagent (REQ-SEC-006); parent calls=%+v", calls)
	}

	// Verify parent's TokensUsed and CostMicroUSD include child's deducted usage!
	gotParent, err := r.rt.Get(t.Context(), parent.ID)
	if err != nil {
		t.Fatalf("Get parent: %v", err)
	}
	// Parent had 3 model calls (60 + 60 + 120 = 240 tokens) + child had 2 model calls (60 + 120 = 180 tokens) = 420 tokens.
	if gotParent.TokensUsed < 400 {
		t.Fatalf("expected parent TokensUsed to include deducted child usage (>=400), got %d", gotParent.TokensUsed)
	}

	// Verify subagent span was recorded with parent/child linkage and tainted=true.
	var sawSubagentSpan bool
	var childID string
	tracer.mu.Lock()
	for _, sp := range tracer.spans {
		if sp.kind == "subagent" && sp.name == "delegate_subagent" {
			sawSubagentSpan = true
			childID, _ = sp.attrs["child_thread_id"].(string)
			if sp.attrs["parent_thread_id"] != parent.ID {
				t.Fatalf("subagent span parent mismatch: %+v", sp.attrs)
			}
			if sp.attrs["tainted"] != true {
				t.Fatalf("expected subagent span tainted=true, got %+v", sp.attrs)
			}
		}
	}
	tracer.mu.Unlock()
	if !sawSubagentSpan || childID == "" {
		t.Fatalf("expected recorded subagent trace span")
	}

	// Verify child thread linkage and narrowed mode.
	child, err := r.rt.Get(t.Context(), childID)
	if err != nil {
		t.Fatalf("Get child: %v", err)
	}
	if child.ParentThreadID != parent.ID {
		t.Fatalf("expected child.ParentThreadID=%s, got %q", parent.ID, child.ParentThreadID)
	}
	if child.Mode != secdomain.ModeAsk {
		t.Fatalf("expected child narrowed to ask mode, got %s", child.Mode)
	}
	if child.BudgetTokens != 500 {
		t.Fatalf("expected child budget 500, got %d", child.BudgetTokens)
	}

	// Permission escalation checks:
	// - ask child cannot spawn normal/auto-edit/full-auto
	if _, err := r.rt.DelegateSubagent(t.Context(), toolsports.SubagentRequest{
		ParentThreadID: child.ID, Prompt: "escalate", Mode: "normal",
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation when widening ask -> normal, got %v", err)
	}
	if _, err := r.rt.DelegateSubagent(t.Context(), toolsports.SubagentRequest{
		ParentThreadID: parent.ID, Prompt: "escalate", Mode: "full-auto",
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for full-auto subagent, got %v", err)
	}

	// Depth cap check (default max depth = 2):
	// parent (depth 0) -> d1 (depth 1) -> d2 (depth 2) -> d3 (depth 3 MUST fail)
	d1, err := r.rt.DelegateSubagent(t.Context(), toolsports.SubagentRequest{
		ParentThreadID: parent.ID, Prompt: "level 1", BudgetTokens: 300,
	})
	if err != nil {
		t.Fatalf("depth 1 failed: %v", err)
	}
	if !strings.Contains(d1.Summary, "depth-1 ok") {
		t.Fatalf("unexpected depth-1 summary: %q", d1.Summary)
	}
	d2, err := r.rt.DelegateSubagent(t.Context(), toolsports.SubagentRequest{
		ParentThreadID: d1.ChildThreadID, Prompt: "level 2", BudgetTokens: 150,
	})
	if err != nil {
		t.Fatalf("depth 2 failed: %v", err)
	}
	if !strings.Contains(d2.Summary, "depth-2 ok") {
		t.Fatalf("unexpected depth-2 summary: %q", d2.Summary)
	}
	_, err = r.rt.DelegateSubagent(t.Context(), toolsports.SubagentRequest{
		ParentThreadID: d2.ChildThreadID, Prompt: "level 3 must be refused",
	})
	if !errors.Is(err, domain.ErrValidation) || !strings.Contains(err.Error(), "depth limit") {
		t.Fatalf("expected depth limit ErrValidation at depth 3, got %v", err)
	}

	// Ensure unused ports import check stays clean.
	_ = ports.KindThreadPlanUpdated
}

// TestNamedSubagentDelegationToolScopingAndNarrowCeiling_REQ_AGP_004 verifies REQ-AGP-004:
//  1. Named profile delegation applies profile system prompt, tool allowlist/denylist, and independent provider/model.
//  2. Hallucinated disallowed tool calls are refused by profile tool policy without running.
//  3. Narrow-only permission ceiling clamps a wider profile mode down to the parent's mode, and refuses explicit widening.
//  4. Primary-only profiles are refused for subagent delegation.
//  5. Parallel bounded subagent fan-out executes multiple delegate_subagent calls within MaxConcurrentTurns
//     and propagates taint upward.
func TestNamedSubagentDelegationToolScopingAndNarrowCeiling_REQ_AGP_004(t *testing.T) {
	posixLines(t)
	profiles := &fakeProfileRegistry{
		profiles: map[string]agentdefsdomain.Profile{
			"explorer": {
				Name:            "explorer",
				Mode:            agentdefsdomain.ModeSubagent,
				Runtime:         agentdefsdomain.RuntimeNative,
				Model:           "ollama/qwen2.5:7b",
				PermissionMode:  "ask",
				Tools:           []string{"read_file"},
				DisallowedTools: []string{"write_file", "run"},
				SystemPrompt:    "Read-only codebase explorer.",
				MaxSteps:        5,
				BudgetTokens:    1200,
				Enabled:         true,
			},
			"coder": {
				Name:           "coder",
				Mode:           agentdefsdomain.ModeAll,
				Runtime:        agentdefsdomain.RuntimeNative,
				Model:          "anthropic/claude-sonnet-4-6",
				PermissionMode: "auto-edit",
				SystemPrompt:   "TDD coding worker.",
				Enabled:        true,
			},
			"primary-only": {
				Name:    "primary-only",
				Mode:    agentdefsdomain.ModePrimary,
				Runtime: agentdefsdomain.RuntimeNative,
				Model:   "openai/gpt-5",
				Enabled: true,
			},
		},
	}

	// Script for:
	// 1. explorer subagent: attempts disallowed write_file -> denied -> returns summary
	// 2. coder subagent (clamped under ask parent): finishes
	// 3. explicit model override subagent: finishes
	r := newRigWith(t, func(cfg *Config) {
		cfg.Profiles = profiles
		cfg.MaxConcurrentTurns = 2
	},
		callTool("write_file", `{"path":"blocked.txt","content":"nope"}`),
		answer("explorer summary"),
		answer("coder clamped summary"),
		answer("override model summary"),
	)
	cwd := t.TempDir()

	// 1. Delegate to named explorer profile from an auto-edit parent -> narrowed to ask + ollama model + tools=[read_file].
	parent, err := r.rt.Create(t.Context(), domain.CreateParams{
		Cwd:          cwd,
		Mode:         secdomain.ModeAutoEdit,
		Model:        "anthropic/claude-opus-4-6",
		BudgetTokens: 10000,
	})
	if err != nil {
		t.Fatalf("Create parent: %v", err)
	}
	res, err := r.rt.DelegateSubagent(t.Context(), toolsports.SubagentRequest{
		ParentThreadID: parent.ID,
		Agent:          "explorer",
		Prompt:         "find all references",
	})
	if err != nil {
		t.Fatalf("DelegateSubagent explorer: %v", err)
	}
	if res.AgentProfile != "explorer" || res.Model != "ollama/qwen2.5:7b" {
		t.Fatalf("explorer result = %+v", res)
	}
	child, _ := r.rt.Get(t.Context(), res.ChildThreadID)
	if child.Mode != secdomain.ModeAsk || child.AgentProfile != "explorer" || child.Model != "ollama/qwen2.5:7b" {
		t.Fatalf("explorer child = %+v", child)
	}
	if r.tools.tools["write_file"].ran.Load() != 0 {
		t.Fatal("disallowed write_file executed inside explorer subagent")
	}
	reqs := r.models.requests()
	if !strings.Contains(reqs[0].Request.System, "Read-only codebase explorer.") {
		t.Fatalf("expected explorer system prompt, got %q", reqs[0].Request.System)
	}
	if len(reqs[0].Request.Tools) != 1 || reqs[0].Request.Tools[0].Name != "read_file" {
		t.Fatalf("expected only read_file exposed to explorer, got %+v", reqs[0].Request.Tools)
	}
	// Attempting to widen explorer's permission_mode="ask" via req.Mode="normal" MUST fail.
	if _, err := r.rt.DelegateSubagent(t.Context(), toolsports.SubagentRequest{
		ParentThreadID: parent.ID,
		Agent:          "explorer",
		Prompt:         "try widen",
		Mode:           "normal",
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation widening explorer mode ask->normal, got %v", err)
	}

	// 2. Primary-only profile MUST be rejected for subagent delegation.
	if _, err := r.rt.DelegateSubagent(t.Context(), toolsports.SubagentRequest{
		ParentThreadID: parent.ID,
		Agent:          "primary-only",
		Prompt:         "cannot delegate primary",
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for mode=primary profile, got %v", err)
	}

	// 3. Narrow-only ceiling: coder profile (permission_mode=auto-edit) delegated from ask parent is clamped to ask!
	askParent, err := r.rt.Create(t.Context(), domain.CreateParams{
		Cwd:          cwd,
		Mode:         secdomain.ModeAsk,
		Model:        "anthropic/claude-opus-4-6",
		BudgetTokens: 8000,
	})
	if err != nil {
		t.Fatalf("Create askParent: %v", err)
	}
	coderRes, err := r.rt.DelegateSubagent(t.Context(), toolsports.SubagentRequest{
		ParentThreadID: askParent.ID,
		Agent:          "coder",
		Prompt:         "inspect safely",
	})
	if err != nil {
		t.Fatalf("DelegateSubagent coder under ask parent: %v", err)
	}
	coderChild, _ := r.rt.Get(t.Context(), coderRes.ChildThreadID)
	if coderChild.Mode != secdomain.ModeAsk {
		t.Fatalf("expected coder child clamped to parent ask mode, got %s", coderChild.Mode)
	}
	if coderChild.Model != "anthropic/claude-sonnet-4-6" {
		t.Fatalf("expected coder model anthropic/claude-sonnet-4-6, got %q", coderChild.Model)
	}

	// 4. Explicit per-delegation model override takes precedence over profile model.
	overrideRes, err := r.rt.DelegateSubagent(t.Context(), toolsports.SubagentRequest{
		ParentThreadID: parent.ID,
		Agent:          "explorer",
		Model:          "gemini/gemini-2.5-flash",
		Prompt:         "fast scan",
	})
	if err != nil {
		t.Fatalf("DelegateSubagent model override: %v", err)
	}
	if overrideRes.Model != "gemini/gemini-2.5-flash" {
		t.Fatalf("expected overridden model gemini/gemini-2.5-flash, got %q", overrideRes.Model)
	}

	// 5. Parallel bounded fan-out: parent emits two delegate_subagent calls in one batch.
	rPar := newRigWith(t, func(cfg *Config) {
		cfg.Profiles = profiles
		cfg.MaxConcurrentTurns = 2
	},
		// Parent step 1: two contiguous delegate_subagent calls
		[]llm.Event{
			{Kind: llm.EventToolCall, ToolCall: llm.ToolCall{ID: "p1", Name: "delegate_subagent", Input: `{"agent":"explorer","prompt":"branch A"}`}},
			{Kind: llm.EventToolCall, ToolCall: llm.ToolCall{ID: "p2", Name: "delegate_subagent", Input: `{"agent":"coder","prompt":"branch B"}`}},
			{Kind: llm.EventUsage, Usage: llm.Usage{InputTokens: 50, OutputTokens: 10, CostMicroUSD: 2}},
			{Kind: llm.EventDone, FinishReason: "tool_calls"},
		},
		answer("parallel result 1"),
		answer("parallel result 2"),
		answer("orchestrator merged both"),
	)
	var fanoutCalls sync.Map
	rPar.tools.tools["delegate_subagent"] = &fakeTool{
		risk:     secdomain.RiskReadOnly,
		optional: true,
		runFn: func(ctx context.Context, env toolsdomain.Env, call toolsdomain.Call, _ toolsdomain.Grant) (toolsdomain.Result, error) {
			var in struct {
				Agent  string `json:"agent"`
				Prompt string `json:"prompt"`
			}
			_ = json.Unmarshal(call.Input, &in)
			out, err := rPar.rt.DelegateSubagent(ctx, toolsports.SubagentRequest{
				ParentThreadID: env.ThreadID,
				Agent:          in.Agent,
				Prompt:         in.Prompt,
				BudgetTokens:   1000,
			})
			if err != nil {
				return toolsdomain.Result{}, err
			}
			fanoutCalls.Store(in.Agent, out.Model)
			return toolsdomain.Result{Text: out.Summary, Summary: out.AgentProfile, Tainted: out.Tainted}, nil
		},
	}
	fanParent, err := rPar.rt.Create(t.Context(), domain.CreateParams{Cwd: cwd, Mode: secdomain.ModeNormal, BudgetTokens: 10000})
	if err != nil {
		t.Fatalf("Create fanParent: %v", err)
	}
	if _, err := rPar.rt.Send(t.Context(), ports.SendParams{ThreadID: fanParent.ID, Text: "fan out two specialists"}); err != nil {
		t.Fatalf("Send fanParent: %v", err)
	}
	var end ports.TurnFinished
	for {
		ev := <-rPar.bus.ended
		if ev.ThreadID == fanParent.ID {
			end = ev
			break
		}
	}
	if end.StopReason != domain.StopEndTurn {
		t.Fatalf("fanout stop = %s", end.StopReason)
	}
	if m, ok := fanoutCalls.Load("explorer"); !ok || m != "ollama/qwen2.5:7b" {
		t.Fatalf("explorer fanout model = %v (ok=%v)", m, ok)
	}
	if m, ok := fanoutCalls.Load("coder"); !ok || m != "anthropic/claude-sonnet-4-6" {
		t.Fatalf("coder fanout model = %v (ok=%v)", m, ok)
	}
}

func TestSubagentCwdScopedToParentOrAttachedWorkspaceRoots_REQ_HRN_007(t *testing.T) {
	t.Parallel()
	parentDir := t.TempDir()
	attachedRepo := t.TempDir()
	outsideDir := t.TempDir()

	r := newRigWith(t, func(cfg *Config) {
		cfg.WorkspaceContext = fakeWorkspaceContextReader{
			items: []ports.WorkspaceContextItem{
				{ID: "wc_1", Kind: "folder", Path: attachedRepo, WriteApproved: true},
			},
		}
	}, answer("repo updated"))

	parent := r.thread(t, domain.CreateParams{
		Cwd:          parentDir,
		Workspace:    "w1",
		Mode:         secdomain.ModeAutoEdit,
		BudgetTokens: 10000,
	})

	// Delegating into an attached workspace root succeeds and runs with that exact Cwd.
	res, err := r.rt.DelegateSubagent(t.Context(), toolsports.SubagentRequest{
		ParentThreadID: parent.ID,
		Title:          "update attached repo",
		Prompt:         "check deps",
		Cwd:            attachedRepo,
		BudgetTokens:   2000,
	})
	if err != nil {
		t.Fatalf("DelegateSubagent with attached workspace root failed: %v", err)
	}
	child, err := r.store.Thread(t.Context(), res.ChildThreadID)
	if err != nil {
		t.Fatalf("load child thread: %v", err)
	}
	if child.Cwd != attachedRepo {
		t.Fatalf("child.Cwd = %q, want %q", child.Cwd, attachedRepo)
	}

	// Delegating to an unattached directory outside parent.Cwd MUST fail validation.
	if _, err := r.rt.DelegateSubagent(t.Context(), toolsports.SubagentRequest{
		ParentThreadID: parent.ID,
		Prompt:         "escape",
		Cwd:            outsideDir,
		BudgetTokens:   2000,
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for unattached cwd, got %v", err)
	}
}
