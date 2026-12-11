package fyneapp_test

import (
	"encoding/json"
	"testing"

	"fyne.io/fyne/v2/test"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	"github.com/ecrespo/umbral/internal/desktop"
)

func TestDesktopActivityModeUrgencyOrderingAndFocus_REQ_DSK_015(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	fb := newFakeBridge()
	fb.handlers["session.snapshot"] = func(_ json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{
			"seq": 1,
			"focused": {"workspace_id":"w1","tab_id":"w1:t1","pane_id":"w1:p1"},
			"workspaces": [{"id":"w1","label":"main","attention_state":"blocked"}],
			"tabs": [{"id":"w1:t1","workspace_id":"w1","label":"dev"}],
			"panes": [
				{"id":"w1:p1","tab_id":"w1:t1","session_id":"ses_1","label":"server","cwd":"/repo","attention_state":"done","state_source":"osc:7501"},
				{"id":"w1:p2","tab_id":"w1:t1","session_id":"ses_2","label":"build","cwd":"/repo","attention_state":"blocked","state_source":"osc:7501"},
				{"id":"w1:p3","tab_id":"w1:t1","session_id":"ses_3","label":"idle-sh","cwd":"/repo","attention_state":"idle"}
			],
			"layouts": [{"tab_id":"w1:t1","focused_pane_id":"w1:p1","root":{"type":"pane","pane_id":"w1:p1"}}]
		}`), nil
	}
	fb.threadsFn = func(_ string) ([]desktop.ThreadRow, error) {
		return []desktop.ThreadRow{
			{ID: "thr_done", Title: "Docs update", State: "idle", Attention: "done"},
			{ID: "thr_work", Title: "Refactor API", State: "running", Attention: "working"},
			{ID: "thr_blk", Title: "Deploy prod", State: "awaiting_approval", Attention: "blocked"},
			{ID: "thr_idle", Title: "Old chat", State: "idle", Attention: "idle"},
		}, nil
	}

	status := fyneapp.NewStatusBar("test")
	ws := fyneapp.NewWorkspaceView(fb, status, "/tmp")
	if err := ws.Refresh(); err != nil {
		t.Fatal(err)
	}
	tv := fyneapp.NewThreadsView(fb, status)
	if err := tv.Refresh("w1"); err != nil {
		t.Fatal(err)
	}

	var openedThread, focusedPane string
	rail := fyneapp.NewLeftRailView(ws, tv,
		func(tid string) { openedThread = tid },
		func(_, pid string) { focusedPane = pid },
	)
	if rail.Mode() != "workspaces" {
		t.Fatalf("default mode = %q, want workspaces", rail.Mode())
	}

	rail.SetMode("activity")
	if rail.Mode() != "activity" {
		t.Fatalf("mode = %q, want activity", rail.Mode())
	}
	entries := rail.Entries()
	// Expect 5 active entries sorted: blocked (thr_blk, w1:p2) -> working (thr_work) -> done (thr_done, w1:p1). Idle items omitted.
	wantIDs := []string{"thr_blk", "w1:p2", "thr_work", "thr_done", "w1:p1"}
	if len(entries) != len(wantIDs) {
		t.Fatalf("entries len = %d (%+v), want %d", len(entries), entries, len(wantIDs))
	}
	for i, want := range wantIDs {
		if entries[i].ID != want {
			t.Fatalf("entry[%d] = %q (%s), want %q", i, entries[i].ID, entries[i].Attention, want)
		}
	}

	// 1-click focus triggers the right handler.
	if !rail.FocusEntry(0) || openedThread != "thr_blk" {
		t.Fatalf("FocusEntry(0) openedThread = %q, want thr_blk", openedThread)
	}
	if !rail.FocusEntry(1) || focusedPane != "w1:p2" {
		t.Fatalf("FocusEntry(1) focusedPane = %q, want w1:p2", focusedPane)
	}
}
