package integration_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ecrespo/umbral/internal/workspaces/domain"
)

// TestRestoreFallsBackToHomeWhenPaneCWDMissing_REQ_TERM_009 verifies that when a persisted
// pane's directory was deleted before daemon restart (for example a /tmp workspace after a
// reboot), Restore falls back to the user's home directory instead of leaving the pane with
// no session (delta 2026-12-desktop-auto-cwd-and-ux-polish).
func TestRestoreFallsBackToHomeWhenPaneCWDMissing_REQ_TERM_009(t *testing.T) {
	t.Parallel()

	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("no user home directory in environment")
	}

	first := newHarness(t)
	ephemeral := filepath.Join(t.TempDir(), "qa-f1-tui")
	if err := os.MkdirAll(ephemeral, 0o750); err != nil {
		t.Fatalf("mkdir %s: %v", ephemeral, err)
	}
	tree, err := first.CreateWorkspace(t.Context(), domain.CreateWorkspaceParams{
		CWD: ephemeral, Label: "qa", TabLabel: "t1", Focus: true,
	})
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}

	// Simulate the temp directory disappearing before the next daemon start.
	if err := os.RemoveAll(ephemeral); err != nil {
		t.Fatalf("remove %s: %v", ephemeral, err)
	}

	restarted := first.restart(t)
	restarted.terminals.checkCWD = true
	if err := restarted.Restore(t.Context()); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	panes, err := restarted.ListPanes(t.Context(), tree.Tab.ID)
	if err != nil {
		t.Fatalf("ListPanes: %v", err)
	}
	if len(panes) != 1 {
		t.Fatalf("restored panes = %d, want 1", len(panes))
	}
	if panes[0].SessionID == "" {
		t.Fatalf("restored pane %s has no session after its CWD disappeared", panes[0].ID)
	}

	launched := restarted.terminals.allLaunched()
	if len(launched) < 2 {
		t.Fatalf("expected original attempt + fallback retry, got %d launches: %+v", len(launched), launched)
	}
	if got := launched[len(launched)-1].CWD; got != home {
		t.Errorf("fallback restored CWD = %q, want home %q", got, home)
	}
}

// TestInheritedTabAndSplitFallBackWhenCWDMissing_REQ_WS_003 verifies that CreateTab and
// SplitPane with omitted CWD fall back to home when the inherited directory no longer exists,
// whereas explicit nonexistent CWDs on CreateWorkspace or SplitPane still return an error.
func TestInheritedTabAndSplitFallBackWhenCWDMissing_REQ_WS_003(t *testing.T) {
	t.Parallel()

	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("no user home directory in environment")
	}

	h := newHarness(t)
	h.terminals.checkCWD = true

	ephemeral := filepath.Join(t.TempDir(), "ephemeral-ws")
	if err := os.MkdirAll(ephemeral, 0o750); err != nil {
		t.Fatalf("mkdir %s: %v", ephemeral, err)
	}
	tree, err := h.CreateWorkspace(t.Context(), domain.CreateWorkspaceParams{
		CWD: ephemeral, Label: "qa", TabLabel: "t1", Focus: true,
	})
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}

	// Remove the workspace directory while the workspace stays open.
	if err := os.RemoveAll(ephemeral); err != nil {
		t.Fatalf("remove %s: %v", ephemeral, err)
	}

	// 1. CreateTab inherits the workspace's CWD -> must fall back to home.
	_, tabPane, err := h.CreateTab(t.Context(), tree.Workspace.ID, "t2", true)
	if err != nil {
		t.Fatalf("CreateTab with missing inherited CWD failed: %v", err)
	}
	if tabPane.SessionID == "" {
		t.Fatalf("CreateTab pane has empty SessionID")
	}
	if tabPane.CWD != home {
		t.Errorf("CreateTab pane CWD = %q, want fallback home %q", tabPane.CWD, home)
	}

	// 2. SplitPane with omitted CWD inherits origin.CWD (still ephemeral) -> must fall back to home.
	splitPane, _, err := h.SplitPane(t.Context(), domain.SplitParams{
		PaneID: tree.RootPane.ID, Direction: domain.SplitRight, Ratio: 0.5,
	})
	if err != nil {
		t.Fatalf("SplitPane with missing inherited CWD failed: %v", err)
	}
	if splitPane.SessionID == "" {
		t.Fatalf("SplitPane has empty SessionID")
	}
	if splitPane.CWD != home {
		t.Errorf("SplitPane CWD = %q, want fallback home %q", splitPane.CWD, home)
	}

	// 3. Explicit nonexistent CWD on SplitPane must STILL fail.
	explicitMissing := filepath.Join(t.TempDir(), "explicitly-missing")
	if _, _, err := h.SplitPane(t.Context(), domain.SplitParams{
		PaneID: tree.RootPane.ID, Direction: domain.SplitDown, Ratio: 0.5, CWD: explicitMissing,
	}); err == nil {
		t.Fatal("SplitPane with explicit nonexistent CWD succeeded, want error")
	}

	// 4. Explicit nonexistent CWD on CreateWorkspace must STILL fail.
	if _, err := h.CreateWorkspace(t.Context(), domain.CreateWorkspaceParams{
		CWD: explicitMissing, Label: "bad", TabLabel: "bad", Focus: false,
	}); err == nil {
		t.Fatal("CreateWorkspace with explicit nonexistent CWD succeeded, want error")
	}
}
