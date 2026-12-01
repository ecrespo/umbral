//go:build linux

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/ecrespo/umbral/internal/bus"
	"github.com/ecrespo/umbral/internal/integrations/adapters/proctree"
	"github.com/ecrespo/umbral/internal/sessions"
	"github.com/ecrespo/umbral/internal/sessions/adapters/blockstore"
	"github.com/ecrespo/umbral/internal/sessions/adapters/ghostty"
	"github.com/ecrespo/umbral/internal/sessions/adapters/pty"
	"github.com/ecrespo/umbral/internal/sessions/adapters/shellinteg"
	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	sessports "github.com/ecrespo/umbral/internal/sessions/ports"
	"github.com/ecrespo/umbral/internal/store"
)

// Lead L13 of the 2026-11-30 security audit (T-HRD-36): a process left behind in a thread
// shell's POSIX session, holding no descriptor on the PTY, outlives the shell. It was answered as
// the user's once the shell was recorded exited; the shell now stays listed while its session
// holds a live process, and only then.
//
// The verdict is computed exactly as cmd/umbrald/main.go wires it:
// agentPeer(sessionService.AgentShellPIDs, proctree.Ancestors, sessionOf(...)).

// TestASurvivorOfAnExitedShellIsStillAnAgentPeer_REQ_ORC_004 asserts the secure invariant: a
// process still in the session of a thread's exited shell is still taken for an agent's, and the
// exited shell stops counting once that process is gone.
func TestASurvivorOfAnExitedShellIsStillAnAgentPeer_REQ_ORC_004(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skipf("bash is not installed: %v", err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("SHELL", bash)
	t.Setenv("BASH_ENV", "")
	t.Setenv("ENV", "")

	db, err := store.Open(t.Context(), store.Options{Path: filepath.Join(t.TempDir(), "umbral.db")})
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	eventBus := bus.New()
	t.Cleanup(eventBus.Close)
	blocks, err := blockstore.New(db)
	if err != nil {
		t.Fatalf("blockstore.New: %v", err)
	}
	t.Cleanup(func() { _ = blocks.Close() })
	svc, err := sessions.New(sessions.Config{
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
	t.Cleanup(svc.Shutdown)

	newThread := func(cwd string) string {
		id := store.NewID(store.PrefixThread)
		if _, err := db.DB().ExecContext(t.Context(),
			`INSERT INTO threads (id, cwd, created_at, updated_at) VALUES (?, ?, 1, 1)`, id, cwd); err != nil {
			t.Fatal(err)
		}
		return id
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()

	// 1. The thread's shell starts a survivor: a background job that ignores SIGHUP and holds
	//    no descriptor on the PTY slave (stdin/stdout/stderr and bash's fd 255 redirected).
	cwd := t.TempDir()
	threadID := newThread(cwd)
	pidFile := filepath.Join(cwd, "survivor.pid")
	run, err := svc.RunForThread(ctx, threadID, cwd,
		`( trap '' HUP; echo $BASHPID > `+pidFile+`; exec sleep 120 ) </dev/null >/dev/null 2>&1 255>&- & disown`)
	if err != nil {
		t.Fatalf("RunForThread: %v", err)
	}
	survivor := 0
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if b, err := os.ReadFile(pidFile); err == nil && len(strings.TrimSpace(string(b))) > 0 {
			survivor, _ = strconv.Atoi(strings.TrimSpace(string(b)))
			break
		}
	}
	if survivor <= 0 {
		t.Fatal("the survivor never wrote its pid")
	}
	t.Cleanup(func() { _ = syscall.Kill(survivor, syscall.SIGKILL) })

	shellPID, ok := svc.ShellPID(run.Block.SessionID)
	if !ok {
		shells := svc.AgentShellPIDs()
		if len(shells) != 1 {
			t.Fatalf("cannot find the thread shell's pid (AgentShellPIDs=%v)", shells)
		}
		shellPID = shells[0]
	}
	if sid, err := unix.Getsid(survivor); err != nil || sid != shellPID {
		t.Fatalf("survivor %d: sid %d (%v), want the thread shell %d", survivor, sid, err, shellPID)
	}
	insideAnAgent := agentPeer(svc.AgentShellPIDs, proctree.Ancestors, sessionOf())
	t.Logf("thread shell pid %d, survivor pid %d (sid %d); while the shell lives: agent peer = %v",
		shellPID, survivor, shellPID, insideAnAgent(survivor))

	// 2. The shell exits (killed here; `exit` typed by the agent has the same effect).
	if err := syscall.Kill(shellPID, syscall.SIGKILL); err != nil {
		t.Fatalf("kill the thread shell: %v", err)
	}
	exited := false
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if s, err := svc.Get(ctx, run.Block.SessionID); err == nil && s.State == sessdomain.StateExited {
			exited = true
			break
		}
	}
	if !exited {
		t.Fatalf("the thread's session was never recorded exited (a survivor may still hold the PTY slave)")
	}
	if err := syscall.Kill(survivor, 0); err != nil {
		t.Fatalf("the survivor did not outlive the shell: %v", err)
	}
	t.Logf("after the shell exited: survivor alive, parent chain %v, sid still %d, AgentShellPIDs=%v",
		proctree.Ancestors(survivor), shellPID, svc.AgentShellPIDs())

	// 3a. No other agent shell alive.
	if !insideAnAgent(survivor) {
		t.Errorf("L13 CONFIRMED (no other agent live): survivor %d in the exited thread shell's session %d "+
			"is answered as the user's, not as an agent peer", survivor, shellPID)
	}

	// 3b. Another thread's shell alive.
	otherCWD := t.TempDir()
	if _, err := svc.RunForThread(ctx, newThread(otherCWD), otherCWD, "true"); err != nil {
		t.Fatalf("RunForThread (second thread): %v", err)
	}
	if !insideAnAgent(survivor) {
		t.Errorf("L13 CONFIRMED (another agent live, AgentShellPIDs=%v): survivor %d is answered as the "+
			"user's, not as an agent peer", svc.AgentShellPIDs(), survivor)
	}

	// 4. Once the survivor is gone the exited shell no longer counts: its pid, reaped, may be
	//    reused by a process of the user's.
	if err := syscall.Kill(survivor, syscall.SIGKILL); err != nil {
		t.Fatalf("kill the survivor: %v", err)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if !slices.Contains(svc.AgentShellPIDs(), shellPID) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the exited shell %d is still listed after its session emptied: %v", shellPID, svc.AgentShellPIDs())
		}
	}
}
