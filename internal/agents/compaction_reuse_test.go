package agents

import (
	"context"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/agents/domain"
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
