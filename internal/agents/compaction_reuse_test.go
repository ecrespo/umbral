package agents

import (
	"context"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
	ctxdomain "github.com/ecrespo/umbral/internal/context/domain"
	harnessdomain "github.com/ecrespo/umbral/internal/harness/domain"
	llm "github.com/ecrespo/umbral/internal/llmgw/domain"
)

func TestOffloadAndCacheSafeCompactionReuseCheckpoints_REQ_HRN_004(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	// 1. CompactCacheSafe preserves req.System byte-for-byte and micro-prunes stale tool outputs.
	origSys := "STATIC SYSTEM PROMPT FOR KV CACHE"
	staleMsgs := []llm.Message{
		{Role: llm.RoleUser, Text: "step 1"},
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "c1", Name: "read_file", Input: `{"path":"a"}`}}},
		{Role: llm.RoleTool, ToolCallID: "c1", ToolName: "read_file", Text: strings.Repeat("Z", 12000)},
		{Role: llm.RoleAssistant, Text: "read a"},
		{Role: llm.RoleUser, Text: "step 2"},
		{Role: llm.RoleAssistant, Text: "ok 2"},
		{Role: llm.RoleUser, Text: "step 3"},
		{Role: llm.RoleAssistant, Text: "ok 3"},
		{Role: llm.RoleUser, Text: "step 4"},
	}
	summarized := 0
	out, compacted, err := ctxdomain.CompactCacheSafe(ctx, llm.Request{System: origSys, Messages: staleMsgs}, "", ctxdomain.Budget{Window: 2500, Reserve: 200}, func(_ context.Context, _ string) (string, error) {
		summarized++
		return "summary checkpoint", nil
	})
	if err != nil {
		t.Fatalf("CompactCacheSafe: %v", err)
	}
	if compacted == nil || summarized != 0 {
		t.Fatalf("expected micro-pruning alone to fit without LLM summarize call; compacted=%+v summarized=%d", compacted, summarized)
	}
	if out.System != origSys {
		t.Fatalf("req.System mutated: got %q, want %q", out.System, origSys)
	}

	// 2. Multi-turn checkpoint reuse: a persisted RoleSystemNote checkpoint prevents re-compacting
	// pre-checkpoint messages on the next turn, and keeps req.System immutable.
	r := newRig(t, answer("turn 2 ok"))
	r.rt.cfg.HarnessProfile = harnessdomain.DefaultProfile()
	r.models.window = 2000
	th := r.thread(t, domain.CreateParams{})
	for range 12 {
		r.store.messages = append(r.store.messages,
			domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: "trn_old", Role: domain.RoleUser, Content: strings.Repeat("q", 500)},
			domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: "trn_old", Role: domain.RoleAssistant, Content: strings.Repeat("a", 500)},
		)
	}
	r.store.messages = append(r.store.messages, domain.Message{
		ID: newID("msg"), ThreadID: th.ID, TurnID: "trn_old", Role: domain.RoleSystemNote,
		Content: "checkpoint summary from turn 1",
	})

	_, end := r.send(t, th.ID, "continue from checkpoint", "")
	if end.StopReason != domain.StopEndTurn {
		t.Fatalf("stop = %s, want end_turn", end.StopReason)
	}
	reqs := r.models.requests()
	if len(reqs) != 1 {
		t.Fatalf("expected 1 model call (checkpoint reused, zero re-summarization), got %d", len(reqs))
	}
	if strings.Contains(reqs[0].Request.System, "checkpoint summary from turn 1") {
		t.Fatalf("checkpoint mutated req.System instead of staying cache-safe in messages: %s", reqs[0].Request.System)
	}
	if len(reqs[0].Request.Messages) == 0 || !strings.Contains(reqs[0].Request.Messages[0].Text, "checkpoint summary from turn 1") {
		t.Fatalf("expected checkpoint message at Messages[0], got %+v", reqs[0].Request.Messages)
	}
}

func TestSmartCompactionFiresOnLargeAndUnknownModelWindows_REQ_CTX_004(t *testing.T) {
	t.Parallel()

	// Formula unit checks: large 1M model window and unknown (0) window are both bounded.
	if got := effectiveCompactionWindow(1_048_576, 0, 400_000); got != 64_000 {
		t.Fatalf("1M window / 400k budget: got %d, want 64000", got)
	}
	if got := effectiveCompactionWindow(0, 0, 400_000); got != 64_000 {
		t.Fatalf("unknown window / 400k budget: got %d, want 64000", got)
	}
	if got := effectiveCompactionWindow(1_048_576, 0, 180_000); got != 30_000 {
		t.Fatalf("1M window / 180k budget: got %d, want 30000", got)
	}
	if got := effectiveCompactionWindow(1_048_576, 20_000, 400_000); got != 20_000 {
		t.Fatalf("explicit compact threshold: got %d, want 20000", got)
	}
	if got := effectiveCompactionWindow(2_000, 0, 400_000); got != 2_000 {
		t.Fatalf("small native window stays native: got %d, want 2000", got)
	}

	// End-to-end: a 1M-window model with CompactThresholdTokens=8000 compacts a 30k-byte history
	// instead of letting it blow past the thread's token budget.
	r := newRig(t, answer("proactive summary"), answer("done"))
	r.rt.cfg.HarnessProfile = harnessdomain.DefaultProfile()
	r.rt.cfg.CompactThresholdTokens = 8_000
	r.models.window = 1_048_576
	th := r.thread(t, domain.CreateParams{})
	for range 16 {
		r.store.messages = append(r.store.messages,
			domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: "trn_prev", Role: domain.RoleUser, Content: strings.Repeat("u", 1200)},
			domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: "trn_prev", Role: domain.RoleAssistant, Content: strings.Repeat("a", 1200)},
		)
	}
	_, end := r.send(t, th.ID, "next step", "")
	if end.StopReason != domain.StopEndTurn {
		t.Fatalf("stop = %s, want end_turn", end.StopReason)
	}
	reqs := r.models.requests()
	if len(reqs) != 2 {
		t.Fatalf("expected summarizer + main call on 1M window, got %d calls", len(reqs))
	}
	if !strings.Contains(reqs[1].Request.Messages[0].Text, "proactive summary") {
		t.Fatalf("expected cache-safe summary checkpoint at Messages[0], got %+v", reqs[1].Request.Messages[0])
	}
}

func TestSummarizerFallsBackToThreadModelWhenFastUnavailable_REQ_CTX_004(t *testing.T) {
	t.Parallel()

	r := newRig(t, answer("fallback summary"), answer("continued"))
	r.rt.cfg.HarnessProfile = harnessdomain.DefaultProfile()
	r.models.window = 2000
	r.models.fastUnavailable = true
	th := r.thread(t, domain.CreateParams{Model: "gemini/gemini-3.1-flash-lite"})
	for range 12 {
		r.store.messages = append(r.store.messages,
			domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: "trn_old", Role: domain.RoleUser, Content: strings.Repeat("q", 400)},
			domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: "trn_old", Role: domain.RoleAssistant, Content: strings.Repeat("a", 400)},
		)
	}
	_, end := r.send(t, th.ID, "finish up", "")
	if end.StopReason != domain.StopEndTurn {
		t.Fatalf("stop = %s, want end_turn", end.StopReason)
	}
	reqs := r.models.requests()
	if len(reqs) != 2 {
		t.Fatalf("expected 2 calls (fallback summarize + main), got %d", len(reqs))
	}
	if reqs[0].Model != "gemini/gemini-3.1-flash-lite" {
		t.Fatalf("expected summarizer fallback to thread model, got class=%q model=%q", reqs[0].Class, reqs[0].Model)
	}
}

func TestDynamicCompactionTightensUnderBudgetPressureAndProviderTokens_REQ_CTX_004(t *testing.T) {
	t.Parallel()

	// 1. At start of a 400k budget (0 spent), dynamic window matches baseline 64k.
	if got := dynamicCompactionWindow(64_000, 0, 400_000, 0, 0, 0); got != 64_000 {
		t.Fatalf("0 spent: got %d, want 64000", got)
	}
	// 2. When 280k of 400k is spent (120k remaining), dynamic window tightens to remaining/5 = 24k
	// so multi-step tool loops compact dynamically instead of burning out the remaining budget.
	if got := dynamicCompactionWindow(64_000, 0, 400_000, 280_000, 0, 0); got != 24_000 {
		t.Fatalf("280k/400k spent: got %d, want 24000", got)
	}
	// 3. Tightening floors at minDynamicCompactionWindow (12k) so small prompts are never crushed.
	if got := dynamicCompactionWindow(64_000, 0, 400_000, 380_000, 0, 0); got != 12_000 {
		t.Fatalf("380k/400k spent floor: got %d, want 12000", got)
	}
	// 4. Explicit user CompactThresholdTokens is respected (budget pressure does not override it).
	if got := dynamicCompactionWindow(48_000, 48_000, 400_000, 280_000, 0, 0); got != 48_000 {
		t.Fatalf("explicit threshold: got %d, want 48000", got)
	}
	// 5. When the real provider reports more input tokens than our bytes/3 estimate, dynamic window
	// subtracts the calibration gap so compaction triggers based on real token usage.
	if got := dynamicCompactionWindow(64_000, 0, 400_000, 50_000, 20_000, 45_000); got != 39_000 {
		t.Fatalf("provider token calibration (+25k gap): got %d, want 39000", got)
	}
	// 6. Small native windows stay native (not lifted to 12k).
	if got := dynamicCompactionWindow(2_000, 0, 400_000, 350_000, 0, 0); got != 2_000 {
		t.Fatalf("small native window: got %d, want 2000", got)
	}

	// End-to-end: a 1M-window model with a 400k budget that already spent 300k tokens
	// dynamically compacts a ~22k-token history (below the static 55.8k available threshold!)
	// instead of sending it uncompacted and exhausting the remaining 100k budget.
	r := newRig(t, answer("dynamic budget summary"), answer("continued cleanly"))
	r.rt.cfg.HarnessProfile = harnessdomain.DefaultProfile()
	r.models.window = 1_048_576
	th := r.thread(t, domain.CreateParams{BudgetTokens: 400_000})
	// Simulate cumulative spend from earlier steps (300k of 400k used -> 100k remaining -> 20k dynamic window).
	r.store.mu.Lock()
	stored := r.store.threads[th.ID]
	stored.TokensUsed = 300_000
	r.store.threads[th.ID] = stored
	r.store.mu.Unlock()
	for range 20 {
		r.store.messages = append(r.store.messages,
			domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: "trn_prev", Role: domain.RoleUser, Content: strings.Repeat("u", 1600)},
			domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: "trn_prev", Role: domain.RoleAssistant, Content: strings.Repeat("a", 1600)},
		)
	}
	_, end := r.send(t, th.ID, "keep classifying remaining books", "")
	if end.StopReason != domain.StopEndTurn {
		t.Fatalf("stop = %s, want end_turn", end.StopReason)
	}
	reqs := r.models.requests()
	if len(reqs) != 2 {
		t.Fatalf("expected dynamic compaction + main call under budget pressure, got %d calls", len(reqs))
	}
	if !strings.Contains(reqs[1].Request.Messages[0].Text, "dynamic budget summary") {
		t.Fatalf("expected dynamic compaction checkpoint at Messages[0], got %+v", reqs[1].Request.Messages[0])
	}

	// Live per-step token counter: at least one ThreadUpdated event must publish cumulative
	// TokensUsed > 300_000 while the turn is running (before turn_finished).
	var sawLiveUsage bool
	for _, ev := range r.bus.events() {
		if tu, ok := ev.(ports.ThreadUpdated); ok && tu.Thread.ID == th.ID && tu.Thread.TokensUsed > 300_000 {
			sawLiveUsage = true
			break
		}
	}
	if !sawLiveUsage {
		t.Fatal("expected live ThreadUpdated with cumulative TokensUsed during turn")
	}

	// Verify minViableSoftWindow keeps tool-heavy requests compactable even when remaining budget is tight.
	heavyReq := llm.Request{
		System:   strings.Repeat("S", 24_000), // ~8k fixed tokens
		Messages: []llm.Message{{Role: llm.RoleUser, Text: strings.Repeat("U", 3_000)}},
	}
	if floor := minViableSoftWindow(heavyReq); floor < 16_000 {
		t.Fatalf("minViableSoftWindow(heavyReq) = %d, want >= 16000 so fixed+pin+summary fit", floor)
	}

	// Verify 70% budget checkpoint triggers automatically even when history size (~4k tokens) is
	// well below the static compaction window.
	r70 := newRig(t, answer("checkpoint at 70%"), answer("continued on slim context"))
	r70.rt.cfg.HarnessProfile = harnessdomain.DefaultProfile()
	r70.models.window = 1_048_576
	th70 := r70.thread(t, domain.CreateParams{BudgetTokens: 400_000})
	r70.store.mu.Lock()
	s70 := r70.store.threads[th70.ID]
	s70.TokensUsed = 285_000 // 71% of 400k
	r70.store.threads[th70.ID] = s70
	r70.store.mu.Unlock()
	for range 4 {
		r70.store.messages = append(r70.store.messages,
			domain.Message{ID: newID("msg"), ThreadID: th70.ID, TurnID: "trn_70", Role: domain.RoleUser, Content: strings.Repeat("q", 400)},
			domain.Message{ID: newID("msg"), ThreadID: th70.ID, TurnID: "trn_70", Role: domain.RoleAssistant, Content: strings.Repeat("a", 400)},
		)
	}
	_, end70 := r70.send(t, th70.ID, "finish moving pdfs", "")
	if end70.StopReason != domain.StopEndTurn {
		t.Fatalf("70%% checkpoint stop = %s, want end_turn", end70.StopReason)
	}
	reqs70 := r70.models.requests()
	if len(reqs70) != 2 || !strings.Contains(reqs70[1].Request.Messages[0].Text, "checkpoint at 70%") {
		t.Fatalf("expected 70%% checkpoint compaction + slim main call, got %d calls", len(reqs70))
	}

	// Verify keepRecentTurnSlice preserves the latest user request + latest assistant/tool pair
	// so mid-turn compaction does not trigger amnesia or restart step 1.
	midTurn := []llm.Message{
		{Role: llm.RoleUser, Text: "organize books"},
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "c1", Name: "run_command"}}},
		{Role: llm.RoleTool, ToolCallID: "c1", ToolName: "run_command", Text: "old output"},
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "c2", Name: "run_command"}}},
		{Role: llm.RoleTool, ToolCallID: "c2", ToolName: "run_command", Text: "latest inventory result"},
	}
	kept := keepRecentTurnSlice(midTurn)
	if len(kept) != 3 || kept[0].Text != "organize books" || kept[2].Text != "latest inventory result" {
		t.Fatalf("keepRecentTurnSlice = %+v, want [user, latest assistant, latest tool]", kept)
	}
}
