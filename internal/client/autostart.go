package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/ecrespo/umbral/internal/config"
)

// StartTimeout is the budget REQ-CLI-003 gives the whole autostart: launch `umbrald` and
// get a usable connection within it, or give up. It covers the attempts together, not
// each one, because the requirement is about how long the user waits.
const StartTimeout = 3 * time.Second

// retryInterval is how often Connect re-dials while the daemon is coming up. The daemon
// binds its socket early, so the first or second retry usually succeeds; the interval is
// short enough that the common case costs a few milliseconds rather than a poll tick.
const retryInterval = 50 * time.Millisecond

// ErrDaemonUnavailable is what Connect returns when REQ-CLI-003's 3 s budget runs out.
// `cmd/umb` turns it into exit code 69 and prints the message, which is why the message
// has to say what the user can do next rather than only what failed.
var ErrDaemonUnavailable = errors.New("umbrald did not become available")

// UnavailableError carries why the autostart failed, so the CLI can print something
// actionable. It is a distinct type rather than a wrapped string because the two
// interesting cases — "the binary is not on PATH" and "it started but never listened" —
// need different advice.
type UnavailableError struct {
	SocketPath string
	// Cause is the last error seen: a launch failure, or the last dial attempt.
	Cause error
	// Launched reports whether `umbrald` was actually started.
	Launched bool
	// Found reports whether the binary was located at all. False is an installation
	// problem and deserves different advice from a daemon that started and went quiet.
	Found bool
	// ExitedEarly reports that the launched `umbrald` process terminated before the
	// socket answered.
	ExitedEarly bool
	// DaemonLog holds a concise summary of the error newly appended to umbrald.log during
	// this launch attempt, when available.
	DaemonLog string
}

func (e *UnavailableError) Error() string {
	if !e.Found {
		return fmt.Sprintf("%v: umbrald is not on PATH, not beside `umb`, and nothing is "+
			"listening on %s. Install it, or start one yourself with `umbrald -socket %s`. (%v)",
			ErrDaemonUnavailable, e.SocketPath, e.SocketPath, e.Cause)
	}
	if !e.Launched {
		return fmt.Sprintf("%v: umbrald was found but could not be started, and nothing is "+
			"listening on %s. (%v)", ErrDaemonUnavailable, e.SocketPath, e.Cause)
	}
	logPath := filepath.Join(filepath.Dir(e.SocketPath), LogFileName)
	if e.ExitedEarly && e.DaemonLog != "" {
		return fmt.Sprintf("%v: it exited on startup: %s (socket %s; log %s; or run `umbrald -socket %s` in another terminal)",
			ErrDaemonUnavailable, e.DaemonLog, e.SocketPath, logPath, e.SocketPath)
	}
	if e.ExitedEarly {
		return fmt.Sprintf("%v: it exited on startup before answering on %s. "+
			"Its log is at %s; or run `umbrald -socket %s` in another terminal to watch it. (%v)",
			ErrDaemonUnavailable, e.SocketPath, logPath, e.SocketPath, e.Cause)
	}
	if e.DaemonLog != "" {
		return fmt.Sprintf("%v within %v: it was started but never answered on %s: %s. "+
			"Its log is at %s; or run `umbrald -socket %s` in another terminal to watch it. (%v)",
			ErrDaemonUnavailable, StartTimeout, e.SocketPath, e.DaemonLog,
			logPath, e.SocketPath, e.Cause)
	}
	return fmt.Sprintf("%v within %v: it was started but never answered on %s. "+
		"Its log is at %s; or run `umbrald -socket %s` in another terminal to watch it. (%v)",
		ErrDaemonUnavailable, StartTimeout, e.SocketPath,
		logPath, e.SocketPath, e.Cause)
}

func (e *UnavailableError) Unwrap() error { return ErrDaemonUnavailable }

// Options tunes Connect. The zero value is what `umb` uses.
type Options struct {
	// SocketPath overrides the platform default.
	SocketPath string
	// DaemonPath overrides how `umbrald` is found. Empty means "look on PATH, then
	// beside this binary", which is what makes a tarball install work without PATH
	// surgery.
	DaemonPath string
	// NoAutostart makes a missing daemon an immediate failure. `umb status` in a script
	// that must not spawn anything wants this.
	NoAutostart bool
	// ClientKind is what the handshake announces (API Spec §2). Empty means ClientKindCLI,
	// which is right for `umb`; `umbral-code` must set ClientKindTUI, because the session
	// methods are outside the `cli` set.
	ClientKind string
}

// Connect returns a connected client, starting `umbrald` if nothing is listening
// (REQ-CLI-003).
//
// The order matters: dial first, launch only on ErrNoSocket. Any other failure — a
// socket owned by another user, an unreadable token, a daemon that answered and rejected
// the handshake — is reported as it is. Starting a second daemon would not fix those, and
// racing one against an existing daemon for the same socket would turn a diagnosable
// error into an intermittent one.
func Connect(ctx context.Context, opts Options) (*Client, error) {
	socketPath := opts.SocketPath
	if socketPath == "" {
		p, err := DefaultSocketPath()
		if err != nil {
			return nil, err
		}
		socketPath = p
	}

	kind := opts.ClientKind
	if kind == "" {
		kind = ClientKindCLI
	}

	c, err := DialKind(ctx, socketPath, kind)
	if err == nil {
		return c, nil
	}
	if !errors.Is(err, ErrNoSocket) || opts.NoAutostart {
		return nil, err
	}

	// The whole budget covers the launch and every retry, because REQ-CLI-003 is about
	// how long the user waits, not about how many attempts are made.
	deadline := time.Now().Add(StartTimeout)
	startCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()

	// The context is deliberately not passed down: the daemon must outlive this CLI
	// invocation, and handing it a context that is cancelled when Connect returns would
	// kill it the moment the connection succeeded.
	//nolint:contextcheck // the started daemon is detached on purpose; see launchDaemonHandle
	launched, found, launchErr := launchDaemonHandle(socketPath, opts.DaemonPath)
	if !launched.ok {
		return nil, &UnavailableError{
			SocketPath: socketPath, Cause: launchErr, Found: found, Launched: false,
		}
	}

	// From here the question is only whether the daemon we just started becomes usable
	// inside the budget. Three kinds of failure answer it differently:
	//
	//   - a JSON-RPC error means the daemon is up and said no. That is a real answer, it
	//     will not change on the next attempt, and hiding it behind "unavailable" would
	//     cost the user the domain code that says what to fix.
	//   - the child process exiting early means startup failed (unless a concurrent client's
	//     daemon won the lock and is now listening). We dial once more and otherwise fail
	//     immediately with the diagnostic line appended to umbrald.log rather than burning
	//     the full 3 s budget.
	//   - anything else — no socket yet, a refused connect, a handshake that timed out
	//     against a daemon still starting — means "not usable yet". Those are retried,
	//     and when the budget runs out they become the 69 REQ-CLI-003 asks for.
	lastErr := err
	earlyExit := func() (*Client, error) {
		if c, retryErr := DialKind(startCtx, socketPath, kind); retryErr == nil {
			return c, nil
		}
		return nil, &UnavailableError{
			SocketPath:  socketPath,
			Cause:       lastErr,
			Found:       true,
			Launched:    true,
			ExitedEarly: true,
			DaemonLog:   readDaemonLogSummary(launched.logPath, launched.logOffset),
		}
	}
	for startCtx.Err() == nil {
		c, dialErr := DialKind(startCtx, socketPath, kind)
		if dialErr == nil {
			return c, nil
		}
		lastErr = dialErr

		var daemonErr *Error
		if errors.As(dialErr, &daemonErr) {
			return nil, dialErr
		}

		select {
		case <-launched.exited:
			return earlyExit()
		default:
		}

		timer := time.NewTimer(retryInterval)
		select {
		case <-startCtx.Done():
			timer.Stop()
		case <-launched.exited:
			timer.Stop()
			return earlyExit()
		case <-timer.C:
		}
	}
	return nil, &UnavailableError{
		SocketPath: socketPath,
		Cause:      lastErr,
		Found:      true,
		Launched:   true,
		DaemonLog:  readDaemonLogSummary(launched.logPath, launched.logOffset),
	}
}

// LogFileName is where an autostarted daemon's log goes, inside the runtime directory.
const LogFileName = "umbrald.log"

type launchHandle struct {
	ok        bool
	logPath   string
	logOffset int64
	exited    <-chan struct{}
}

// launchDaemon starts `umbrald` detached and reports whether it was found and launched.
func launchDaemon(socketPath, daemonPath string) (found, launched bool, err error) {
	h, found, err := launchDaemonHandle(socketPath, daemonPath)
	return found, h.ok, err
}

// launchDaemonHandle starts `umbrald` detached and returns a handle that reports early exit
// and tracks the umbrald.log offset written by this launch attempt.
func launchDaemonHandle(socketPath, daemonPath string) (handle launchHandle, found bool, err error) {
	bin, err := findDaemon(daemonPath)
	if err != nil {
		return launchHandle{}, false, err
	}

	// On a machine where the daemon has never run there is no runtime directory yet, so
	// the log file has nowhere to go. The daemon would create the directory itself, but
	// not before this process needs to open a file in it.
	// It is checked once made, as the daemon checks it: one another user made in /tmp in the
	// meantime would hold the log this process opens and the socket it then dials (T-HRD-37).
	dir := filepath.Dir(socketPath)
	if err := config.MakePrivateDir(dir); err != nil {
		return launchHandle{}, true, fmt.Errorf("client: %w", err)
	}

	logPath := filepath.Join(dir, LogFileName)
	// Open without os.O_APPEND and seek to EOF instead: on Windows, Go opens O_APPEND
	// handles with FILE_APPEND_DATA only (omitting FILE_WRITE_DATA), so inherited child
	// os.Stdout/os.Stderr writes fail with ERROR_ACCESS_DENIED because the child's std
	// handles do not know they are in append mode.
	//nolint:gosec // logPath is derived from the socket path, which comes from a flag or from config
	logFile, err := os.OpenFile(logPath, os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		return launchHandle{}, true, fmt.Errorf("client: open the daemon log %s: %w", logPath, err)
	}
	defer func() { _ = logFile.Close() }()

	var logOffset int64
	if off, seekErr := logFile.Seek(0, io.SeekEnd); seekErr == nil {
		logOffset = off
	}

	null, err := os.OpenFile(os.DevNull, os.O_RDONLY, 0)
	if err != nil {
		return launchHandle{}, true, fmt.Errorf("client: open %s: %w", os.DevNull, err)
	}
	defer func() { _ = null.Close() }()

	// context.Background rather than the caller's context, deliberately: the daemon has
	// to outlive this CLI invocation. Binding it to the context that bounds the autostart
	// would kill the daemon the moment the connection succeeded, which is the opposite of
	// what REQ-CLI-003 asks for.
	//nolint:gosec // bin is resolved from PATH or from a caller-supplied path, never from the socket
	cmd := exec.CommandContext(context.Background(), bin, "-socket", socketPath)
	cmd.Stdin = null
	cmd.Stdout, cmd.Stderr = logFile, logFile
	cmd.SysProcAttr = detachAttr()

	if err := cmd.Start(); err != nil {
		return launchHandle{}, true, fmt.Errorf("client: start %s: %w", bin, err)
	}
	// Monitor the detached child so Connect can fail fast when startup exits immediately
	// (and reap it cleanly without leaving a zombie if it exits while a long-lived client is
	// still running). When a short-lived CLI exits after Connect succeeds, the detached
	// daemon stays alive in its own session (REQ-TERM-003).
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	return launchHandle{
		ok:        true,
		logPath:   logPath,
		logOffset: logOffset,
		exited:    exited,
	}, true, nil
}

const (
	maxDaemonLogTailBytes = 4096
	maxDaemonLogRunes     = 320
)

// readDaemonLogSummary reads the most recent error line appended to umbrald.log at or after
// offset, formats structured slog JSON entries concisely, and adds a chmod 600 hint when the
// daemon rejected a group- or world-writable config file (REQ-SEC-037).
func readDaemonLogSummary(logPath string, offset int64) string {
	if logPath == "" {
		return ""
	}
	//nolint:gosec // logPath is derived from the runtime socket directory managed by this client
	f, err := os.Open(logPath)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return ""
	}
	size := info.Size()
	start := offset
	if start < 0 || start > size {
		start = 0
	}
	if size-start > maxDaemonLogTailBytes {
		start = size - maxDaemonLogTailBytes
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return ""
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxDaemonLogTailBytes))
	if err != nil {
		return ""
	}

	var bestLine string
	var lastNonEmpty string
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		lastNonEmpty = trimmed
		if strings.Contains(trimmed, `"level":"ERROR"`) || strings.Contains(strings.ToLower(trimmed), "error") {
			bestLine = trimmed
		}
	}
	chosen := bestLine
	if chosen == "" {
		chosen = lastNonEmpty
	}
	if chosen == "" {
		return ""
	}

	summary := formatDaemonLogLine(chosen)
	if strings.Contains(summary, "must not have 0022 bits") || strings.Contains(summary, "group- or world-writable") {
		summary += " (fix with: chmod 600 on that file)"
	}
	return summary
}

func formatDaemonLogLine(line string) string {
	var entry struct {
		Msg   string `json:"msg"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(line), &entry); err == nil && (entry.Error != "" || entry.Msg != "") {
		switch {
		case entry.Error != "" && entry.Msg != "":
			return clampRunes(entry.Msg+": "+entry.Error, maxDaemonLogRunes)
		case entry.Error != "":
			return clampRunes(entry.Error, maxDaemonLogRunes)
		default:
			return clampRunes(entry.Msg, maxDaemonLogRunes)
		}
	}
	return clampRunes(line, maxDaemonLogRunes)
}

func clampRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen-1]) + "…"
}

// findDaemon locates `umbrald`: an explicit path wins, then PATH, then the directory
// holding this binary. The last one is what makes an unpacked tarball work, where `umb`
// and `umbrald` sit side by side and neither is on PATH.
func findDaemon(explicit string) (string, error) {
	if explicit != "" {
		if _, err := os.Stat(explicit); err != nil {
			return "", fmt.Errorf("client: %s: %w", explicit, err)
		}
		return explicit, nil
	}
	if bin, err := exec.LookPath("umbrald"); err == nil {
		return bin, nil
	}
	self, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("client: umbrald is not on PATH and this binary cannot locate itself: %w", err)
	}
	sibling := filepath.Join(filepath.Dir(self), "umbrald")
	if _, err := os.Stat(sibling); err != nil {
		return "", fmt.Errorf("client: umbrald is neither on PATH nor beside %s", self)
	}
	return sibling, nil
}
