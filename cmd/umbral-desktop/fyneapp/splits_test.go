package fyneapp_test

import (
	"encoding/json"
	"testing"
	"time"

	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	"github.com/ecrespo/umbral/internal/desktop"
)

func TestDesktopHorizontalVerticalSplitsFocusAndRatioPersistence_REQ_DSK_019(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	fb := newFakeBridge()
	snap := fyneapp.Snapshot{
		Seq:        1,
		Focused:    fyneapp.FocusState{WorkspaceID: "w1", TabID: "w1:t1", PaneID: "w1:p1"},
		Workspaces: []fyneapp.WorkspaceInfo{{ID: "w1", Label: "dev"}},
		Tabs:       []fyneapp.TabInfo{{ID: "w1:t1", WorkspaceID: "w1", Label: "main"}},
		Panes: []fyneapp.PaneInfo{
			{ID: "w1:p1", TabID: "w1:t1", SessionID: "ses_1", Label: "editor", CWD: "/work"},
			{ID: "w1:p2", TabID: "w1:t1", SessionID: "ses_2", Label: "server", CWD: "/work"},
			{ID: "w1:p3", TabID: "w1:t1", SessionID: "ses_3", Label: "logs", CWD: "/work"},
		},
		Layouts: []fyneapp.LayoutInfo{
			{
				TabID:         "w1:t1",
				FocusedPaneID: "w1:p1",
				Root: &fyneapp.LayoutNode{
					Type:      "split",
					Direction: "right",
					Ratio:     0.5,
					First:     &fyneapp.LayoutNode{Type: "pane", PaneID: "w1:p1"},
					Second: &fyneapp.LayoutNode{
						Type:      "split",
						Direction: "down",
						Ratio:     0.5,
						First:     &fyneapp.LayoutNode{Type: "pane", PaneID: "w1:p2"},
						Second:    &fyneapp.LayoutNode{Type: "pane", PaneID: "w1:p3"},
					},
				},
			},
		},
	}

	fb.handlers["session.snapshot"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.Marshal(snap)
	}
	var splitDirs []string
	fb.handlers["pane.split"] = func(raw json.RawMessage) (json.RawMessage, error) {
		var p struct {
			Direction string `json:"direction"`
		}
		_ = json.Unmarshal(raw, &p)
		splitDirs = append(splitDirs, p.Direction)
		return json.RawMessage(`{}`), nil
	}

	w, shell := fyneapp.NewShellWindow(a, "0.1.0-test")
	shell.SetSavePrefs(func(desktop.Prefs) error { return nil })
	shell.MountWorkspace(w, fb, "/home/tester")
	ws := shell.WorkspaceView()
	ws.SetResizeDebounce(15 * time.Millisecond)
	if err := ws.Refresh(); err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	// 1. Spatial focus navigation across nested H + V splits: p1 -> right -> p2 -> down -> p3 -> up -> p2 -> left -> p1.
	if got := ws.FocusAdjacentPane("right"); got != "w1:p2" || ws.FocusedPaneID() != "w1:p2" {
		t.Fatalf("FocusAdjacentPane(right) = %q (focused %q), want w1:p2", got, ws.FocusedPaneID())
	}
	if got := ws.FocusAdjacentPane("down"); got != "w1:p3" || ws.FocusedPaneID() != "w1:p3" {
		t.Fatalf("FocusAdjacentPane(down) = %q (focused %q), want w1:p3", got, ws.FocusedPaneID())
	}
	if got := ws.FocusAdjacentPane("up"); got != "w1:p2" || ws.FocusedPaneID() != "w1:p2" {
		t.Fatalf("FocusAdjacentPane(up) = %q (focused %q), want w1:p2", got, ws.FocusedPaneID())
	}
	if got := ws.FocusAdjacentPane("left"); got != "w1:p1" || ws.FocusedPaneID() != "w1:p1" {
		t.Fatalf("FocusAdjacentPane(left) = %q (focused %q), want w1:p1", got, ws.FocusedPaneID())
	}

	// 2. Horizontal and vertical split triggers on focused pane.
	ws.SplitFocusedPane("right")
	ws.SplitFocusedPane("down")
	if len(splitDirs) != 2 || splitDirs[0] != "right" || splitDirs[1] != "down" {
		t.Fatalf("splitDirs = %v, want [right down]", splitDirs)
	}

	// 3. Divider drag triggers debounced `pane.resize` persistence via SyncSplitOffsets.
	outer, ok := ws.PanesRoot().(*container.Split)
	if !ok {
		t.Fatalf("PanesRoot = %T, want *container.Split", ws.PanesRoot())
	}
	outer.SetOffset(0.35)
	ws.SyncSplitOffsets()

	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		fb.mu.Lock()
		n := len(fb.paneResizes)
		fb.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	fb.mu.Lock()
	gotResizes := append([]string(nil), fb.paneResizes...)
	fb.mu.Unlock()
	if len(gotResizes) != 1 || gotResizes[0] != "w1:p1=0.35" {
		t.Fatalf("paneResizes = %v, want [w1:p1=0.35]", gotResizes)
	}
}
