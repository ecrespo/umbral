package agents

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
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
