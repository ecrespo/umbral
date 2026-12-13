package sessions

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ecrespo/umbral/internal/sessions/domain"
	"github.com/ecrespo/umbral/internal/sessions/ports"
)

// launch decides what the child process actually is.
//
// Two shapes, and they are mutually exclusive on purpose. Without a command the child is
// the configured shell, with the integration bootstrap injected when there is one
// (REQ-BLK-005). With a command the child is that command and nothing is injected: the
// bootstrap works by sourcing a file into bash, zsh or fish, and an arbitrary program has
// nowhere to source it. Trying anyway would mean a `go test` that inherited a shell's
// prompt hooks, which is worse than no integration.
//
// argv[0] is resolved here, not in the PTY adapter, and the difference from
// `domain.CreateParams.Validate` is worth naming: that comment says "whether the shell is
// executable and the directory exists is an adapter's job", and it stands — the adapter
// still refuses a path it cannot execute. Resolving a *name* is a different question. It
// has to be answered against the child's own environment, because a portable layout may
// carry `env: {"PATH": "/opt/toolchain/bin"}` beside `command: ["mytool"]`, and the
// daemon's PATH is not where that layout said to look. The environment is assembled here,
// so this is where the answer lives.
func (s *Service) launch(ctx context.Context, id string, params domain.CreateParams) (program string, args, env []string, cleanup func() error, err error) {
	if len(params.Command) == 0 {
		var dir string
		args, env, dir, cleanup, err = s.bootstrap(id, params)
		if err != nil || !params.Confined {
			return params.Shell, args, env, cleanup, err
		}
		return s.confine(ctx, params, args, env, dir, cleanup)
	}

	if params.Confined {
		// Only a thread's own shell is confined; a command asked for confined must not run
		// as if it were.
		return "", nil, nil, nil, fmt.Errorf("%w: a session with a command cannot be confined", domain.ErrValidation)
	}
	env = environ(params.Env, s.umbralEnv(id, params.Pane, params.OwnerThreadID != ""))
	program, err = lookPath(params.Command[0], env)
	if err != nil {
		return "", nil, nil, nil, err
	}
	return program, params.Command[1:], env, nil, nil
}

// lookPath resolves a program name against the PATH the child will actually run with.
//
// `exec.LookPath` cannot be used: it reads the daemon's own PATH from the process
// environment, and the whole point here is that the caller may have declared a different
// one. A name that already carries a separator is a path and is returned as it stands, for
// the adapter to validate.
func lookPath(name string, env []string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("%w: command names no program", domain.ErrValidation)
	}
	if strings.ContainsAny(name, pathSeparators) {
		return name, nil
	}

	for _, dir := range filepath.SplitList(pathFrom(env)) {
		if dir == "" {
			// POSIX: an empty element means the working directory. Honouring it would let
			// a layout run whatever happens to sit in the directory it opens in, which is
			// the classic way a `.` on PATH becomes an execution primitive, so it is
			// skipped rather than resolved.
			continue
		}
		for _, candidate := range candidates(filepath.Join(dir, name), env) {
			info, err := os.Stat(candidate)
			if err != nil || info.IsDir() || !runnable(candidate, info) {
				continue
			}
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%w: command %q is not on the session's PATH", domain.ErrValidation, name)
}

// pathFrom reads PATH out of an assembled environment, taking the last assignment because
// that is what execve does with duplicates — and `environ` appends the caller's overrides
// after the daemon's own.
func pathFrom(env []string) string {
	path := ""
	for _, entry := range env {
		if key, value, ok := strings.Cut(entry, "="); ok && envKeyIs(key, "PATH") {
			path = value
		}
	}
	return path
}

// bootstrap assembles the child's argv and environment, injecting shell integration when
// the caller asked for it and the shell has a bootstrap (REQ-BLK-005).
//
// A shell with no bootstrap is not an error. The session starts without integration and
// REQ-BLK-003 marks it `integration: none` after five seconds, which is the degraded mode
// DD-002 describes.
func (s *Service) bootstrap(id string, params domain.CreateParams) (args, env []string, dir string, cleanup func() error, err error) {
	env = environ(params.Env, s.umbralEnv(id, params.Pane, params.OwnerThreadID != ""))

	if !params.ShellIntegration || s.cfg.Bootstrap == nil {
		return nil, env, "", nil, nil
	}

	args, extraEnv, dir, cleanup, err := s.cfg.Bootstrap.Prepare(params.Shell)
	if err != nil {
		s.cfg.Logger.Info("starting without shell integration",
			slog.String("shell", params.Shell), slog.Any("reason", err))
		return nil, env, "", nil, nil
	}
	return args, append(env, extraEnv...), dir, cleanup, nil
}

// confine replaces a thread's shell's command line by the one that runs it inside the sandbox
// (REQ-SBX-006). A shell that cannot be confined is not started: running it unconfined
// instead would give a `full-auto` thread the whole machine while it reads as confined.
func (s *Service) confine(ctx context.Context, params domain.CreateParams, args, env []string, dir string, cleanup func() error) (string, []string, []string, func() error, error) {
	fail := func(err error) (string, []string, []string, func() error, error) {
		if cleanup != nil {
			_ = cleanup()
		}
		return "", nil, nil, nil, err
	}
	if s.cfg.Confiner == nil {
		return fail(fmt.Errorf("%w: a confined shell was asked for and there is no sandbox", domain.ErrValidation))
	}
	var read []string
	if dir != "" {
		read = []string{dir}
	}
	argv, extra, release, err := s.cfg.Confiner.Confine(ctx, params.OwnerThreadID, read, append([]string{params.Shell}, args...))
	if err != nil {
		return fail(err)
	}
	if release != nil {
		// What the confiner made for this shell goes with it, after the shell's own files.
		bootstrap := cleanup
		cleanup = func() error {
			var first error
			if bootstrap != nil {
				first = bootstrap()
			}
			return errors.Join(first, release())
		}
	}
	if len(argv) == 0 {
		return fail(fmt.Errorf("%w: the sandbox gave no command to run", domain.ErrValidation))
	}
	return argv[0], argv[1:], append(env, extra...), cleanup, nil
}

// paneTerminal is what every pane says it is: the emulator that renders it (REQ-TERM-013).
// xterm-256color rather than a Ghostty-specific name because its terminfo entry is installed
// everywhere, and truecolor because REQ-TERM-002's conformance suite includes it.
var paneTerminal = []string{"TERM=xterm-256color", "COLORTERM=truecolor"}

// environ builds the child's environment: the daemon's own, then the pane's terminal, then
// the caller's overrides, then Umbral's own variables. Later entries win (os/exec keeps the
// last value of a duplicated key), so the daemon's own TERM — none under systemd or launchd,
// `screen` inside tmux — never reaches a pane, while a layout that declares one keeps it.
//
// Umbral's variables are not merely appended last: every inherited or declared one is dropped
// first (REQ-INT-001, Tech Design §5.2b). A daemon autostarted by `umb` inside another
// daemon's pane inherits that pane's UMBRAL_PANE_ID, and a layout can declare any of them; a
// session with no pane would otherwise keep either, and a hook in it would report for a pane
// it is not in.
func environ(overrides map[string]string, umbral []string) []string {
	env := []string{}
	for _, entry := range os.Environ() {
		if name, _, _ := strings.Cut(entry, "="); !umbralOwned[name] {
			env = append(env, entry)
		}
	}
	env = append(env, paneTerminal...)
	for key, value := range overrides {
		if !umbralOwned[key] {
			env = append(env, key+"="+value)
		}
	}
	return append(env, umbral...)
}

// umbralOwned is every variable only Umbral sets in a pane.
var umbralOwned = map[string]bool{
	"UMBRAL_SESSION": true, "UMBRAL_ENV": true, "UMBRAL_SESSION_ID": true,
	"UMBRAL_SOCKET_PATH": true, "UMBRAL_BIN_PATH": true,
	"UMBRAL_WORKSPACE_ID": true, "UMBRAL_TAB_ID": true, "UMBRAL_PANE_ID": true,
	"UMBRAL_AGENT_SESSION": true,
}

// umbralEnv is REQ-INT-001's variables for one session, leaving out the ones with no value: a
// thread's PTY is in no pane. UMBRAL_SESSION=1 is the marker every session carried before
// REQ-INT-001, kept so that nothing that tested for it breaks. UMBRAL_AGENT_SESSION=1 marks a
// session the daemon owns for a thread, which the zsh bootstrap reads to turn PROMPT_SP off.
func (s *Service) umbralEnv(id string, pane domain.PaneLocation, agent bool) []string {
	env := []string{"UMBRAL_SESSION=1", "UMBRAL_ENV=1", "UMBRAL_SESSION_ID=" + id}
	if agent {
		// Disable interactive pagers and credential prompts in agent-owned PTYs so commands
		// such as `git branch -a`, `git log`, `git diff`, or `gh` never block waiting for `q`.
		env = append(env,
			"UMBRAL_AGENT_SESSION=1",
			"PAGER=cat",
			"GIT_PAGER=cat",
			"GH_PAGER=cat",
			"GH_PROMPT_DISABLED=1",
			"MANPAGER=cat",
			"SYSTEMD_PAGER=cat",
			"AWS_PAGER=",
			"GIT_TERMINAL_PROMPT=0",
			"PIP_NO_INPUT=1",
			"LESS=-FRX",
		)
	}
	for _, v := range []struct{ name, value string }{
		{"UMBRAL_SOCKET_PATH", s.cfg.SocketPath},
		{"UMBRAL_BIN_PATH", s.cfg.BinPath},
		{"UMBRAL_WORKSPACE_ID", pane.WorkspaceID},
		{"UMBRAL_TAB_ID", pane.TabID},
		{"UMBRAL_PANE_ID", pane.PaneID},
	} {
		if v.value != "" {
			env = append(env, v.name+"="+v.value)
		}
	}
	return env
}

// replyTarget carries the emulator's answers to device queries back to the PTY.
//
// It exists because of an ordering problem: the emulator is built before the PTY, so it
// needs somewhere to send replies at a moment when the PTY it should reach does not exist
// yet. Replies that arrive before the PTY is attached are dropped, which is safe because
// nothing has been written to the emulator by then and so nothing can have asked anything.
type replyTarget struct {
	mu        sync.RWMutex
	pty       ports.PTY
	logger    *slog.Logger
	sessionID string
}

// attach names the PTY replies should go to.
func (r *replyTarget) attach(pty ports.PTY, sessionID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pty = pty
	r.sessionID = sessionID
}

// write sends one reply. It is called from inside the emulator, on the drain goroutine, so
// it must not call back into the emulator and must not block for long: the replies are a
// handful of bytes each and a PTY that cannot take them is a PTY that is going away.
func (r *replyTarget) write(data []byte) {
	r.mu.RLock()
	pty, sessionID := r.pty, r.sessionID
	r.mu.RUnlock()

	if pty == nil {
		return
	}
	if _, err := pty.Write(data); err != nil {
		r.logger.Debug("could not answer a terminal query",
			slog.String("session_id", sessionID), slog.Any("error", err))
	}
}

// persistCreate writes the session row before the PTY is announced (DD-007).
func (s *Service) persistCreate(ctx context.Context, session domain.Session) error {
	_, err := s.cfg.Store.DB().ExecContext(ctx, `
		INSERT INTO sessions(id, shell, cwd, cols, rows, state, integration, input_owner, owner_thread_id, created_at, execution_target)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		session.ID, session.Shell, session.CWD,
		session.Size.Cols, session.Size.Rows,
		string(session.State), string(session.Integration), string(session.InputOwner),
		nullable(session.OwnerThreadID), session.CreatedAt.UTC().UnixMilli(), session.EffectiveExecutionTarget())
	if err != nil {
		return fmt.Errorf("sessions: persist %s: %w", session.ID, err)
	}
	return nil
}

// drain reads the PTY until it ends, feeding the emulator and publishing output.
//
// It runs for the session's whole life on a background context, because REQ-TERM-003
// promises the PTY and the screen survive with no client attached. Nothing here waits on a
// subscriber: the bus drops rather than blocks, so a stalled client cannot stall the shell.
func (s *Service) drain(live *liveSession) {
	released := false
	defer func() {
		// A session released to the next daemon is not over: its shell runs on there.
		if !released {
			s.finish(live)
		}
	}()

	buf := make([]byte, readBufferSize)
	for {
		if !live.park() {
			released = true
			return
		}
		n, err := live.pty.Read(buf)
		if errors.Is(err, ports.ErrPaused) {
			// A handoff's freeze: the next turn of the loop parks.
			continue
		}
		if n > 0 {
			chunk := make([]byte, n)
			copy(chunk, buf[:n])

			// The emulator write and the sequence increment are one step as far as a
			// snapshot is concerned: a reader must never see the screen updated but the
			// counter not, or it would ask for a chunk it already has.
			live.snapshotMu.Lock()
			if _, writeErr := live.emu.Write(chunk); writeErr != nil {
				s.cfg.Logger.Error("emulator write failed",
					slog.String("session_id", live.session.ID), slog.Any("error", writeErr))
			}
			live.mu.Lock()
			live.seq++
			seq := live.seq
			live.keepRecent(seq, chunk)
			live.mu.Unlock()
			live.snapshotMu.Unlock()

			s.cfg.Bus.Publish(ports.SessionOutput{
				SessionID: live.session.ID, Seq: seq, Data: chunk,
			})

			// Blocks are recorded after the chunk is on its way to the clients, so a
			// slow database delays the history and never the screen.
			s.recordOutput(live, chunk)
		}
		if err != nil {
			return
		}
		if n == 0 {
			// A PTY whose child has gone reports EIO, which the adapter turns into a
			// zero-length read. Without this the loop would spin.
			return
		}
	}
}

// finish records the shell's exit exactly once (REQ-TERM-005).
//
// The blocks stay: only the session's state changes. A session that loses its history when
// the shell exits would defeat the point of owning the history in the daemon at all.
func (s *Service) finish(live *liveSession) {
	live.doneOnce.Do(func() {
		defer close(live.done)

		code, waitErr := live.pty.Wait()
		// An adopted shell's code went to the daemon that started it (REQ-HND-001): the exit
		// is recorded with none.
		var exitCode *int
		switch {
		case errors.Is(waitErr, ports.ErrExitUnknown):
			waitErr = nil
		case waitErr == nil:
			exitCode = &code
		}
		if waitErr != nil {
			s.cfg.Logger.Error("wait failed",
				slog.String("session_id", live.session.ID), slog.Any("error", waitErr))
		}
		exitedAt := time.Now()

		// The block the shell died under is closed before the session is, so a client
		// that reacts to session.exited finds no block still claiming to be running.
		s.abandonOpenBlock(live)
		// The exit settles the integration verdict rather than cancelling it (REQ-BLK-003):
		// the timer was the only thing that ever wrote `none`, so stopping it alone left a
		// session that exited inside the window on `pending` for the life of the daemon. A
		// session that already spoke OSC 133 keeps `osc133`, which setIntegration's
		// transition rule gives for free. Settled before the state flips, so a client that
		// sees the session exited never sees it undecided.
		if live.integrationTimer != nil {
			live.integrationTimer.Stop()
			s.setIntegration(live, domain.IntegrationNone)
		}

		live.mu.Lock()
		hadProgress := live.progress.State != "" && live.progress.State != domain.ProgressNone
		live.progress = domain.Progress{}
		live.session.State = domain.StateExited
		live.session.ExitCode = exitCode
		live.session.ExitedAt = &exitedAt
		sessionID := live.session.ID
		live.mu.Unlock()
		if hadProgress && s.cfg.Bus != nil {
			s.cfg.Bus.Publish(ports.SessionProgress{SessionID: sessionID, Progress: domain.Progress{State: domain.ProgressNone}})
		}

		// Persist before notifying (DD-007): a client that reacts to session.exited must
		// find the row already saying so.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := s.cfg.Store.DB().ExecContext(ctx,
			"UPDATE sessions SET state = 'exited', exit_code = ?, exited_at = ? WHERE id = ?",
			nullableInt(exitCode), exitedAt.UTC().UnixMilli(), sessionID); err != nil {
			s.cfg.Logger.Error("persist the session exit",
				slog.String("session_id", sessionID), slog.Any("error", err))
		}

		s.cfg.Bus.Publish(ports.SessionExited{
			SessionID:  sessionID,
			ExitCode:   exitCode,
			ExitedAtMs: exitedAt.UTC().UnixMilli(),
		})

		_ = live.pty.Close()
		_ = live.emu.Close()
		runCleanup(live.cleanup)
		live.cancel()

		// The session stays in the map so session.list and a late session.get still find
		// it with its exit code, rather than answering NOT_FOUND for something that
		// existed a moment ago.
	})
}

// rowScanner is satisfied by both *sql.Row and *sql.Rows.
type rowScanner interface {
	Scan(dest ...any) error
}

// scanSession reads one session row.
func scanSession(row rowScanner) (domain.Session, error) {
	var (
		session                              domain.Session
		state, integration, inputOwner       string
		cols, rows                           int64
		exitCode                             sql.NullInt64
		owner                                sql.NullString
		createdAtMillis, exitedAtMillisValue sql.NullInt64
	)

	err := row.Scan(&session.ID, &session.Shell, &session.CWD, &cols, &rows,
		&state, &integration, &inputOwner, &owner, &exitCode, &createdAtMillis, &exitedAtMillisValue, &session.ExecutionTarget)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return domain.Session{}, fmt.Errorf("%w: %s", domain.ErrNotFound, session.ID)
	case err != nil:
		return domain.Session{}, fmt.Errorf("sessions: scan: %w", err)
	}

	// The schema CHECK bounds these to 1000 and 500, so the narrowing is safe.
	session.Size = domain.Size{Cols: uint16(cols), Rows: uint16(rows)}
	session.State = domain.State(state)
	session.Integration = domain.Integration(integration)
	session.InputOwner = domain.InputOwner(inputOwner)
	session.OwnerThreadID = owner.String
	session.CreatedAt = time.UnixMilli(createdAtMillis.Int64).UTC()
	if exitCode.Valid {
		code := int(exitCode.Int64)
		session.ExitCode = &code
	}
	if exitedAtMillisValue.Valid {
		exitedAt := time.UnixMilli(exitedAtMillisValue.Int64).UTC()
		session.ExitedAt = &exitedAt
	}
	return session, nil
}
