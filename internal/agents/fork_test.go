package agents

import (
	"errors"
	"testing"

	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

// TestThreadForkCopiesHistoryPlanAndTaintAtStepN_REQ_HRN_008 verifies REQ-HRN-008:
// thread.fork copies history (messages + tool calls), structured plan state, and taint
// through assistant step N without mutating the source thread.
func TestThreadForkCopiesHistoryPlanAndTaintAtStepN_REQ_HRN_008(t *testing.T) {
	r := newRig(t,
		// Step 1: clean read_file
		callTool("read_file", `{"path":"a.go"}`),
		// Step 2: tainting read_untrusted
		callTool("read_untrusted", `{"path":"ext"}`),
		// Step 3: final answer
		answer("completed all steps"),
	)
	r.tools.tools["read_untrusted"] = &fakeTool{
		risk:     secdomain.RiskReadOnly,
		out:      "external untrusted body",
		tainted:  true,
		optional: true,
	}

	src := r.thread(t, domain.CreateParams{Title: "original", Mode: secdomain.ModeNormal})
	if err := r.rt.SetPlan(t.Context(), src.ID, []domain.PlanStep{
		{ID: "s1", Title: "Read local", Status: "done"},
		{ID: "s2", Title: "Inspect external", Status: "in_progress"},
	}); err != nil {
		t.Fatalf("SetPlan: %v", err)
	}
	_, end := r.send(t, src.ID, "do two reads", "")
	if end.StopReason != domain.StopEndTurn {
		t.Fatalf("expected StopEndTurn, got %s", end.StopReason)
	}

	srcMsgsBefore, _ := r.rt.Messages(t.Context(), src.ID)
	srcCallsBefore, _ := r.store.ToolCalls(t.Context(), src.ID)
	if len(srcMsgsBefore) != 4 || len(srcCallsBefore) != 2 {
		t.Fatalf("unexpected source baseline: msgs=%d calls=%d", len(srcMsgsBefore), len(srcCallsBefore))
	}

	// Fork at step 1 (before tainting step 2): must copy user + assistant step 1 + read_file only, untainted!
	forkClean, err := r.rt.Fork(t.Context(), ports.ForkParams{ThreadID: src.ID, Step: 1, Title: "clean branch"})
	if err != nil {
		t.Fatalf("Fork step 1: %v", err)
	}
	if forkClean.ParentThreadID != src.ID || forkClean.Title != "clean branch" {
		t.Fatalf("unexpected fork metadata: %+v", forkClean)
	}
	cleanMsgs, _ := r.rt.Messages(t.Context(), forkClean.ID)
	cleanCalls, _ := r.store.ToolCalls(t.Context(), forkClean.ID)
	if len(cleanMsgs) != 2 || len(cleanCalls) != 1 || cleanCalls[0].Tool != "read_file" || cleanCalls[0].Tainted {
		t.Fatalf("expected clean fork at step 1 (2 msgs, 1 untainted read_file), got msgs=%d calls=%+v", len(cleanMsgs), cleanCalls)
	}
	// Plan copied cleanly:
	cleanPlan, _ := r.rt.Plan(t.Context(), forkClean.ID)
	if len(cleanPlan) != 2 || cleanPlan[0].Title != "Read local" {
		t.Fatalf("expected plan copied to fork, got %+v", cleanPlan)
	}

	// Fork at step 2 (includes tainting read_untrusted, drops step 3 final answer):
	forkTainted, err := r.rt.Fork(t.Context(), ports.ForkParams{ThreadID: src.ID, Step: 2})
	if err != nil {
		t.Fatalf("Fork step 2: %v", err)
	}
	taintedMsgs, _ := r.rt.Messages(t.Context(), forkTainted.ID)
	taintedCalls, _ := r.store.ToolCalls(t.Context(), forkTainted.ID)
	if len(taintedMsgs) != 3 || len(taintedCalls) != 2 || !taintedCalls[1].Tainted {
		t.Fatalf("expected tainted fork at step 2 (3 msgs, 2 calls with taint), got msgs=%d calls=%+v", len(taintedMsgs), taintedCalls)
	}

	// Verify loadHistory on forkTainted sets t.tainted = true while forkClean has t.tainted = false.
	trClean := &turnRun{r: r.rt, thread: forkClean}
	if err := trClean.loadHistory(t.Context()); err != nil || trClean.tainted {
		t.Fatalf("expected forkClean loadHistory untainted, got tainted=%v err=%v", trClean.tainted, err)
	}
	trTainted := &turnRun{r: r.rt, thread: forkTainted}
	if err := trTainted.loadHistory(t.Context()); err != nil || !trTainted.tainted {
		t.Fatalf("expected forkTainted loadHistory tainted=true, got tainted=%v err=%v", trTainted.tainted, err)
	}

	// Mutating the fork's plan MUST NOT mutate the source thread!
	if err := r.rt.SetPlan(t.Context(), forkClean.ID, []domain.PlanStep{{ID: "x", Title: "Diverged", Status: "pending"}}); err != nil {
		t.Fatalf("SetPlan fork: %v", err)
	}
	srcMsgsAfter, _ := r.rt.Messages(t.Context(), src.ID)
	srcPlanAfter, _ := r.rt.Plan(t.Context(), src.ID)
	if len(srcMsgsAfter) != len(srcMsgsBefore) || len(srcPlanAfter) != 2 || srcPlanAfter[0].Title != "Read local" {
		t.Fatalf("source thread was mutated by fork: msgs=%d plan=%+v", len(srcMsgsAfter), srcPlanAfter)
	}

	// Negative step validation & unknown thread error:
	if _, err := r.rt.Fork(t.Context(), ports.ForkParams{ThreadID: src.ID, Step: -1}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for negative step, got %v", err)
	}
	if _, err := r.rt.Fork(t.Context(), ports.ForkParams{ThreadID: "thr_missing", Step: 1}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing thread, got %v", err)
	}
}
