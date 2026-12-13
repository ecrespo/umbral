package builtin_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	ctxdomain "github.com/ecrespo/umbral/internal/context/domain"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/tools/adapters/builtin"
	"github.com/ecrespo/umbral/internal/tools/adapters/registry"
	"github.com/ecrespo/umbral/internal/tools/domain"
	"github.com/ecrespo/umbral/internal/tools/ports"
)

type fakePaneReader struct {
	bound map[string]ports.BoundPaneSnapshot
}

func (f fakePaneReader) ReadBoundPane(_ context.Context, threadID, paneID string, maxBlocks int) (ports.BoundPaneSnapshot, error) {
	snap, ok := f.bound[threadID+"|"+paneID]
	if !ok {
		return ports.BoundPaneSnapshot{}, fmt.Errorf("%w: pane %q is not bound to thread %q", domain.ErrNotAuthorized, paneID, threadID)
	}
	if maxBlocks < len(snap.RecentBlocks) {
		snap.RecentBlocks = snap.RecentBlocks[:maxBlocks]
	}
	return snap, nil
}

func TestReadPaneToolConfinedToBoundPanesRedactedAndTainted_REQ_AGT_019(t *testing.T) {
	t.Parallel()

	exitZero := 0
	hugeScreen := strings.Repeat("A", 20<<10) + "\nTAIL_MARKER_123\nOPENAI_KEY=sk-proj-abcdefghijklmnopqrstuvwxyz1234567890\nCUSTOM_SECRET_TOKEN"
	hugeBlockOut := strings.Repeat("B", 6<<10) + "\nBLOCK_TAIL_999\nCUSTOM_SECRET_TOKEN"

	reader := fakePaneReader{
		bound: map[string]ports.BoundPaneSnapshot{
			"thr_1|w1:p1": {
				PaneID:     "w1:p1",
				TabID:      "w1:t1",
				Title:      "server logs",
				Cwd:        "/workspace/app",
				Role:       "primary",
				SessionID:  "ses_1",
				ScreenText: hugeScreen,
				RecentBlocks: []ports.PaneBlockSummary{
					{ID: "blk_1", Command: "make test TOKEN=CUSTOM_SECRET_TOKEN", ExitCode: &exitZero, Plain: hugeBlockOut},
				},
			},
		},
	}

	reg, err := registry.New(builtin.All(builtin.Config{
		Panes: reader,
		Fetch: builtin.FetchConfig{
			Redact: func(s string) string {
				return strings.ReplaceAll(s, "CUSTOM_SECRET_TOKEN", "[REDACTED]")
			},
		},
	})...)
	if err != nil {
		t.Fatalf("registry.New: %v", err)
	}

	env := domain.Env{ThreadID: "thr_1", Cwd: t.TempDir(), WriteRoot: t.TempDir()}

	// 1. Bound pane succeeds, truncates to 16 KiB / 4 KiB tails, scrubs secrets, and ALWAYS taints the turn.
	boundCall := domain.Call{Tool: "read_pane", Input: json.RawMessage(`{"pane_id":"w1:p1","recent_blocks":2}`)}
	act, err := reg.Action(env, boundCall)
	if err != nil {
		t.Fatalf("Action(bound): %v", err)
	}
	if act.Risk != secdomain.RiskReadOnly {
		t.Fatalf("risk = %q, want %q", act.Risk, secdomain.RiskReadOnly)
	}
	grant := domain.Grant{Action: act, Decision: secdomain.Decision{Verdict: secdomain.VerdictAllow}}

	res, err := reg.Invoke(context.Background(), env, boundCall, grant)
	if err != nil {
		t.Fatalf("Invoke(bound): %v", err)
	}
	if !res.Tainted {
		t.Fatal("read_pane result MUST set Tainted=true (REQ-AGT-019, REQ-SEC-034)")
	}
	if !strings.Contains(res.Text, "TAIL_MARKER_123") {
		t.Fatalf("expected screen tail marker in output:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "BLOCK_TAIL_999") {
		t.Fatalf("expected block tail marker in output:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "[truncated: showing tail of screen]") {
		t.Fatalf("expected screen truncation notice in output")
	}
	if !strings.Contains(res.Text, "[truncated: showing tail of block output]") {
		t.Fatalf("expected block truncation notice in output")
	}
	if strings.Contains(res.Text, "CUSTOM_SECRET_TOKEN") {
		t.Fatalf("custom secret leaked into read_pane output")
	}
	if strings.Contains(res.Text, "sk-proj-abcdefghijklmnopqrstuvwxyz1234567890") {
		t.Fatalf("API key secret leaked into read_pane output")
	}

	// 2. Unbound pane is refused with ErrNotAuthorized.
	unboundCall := domain.Call{Tool: "read_pane", Input: json.RawMessage(`{"pane_id":"w1:p99"}`)}
	act2, err := reg.Action(env, unboundCall)
	if err != nil {
		t.Fatalf("Action(unbound): %v", err)
	}
	grant2 := domain.Grant{Action: act2, Decision: secdomain.Decision{Verdict: secdomain.VerdictAllow}}
	if _, err := reg.Invoke(context.Background(), env, unboundCall, grant2); !errors.Is(err, domain.ErrNotAuthorized) {
		t.Fatalf("Invoke(unbound) err = %v, want ErrNotAuthorized", err)
	}

	// 3. System prompt renders <bound_terminals> manifest with escaped fields.
	prompt, err := ctxdomain.RenderSystem(ctxdomain.SystemInput{
		Cwd:  "/workspace/app",
		Mode: "normal",
		BoundTerminals: []ctxdomain.BoundTerminal{
			{PaneID: "w1:p1", TabID: "w1:t1", Title: "logs <script>", Cwd: "/workspace/app", Role: "primary"},
		},
	})
	if err != nil {
		t.Fatalf("RenderSystem: %v", err)
	}
	if !strings.Contains(prompt, "<bound_terminals>") || !strings.Contains(prompt, "read_pane") {
		t.Fatalf("expected <bound_terminals> section referencing read_pane in prompt:\n%s", prompt)
	}
	if strings.Contains(prompt, "<script>") || !strings.Contains(prompt, "&lt;script&gt;") {
		t.Fatalf("expected HTML/tag escaping in bound_terminals title:\n%s", prompt)
	}
}
