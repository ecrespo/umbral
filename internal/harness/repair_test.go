package harness_test

import (
	"testing"

	"github.com/ecrespo/umbral/internal/harness"
	"github.com/ecrespo/umbral/internal/harness/domain"
)

func TestToolRepairSlidingWindowRecoversWithoutPrematureAbort_REQ_HRN_003(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	mw := harness.NewToolRepairMiddleware(2, 4)
	tc := &domain.TurnContext{ThreadID: "thr_1", TurnID: "trn_rep"}
	if err := mw.BeforeTurn(ctx, tc); err != nil {
		t.Fatal(err)
	}

	// 1. Two consecutive invalid calls are repaired (not aborted).
	for i := 1; i <= 2; i++ {
		ev := &domain.ToolEvent{Turn: tc, Tool: "edit_file", InvalidArgs: true, Error: "missing path"}
		if err := mw.AfterTool(ctx, ev); err != nil {
			t.Fatal(err)
		}
		if ev.AbortStopReason != "" || ev.InjectedDirective == "" {
			t.Fatalf("attempt %d should inject repair directive without aborting: %+v", i, ev)
		}
	}

	// 2. A valid call succeeds -> resets consecutive counter!
	okEv := &domain.ToolEvent{Turn: tc, Tool: "run_command", Status: "ok"}
	if err := mw.AfterTool(ctx, okEv); err != nil {
		t.Fatal(err)
	}

	// 3. Another two invalid calls later in the turn still recover because consecutive reset!
	for i := 3; i <= 4; i++ {
		ev := &domain.ToolEvent{Turn: tc, Tool: "edit_file", InvalidArgs: true, Error: "bad json"}
		if err := mw.AfterTool(ctx, ev); err != nil {
			t.Fatal(err)
		}
		if ev.AbortStopReason != "" {
			t.Fatalf("attempt %d (total=%d/4) should still recover after consecutive reset", i, i)
		}
	}

	// 4. 5th invalid call exceeds per-turn budget (4) -> aborts with tool_error.
	fifth := &domain.ToolEvent{Turn: tc, Tool: "edit_file", InvalidArgs: true, Error: "bad json"}
	if err := mw.AfterTool(ctx, fifth); err != nil {
		t.Fatal(err)
	}
	if fifth.AbortStopReason != "tool_error" {
		t.Fatalf("5th invalid call must abort with tool_error, got %q", fifth.AbortStopReason)
	}
}
