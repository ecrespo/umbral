package integration_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ecrespo/umbral/internal/sessions"
	"github.com/ecrespo/umbral/internal/sessions/domain"
	"github.com/ecrespo/umbral/internal/store"
)

// thread inserts the thread row a thread's PTY and its blocks hold foreign keys against.
func thread(t *testing.T, h *harness, cwd string) string {
	t.Helper()
	id := store.NewID(store.PrefixThread)
	if _, err := h.store.DB().ExecContext(t.Context(),
		`INSERT INTO threads (id, cwd, created_at, updated_at) VALUES (?, ?, 1, 1)`, id, cwd); err != nil {
		t.Fatal(err)
	}
	return id
}

// TestRunCommandCreatesAgentBlock_REQ_AGT_003: run_command runs in a PTY dedicated to the
// thread — a session whose owner is the thread and whose input belongs to the agent, created
// on first use and reused after — and is recorded as a block with origin agent and the
// thread's id, whose exit code and output come back to the caller.
func TestRunCommandCreatesAgentBlock_REQ_AGT_003(t *testing.T) {
	h := newHarness(t)
	cwd := t.TempDir()
	threadID := thread(t, h, cwd)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()

	run, err := h.RunForThread(ctx, threadID, cwd, `printf 'agent says hi\n'; sh -c 'exit 4'`)
	if err != nil {
		t.Fatal(err)
	}
	b := run.Block
	switch {
	case b.Origin != domain.OriginAgent || b.ThreadID != threadID:
		t.Errorf("block origin %q thread %q, want agent and %s", b.Origin, b.ThreadID, threadID)
	case b.State != domain.BlockFinished || b.ExitCode == nil || *b.ExitCode != 4:
		t.Errorf("block %s exit %v, want finished with 4", b.State, b.ExitCode)
	case !strings.Contains(run.Output, "agent says hi"):
		t.Errorf("output = %q", run.Output)
	case !strings.Contains(b.Command, "agent says hi"):
		t.Errorf("command = %q", b.Command)
	}

	var origin, rowThread, owner, inputOwner string
	if err := h.store.DB().QueryRowContext(t.Context(), `
		SELECT b.origin, b.thread_id, s.owner_thread_id, s.input_owner
		FROM blocks b JOIN sessions s ON s.id = b.session_id WHERE b.id = ?`, b.ID).
		Scan(&origin, &rowThread, &owner, &inputOwner); err != nil {
		t.Fatal(err)
	}
	if origin != "agent" || rowThread != threadID || owner != threadID || inputOwner != "agent" {
		t.Errorf("rows: origin %s thread %s owner %s input %s", origin, rowThread, owner, inputOwner)
	}

	got, err := h.Get(t.Context(), b.SessionID)
	if err != nil || got.OwnerThreadID != threadID || got.InputOwner != domain.InputOwnerAgent {
		t.Errorf("session.get = %+v, %v; want the thread as owner and the agent holding input", got, err)
	}
	listed, err := h.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, sess := range listed {
		if sess.ID == b.SessionID && sess.OwnerThreadID != threadID {
			t.Errorf("session.list shows the thread's PTY with owner %q", sess.OwnerThreadID)
		}
	}

	again, err := h.RunForThread(ctx, threadID, cwd, "printf 'second\\n'")
	if err != nil {
		t.Fatal(err)
	}
	if again.Block.SessionID != b.SessionID {
		t.Error("a second command got a new PTY instead of the thread's")
	}
	if err := h.Input(t.Context(), b.SessionID, []byte("echo human\n"), domain.InputOwnerHuman); !isInputLocked(err) {
		t.Errorf("a human typed into the agent's PTY: %v", err)
	}
	for _, bad := range []string{"", "echo a\necho b", "echo a\r"} {
		if _, err := h.RunForThread(ctx, threadID, cwd, bad); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%q: err = %v, want ErrValidation", bad, err)
		}
	}
}

// TestKillForegroundUnder500ms_REQ_AGT_007: cancelling a running command kills what it launched
// in under 500 ms — its process group, not the thread's shell — and the block closes; the
// same PTY runs the next command.
func TestKillForegroundUnder500ms_REQ_AGT_007(t *testing.T) {
	h := newHarness(t)
	cwd := t.TempDir()
	threadID := thread(t, h, cwd)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	if _, err := h.RunForThread(ctx, threadID, cwd, "true"); err != nil {
		t.Fatal(err)
	}

	runCtx, stop := context.WithCancel(ctx)
	type outcome struct {
		run domain.AgentRun
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		run, err := h.RunForThread(runCtx, threadID, cwd, "sleep 3171 & wait")
		done <- outcome{run, err}
	}()
	time.Sleep(500 * time.Millisecond)
	stopped := time.Now()
	stop()
	var got outcome
	select {
	case got = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the cancelled command did not return")
	}
	if took := time.Since(stopped); took > 500*time.Millisecond {
		t.Errorf("cancel took %v, want under 500 ms", took)
	}
	if !errors.Is(got.err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", got.err)
	}
	after, err := h.RunForThread(ctx, threadID, cwd, "pgrep -f 'sleep 3171' || echo gone")
	if err != nil {
		t.Fatalf("the thread's PTY did not survive the cancel: %v", err)
	}
	if !strings.Contains(after.Output, "gone") {
		t.Errorf("the command's children outlived the cancel: %q", after.Output)
	}

	// A command in the foreground, with no job of its own.
	fgCtx, fgStop := context.WithCancel(ctx)
	go func() { time.Sleep(500 * time.Millisecond); fgStop() }()
	start := time.Now()
	fg, err := h.RunForThread(fgCtx, threadID, cwd, "sleep 3172")
	if !errors.Is(err, context.Canceled) || time.Since(start) > 1500*time.Millisecond {
		t.Errorf("foreground cancel: err %v after %v", err, time.Since(start))
	}
	if fg.Block.ExitCode == nil || *fg.Block.ExitCode == 0 {
		t.Errorf("the killed command's block = %+v, want a non-zero exit", fg.Block)
	}
	if _, err := h.RunForThread(ctx, threadID, cwd, "true"); err != nil {
		t.Errorf("the PTY after a foreground cancel: %v", err)
	}

	// A command that ignores SIGTERM is killed 300 ms later, still inside the budget.
	stubCtx, stubStop := context.WithCancel(ctx)
	go func() { time.Sleep(500 * time.Millisecond); stubStop() }()
	start = time.Now()
	if _, err := h.RunForThread(stubCtx, threadID, cwd, "sh -c \"trap '' TERM; sleep 3173\""); !errors.Is(err, context.Canceled) {
		t.Errorf("TERM-ignoring cancel: err %v", err)
	}
	if took := time.Since(start) - 500*time.Millisecond; took > 500*time.Millisecond {
		t.Errorf("a command ignoring SIGTERM took %v to stop", took)
	}
	gone, err := h.RunForThread(ctx, threadID, cwd, "pgrep -f 'sleep 3173' || echo gone")
	if err != nil || !strings.Contains(gone.Output, "gone") {
		t.Errorf("the TERM-ignoring command survived: %q, %v", gone.Output, err)
	}

	// A loop of builtins: no child to kill, so the shell itself is interrupted.
	loopCtx, loopStop := context.WithCancel(ctx)
	go func() { time.Sleep(500 * time.Millisecond); loopStop() }()
	if _, err := h.RunForThread(loopCtx, threadID, cwd, "while :; do :; done"); !errors.Is(err, context.Canceled) {
		t.Errorf("loop cancel: err %v", err)
	}
	after2, err := h.RunForThread(ctx, threadID, cwd, "echo still-here")
	if err != nil || !strings.Contains(after2.Output, "still-here") {
		t.Errorf("the PTY after cancelling a builtin loop: %q, %v", after2.Output, err)
		dumpThreadPTY(t, h, threadID)
	}
}

// TestACancelBeforeTheCommandStartsStillStopsIt_REQ_AGT_007: a run cancelled before the shell
// has started its command — no OSC 133;C yet — is stopped once it does. Signalled at once,
// the interrupt reached a shell that had not begun the loop and was lost, so the loop ran for
// good and held the PTY: the macOS runner's slowness made that window wide enough to hit.
func TestACancelBeforeTheCommandStartsStillStopsIt_REQ_AGT_007(t *testing.T) {
	h := newHarness(t)
	cwd := t.TempDir()
	threadID := thread(t, h, cwd)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	if _, err := h.RunForThread(ctx, threadID, cwd, "true"); err != nil {
		t.Fatal(err)
	}
	// Several rounds, because what decides the outcome is where the shell is when the signal
	// lands.
	for round := range 5 {
		for _, command := range []string{"while :; do :; done", "sleep 3174"} {
			early, stop := context.WithCancel(ctx)
			stop()
			if _, err := h.RunForThread(early, threadID, cwd, command); !errors.Is(err, context.Canceled) {
				t.Errorf("%s: err %v", command, err)
			}
			next, done := context.WithTimeout(ctx, 10*time.Second)
			after, err := h.RunForThread(next, threadID, cwd, "echo still-here")
			done()
			if err != nil || !strings.Contains(after.Output, "still-here") {
				dumpThreadPTY(t, h, threadID)
				t.Fatalf("after cancelling %q before it started (round %d): %q, %v", command, round, after.Output, err)
			}
		}
	}
}

// TestALateInterruptDoesNotEatTheNextCommand_REQ_AGT_007: a cancelled command is interrupted
// again while its PTY stays silent, and one of those interrupts can reach the shell after the
// command has ended but before the daemon has read the block's close. bash and zsh keep it
// pending and spend it on the next line they parse, dropping its first byte: `echo still-here`
// ran as `cho still-here` (T-HRD-03; CI run 39181065284). Interrupting every millisecond makes
// that race frequent instead of rare, so the next command must still arrive whole.
func TestALateInterruptDoesNotEatTheNextCommand_REQ_AGT_007(t *testing.T) {
	h := newHarnessForShell(t, "bash", func(cfg *sessions.Config) { cfg.AgentInterruptEvery = time.Millisecond })
	cwd := t.TempDir()
	threadID := thread(t, h, cwd)
	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
	defer cancel()
	for round := range 40 {
		early, stop := context.WithCancel(ctx)
		stop()
		if _, err := h.RunForThread(early, threadID, cwd, "sleep 3174"); !errors.Is(err, context.Canceled) {
			t.Fatalf("round %d: the cancelled run: %v", round, err)
		}
		next, done := context.WithTimeout(ctx, 10*time.Second)
		after, err := h.RunForThread(next, threadID, cwd, "echo still-here")
		done()
		if err != nil || after.Block.Command != "echo still-here" || !strings.Contains(after.Output, "still-here") {
			dumpThreadPTY(t, h, threadID)
			t.Fatalf("round %d: the command after a cancel ran as %q: %q, %v", round, after.Block.Command, after.Output, err)
		}
	}
}

// TestAPromptHookIsNotTakenForTheNextCommand_REQ_AGT_003: with a hook of the user's own in
// bash's PROMPT_COMMAND — Starship, direnv — the empty line typed after a cancel must not open
// a block. The integration armed its DEBUG trap at the end of one prompt and kept it armed
// through the next PROMPT_COMMAND, so an empty line ran the hook as a "command": a block named
// after it opened, took the agent's claim, and the agent's real command ran unrecorded.
//
// Not parallel: it gives the package's shells bash and a home whose ~/.bashrc sets the hook.
func TestAPromptHookIsNotTakenForTheNextCommand_REQ_AGT_003(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skipf("bash is not installed: %v", err)
	}
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte("myhook() { :; }\nPROMPT_COMMAND=myhook\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("SHELL", bash)
	h := newHarnessForShell(t, "bash", func(cfg *sessions.Config) { cfg.AgentInterruptEvery = time.Millisecond })
	cwd := t.TempDir()
	threadID := thread(t, h, cwd)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	for round := range 5 {
		early, stop := context.WithCancel(ctx)
		stop()
		if _, err := h.RunForThread(early, threadID, cwd, "sleep 3174"); !errors.Is(err, context.Canceled) {
			t.Fatalf("round %d: the cancelled run: %v", round, err)
		}
		next, done := context.WithTimeout(ctx, 10*time.Second)
		after, err := h.RunForThread(next, threadID, cwd, "echo still-here")
		done()
		if err != nil || after.Block.Command != "echo still-here" || !strings.Contains(after.Output, "still-here") {
			dumpThreadPTY(t, h, threadID)
			t.Fatalf("round %d: the run after a cancel recorded %q: %q, %v", round, after.Block.Command, after.Output, err)
		}
	}
}

// TestParallelFirstUsesShareOnePTY_REQ_AGT_003: two commands of a thread that has no PTY yet,
// started together, end up in one PTY — the thread's — rather than one each.
func TestParallelFirstUsesShareOnePTY_REQ_AGT_003(t *testing.T) {
	h := newHarness(t)
	cwd := t.TempDir()
	threadID := thread(t, h, cwd)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()

	type outcome struct {
		run domain.AgentRun
		err error
	}
	results := make(chan outcome, 2)
	for range 2 {
		go func() {
			var run domain.AgentRun
			var err error
			for range 200 {
				run, err = h.RunForThread(ctx, threadID, cwd, "true")
				if !errors.Is(err, sessions.ErrAgentBusy) {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			results <- outcome{run, err}
		}()
	}
	a, b := <-results, <-results
	if a.err != nil || b.err != nil {
		t.Fatalf("errs: %v, %v", a.err, b.err)
	}
	if a.run.Block.SessionID != b.run.Block.SessionID {
		t.Error("two first uses of one thread made two PTYs")
	}
	if !a.run.Persisted || !b.run.Persisted {
		t.Error("a stored block was reported as not persisted")
	}
}

// dumpThreadPTY logs the thread's screen and its shell's version, for a cancel that left the
// PTY in a state the assertion cannot describe — the failures it exists for were seen only on
// the macOS runner.
func dumpThreadPTY(t *testing.T, h *harness, threadID string) {
	t.Helper()
	if out, err := exec.CommandContext(t.Context(), h.shell, "--version").Output(); err == nil {
		t.Logf("shell %s: %s", h.shell, strings.SplitN(string(out), "\n", 2)[0])
	}
	sessions, err := h.List(t.Context())
	if err != nil {
		t.Logf("list: %v", err)
		return
	}
	for _, s := range sessions {
		if s.OwnerThreadID != threadID {
			continue
		}
		snap, err := h.Snapshot(t.Context(), s.ID)
		if err != nil {
			t.Logf("snapshot: %v", err)
			continue
		}
		data := snap.Data
		if len(data) > 3000 {
			data = data[len(data)-3000:]
		}
		t.Logf("the thread's screen (%s): %q", s.ID, data)
	}
}

// TestAThreadsPTYFollowsItsCwd_REQ_WT_002: the thread's PTY is its own while its cwd stays the
// same, and when the cwd changes — the thread moved into its worktree, or back out — the old
// shell is closed and the next command runs in a new one started there.
func TestAThreadsPTYFollowsItsCwd_REQ_WT_002(t *testing.T) {
	h := newHarness(t)
	repo, worktree := t.TempDir(), t.TempDir()
	threadID := thread(t, h, repo)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()

	first, err := h.RunForThread(ctx, threadID, repo, `pwd`)
	if err != nil {
		t.Fatal(err)
	}
	again, err := h.RunForThread(ctx, threadID, repo, `cd /; pwd`)
	if err != nil {
		t.Fatal(err)
	}
	if again.Block.SessionID != first.Block.SessionID {
		t.Fatal("one cwd, two PTYs")
	}
	moved, err := h.RunForThread(ctx, threadID, worktree, `pwd`)
	if err != nil {
		t.Fatal(err)
	}
	if moved.Block.SessionID == first.Block.SessionID {
		t.Fatal("the thread's new cwd reused the old PTY")
	}
	if !strings.Contains(moved.Output, worktree) {
		t.Fatalf("the command ran in %q, want %s", moved.Output, worktree)
	}
	old, err := h.Get(t.Context(), first.Block.SessionID)
	if err != nil || old.State != domain.StateExited {
		t.Fatalf("the old PTY is %+v (%v), want exited", old.State, err)
	}
}

// TestAgentShellsAreKnown_REQ_ORC_004: the daemon knows which shells are an agent's terminal —
// a thread's live PTY — so the API can refuse what such a terminal may not ask; a user's own
// pane is not one, and a thread's closed PTY no longer is.
func TestAgentShellsAreKnown_REQ_ORC_004(t *testing.T) {
	h := newHarness(t)
	cwd := t.TempDir()
	threadID := thread(t, h, cwd)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()

	user, err := h.Create(ctx, domain.CreateParams{CWD: cwd, Size: domain.Size{Cols: 80, Rows: 24}})
	if err != nil {
		t.Fatal(err)
	}
	run, err := h.RunForThread(ctx, threadID, cwd, `echo $$`)
	if err != nil {
		t.Fatal(err)
	}
	agentPID, ok := h.ShellPID(run.Block.SessionID)
	if !ok || !strings.Contains(run.Output, strconv.Itoa(agentPID)) {
		t.Fatalf("the thread's shell is pid %d (%v), and said %q", agentPID, ok, run.Output)
	}
	userPID, _ := h.ShellPID(user.ID)
	shells := h.AgentShellPIDs()
	if !slices.Contains(shells, agentPID) || slices.Contains(shells, userPID) {
		t.Fatalf("agent shells %v: want the thread's %d and not the user's %d", shells, agentPID, userPID)
	}

	if err := h.Close(ctx, run.Block.SessionID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for slices.Contains(h.AgentShellPIDs(), agentPID) {
		if time.Now().After(deadline) {
			t.Fatal("a closed thread PTY is still an agent's terminal")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestAZshThreadKeepsAnUnterminatedLastLine_REQ_AGT_007: zsh's PROMPT_SP writes a mark, spaces
// and a carriage return before each prompt, which erased a last line printed without a
// newline from what run_command returned. A session the daemon owns for a thread turns the
// option off after the user's rc, so `printf x` comes back as `x`; a user's own zsh pane keeps
// the option (delta `2026-10-zsh-prompt-sp`, Q9 of `2026-10-hrd02-open-questions`).
func TestAZshThreadKeepsAnUnterminatedLastLine_REQ_AGT_007(t *testing.T) {
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skipf("zsh is not installed: %v", err)
	}
	h := newHarnessForShell(t, "zsh", func(c *sessions.Config) { c.DefaultShell = zsh })
	cwd := t.TempDir()
	threadID := thread(t, h, cwd)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()

	run, err := h.RunForThread(ctx, threadID, cwd, "printf x")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimRight(run.Output, "\r\n"); got != "x" {
		t.Errorf("printf x in a zsh thread returned %q, want %q", run.Output, "x")
	}
	opt, err := h.RunForThread(ctx, threadID, cwd, "echo promptsp=$options[promptsp]")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(opt.Output, "promptsp=off") {
		t.Errorf("the thread's zsh reports %q, want PROMPT_SP off", opt.Output)
	}

	pane := h.create(t, domain.CreateParams{ShellIntegration: true})
	waitUntilArmed(t, h, pane.ID)
	typeCommand(t, h, pane.ID, "echo pane-promptsp=$options[promptsp]")
	if !waitForScreen(t, h, pane.ID, "pane-promptsp=on") {
		t.Error("a user's zsh pane lost PROMPT_SP")
	}
}

// TestAZshThreadKeepsPromptSPOffUnderAFramework_REQ_AGT_007: a prompt framework that turns
// PROMPT_SP back on from its own precmd hook, every prompt, does not bring the lost last line
// back — neither one its rc registers nor one a lazy loader appends after the bootstrap's own
// hook at the first prompt.
func TestAZshThreadKeepsPromptSPOffUnderAFramework_REQ_AGT_007(t *testing.T) {
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skipf("zsh is not installed: %v", err)
	}
	for name, rcText := range map[string]string{
		"registered by the rc": "setopt PROMPT_SP\nautoload -Uz add-zsh-hook\n__framework() { setopt PROMPT_SP }\nadd-zsh-hook precmd __framework\n",
		"appended late": "autoload -Uz add-zsh-hook\n__late() { setopt PROMPT_SP }\n" +
			"__defer() { precmd_functions+=(__late); add-zsh-hook -d precmd __defer }\nadd-zsh-hook precmd __defer\n",
	} {
		t.Run(name, func(t *testing.T) { zshFrameworkRun(t, zsh, rcText) })
	}
}

func zshFrameworkRun(t *testing.T, zsh, rcText string) {
	rc := t.TempDir()
	if err := os.WriteFile(filepath.Join(rc, ".zshrc"), []byte(rcText), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZDOTDIR", rc)
	h := newHarnessForShell(t, "zsh", func(c *sessions.Config) { c.DefaultShell = zsh })
	cwd := t.TempDir()
	threadID := thread(t, h, cwd)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()

	for range 3 {
		run, err := h.RunForThread(ctx, threadID, cwd, "printf x")
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimRight(run.Output, "\r\n"); got != "x" {
			t.Fatalf("printf x under a framework returned %q, want %q", run.Output, "x")
		}
	}
}

// TestAZshThreadReadsCommentsAsBashDoes_REQ_SEC_005: a session the daemon owns for a thread turns
// zsh's interactive_comments on after the user's rc, so a line reads there as the destructive
// floor's bash parser reads it: `true # ; echo ran-hash` runs no second command (T-HRD-25, lead
// L02 of the 2026-11-30 audit; the floor also reads the line as a zsh without the option would).
func TestAZshThreadReadsCommentsAsBashDoes_REQ_SEC_005(t *testing.T) {
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skipf("zsh is not installed: %v", err)
	}
	h := newHarnessForShell(t, "zsh", func(c *sessions.Config) { c.DefaultShell = zsh })
	cwd := t.TempDir()
	threadID := thread(t, h, cwd)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()

	run, err := h.RunForThread(ctx, threadID, cwd, "true # ; echo ran-hash")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(run.Output, "ran-hash") {
		t.Errorf("the thread's zsh ran what bash reads as a comment: %q", run.Output)
	}
	opt, err := h.RunForThread(ctx, threadID, cwd, "echo ic=$options[interactivecomments]")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(opt.Output, "ic=on") {
		t.Errorf("the thread's zsh reports %q, want interactive_comments on", opt.Output)
	}
}
