package harness_test

import (
	"os"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/harness"
	"github.com/ecrespo/umbral/internal/harness/domain"
)

func TestOffloadMiddlewarePersistsArtifactAndShrinksOutput_REQ_HRN_004(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	offStore := harness.NewFileOffloadStore(t.TempDir())
	offMW := harness.NewOffloadMiddleware(offStore, 1024)
	huge := strings.Repeat("line-of-output\n", 200)
	ev := &domain.ToolEvent{
		Turn:       &domain.TurnContext{ThreadID: "thr_off", TurnID: "trn_off"},
		CallID:     "tc_huge",
		Tool:       "run_command",
		ResultText: huge,
	}
	if err := offMW.AfterTool(ctx, ev); err != nil {
		t.Fatalf("OffloadMiddleware.AfterTool: %v", err)
	}
	if ev.OffloadRef == "" || !strings.Contains(ev.ResultText, ev.OffloadRef) || len(ev.ResultText) >= len(huge) {
		t.Fatalf("expected offloaded ref and shrunk preview, got ref=%q len=%d", ev.OffloadRef, len(ev.ResultText))
	}
	raw, err := os.ReadFile(ev.OffloadRef)
	if err != nil || string(raw) != huge {
		t.Fatalf("offloaded file content mismatch: err=%v len=%d", err, len(raw))
	}
}
