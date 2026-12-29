package agents

import (
	"strings"
	"testing"
	"time"

	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
)

// TestAutoContinueForksWithMemoryHandoffAndGuardrails_REQ_HRN_009 verifies DD-046:
//  1. When auto_continue=true and a top-level native thread ends with StopBudget while work
//     remains, the daemon persists a structured RoleSystemNote handoff checkpoint, forks a
//     child thread (propagating plan, mode, model, and taint), emits ThreadAutoContinued, and
//     automatically launches and completes the continuation turn.
//  2. Respects auto_continue_max_hops strictly (never forks past max_hops).
//  3. Respects cumulative ancestor-chain max_cost_usd_per_thread (never forks past USD cap).
//  4. Short-circuits when wrap-up emits [TASK_COMPLETE].
//  5. Live SetLiveAgentSettings updates default_budget_tokens immediately for new threads.
func TestAutoContinueForksWithMemoryHandoffAndGuardrails_REQ_HRN_009(t *testing.T) {
	t.Parallel()

	// Step 1 on parent: calls read_file, burns 90k/100k budget (90% -> triggers budget wrap-up).
	step1 := callTool("read_file", `{"path":"README.md"}`)
	step1[1].Usage.InputTokens = 89_500
	step1[1].Usage.OutputTokens = 500
	// Step 2 on parent: tool-free budget wrap-up handoff summary.
	step2 := answer("COMPLETED: read README.md\nNEXT ACTION: update CHANGELOG and run pytest")
	// Step 3 on auto-forked child: completes the task cleanly.
	step3 := answer("Updated CHANGELOG and verified pytest green. All done!")

	r := newRig(t, step1, step2, step3)
	r.models.window = 1_048_576
	r.rt.SetLiveAgentSettings(100_000, 0, "", "", true, 2)

	// Verify live default_budget_tokens applied without restart.
	parent := r.thread(t, domain.CreateParams{})
	if parent.BudgetTokens != 100_000 {
		t.Fatalf("live default budget = %d, want 100000", parent.BudgetTokens)
	}
	if err := r.rt.cfg.Store.SetPlan(t.Context(), parent.ID, []domain.PlanStep{
		{ID: "1", Title: "Read README", Status: "done"},
		{ID: "2", Title: "Update CHANGELOG", Status: "in_progress"},
	}, r.rt.now()); err != nil {
		t.Fatal(err)
	}

	_, endParent := r.send(t, parent.ID, "update changelog and release framedown", "")
	if endParent.StopReason != domain.StopBudget {
		t.Fatalf("parent stop = %s, want budget", endParent.StopReason)
	}

	// Wait for ThreadAutoContinued event and child turn completion.
	var acEv *ports.ThreadAutoContinued
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		for _, ev := range r.bus.events() {
			if c, ok := ev.(ports.ThreadAutoContinued); ok && c.ParentThreadID == parent.ID {
				cp := c
				acEv = &cp
				break
			}
		}
		if acEv != nil {
			// Also wait until child's TurnFinished arrives.
			var childDone bool
			for _, ev := range r.bus.events() {
				if tf, ok := ev.(ports.TurnFinished); ok && tf.ThreadID == acEv.ChildThreadID {
					childDone = true
					break
				}
			}
			if childDone {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	if acEv == nil {
		t.Fatal("expected ThreadAutoContinued event after StopBudget with pending work")
	}
	if acEv.Hop != 1 || acEv.MaxHops != 2 || acEv.RootThreadID != parent.ID || acEv.Reason != string(domain.StopBudget) {
		t.Fatalf("unexpected ThreadAutoContinued payload: %+v", acEv)
	}

	// Verify child received the structured handoff checkpoint + original USER GOAL + plan.
	childMsgs, err := r.rt.Messages(t.Context(), acEv.ChildThreadID)
	if err != nil {
		t.Fatal(err)
	}
	var sawCheckpoint, sawFinal bool
	for _, m := range childMsgs {
		if m.Role == domain.RoleSystemNote &&
			strings.Contains(m.Content, "USER GOAL:") &&
			strings.Contains(m.Content, "update changelog and release framedown") &&
			strings.Contains(m.Content, "update CHANGELOG and run pytest") {
			sawCheckpoint = true
		}
		if m.Role == domain.RoleAssistant && strings.Contains(m.Content, "Updated CHANGELOG and verified pytest green") {
			sawFinal = true
		}
	}
	if !sawCheckpoint {
		t.Fatalf("child missing structured memory-handoff checkpoint: %+v", childMsgs)
	}
	if !sawFinal {
		t.Fatalf("child did not complete continuation turn: %+v", childMsgs)
	}
	childPlan, err := r.rt.Plan(t.Context(), acEv.ChildThreadID)
	if err != nil || len(childPlan) != 2 {
		t.Fatalf("child plan not inherited: %+v, err=%v", childPlan, err)
	}

	// Guardrail A: [TASK_COMPLETE] short-circuits auto-continue (no child spawned).
	tcStep1 := callTool("read_file", `{"path":"README.md"}`)
	tcStep1[1].Usage.InputTokens = 89_500
	tcStep1[1].Usage.OutputTokens = 500
	tcStep2 := answer("Everything requested is finished. [TASK_COMPLETE]")
	rTC := newRig(t, tcStep1, tcStep2)
	rTC.models.window = 1_048_576
	rTC.rt.SetLiveAgentSettings(100_000, 0, "", "", true, 3)
	pTC := rTC.thread(t, domain.CreateParams{})
	_, _ = rTC.send(t, pTC.ID, "quick check", "")
	rTC.rt.Close()
	for _, ev := range rTC.bus.events() {
		if _, ok := ev.(ports.ThreadAutoContinued); ok {
			t.Fatal("auto_continue must not fork when wrap-up signals [TASK_COMPLETE]")
		}
	}

	// Guardrail B: cumulative ancestor-chain USD cost cap prevents runaway auto-forks.
	costStep1 := callTool("read_file", `{"path":"README.md"}`)
	costStep1[1].Usage.InputTokens = 89_500
	costStep1[1].Usage.OutputTokens = 500
	costStep1[1].Usage.CostMicroUSD = 2_000_000 // $2.00 >= $1.50 cap
	costStep2 := answer("Need more steps")
	rCost := newRig(t, costStep1, costStep2)
	rCost.models.window = 1_048_576
	rCost.rt.cfg.MaxCostMicroUSD = func() int64 { return 1_500_000 }
	rCost.rt.SetLiveAgentSettings(100_000, 0, "", "", true, 3)
	pCost := rCost.thread(t, domain.CreateParams{})
	_, _ = rCost.send(t, pCost.ID, "expensive task", "")
	rCost.rt.Close()
	for _, ev := range rCost.bus.events() {
		if _, ok := ev.(ports.ThreadAutoContinued); ok {
			t.Fatal("auto_continue must not fork when cumulative chain cost exceeds max_cost_usd_per_thread")
		}
	}
}

func TestLiveUsageVisibleInWithStallWhileTurnRunning_REQ_TUI_014(t *testing.T) {
	t.Parallel()

	r := newRig(t)
	th := r.thread(t, domain.CreateParams{})
	r.rt.mu.Lock()
	r.rt.turns[th.ID] = &turn{id: "trn_live"}
	r.rt.mu.Unlock()
	r.rt.setLiveUsage(th.ID, domain.Usage{InTokens: 12_000, OutTokens: 3_500, CostMicroUSD: 420})

	running := r.rt.withStall(domain.Thread{ID: th.ID, State: domain.StateRunning, TokensUsed: 1_000, CostMicroUSD: 10})
	if running.TokensUsed != 16_500 || running.CostMicroUSD != 430 {
		t.Fatalf("running withStall = (%d tok, %d uUSD), want (16500, 430)", running.TokensUsed, running.CostMicroUSD)
	}
	idle := r.rt.withStall(domain.Thread{ID: th.ID, State: domain.StateIdle, TokensUsed: 16_500, CostMicroUSD: 430})
	if idle.TokensUsed != 16_500 || idle.CostMicroUSD != 430 {
		t.Fatalf("idle withStall must not double-count live usage: (%d tok, %d uUSD)", idle.TokensUsed, idle.CostMicroUSD)
	}
}

func TestAutoContinueResetsHopCountAfterHumanPrompt_REQ_HRN_009(t *testing.T) {
	t.Parallel()

	r := newRig(t)
	root := r.thread(t, domain.CreateParams{Title: "Main task"})
	hop1, err := r.rt.Fork(t.Context(), ports.ForkParams{ThreadID: root.ID, Title: "auto (hop 1/1): Main task"})
	if err != nil {
		t.Fatalf("fork hop1: %v", err)
	}
	// First: if hop1's latest user message is an auto-continue prompt, hop count is 1 (at cap).
	_ = r.store.AppendMessage(t.Context(), domain.Message{
		ID: "msg_auto_1", ThreadID: hop1.ID, Role: domain.RoleUser,
		Content: autoContinuePromptPrefix + "hop 1/1 after budget). Continue.",
	})
	_, hopsBefore, _ := r.rt.autoContinueChain(t.Context(), hop1)
	if hopsBefore != 1 {
		t.Fatalf("expected consecutive auto hop count 1 before human prompt, got %d", hopsBefore)
	}

	// Second: when the user sends a fresh human prompt on hop1, consecutive hops reset to 0.
	_ = r.store.AppendMessage(t.Context(), domain.Message{
		ID: "msg_human_2", ThreadID: hop1.ID, Role: domain.RoleUser,
		Content: "Ahora revisa el CI y prepara el release v0.1.1",
	})
	_, hopsAfter, _ := r.rt.autoContinueChain(t.Context(), hop1)
	if hopsAfter != 0 {
		t.Fatalf("expected consecutive auto hop count to reset to 0 after human prompt, got %d", hopsAfter)
	}
}
