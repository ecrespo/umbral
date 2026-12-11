package fyneapp_test

import (
	"encoding/json"
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
)

func TestDesktopScrollbackSearchBlockJumpAndProgressBar_REQ_DSK_013(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	w := a.NewWindow("Umbral")

	br := newFakeBridge()
	br.handlers["block.search"] = func(_ json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"items":[{"block_id":"blk_fail","command":"go test ./...","snippet":"FAIL internal/api"}]}`), nil
	}
	br.handlers["block.list"] = func(_ json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"items":[{"id":"blk_fail","command":"go test ./...","state":"finished","exit_code":1},{"id":"blk_ok","command":"git status","state":"finished","exit_code":0}]}`), nil
	}

	var sentBlockID, sentCmd string
	bar := fyneapp.NewTerminalSearchBar(
		br,
		fyneapp.NewStatusBar("test"),
		func() string { return "ses_1" },
		func() string { return "line 1 ok\nFAIL internal/api\nline 3" },
		func(blockID, cmd string) {
			sentBlockID = blockID
			sentCmd = cmd
		},
	)
	bar.SetWindow(w)

	// 1. Scrollback search finds both visible screen and block.search matches and navigates next/prev.
	bar.OpenSearch()
	if !bar.Visible() {
		t.Fatal("expected search bar to be visible")
	}
	matches := bar.Search("FAIL")
	if len(matches) != 2 {
		t.Fatalf("matches = %+v, want 2 (screen + block.search)", matches)
	}
	bar.Next()
	if bar.CurrentMatchIndex() != 1 {
		t.Fatalf("match index = %d, want 1", bar.CurrentMatchIndex())
	}
	if bar.SelectedBlockID() != "blk_fail" {
		t.Fatalf("selected block from match = %q, want blk_fail", bar.SelectedBlockID())
	}
	bar.Prev()
	if bar.CurrentMatchIndex() != 0 {
		t.Fatalf("match index after Prev = %d, want 0", bar.CurrentMatchIndex())
	}

	// 2. OSC 133 JumpBlock navigates between recorded blocks and sends @block:<id> to agent.
	b1 := bar.JumpBlock(-1)
	if b1 == nil || b1.ID != "blk_fail" {
		t.Fatalf("first JumpBlock = %+v, want blk_fail", b1)
	}
	b2 := bar.JumpBlock(-1)
	if b2 == nil || b2.ID != "blk_ok" {
		t.Fatalf("second JumpBlock(-1) = %+v, want blk_ok", b2)
	}
	b3 := bar.JumpBlock(+1)
	if b3 == nil || b3.ID != "blk_fail" {
		t.Fatalf("JumpBlock(+1) = %+v, want blk_fail", b3)
	}
	if !bar.SendSelectedBlockToAgent() {
		t.Fatal("SendSelectedBlockToAgent returned false")
	}
	if sentBlockID != "blk_fail" || !strings.Contains(sentCmd, "go test") {
		t.Fatalf("sent = (%q, %q), want (blk_fail, go test ./...)", sentBlockID, sentCmd)
	}

	// 3. OSC 9;4 progress bar badge formatting.
	pct := 64
	if got := fyneapp.FormatPaneProgressBadge("normal", &pct); got != "64%" {
		t.Fatalf("progress badge = %q, want 64%%", got)
	}
	if got := fyneapp.FormatPaneProgressBadge("indeterminate", nil); got != "⏳" {
		t.Fatalf("indeterminate badge = %q, want ⏳", got)
	}
	if got := fyneapp.FormatPaneProgressBadge("error", &pct); got != "!64%" {
		t.Fatalf("error badge = %q, want !64%%", got)
	}
	if got := fyneapp.FormatPaneProgressBadge("none", nil); got != "" {
		t.Fatalf("none badge = %q, want empty", got)
	}
}
