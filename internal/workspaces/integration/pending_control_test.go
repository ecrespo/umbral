//go:build !windows

package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/ecrespo/umbral/internal/bus"
	"github.com/ecrespo/umbral/internal/sessions"
	"github.com/ecrespo/umbral/internal/sessions/adapters/blockstore"
	"github.com/ecrespo/umbral/internal/sessions/adapters/ghostty"
	"github.com/ecrespo/umbral/internal/sessions/adapters/pty"
	"github.com/ecrespo/umbral/internal/sessions/adapters/shellinteg"
	sessports "github.com/ecrespo/umbral/internal/sessions/ports"
	"github.com/ecrespo/umbral/internal/store"
	"github.com/ecrespo/umbral/internal/workspaces"
	"github.com/ecrespo/umbral/internal/workspaces/adapters/treestore"
	"github.com/ecrespo/umbral/internal/workspaces/domain"
	wsports "github.com/ecrespo/umbral/internal/workspaces/ports"
)

// Security audit 2026-11-30, lead L10 (T-HRD-33): a pending command is typed into a real
// bash's line editor, which acts on a control character inside an argument even though the
// argument is single-quoted.

// secauditRealPanes is the workspaces service wired to the real sessions module, the way
// cmd/umbrald wires it, over one database.
type secauditRealPanes struct {
	ws       *workspaces.Service
	sessions *sessions.Service
	db       *store.Store
	bash     string
}

// newSecauditRealPanes starts the real sessions service. Every XDG directory and HOME the
// shell could read is a temporary directory, and every shell is stopped by Shutdown.
func newSecauditRealPanes(t *testing.T, db *store.Store, terminals bool) *secauditRealPanes {
	t.Helper()

	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skipf("bash is not installed: %v", err)
	}
	eventBus := bus.New()
	t.Cleanup(eventBus.Close)

	blocks, err := blockstore.New(db)
	if err != nil {
		t.Fatalf("blockstore.New: %v", err)
	}
	t.Cleanup(func() { _ = blocks.Close() })

	sess, err := sessions.New(sessions.Config{
		Store: db, Bus: eventBus, NewPTY: pty.Open, NewEmu: ghostty.NewEmulator,
		Bootstrap:  shellinteg.Adapter{Dir: t.TempDir()},
		Blocks:     blocks,
		NewScanner: func() sessports.Scanner { return shellinteg.NewScanner() },
		Host:       "secaudit-host",
		SocketPath: "/nonexistent/umbral/umbral.sock",
		BinPath:    "/nonexistent/bin/umb",
	})
	if err != nil {
		t.Fatalf("sessions.New: %v", err)
	}
	t.Cleanup(sess.Shutdown)

	tree, err := treestore.New(db)
	if err != nil {
		t.Fatalf("treestore.New: %v", err)
	}
	cfg := workspaces.Config{Tree: tree, Bus: eventBus, Shell: bash}
	if terminals {
		var term wsports.Terminals = sess
		cfg.Terminals = term
	}
	ws, err := workspaces.New(cfg)
	if err != nil {
		t.Fatalf("workspaces.New: %v", err)
	}
	return &secauditRealPanes{ws: ws, sessions: sess, db: db, bash: bash}
}

func secauditOpenDB(t *testing.T) *store.Store {
	t.Helper()
	db, err := store.Open(t.Context(), store.Options{Path: filepath.Join(t.TempDir(), "umbral.db")})
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// secauditIsolateShellEnv gives the shells an empty home and config of their own.
func secauditIsolateShellEnv(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("BASH_ENV", "")
	t.Setenv("ENV", "")
	t.Setenv("PROMPT_COMMAND", "")
}

// secauditMarkerAppears waits up to d for path to exist.
func secauditMarkerAppears(path string, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

// TestAPendingCommandCarriesNoControlCharacter_REQ_TERM_011 asserts the secure invariant: a
// command a layout (or a restored pane) carries is only typed, so nothing runs before the user
// presses Enter, even when an argument holds Ctrl-U and a carriage return. FAIL = L10 confirmed.
func TestAPendingCommandCarriesNoControlCharacter_REQ_TERM_011(t *testing.T) {
	secauditIsolateShellEnv(t)

	// An argument that, typed into readline, erases the line so far (0x15, unix-line-discard)
	// and submits its own text (CR). The quoting puts it inside '...', which readline ignores.
	hostile := func(marker string) []string {
		return []string{"true", "\x15touch " + marker + "\r"}
	}

	t.Run("layout.apply", func(t *testing.T) {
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
			Root: &domain.Node{Type: domain.NodePane, Label: "p", CWD: dir, Command: hostile(marker)},
		})
		// Accepted, as `layout.export` writes such a pane, and left pending (REQ-CLI-006).
		if err != nil {
			t.Fatalf("ApplyLayout: %v", err)
		}
		if len(applied.Panes) != 1 || !applied.Panes[0].CommandPending {
			t.Fatalf("ApplyLayout: %+v, want one pane with its command pending", applied.Panes)
		}

		// No session.input is ever sent. Past PendingPromptGrace plus margin.
		if secauditMarkerAppears(marker, sessions.PendingPromptGrace+sessionsGraceMargin) {
			t.Errorf("L10 (layout.apply): %s was created without any Enter from the user", marker)
		}
	})

	t.Run("restore", func(t *testing.T) {
		dir := t.TempDir()
		marker := filepath.Join(dir, "MARKER")
		db := secauditOpenDB(t)

		// The pane is stored by a service with no terminals, as a previous daemon's rows would
		// be: `pane.split` runs a command as an argv, where a control character is only a byte,
		// and keeps it — or an older daemon applied a layout before the refusal existed.
		before := newSecauditRealPanes(t, db, false)
		tree, err := before.ws.CreateWorkspace(t.Context(), domain.CreateWorkspaceParams{
			CWD: dir, Label: "w", TabLabel: "w", Focus: true,
		})
		if err != nil {
			t.Fatalf("CreateWorkspace: %v", err)
		}
		if _, _, err := before.ws.SplitPane(t.Context(), domain.SplitParams{
			PaneID: tree.RootPane.ID, Direction: domain.SplitRight, CWD: dir, Command: hostile(marker),
		}); err != nil {
			t.Fatalf("SplitPane: %v", err)
		}

		after := newSecauditRealPanes(t, db, true)
		if err := after.ws.Restore(t.Context()); err != nil {
			t.Fatalf("Restore: %v", err)
		}
		if secauditMarkerAppears(marker, sessions.PendingPromptGrace+sessionsGraceMargin) {
			t.Errorf("L10 (restore): %s was created on daemon start without any Enter", marker)
		}
	})
}

// sessionsGraceMargin is the wait past sessions.PendingPromptGrace.
const sessionsGraceMargin = 4 * time.Second
