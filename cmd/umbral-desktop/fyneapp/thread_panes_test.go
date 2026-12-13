package fyneapp_test

import (
	"encoding/json"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	"github.com/ecrespo/umbral/internal/desktop"
	deskports "github.com/ecrespo/umbral/internal/desktop/ports"
)

func TestDesktopThreadMultiTerminalBindingFilterAndJump_REQ_DSK_020(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	fb := newFakeBridge()
	snap := fyneapp.Snapshot{
		Seq:        1,
		Focused:    fyneapp.FocusState{WorkspaceID: "w1", TabID: "w1:t1", PaneID: "w1:p1"},
		Workspaces: []fyneapp.WorkspaceInfo{{ID: "w1", Label: "umbral"}},
		Tabs: []fyneapp.TabInfo{
			{ID: "w1:t1", WorkspaceID: "w1", Label: "backend"},
			{ID: "w1:t2", WorkspaceID: "w1", Label: "logs"},
		},
		Panes: []fyneapp.PaneInfo{
			{ID: "w1:p1", TabID: "w1:t1", SessionID: "ses_1", Label: "api", CWD: "/work"},
			{ID: "w1:p2", TabID: "w1:t2", SessionID: "ses_2", Label: "tail", CWD: "/work"},
		},
		Layouts: []fyneapp.LayoutInfo{
			{TabID: "w1:t1", FocusedPaneID: "w1:p1", Root: &fyneapp.LayoutNode{Type: "pane", PaneID: "w1:p1"}},
			{TabID: "w1:t2", FocusedPaneID: "w1:p2", Root: &fyneapp.LayoutNode{Type: "pane", PaneID: "w1:p2"}},
		},
	}

	allRows := []desktop.ThreadRow{
		{ID: "thr_a", Title: "Debug API", State: "idle", Attention: "idle", Mode: "normal", BoundPaneIDs: []string{"w1:p1", "w1:p2"}, AgentSessionID: "ses_agent_a"},
		{ID: "thr_b", Title: "Docs update", State: "idle", Attention: "idle", Mode: "normal", BoundPaneIDs: []string{"w1:p2"}},
	}

	fb.handlers["session.snapshot"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.Marshal(snap)
	}
	fb.handlers["thread.create"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"id":"thr_new"}`), nil
	}
	fb.handlers["thread.get"] = func(raw json.RawMessage) (json.RawMessage, error) {
		var p struct {
			ThreadID string `json:"thread_id"`
		}
		_ = json.Unmarshal(raw, &p)
		return json.Marshal(map[string]any{
			"id":               p.ThreadID,
			"title":            "Debug API",
			"state":            "idle",
			"attention_state":  "idle",
			"mode":             "normal",
			"cwd":              "/work",
			"agent_session_id": "ses_agent_a",
			"messages":         []any{},
		})
	}
	fb.threadsFn = func(string) ([]desktop.ThreadRow, error) { return allRows, nil }
	fb.threadsFilteredFn = func(_, tabID, paneID string) ([]desktop.ThreadRow, error) {
		if paneID == "w1:p1" || tabID == "w1:t1" {
			return allRows[:1], nil
		}
		return allRows, nil
	}

	w, shell := fyneapp.NewShellWindow(a, "0.1.0-test")
	shell.SetSavePrefs(func(desktop.Prefs) error { return nil })
	shell.MountWorkspace(w, fb, "/home/tester")
	ws := shell.WorkspaceView()
	tv := shell.ThreadsView()

	if err := ws.Refresh(); err != nil {
		t.Fatalf("ws.Refresh: %v", err)
	}
	if err := tv.Refresh("w1"); err != nil {
		t.Fatalf("tv.Refresh: %v", err)
	}
	if got := len(tv.Rows()); got != 2 {
		t.Fatalf("workspace rows = %d, want 2", got)
	}

	// 1. Scope filter: Focused Terminal filters to threads bound to w1:p1.
	if err := tv.SetScopeFilter("pane"); err != nil {
		t.Fatalf("SetScopeFilter(pane): %v", err)
	}
	if got := tv.Rows(); len(got) != 1 || got[0].ID != "thr_a" {
		t.Fatalf("pane-filtered rows = %+v, want [thr_a]", got)
	}

	// 2. Open thread, attach multiple panes across tabs, toggle, and detach.
	if err := tv.OpenThread("thr_a"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}
	if err := tv.AttachPanesToActiveThread([]string{"w1:p1", "w1:p2"}, "w1:p1"); err != nil {
		t.Fatalf("AttachPanes: %v", err)
	}
	if !tv.IsPaneBoundToActiveThread("w1:p1") || !tv.IsPaneBoundToActiveThread("w1:p2") {
		t.Fatalf("expected both w1:p1 and w1:p2 bound; got %+v", tv.BoundPanes())
	}
	if err := tv.TogglePaneLinkForActiveThread("w1:p2"); err != nil {
		t.Fatalf("TogglePaneLink(detach w1:p2): %v", err)
	}
	if tv.IsPaneBoundToActiveThread("w1:p2") {
		t.Fatal("expected w1:p2 detached after toggle")
	}

	// 3. Live Agent Terminal opens in the MAIN center terminal area (never embedded inside chat),
	// receives frames, supports Take Over / Hand Back, and returns cleanly on FocusTab.
	tv.ToggleAgentTerminal()
	active, tid, _, sid, taken := ws.AgentTerminalState()
	if !active || tid != "thr_a" || sid != "ses_agent_a" || taken {
		t.Fatalf("main-area AgentTerminalState = (%v, %q, %q, %v), want (true, thr_a, ses_agent_a, false)", active, tid, sid, taken)
	}
	ws.HandleEvent(fyneapp.Event{
		Name: desktop.EventFrame,
		Data: desktop.Frame{
			SessionID: "ses_agent_a",
			Frame:     deskports.Frame{Cols: 80, Rows: [][]deskports.Run{{{Text: "$ go test ./... OK"}}}},
		},
	})
	if err := tv.TakeOverActiveThread(); err != nil {
		t.Fatalf("TakeOverActiveThread: %v", err)
	}
	if _, _, _, _, taken := ws.AgentTerminalState(); !taken {
		t.Fatal("expected main-area AgentTerminalState takenOver=true after TakeOverActiveThread")
	}
	if err := tv.HandBackActiveThread(); err != nil {
		t.Fatalf("HandBackActiveThread: %v", err)
	}
	if _, _, _, _, taken := ws.AgentTerminalState(); taken {
		t.Fatal("expected main-area AgentTerminalState takenOver=false after HandBackActiveThread")
	}
	ws.FocusTab("w1:t1")
	if active, _, _, _, _ := ws.AgentTerminalState(); active {
		t.Fatal("expected FocusTab(w1:t1) to switch main terminal area back to user tab")
	}

	// 4. Switching provider automatically selects the first model of that provider.
	fb.modelsFn = func(bool) ([]desktop.ModelView, error) {
		return []desktop.ModelView{
			{ID: "gemini/gemini-3.5-flash", Provider: "gemini"},
			{ID: "ollama/qwen2.5-coder:14b", Provider: "ollama"},
			{ID: "ollama/gpt-oss:20b", Provider: "ollama"},
		}, nil
	}
	if err := tv.RefreshModels(false); err != nil {
		t.Fatalf("RefreshModels: %v", err)
	}
	tv.SelectProvider("ollama")
	if got := tv.ActiveModel(); got != "ollama/qwen2.5-coder:14b" {
		t.Fatalf("SelectProvider(ollama) ActiveModel = %q, want ollama/qwen2.5-coder:14b", got)
	}
	tv.SelectProvider("gemini")
	if got := tv.ActiveModel(); got != "gemini/gemini-3.5-flash" {
		t.Fatalf("SelectProvider(gemini) ActiveModel = %q, want gemini/gemini-3.5-flash", got)
	}

	// 5. Creating a new thread automatically binds the focused main terminal pane (w1:p1) in the
	// background so the agent always has read_pane / <bound_terminals> context without UI clutter.
	var createdPaneIDs []string
	fb.handlers["thread.create"] = func(raw json.RawMessage) (json.RawMessage, error) {
		var req struct {
			PaneIDs []string `json:"pane_ids"`
		}
		_ = json.Unmarshal(raw, &req)
		createdPaneIDs = append([]string(nil), req.PaneIDs...)
		return json.RawMessage(`{"id":"thr_auto_bind"}`), nil
	}
	fb.handlers["thread.get"] = func(raw json.RawMessage) (json.RawMessage, error) {
		var req struct {
			ThreadID string `json:"thread_id"`
		}
		_ = json.Unmarshal(raw, &req)
		if req.ThreadID == "thr_auto_bind" {
			return json.RawMessage(`{"id":"thr_auto_bind","title":"New","mode":"normal","state":"idle","attention_state":"idle","cwd":"/work","bound_pane_ids":["w1:p1"],"messages":[]}`), nil
		}
		return json.RawMessage(`{"id":"thr_a","title":"Debug API","mode":"normal","state":"idle","attention_state":"idle","cwd":"/work","agent_session_id":"ses_agent_a","messages":[]}`), nil
	}
	if err := tv.CreateThread("", "normal"); err != nil {
		t.Fatalf("CreateThread(auto-bind): %v", err)
	}
	if len(createdPaneIDs) != 1 || createdPaneIDs[0] != "w1:p1" {
		t.Fatalf("CreateThread auto-bound pane_ids = %v, want [w1:p1]", createdPaneIDs)
	}
}

func TestDesktopThreadDateGroupingPinRenameDeleteAndDynamicTitle_REQ_DSK_021(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	now := time.Date(2026, 12, 13, 15, 0, 0, 0, time.UTC)
	rows := []desktop.ThreadRow{
		{ID: "thr_old_pinned", Title: "Pinned release checklist", Pinned: true, UpdatedAt: now.AddDate(0, 0, -45).UnixMilli()},
		{ID: "thr_today", Title: "Fix horizontal tab bar", UpdatedAt: now.Add(-2 * time.Hour).UnixMilli()},
		{ID: "thr_yesterday", Title: "Refactor MCP trust", UpdatedAt: now.AddDate(0, 0, -1).UnixMilli()},
		{ID: "thr_prev7", Title: "Add semantic index", UpdatedAt: now.AddDate(0, 0, -4).UnixMilli()},
		{ID: "thr_prev30", Title: "Build onboarding wizard", UpdatedAt: now.AddDate(0, 0, -15).UnixMilli()},
		{ID: "thr_older", Title: "Initial daemon setup", UpdatedAt: now.AddDate(0, 0, -60).UnixMilli()},
	}

	// 1. Chronological grouping in EN and ES with Pinned always first outside date groups.
	groupsEN := fyneapp.GroupThreadsForDisplay(rows, now, fyneapp.NewTranslator("en"))
	wantKeys := []string{"pinned", "today", "yesterday", "prev7", "prev30", "older"}
	wantLabelsEN := []string{"Pinned", "Today", "Yesterday", "Previous 7 Days", "Previous 30 Days", "Older"}
	if len(groupsEN) != len(wantKeys) {
		t.Fatalf("groupsEN len = %d, want %d", len(groupsEN), len(wantKeys))
	}
	for i := range wantKeys {
		if groupsEN[i].Key != wantKeys[i] || groupsEN[i].Label != wantLabelsEN[i] {
			t.Fatalf("group[%d] = %q/%q, want %q/%q", i, groupsEN[i].Key, groupsEN[i].Label, wantKeys[i], wantLabelsEN[i])
		}
	}
	groupsES := fyneapp.GroupThreadsForDisplay(rows, now, fyneapp.NewTranslator("es"))
	if groupsES[0].Label != "Fijados" || groupsES[1].Label != "Hoy" || groupsES[2].Label != "Ayer" {
		t.Fatalf("ES labels = [%q, %q, %q]", groupsES[0].Label, groupsES[1].Label, groupsES[2].Label)
	}

	// 2. Pin, Rename, Dynamic auto-title update, and Delete through ThreadsView.
	fb := newFakeBridge()
	fb.threadsFn = func(string) ([]desktop.ThreadRow, error) { return rows, nil }
	tv := fyneapp.NewThreadsView(fb, fyneapp.NewStatusBar("0.1.0-test"))
	if err := tv.Refresh("w1"); err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	if err := tv.TogglePinThread("thr_today"); err != nil {
		t.Fatalf("TogglePinThread: %v", err)
	}
	if err := tv.RenameThread("thr_yesterday", "Renamed MCP fix"); err != nil {
		t.Fatalf("RenameThread: %v", err)
	}
	// Live dynamic auto-title arriving via `thread.updated` (real daemon root-level Thread JSON).
	tv.HandleThreadUpdated(json.RawMessage(`{"id":"thr_older","title":"Dynamic auto-generated title","pinned":false}`))

	// Verify updated state reflected in rows.
	byID := map[string]desktop.ThreadRow{}
	for _, r := range tv.Rows() {
		byID[r.ID] = r
	}
	if !byID["thr_today"].Pinned {
		t.Fatal("expected thr_today to be pinned after TogglePinThread")
	}
	if byID["thr_yesterday"].Title != "Renamed MCP fix" {
		t.Fatalf("thr_yesterday title = %q", byID["thr_yesterday"].Title)
	}
	if byID["thr_older"].Title != "Dynamic auto-generated title" {
		t.Fatalf("thr_older dynamic title = %q", byID["thr_older"].Title)
	}

	// Delete removes thread locally and calls `thread.delete`.
	if err := tv.DeleteThread("thr_prev30"); err != nil {
		t.Fatalf("DeleteThread: %v", err)
	}
	for _, r := range tv.Rows() {
		if r.ID == "thr_prev30" {
			t.Fatal("expected thr_prev30 removed after DeleteThread")
		}
	}
}
