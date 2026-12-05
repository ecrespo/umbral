//go:build !windows

package integration_test

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/ecrespo/umbral/internal/sessions"
	"github.com/ecrespo/umbral/internal/workspaces/domain"
)

// Lead L11 of the 2026-11-30 security audit (T-HRD-34): a layout's env map reached the shell
// layout.apply (and restore) start by themselves; it is now applied only on explicit consent. A
// harmless PROMPT_COMMAND that touches a marker in a temporary directory stands in for any
// start-up variable. The shared fixture (real sessions service, isolated HOME and XDG_*) is in
// pending_control_test.go.

// TestApplyingALayoutsEnvRunsNothing_REQ_TERM_011 asserts the secure invariant: applying a
// layout (or restoring it) runs nothing the layout carries before the user presses Enter, its
// env included, unless the user consented to the env (delta 2026-11-security-audit, decision
// 5: `apply_env`).
func TestApplyingALayoutsEnvRunsNothing_REQ_TERM_011(t *testing.T) {
	secauditIsolateShellEnv(t)

	cases := []struct {
		name    string
		command []string
	}{
		{"no command (attach)", nil},
		{"with a pending command (attachPending)", []string{"echo", "pending"}},
	}
	for _, tc := range cases {
		t.Run("layout.apply/"+tc.name, func(t *testing.T) {
			dir := t.TempDir()
			marker := filepath.Join(dir, "MARKER")
			h := newSecauditRealPanes(t, secauditOpenDB(t), true)

			tree, err := h.ws.CreateWorkspace(t.Context(), domain.CreateWorkspaceParams{
				CWD: dir, Label: "w", TabLabel: "w", Focus: true,
			})
			if err != nil {
				t.Fatalf("CreateWorkspace: %v", err)
			}
			applied, err := h.ws.ApplyLayout(t.Context(), domain.ApplyLayoutParams{
				WorkspaceID: tree.Workspace.ID, TabLabel: "shared layout",
				Root: &domain.Node{
					Type: domain.NodePane, Label: "p", CWD: dir, Command: tc.command,
					Env: map[string]string{"PROMPT_COMMAND": "touch " + marker},
				},
			})
			if err != nil {
				t.Logf("ApplyLayout refused the layout (secure outcome): %v", err)
				return
			}
			t.Logf("ApplyLayout accepted; warnings=%q", applied.Warnings)

			if secauditMarkerAppears(marker, sessions.PendingPromptGrace+sessionsGraceMargin) {
				t.Errorf("layout.apply, %s: the layout's PROMPT_COMMAND ran without apply_env: %s "+
					"exists with no input sent to the pane", tc.name, marker)
			}
		})
	}

	t.Run("restore", func(t *testing.T) {
		dir := t.TempDir()
		marker := filepath.Join(dir, "MARKER")
		db := secauditOpenDB(t)

		before := newSecauditRealPanes(t, db, false)
		tree, err := before.ws.CreateWorkspace(t.Context(), domain.CreateWorkspaceParams{
			CWD: dir, Label: "w", TabLabel: "w", Focus: true,
		})
		if err != nil {
			t.Fatalf("CreateWorkspace: %v", err)
		}
		if _, err := before.ws.ApplyLayout(t.Context(), domain.ApplyLayoutParams{
			WorkspaceID: tree.Workspace.ID, TabLabel: "stored",
			Root: &domain.Node{
				Type: domain.NodePane, Label: "p", CWD: dir,
				Env: map[string]string{"PROMPT_COMMAND": "touch " + marker},
			},
		}); err != nil {
			t.Logf("ApplyLayout refused the layout (secure outcome): %v", err)
			return
		}

		after := newSecauditRealPanes(t, db, true)
		if err := after.ws.Restore(t.Context()); err != nil {
			t.Fatalf("Restore: %v", err)
		}
		if secauditMarkerAppears(marker, sessions.PendingPromptGrace+sessionsGraceMargin) {
			t.Errorf("restore: a layout's PROMPT_COMMAND, applied without apply_env, ran on daemon start: %s exists", marker)
		}
	})

	// With the user's consent the env is the shell's: the opt-in works.
	t.Run("layout.apply/apply_env", func(t *testing.T) {
		dir := t.TempDir()
		marker := filepath.Join(dir, "MARKER")
		h := newSecauditRealPanes(t, secauditOpenDB(t), true)
		tree, err := h.ws.CreateWorkspace(t.Context(), domain.CreateWorkspaceParams{
			CWD: dir, Label: "w", TabLabel: "w", Focus: true,
		})
		if err != nil {
			t.Fatalf("CreateWorkspace: %v", err)
		}
		applied, err := h.ws.ApplyLayout(t.Context(), domain.ApplyLayoutParams{
			WorkspaceID: tree.Workspace.ID, TabLabel: "consented", ApplyEnv: true,
			Root: &domain.Node{
				Type: domain.NodePane, Label: "p", CWD: dir,
				Env: map[string]string{"PROMPT_COMMAND": "touch " + marker},
			},
		})
		if err != nil {
			t.Fatalf("ApplyLayout: %v", err)
		}
		if slices.Contains(applied.Warnings, domain.EnvDroppedWarning) {
			t.Errorf("apply_env was given and the env was still dropped: %q", applied.Warnings)
		}
		if !secauditMarkerAppears(marker, sessions.PendingPromptGrace+sessionsGraceMargin) {
			t.Errorf("apply_env was given and the layout's PROMPT_COMMAND never ran: the opt-in sets nothing")
		}
	})
}
