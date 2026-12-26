package fyneapp_test

import (
	"encoding/json"
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	"github.com/ecrespo/umbral/internal/desktop"
)

func TestDesktopTerminalTabBarCreateSwitchRenameCloseAndShortcuts_REQ_DSK_018(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	fb := newFakeBridge()
	snap := fyneapp.Snapshot{
		Seq:     1,
		Focused: fyneapp.FocusState{WorkspaceID: "w1", TabID: "w1:t1", PaneID: "w1:p1"},
		Workspaces: []fyneapp.WorkspaceInfo{
			{ID: "w1", Label: "backend", AttentionState: "idle"},
			{ID: "w2", Label: "docs", AttentionState: "blocked"},
		},
		Tabs: []fyneapp.TabInfo{
			{ID: "w1:t1", WorkspaceID: "w1", Label: "server"},
			{ID: "w1:t2", WorkspaceID: "w1", Label: "logs"},
			{ID: "w2:t1", WorkspaceID: "w2", Label: "readme"},
		},
		Panes: []fyneapp.PaneInfo{
			{ID: "w1:p1", TabID: "w1:t1", SessionID: "ses_1", CWD: "/work/backend", AttentionState: "idle"},
			{ID: "w1:p2", TabID: "w1:t2", SessionID: "ses_2", CWD: "/work/backend", AttentionState: "working"},
			{ID: "w2:p1", TabID: "w2:t1", SessionID: "ses_3", CWD: "/work/docs", AttentionState: "idle"},
		},
		Layouts: []fyneapp.LayoutInfo{
			{TabID: "w1:t1", FocusedPaneID: "w1:p1", Root: &fyneapp.LayoutNode{Type: "pane", PaneID: "w1:p1"}},
			{TabID: "w1:t2", FocusedPaneID: "w1:p2", Root: &fyneapp.LayoutNode{Type: "pane", PaneID: "w1:p2"}},
			{TabID: "w2:t1", FocusedPaneID: "w2:p1", Root: &fyneapp.LayoutNode{Type: "pane", PaneID: "w2:p1"}},
		},
	}

	fb.handlers["session.snapshot"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.Marshal(snap)
	}
	fb.handlers["tab.create"] = func(raw json.RawMessage) (json.RawMessage, error) {
		var p struct {
			WorkspaceID string `json:"workspace_id"`
			Label       string `json:"label"`
		}
		_ = json.Unmarshal(raw, &p)
		newTabID := "w1:t3"
		lbl := p.Label
		if lbl == "" {
			lbl = "shell-3"
		}
		snap.Tabs = append(snap.Tabs, fyneapp.TabInfo{ID: newTabID, WorkspaceID: p.WorkspaceID, Label: lbl})
		snap.Panes = append(snap.Panes, fyneapp.PaneInfo{ID: "w1:p3", TabID: newTabID, SessionID: "ses_4", CWD: "/work/backend"})
		snap.Layouts = append(snap.Layouts, fyneapp.LayoutInfo{TabID: newTabID, FocusedPaneID: "w1:p3", Root: &fyneapp.LayoutNode{Type: "pane", PaneID: "w1:p3"}})
		snap.Focused.TabID = newTabID
		snap.Focused.PaneID = "w1:p3"
		return json.Marshal(map[string]any{"tab": map[string]any{"id": newTabID}})
	}
	fb.handlers["tab.rename"] = func(raw json.RawMessage) (json.RawMessage, error) {
		var p struct {
			TabID string `json:"tab_id"`
			Label string `json:"label"`
		}
		_ = json.Unmarshal(raw, &p)
		for i := range snap.Tabs {
			if snap.Tabs[i].ID == p.TabID {
				snap.Tabs[i].Label = p.Label
			}
		}
		return json.RawMessage(`{}`), nil
	}
	closedTabs := []string{}
	fb.handlers["tab.close"] = func(raw json.RawMessage) (json.RawMessage, error) {
		var p struct {
			TabID string `json:"tab_id"`
		}
		_ = json.Unmarshal(raw, &p)
		closedTabs = append(closedTabs, p.TabID)
		now := int64(999)
		for i := range snap.Tabs {
			if snap.Tabs[i].ID == p.TabID {
				snap.Tabs[i].ClosedAt = &now
			}
		}
		return json.RawMessage(`{"closed":true}`), nil
	}
	fb.handlers["workspace.rename"] = func(raw json.RawMessage) (json.RawMessage, error) {
		var p struct {
			WorkspaceID string `json:"workspace_id"`
			Label       string `json:"label"`
		}
		_ = json.Unmarshal(raw, &p)
		for i := range snap.Workspaces {
			if snap.Workspaces[i].ID == p.WorkspaceID {
				snap.Workspaces[i].Label = p.Label
			}
		}
		return json.RawMessage(`{}`), nil
	}
	closedWorkspaces := []string{}
	fb.handlers["workspace.close"] = func(raw json.RawMessage) (json.RawMessage, error) {
		var p struct {
			WorkspaceID string `json:"workspace_id"`
		}
		_ = json.Unmarshal(raw, &p)
		closedWorkspaces = append(closedWorkspaces, p.WorkspaceID)
		now := int64(999)
		for i := range snap.Workspaces {
			if snap.Workspaces[i].ID == p.WorkspaceID {
				snap.Workspaces[i].ClosedAt = &now
			}
		}
		return json.RawMessage(`{"closed":true}`), nil
	}

	w, shell := fyneapp.NewShellWindow(a, "0.1.0-test")
	shell.SetSavePrefs(func(desktop.Prefs) error { return nil })
	shell.MountWorkspace(w, fb, "/home/tester")
	if err := shell.WorkspaceView().Refresh(); err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	// Collapse left sidebar and confirm tab bar remains mounted with active workspace tabs only.
	if err := shell.SetSidebarCollapsed(true); err != nil {
		t.Fatalf("SetSidebarCollapsed: %v", err)
	}
	tb := shell.TabBar()
	if tb == nil {
		t.Fatal("Shell.TabBar() is nil")
	}
	labels := tb.TabLabels()
	if len(labels) != 2 || labels[0] != "server" || !strings.Contains(labels[1], "logs") || !strings.Contains(labels[1], "●") {
		t.Fatalf("initial TabLabels = %v, want [server, ● logs]", labels)
	}

	// Create a new tab via tab bar and verify active tab switches to it.
	if err := tb.CreateTab("tests"); err != nil {
		t.Fatalf("CreateTab: %v", err)
	}
	if got := shell.WorkspaceView().FocusedTabID(); got != "w1:t3" {
		t.Fatalf("FocusedTabID after CreateTab = %q, want w1:t3", got)
	}
	if len(tb.TabLabels()) != 3 {
		t.Fatalf("TabLabels after CreateTab = %v, want 3 tabs", tb.TabLabels())
	}

	// Alt+1..9 direct jump and Ctrl+Tab cycling.
	tb.FocusTabByIndex(1)
	if got := shell.WorkspaceView().FocusedTabID(); got != "w1:t1" {
		t.Fatalf("FocusTabByIndex(1) = %q, want w1:t1", got)
	}
	tb.CycleTab(+1)
	if got := shell.WorkspaceView().FocusedTabID(); got != "w1:t2" {
		t.Fatalf("CycleTab(+1) = %q, want w1:t2", got)
	}
	tb.CycleTab(-1)
	if got := shell.WorkspaceView().FocusedTabID(); got != "w1:t1" {
		t.Fatalf("CycleTab(-1) = %q, want w1:t1", got)
	}

	// Rename active tab.
	if err := tb.RenameActiveTab("api-server"); err != nil {
		t.Fatalf("RenameActiveTab: %v", err)
	}
	if got := tb.TabLabels()[0]; got != "api-server" {
		t.Fatalf("renamed tab label = %q, want api-server", got)
	}

	// Safe-close on busy tab w1:t2 (working) triggers confirmation before closing.
	prompted := false
	shell.WorkspaceView().SetConfirmClose(func(title, _ string, _ func()) {
		prompted = strings.Contains(title, "Close active tab")
	})
	tb.FocusTabByIndex(2)
	tb.CloseActiveTab()
	if !prompted || len(closedTabs) != 0 {
		t.Fatalf("expected safe-close confirmation for busy tab w1:t2; prompted=%v closed=%v", prompted, closedTabs)
	}

	// Idle tab w1:t1 closes immediately without prompting.
	tb.FocusTabByIndex(1)
	tb.CloseActiveTab()
	if len(closedTabs) != 1 || closedTabs[0] != "w1:t1" {
		t.Fatalf("closedTabs = %v, want [w1:t1]", closedTabs)
	}

	// Left Workspaces rail rename & close operations.
	if err := shell.WorkspaceView().RenameWorkspace("w1", "core-api"); err != nil {
		t.Fatalf("RenameWorkspace: %v", err)
	}
	if err := shell.WorkspaceView().CloseWorkspace("w2"); err != nil {
		t.Fatalf("CloseWorkspace: %v", err)
	}
	if len(closedWorkspaces) != 1 || closedWorkspaces[0] != "w2" {
		t.Fatalf("closedWorkspaces = %v, want [w2]", closedWorkspaces)
	}
	summaries := shell.WorkspaceView().WorkspaceSummaries()
	if len(summaries) != 1 || summaries[0] != "core-api" {
		t.Fatalf("WorkspaceSummaries after rename+close = %v, want [core-api]", summaries)
	}
}

func TestFocusWorkspaceSwitchesActiveWorkspaceAndNotifiesThreads_REQ_DSK_018(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()

	focusedWS := "w2"
	focusedTab := "w2:t1"
	fb := newFakeBridge()
	fb.handlers["workspace.focus"] = func(raw json.RawMessage) (json.RawMessage, error) {
		var p struct {
			WorkspaceID string `json:"workspace_id"`
		}
		_ = json.Unmarshal(raw, &p)
		focusedWS = p.WorkspaceID
		if focusedWS == "w1" {
			focusedTab = "w1:t2"
		} else {
			focusedTab = "w2:t1"
		}
		return json.RawMessage(`{}`), nil
	}
	fb.handlers["session.snapshot"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.Marshal(fyneapp.Snapshot{
			Focused: fyneapp.FocusState{WorkspaceID: focusedWS, TabID: focusedTab},
			Workspaces: []fyneapp.WorkspaceInfo{
				{ID: "w1", Label: "alpha"},
				{ID: "w2", Label: "beta"},
			},
			Tabs: []fyneapp.TabInfo{
				{ID: "w1:t1", WorkspaceID: "w1", Label: "t1"},
				{ID: "w1:t2", WorkspaceID: "w1", Label: "qa-split"},
				{ID: "w2:t1", WorkspaceID: "w2", Label: "main"},
			},
			Panes: []fyneapp.PaneInfo{
				{ID: "w1:p1", TabID: "w1:t1", SessionID: "s1", CWD: "/a"},
				{ID: "w1:p2", TabID: "w1:t2", SessionID: "s2", CWD: "/a"},
				{ID: "w2:p1", TabID: "w2:t1", SessionID: "s3", CWD: "/b"},
			},
		})
	}

	w, shell := fyneapp.NewShellWindow(app, "0.0.0-test")
	shell.SetSavePrefs(func(desktop.Prefs) error { return nil })
	shell.MountWorkspace(w, fb, "/tmp")
	ws := shell.WorkspaceView()

	var notified []string
	ws.SetOnWorkspaceFocus(func(wsID string) {
		notified = append(notified, wsID)
	})
	if err := ws.Refresh(); err != nil {
		t.Fatalf("initial Refresh: %v", err)
	}
	if ws.FocusedWorkspaceID() != "w2" || ws.FocusedTabID() != "w2:t1" || ws.FocusedPaneID() != "w2:p1" {
		t.Fatalf("initial focus = (%q, %q, %q), want (w2, w2:t1, w2:p1)", ws.FocusedWorkspaceID(), ws.FocusedTabID(), ws.FocusedPaneID())
	}

	// Switching to w1 while w2:t1 is still open MUST adopt w1, w1:t2, and w1:p2 instead of clamping to w2/w2:p1.
	if err := ws.FocusWorkspace("w1"); err != nil {
		t.Fatalf("FocusWorkspace(w1): %v", err)
	}
	if ws.FocusedWorkspaceID() != "w1" || ws.FocusedTabID() != "w1:t2" || ws.FocusedPaneID() != "w1:p2" {
		t.Fatalf("after FocusWorkspace(w1) focus = (%q, %q, %q), want (w1, w1:t2, w1:p2)", ws.FocusedWorkspaceID(), ws.FocusedTabID(), ws.FocusedPaneID())
	}
	if len(notified) == 0 || notified[len(notified)-1] != "w1" {
		t.Fatalf("onWorkspaceFocus notifications = %v, want last=w1", notified)
	}
}
