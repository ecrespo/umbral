package harness_test

import (
	"testing"

	"github.com/ecrespo/umbral/internal/harness"
	"github.com/ecrespo/umbral/internal/harness/domain"
)

func TestDoomLoopMiddlewareNudgesThenBreaksOscillation_REQ_HRN_002(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	mw := harness.NewDoomLoopMiddleware(3, 8)
	tc := &domain.TurnContext{ThreadID: "thr_1", TurnID: "trn_doom"}
	if err := mw.BeforeTurn(ctx, tc); err != nil {
		t.Fatal(err)
	}

	// Simulate US-003 run 9 oscillation: read_file / edit_file repeating on sum.go.
	var nudged, aborted bool
	for i := 1; i <= 10; i++ {
		tool := "read_file"
		if i%2 == 0 {
			tool = "edit_file"
		}
		ev := &domain.ToolEvent{
			Turn:      tc,
			StepIndex: i,
			CallID:    "tc",
			Tool:      tool,
			ArgsJSON:  `{"path": "sum.go"}`,
			Status:    "ok",
		}
		if err := mw.AfterTool(ctx, ev); err != nil {
			t.Fatal(err)
		}
		if ev.InjectedDirective != "" {
			nudged = true
		}
		if ev.AbortStopReason == domain.StopDoomLoop {
			aborted = true
			break
		}
	}
	if !nudged {
		t.Fatal("expected DoomLoopMiddleware to inject a corrective nudge before aborting")
	}
	if !aborted {
		t.Fatal("expected DoomLoopMiddleware to abort with stop_reason=doom_loop when oscillation persists")
	}
}
