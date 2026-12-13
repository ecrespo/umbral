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

// TestThreadForkAfterCompactionCopiesOnlyCheckpointOnwardAndPreservesTaintAndMetadata_REQ_HRN_008
// verifies that full-thread fork (Step == 0) after compaction starts cleanly from the latest
// RoleSystemNote checkpoint, preserves pre-checkpoint taint, copies ExecutionTarget/AgentProfile,
// avoids nested "fork: fork: " titles, and starts with a fresh zero TokensUsed budget.
func TestThreadForkAfterCompactionCopiesOnlyCheckpointOnwardAndPreservesTaintAndMetadata_REQ_HRN_008(t *testing.T) {
	r := newRig(t, answer("COMPLETED: scanned books.\nKEY DATA: 923 PDFs.\nNEXT ACTION: move DuckDB PDF."))
	src := r.thread(t, domain.CreateParams{
		Title:           "fork: classify books",
		Mode:            secdomain.ModeAutoEdit,
		Model:           "gemini/gemini-3.5-flash",
		Cwd:             "/srv/books",
		BudgetTokens:    400_000,
		ExecutionTarget: "ssh:devbox",
	})
	// Seed pre-checkpoint tainted history + post-checkpoint message.
	r.store.mu.Lock()
	th := r.store.threads[src.ID]
	th.TokensUsed = 403_000
	th.AgentProfile = "researcher"
	r.store.threads[src.ID] = th
	r.store.messages = append(r.store.messages,
		domain.Message{ID: "msg_u1", ThreadID: src.ID, TurnID: "trn_1", Role: domain.RoleUser, Content: "scan books", Tainted: true},
		domain.Message{ID: "msg_a1", ThreadID: src.ID, TurnID: "trn_1", Role: domain.RoleAssistant, Content: "scanning..."},
		domain.Message{ID: "msg_cp", ThreadID: src.ID, TurnID: "trn_1", Role: domain.RoleSystemNote, Content: "COMPLETED: scanned.\nNEXT ACTION: move file."},
		domain.Message{ID: "msg_u2", ThreadID: src.ID, TurnID: "trn_2", Role: domain.RoleUser, Content: "continue"},
	)
	r.store.mu.Unlock()

	forked, err := r.rt.Fork(t.Context(), ports.ForkParams{ThreadID: src.ID})
	if err != nil {
		t.Fatalf("Fork: %v", err)
	}
	if forked.TokensUsed != 0 || forked.BudgetTokens != 400_000 {
		t.Fatalf("expected fresh 0/400k budget, got %d/%d", forked.TokensUsed, forked.BudgetTokens)
	}
	if forked.Title != "fork: classify books" {
		t.Fatalf("expected deduplicated fork title %q, got %q", "fork: classify books", forked.Title)
	}
	if forked.ExecutionTarget != "ssh:devbox" || forked.AgentProfile != "researcher" {
		t.Fatalf("expected preserved ExecutionTarget/AgentProfile, got target=%q profile=%q", forked.ExecutionTarget, forked.AgentProfile)
	}
	msgs, _ := r.rt.Messages(t.Context(), forked.ID)
	if len(msgs) != 2 || msgs[0].Role != domain.RoleSystemNote || msgs[1].Content != "continue" {
		t.Fatalf("expected only [checkpoint, post-checkpoint user] copied, got %+v", msgs)
	}
	if !msgs[0].Tainted {
		t.Fatal("expected pre-checkpoint taint carried onto copied RoleSystemNote checkpoint")
	}
	tr := &turnRun{r: r.rt, thread: forked}
	if err := tr.loadHistory(t.Context()); err != nil || !tr.tainted || tr.summary == "" {
		t.Fatalf("expected loadHistory to restore summary and tainted=true, got summary=%q tainted=%v err=%v", tr.summary, tr.tainted, err)
	}
}
