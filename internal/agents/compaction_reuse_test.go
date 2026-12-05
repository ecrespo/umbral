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
