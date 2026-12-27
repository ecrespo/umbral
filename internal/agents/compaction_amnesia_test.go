package agents

import (
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/agents/domain"
	harnessdomain "github.com/ecrespo/umbral/internal/harness/domain"
	llm "github.com/ecrespo/umbral/internal/llmgw/domain"
)

// TestCompactionPreservesUserGoalWhenSummarizerDropsIt_REQ_CTX_004 verifies that compaction
// explicitly instructs the summarizer to preserve USER GOAL and defensively prepends the
// user's original goal when a weak summarizer returns a terse stub (preventing amnesia across
// compaction and /fork).
func TestCompactionPreservesUserGoalWhenSummarizerDropsIt_REQ_CTX_004(t *testing.T) {
	t.Parallel()

	if !strings.Contains(summaryPrompt, "USER GOAL:") {
		t.Fatalf("summaryPrompt must require a USER GOAL section:\n%s", summaryPrompt)
	}

	msgs := []llm.Message{
		{Role: llm.RoleUser, Text: "Analyze the vigia-eew repository: code architecture, git commits, and evolution."},
		{Role: llm.RoleAssistant, Text: "Scanning repo files..."},
	}
	stub := `[next_action: run "python3 scripts/check_packaging_assets.py"]`
	got := ensureSummaryPreservesGoal(stub, "", msgs)
	if !strings.Contains(got, "USER GOAL:") || !strings.Contains(got, "Analyze the vigia-eew repository") {
		t.Fatalf("ensureSummaryPreservesGoal dropped user goal: %q", got)
	}
	if !strings.Contains(got, stub) {
		t.Fatalf("ensureSummaryPreservesGoal dropped summarizer body: %q", got)
	}

	// If a prior summary already carried USER GOAL and current messages only have a short follow-up,
	// carry forward the original USER GOAL line instead of losing it.
	prev := "USER GOAL: Analyze vigia-eew architecture and commits.\nCOMPLETED: read README."
	got2 := ensureSummaryPreservesGoal("COMPLETED: checked scripts.", prev, []llm.Message{
		{Role: llm.RoleUser, Text: "continue"},
	})
	if !strings.Contains(got2, "USER GOAL: Analyze vigia-eew architecture and commits.") {
		t.Fatalf("expected prior USER GOAL carried forward, got: %q", got2)
	}

	// Verify summarizeTranscript does NOT set req.Reasoning so adapters without explicit
	// reasoning-level support (e.g. google) never reject compaction requests.
	rSum := newRig(t, answer("USER GOAL: test\nCOMPLETED: ok"))
	thSum := rSum.thread(t, domain.CreateParams{})
	if _, _, err := rSum.rt.summarizeTranscript(t.Context(), thSum, "trn_s", summaryPrompt, "transcript", nil); err != nil {
		t.Fatalf("summarizeTranscript: %v", err)
	}
	if sumReqs := rSum.models.requests(); len(sumReqs) != 1 || sumReqs[0].Request.Reasoning != "" {
		t.Fatalf("summarizeTranscript set Reasoning=%q, want empty string", sumReqs[0].Request.Reasoning)
	}
}

// TestSeventyPercentCheckpointSkipsTinyPostSummaryHistory_REQ_CTX_004 verifies that after a
// compaction summary already exists on a thread above 70% cumulative spend, a subsequent turn
// with a tiny post-checkpoint history (~1.3k tokens) does NOT re-compact and thrash memory.
func TestSeventyPercentCheckpointSkipsTinyPostSummaryHistory_REQ_CTX_004(t *testing.T) {
	t.Parallel()

	r := newRig(t, answer("main response directly"))
	r.rt.cfg.HarnessProfile = harnessdomain.DefaultProfile()
	r.models.window = 1_048_576
	th := r.thread(t, domain.CreateParams{BudgetTokens: 400_000})

	// Thread already spent 300k/400k (75%) and already has a recent persisted summary checkpoint,
	// plus only 4 tiny post-checkpoint messages (~300 tokens).
	r.store.mu.Lock()
	stored := r.store.threads[th.ID]
	stored.TokensUsed = 300_000
	r.store.threads[th.ID] = stored
	r.store.messages = append(r.store.messages,
		domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: "trn_old", Role: domain.RoleSystemNote, Content: "USER GOAL: audit vigia-eew\nCOMPLETED: read src/"},
		domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: "trn_old2", Role: domain.RoleUser, Content: "what branch are we on?"},
		domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: "trn_old2", Role: domain.RoleAssistant, Content: "develop"},
		domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: "trn_old3", Role: domain.RoleUser, Content: "any uncommitted changes?"},
		domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: "trn_old3", Role: domain.RoleAssistant, Content: "clean tree"},
	)
	r.store.mu.Unlock()

	_, end := r.send(t, th.ID, "now inspect the macOS packaging issue", "")
	if end.StopReason != domain.StopEndTurn {
		t.Fatalf("stop = %s, want end_turn", end.StopReason)
	}
	if reqs := r.models.requests(); len(reqs) != 1 {
		t.Fatalf("expected 1 direct model call without re-compacting tiny post-summary history, got %d calls", len(reqs))
	}
}

// TestNearBudgetTriggersToolFreeFinalWrapUpAnswer_REQ_AGT_008 verifies that when a multi-step
// tool turn crosses 85% of a real thread budget (>= 50k tokens) after completing a tool step,
// the next step runs tool-free so the user receives a complete final summary instead of a
// silent cutoff mid-tool-loop.
func TestNearBudgetTriggersToolFreeFinalWrapUpAnswer_REQ_AGT_008(t *testing.T) {
	t.Parallel()

	// Step 1 calls read_file and uses 175k input tokens out of 200k budget (87.5%).
	// Step 2 must run tool-free (Tools == nil) to synthesize a clear final answer.
	step1 := callTool("read_file", `{"path":"README.md"}`)
	step1[1].Usage.InputTokens = 175_000
	step1[1].Usage.OutputTokens = 500
	step2 := answer("Final synthesized analysis of vigia-eew before hitting budget.")

	r := newRig(t, step1, step2)
	r.models.window = 1_048_576
	th := r.thread(t, domain.CreateParams{BudgetTokens: 200_000})

	_, end := r.send(t, th.ID, "analyze everything", "")
	if end.StopReason != domain.StopBudget {
		t.Fatalf("stop = %s, want budget", end.StopReason)
	}
	reqs := r.models.requests()
	if len(reqs) != 2 {
		t.Fatalf("expected 2 model calls (tool step + tool-free wrap-up), got %d", len(reqs))
	}
	if len(reqs[1].Request.Tools) != 0 {
		t.Fatalf("budget wrap-up step still exposed %d tools, want 0", len(reqs[1].Request.Tools))
	}
	if !strings.Contains(reqs[1].Request.System, "Budget Limit") {
		t.Fatalf("budget wrap-up step missing budget wrap-up instruction in system prompt")
	}
	if n := len(reqs[1].Request.Messages); n == 0 || reqs[1].Request.Messages[n-1].Role != llm.RoleUser ||
		!strings.Contains(reqs[1].Request.Messages[n-1].Text, "Budget Limit") {
		t.Fatalf("budget wrap-up step must end with a transient RoleUser wrap-up nudge, got: %+v", reqs[1].Request.Messages)
	}

	// Verify the final synthesized assistant answer was persisted to the thread.
	r.store.mu.Lock()
	var sawFinal bool
	for _, m := range r.store.messages {
		if m.ThreadID == th.ID && m.Role == domain.RoleAssistant && strings.Contains(m.Content, "Final synthesized analysis") {
			sawFinal = true
		}
	}
	r.store.mu.Unlock()
	if !sawFinal {
		t.Fatal("expected final wrap-up assistant answer to be persisted before stopping on budget")
	}
}
