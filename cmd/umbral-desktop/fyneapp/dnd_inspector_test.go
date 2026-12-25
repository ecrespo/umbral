package fyneapp_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	"github.com/ecrespo/umbral/internal/desktop"
)

func TestDesktopDragAndDropAndInspectorModal_REQ_DSK_016(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	tmpDir := t.TempDir()
	imgPath := filepath.Join(tmpDir, "shot.png")
	filePath := filepath.Join(tmpDir, "notes' 1.md")
	subDir := filepath.Join(tmpDir, "repo")
	if err := os.WriteFile(imgPath, []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filePath, []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(subDir, 0o700); err != nil {
		t.Fatal(err)
	}

	fb := newFakeBridge()
	fb.handlers["session.snapshot"] = func(_ json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{
			"seq": 1,
			"focused": {"workspace_id":"w1","tab_id":"w1:t1","pane_id":"w1:p1"},
			"workspaces": [{"id":"w1","label":"main","attention_state":"working"}],
			"tabs": [{"id":"w1:t1","workspace_id":"w1","label":"dev"}],
			"panes": [
				{"id":"w1:p1","tab_id":"w1:t1","session_id":"ses_1","label":"shell","cwd":"/repo","attention_state":"working","state_source":"osc:7501","progress_state":"normal","progress_percent":55,"listening_ports":[5173]}
			],
			"layouts": [{"tab_id":"w1:t1","focused_pane_id":"w1:p1","root":{"type":"pane","pane_id":"w1:p1"}}]
		}`), nil
	}
	fb.handlers["system.status"] = func(_ json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"daemon_version":"0.1.0-dev","status":"ok"}`), nil
	}
	_, _ = fb.SSHForwardAdd("prod", 8080, "127.0.0.1", 0)

	w, sh := fyneapp.NewShellWindow(a, "0.1.0-dev")
	sh.MountWorkspace(w, fb, tmpDir)
	if err := sh.WorkspaceView().Refresh(); err != nil {
		t.Fatal(err)
	}
	if err := sh.ThreadsView().Refresh("w1"); err != nil {
		t.Fatal(err)
	}

	// 1. Shell-escaping quotes single quotes safely and strips/collapses control characters.
	if got := fyneapp.ShellEscapePath("/tmp/a'b\nc"); got != `'/tmp/a'\''b c'` {
		t.Fatalf("ShellEscapePath = %q", got)
	}

	// 2. Drop file + image + folder onto composer: files/images become pending attachments,
	//    folder triggers 1-by-1 write confirmation callback before WorkspaceContextAdd.
	var confirmedFolders []string
	n, _, err := fyneapp.HandleDroppedPaths(
		[]string{imgPath, filePath, subDir},
		"composer",
		sh.WorkspaceView(),
		sh.ThreadsView(),
		"",
		func(p string, decide func(bool)) {
			confirmedFolders = append(confirmedFolders, p)
			decide(true)
		},
	)
	if err != nil || n != 3 {
		t.Fatalf("composer drop = (%d, %v), want (3, nil)", n, err)
	}
	if len(confirmedFolders) != 1 || confirmedFolders[0] != subDir {
		t.Fatalf("folder confirmation = %v, want [%s]", confirmedFolders, subDir)
	}
	pending := sh.ThreadsView().PendingAttachments()
	if len(pending) != 2 || pending[0].Kind != "image" || pending[1].Kind != "file" {
		t.Fatalf("pending attachments = %+v, want [image, file]", pending)
	}

	// 3. Drop onto local terminal sends shell-escaped path to focused PTY; remote SSH target refuses.
	n, inserted, err := fyneapp.HandleDroppedPaths([]string{filePath}, "terminal", sh.WorkspaceView(), sh.ThreadsView(), "", nil)
	if err != nil || n != 1 || !strings.Contains(inserted, `'\''`) {
		t.Fatalf("terminal drop = (%d, %q, %v)", n, inserted, err)
	}
	if _, _, err := fyneapp.HandleDroppedPaths([]string{filePath}, "terminal", sh.WorkspaceView(), sh.ThreadsView(), "prod", nil); err == nil {
		t.Fatal("expected error dropping local path onto remote SSH terminal")
	}

	// 4. Read-only Terminal & Protocol Inspector snapshot includes OSC states, ports, forwards, and daemon health.
	insp := sh.InspectFocusedPane()
	if insp.PaneID != "w1:p1" || insp.AttentionState != "working" || insp.StateSource != "osc:7501" ||
		insp.ProgressState != "normal" || insp.ProgressPercent != 55 || len(insp.ListeningPorts) != 1 ||
		insp.ListeningPorts[0] != 5173 || len(insp.ActiveForwards) != 1 || insp.DaemonVersion != "0.1.0-dev" {
		t.Fatalf("unexpected inspector snapshot: %+v", insp)
	}
	summary := fyneapp.FormatInspectorSummary(insp)
	for _, want := range []string{"w1:p1", "osc:7501", "55%", ":5173", "127.0.0.1:", "0.1.0-dev"} {
		if !strings.Contains(summary, want) {
			t.Fatalf("inspector summary missing %q:\n%s", want, summary)
		}
	}
	_ = desktop.SSHForwardView{}
}

func TestResolveDropTargetRoutesChatDropsOnWaylandAndSplitOffset_REQ_DSK_016(t *testing.T) {
	tmpDir := t.TempDir()
	mp4Path := filepath.Join(tmpDir, "demo.mp4")
	goPath := filepath.Join(tmpDir, "main.go")
	if err := os.WriteFile(mp4Path, []byte("mp4"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(goPath, []byte("package main"), 0o600); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		ctx  fyneapp.DropTargetContext
		want string
	}{
		{
			name: "drop_inside_resized_right_panel_below_65pct_routes_to_composer",
			ctx: fyneapp.DropTargetContext{
				DropX:            650,
				WindowWidth:      1200,
				SidePanelX:       600,
				ThreadsTabActive: true,
				Paths:            []string{goPath},
			},
			want: "composer",
		},
		{
			name: "composer_focused_overrides_stale_left_drop_coords",
			ctx: fyneapp.DropTargetContext{
				DropX:            120,
				WindowWidth:      1200,
				SidePanelX:       800,
				ThreadsTabActive: true,
				ComposerFocused:  true,
				Paths:            []string{goPath},
			},
			want: "composer",
		},
		{
			name: "wayland_unfocused_terminal_with_threads_open_routes_to_composer",
			ctx: fyneapp.DropTargetContext{
				DropX:            0,
				WindowWidth:      1200,
				SidePanelX:       800,
				ThreadsTabActive: true,
				TerminalFocused:  false,
				StaleCoordsOS:    true,
				Paths:            []string{goPath},
			},
			want: "composer",
		},
		{
			name: "wayland_media_drop_with_threads_open_routes_to_composer_even_if_terminal_focused",
			ctx: fyneapp.DropTargetContext{
				DropX:            100,
				WindowWidth:      1200,
				SidePanelX:       800,
				ThreadsTabActive: true,
				TerminalFocused:  true,
				StaleCoordsOS:    true,
				Paths:            []string{mp4Path},
			},
			want: "composer",
		},
		{
			name: "wayland_code_file_drop_with_terminal_focused_routes_to_terminal",
			ctx: fyneapp.DropTargetContext{
				DropX:            100,
				WindowWidth:      1200,
				SidePanelX:       800,
				ThreadsTabActive: true,
				TerminalFocused:  true,
				StaleCoordsOS:    true,
				Paths:            []string{goPath},
			},
			want: "terminal",
		},
		{
			name: "x11_or_macos_drop_over_terminal_routes_to_terminal",
			ctx: fyneapp.DropTargetContext{
				DropX:            200,
				WindowWidth:      1200,
				SidePanelX:       800,
				ThreadsTabActive: true,
				TerminalFocused:  false,
				StaleCoordsOS:    false,
				Paths:            []string{mp4Path},
			},
			want: "terminal",
		},
		{
			name: "fallback_65pct_boundary_when_side_panel_x_unknown",
			ctx: fyneapp.DropTargetContext{
				DropX:            900,
				WindowWidth:      1200,
				SidePanelX:       0,
				ThreadsTabActive: false,
				Paths:            []string{goPath},
			},
			want: "composer",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := fyneapp.ResolveDropTarget(tc.ctx); got != tc.want {
				t.Fatalf("ResolveDropTarget(%+v) = %q, want %q", tc.ctx, got, tc.want)
			}
		})
	}
}
