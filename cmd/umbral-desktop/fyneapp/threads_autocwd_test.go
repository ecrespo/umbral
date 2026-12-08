package fyneapp_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
)

func walkCanvasObjects(root fyne.CanvasObject, visit func(fyne.CanvasObject)) {
	if root == nil {
		return
	}
	visit(root)
	switch obj := root.(type) {
	case *fyne.Container:
		for _, child := range obj.Objects {
			walkCanvasObjects(child, visit)
		}
	case *container.Scroll:
		walkCanvasObjects(obj.Content, visit)
	case *container.Split:
		walkCanvasObjects(obj.Leading, visit)
		walkCanvasObjects(obj.Trailing, visit)
	}
}

// TestDesktopThreadsListHasNoCWDInput_REQ_DSK_009 verifies that the Threads list view
// no longer renders an upfront CWD: label or text entry (Option B, delta
// 2026-12-desktop-auto-cwd-and-ux-polish), while the New thread button still works in one click.
func TestDesktopThreadsListHasNoCWDInput_REQ_DSK_009(t *testing.T) {
	a := test.NewTempApp(t)
	homeDir := t.TempDir()

	var createdParams map[string]string
	fb := newFakeBridge()
	fb.handlers["session.snapshot"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"focused":{"workspace_id":"w1"},"workspaces":[{"id":"w1","label":"main"}]}`), nil
	}
	fb.handlers["thread.create"] = func(raw json.RawMessage) (json.RawMessage, error) {
		_ = json.Unmarshal(raw, &createdParams)
		return json.RawMessage(`{"id":"thr_auto"}`), nil
	}
	fb.handlers["thread.get"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"id":"thr_auto","title":"Auto","state":"idle","mode":"normal","cwd":"` + filepath.ToSlash(homeDir) + `","messages":[]}`), nil
	}

	w, shell := fyneapp.NewShellWindow(a, "0.1.0-test")
	shell.MountWorkspace(w, fb, homeDir)
	tv := shell.ThreadsView()
	if err := tv.Refresh("w1"); err != nil {
		t.Fatalf("Refresh(w1): %v", err)
	}

	var foundNewBtn *widget.Button
	walkCanvasObjects(tv.Object(), func(obj fyne.CanvasObject) {
		switch w := obj.(type) {
		case *widget.Label:
			if strings.TrimSpace(w.Text) == "CWD:" {
				t.Errorf("Threads list still renders upfront %q label", w.Text)
			}
		case *widget.Entry:
			if strings.Contains(strings.ToLower(w.PlaceHolder), "working directory") {
				t.Errorf("Threads list still renders upfront CWD entry (placeholder=%q)", w.PlaceHolder)
			}
		case *widget.Button:
			if w.Text == "New thread" {
				foundNewBtn = w
			}
		}
	})
	if foundNewBtn == nil {
		t.Fatal("Threads list is missing the 'New thread' button")
	}

	test.Tap(foundNewBtn)
	if createdParams["cwd"] != homeDir {
		t.Fatalf("tapping New thread sent cwd=%q, want auto-resolved homeDir %q", createdParams["cwd"], homeDir)
	}
}

// TestDesktopCreateThreadAutoResolvesCWD_REQ_DSK_009 verifies automatic thread CWD
// resolution priority: attached existing workspace folder > existing focused pane CWD >
// homeDir, ignoring nonexistent stale pane CWDs and never leaking prior explicit CWDs.
func TestDesktopCreateThreadAutoResolvesCWD_REQ_DSK_009(t *testing.T) {
	a := test.NewTempApp(t)
	homeDir := t.TempDir()
	stalePaneDir := filepath.Join(t.TempDir(), "deleted-qa-f1-tui")
	livePaneDir := t.TempDir()
	attachedRepoDir := t.TempDir()

	currentPaneCWD := stalePaneDir
	var createdParams map[string]string

	fb := newFakeBridge()
	fb.handlers["session.snapshot"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"focused":{"workspace_id":"w1"},"workspaces":[{"id":"w1","label":"main"}]}`), nil
	}
	fb.handlers["thread.create"] = func(raw json.RawMessage) (json.RawMessage, error) {
		_ = json.Unmarshal(raw, &createdParams)
		return json.RawMessage(`{"id":"thr_auto"}`), nil
	}
	fb.handlers["thread.get"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"id":"thr_auto","title":"Auto","state":"idle","mode":"normal","cwd":"` + filepath.ToSlash(createdParams["cwd"]) + `","messages":[]}`), nil
	}

	w, shell := fyneapp.NewShellWindow(a, "0.1.0-test")
	shell.MountWorkspace(w, fb, homeDir)
	tv := shell.ThreadsView()
	if err := tv.Refresh("w1"); err != nil {
		t.Fatalf("Refresh(w1): %v", err)
	}
	tv.SetCWDProvider(func() string { return currentPaneCWD })

	// 1. Stale/deleted focused pane CWD falls back to homeDir.
	if err := tv.CreateThread("", "normal"); err != nil {
		t.Fatalf("CreateThread (stale pane): %v", err)
	}
	if createdParams["cwd"] != homeDir {
		t.Fatalf("stale pane CWD sent %q, want fallback homeDir %q", createdParams["cwd"], homeDir)
	}
	tv.LeaveThread()

	// 2. Existing focused pane CWD is used when no workspace folder is attached.
	currentPaneCWD = livePaneDir
	if err := tv.CreateThread("", "normal"); err != nil {
		t.Fatalf("CreateThread (live pane): %v", err)
	}
	if createdParams["cwd"] != livePaneDir {
		t.Fatalf("live pane CWD sent %q, want %q", createdParams["cwd"], livePaneDir)
	}
	tv.LeaveThread()

	// 3. Attached existing workspace_context folder takes precedence over focused pane CWD.
	if _, err := tv.AttachWorkspaceFolder(attachedRepoDir, false); err != nil {
		t.Fatalf("AttachWorkspaceFolder: %v", err)
	}
	if err := tv.CreateThread("", "normal"); err != nil {
		t.Fatalf("CreateThread (attached repo): %v", err)
	}
	if createdParams["cwd"] != attachedRepoDir {
		t.Fatalf("attached folder CWD sent %q, want %q", createdParams["cwd"], attachedRepoDir)
	}
	tv.LeaveThread()

	// 4. An explicit programmatic CreateThread override does not stick as stale customCWD.
	if err := tv.CreateThread("~/custom-once", "normal"); err != nil {
		t.Fatalf("CreateThread (explicit override): %v", err)
	}
	wantCustom := filepath.Join(homeDir, "custom-once")
	if createdParams["cwd"] != wantCustom {
		t.Fatalf("explicit CWD sent %q, want %q", createdParams["cwd"], wantCustom)
	}
	tv.LeaveThread()

	if err := tv.CreateThread("", "normal"); err != nil {
		t.Fatalf("CreateThread (after override): %v", err)
	}
	if createdParams["cwd"] != attachedRepoDir {
		t.Fatalf("subsequent auto CreateThread leaked stale CWD %q, want %q", createdParams["cwd"], attachedRepoDir)
	}
}
