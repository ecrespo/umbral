package workspaces

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"
	"unicode"

	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	"github.com/ecrespo/umbral/internal/workspaces/domain"
)

// fallbackCWD returns a safe existing directory when an inherited or persisted pane CWD no
// longer exists on disk (delta 2026-12-desktop-auto-cwd-and-ux-polish).
func fallbackCWD() string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if info, statErr := os.Stat(home); statErr == nil && info.IsDir() {
			return home
		}
	}
	if tmp := os.TempDir(); tmp != "" {
		return tmp
	}
	return "/"
}

// createTerminalWithCWDFallback starts a pane's terminal and, if the persisted/inherited CWD
// disappeared from disk (os.ErrNotExist), retries once in fallbackCWD with a warning log.
func (s *Service) createTerminalWithCWDFallback(
	ctx context.Context, paneID string, params sessdomain.CreateParams,
) (sessdomain.Session, string, error) {
	session, err := s.terminals.Create(ctx, params)
	if err == nil {
		return session, params.CWD, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		if fb := fallbackCWD(); fb != "" && fb != params.CWD {
			s.log.Warn("pane cwd no longer exists; falling back",
				slog.String("pane_id", paneID),
				slog.String("original_cwd", params.CWD),
				slog.String("fallback_cwd", fb))
			params.CWD = fb
			retrySession, retryErr := s.terminals.Create(ctx, params)
			if retryErr == nil {
				return retrySession, fb, nil
			}
			return sessdomain.Session{}, "", retryErr
		}
	}
	return sessdomain.Session{}, "", err
}

// Restore rebuilds the tree a previous run left (REQ-TERM-009).
//
// It runs once, from the composition root, before the socket accepts a connection. A client
// that reached a half-restored tree would watch panes appear one at a time with no
// notification explaining them, and `session.snapshot` would report a state that was true for
// a moment.
//
// What it does *not* do is the part that matters. **Every pane gets a fresh shell**, whatever
// it was running before. A pane with a stored command keeps it, marked pending, and the
// command is typed at the new shell's prompt without a newline — visible, waiting for the
// user to press Enter. REQ-TERM-011 exists because the alternative is a daemon that re-runs
// `terraform apply` or `make deploy` unattended on every start, possibly after a crash that
// command caused. Data Model §6 step 5 used to say the opposite; delta
// `2026-09-restore-semantics` settles it.
func (s *Service) Restore(ctx context.Context) error {
	restored, err := s.tree.Restore(ctx)
	if err != nil {
		return err
	}

	// Focus first, so a client connecting the instant the socket opens is told where to
	// look even while a pane's terminal is still starting.
	if restored.Focus.WorkspaceID != "" {
		s.adoptFocus(restored.Focus.WorkspaceID, restored.Focus.TabID)
	}
	if len(restored.Panes) == 0 {
		s.log.Info("no structure to restore")
		return nil
	}

	var attached, failed, pending int
	for _, pane := range restored.Panes {
		live, err := s.restorePane(ctx, pane)
		if err != nil {
			// One pane that cannot start must not cost the user the rest of the tree.
			// It stays in the database with no session, which is a state the schema
			// allows and which `panes.session_id IS NULL` already means everywhere else.
			failed++
			s.log.Error("restore: the pane's terminal did not start",
				slog.String("pane_id", pane.ID), slog.String("error", err.Error()))
			continue
		}
		attached++
		if live.CommandPending {
			pending++
		}
	}

	s.log.Info("structure restored",
		slog.Int("panes", attached), slog.Int("failed", failed),
		slog.Int("pending_commands", pending),
		slog.String("focused_workspace", restored.Focus.WorkspaceID),
		slog.String("focused_tab", restored.Focus.TabID))
	return nil
}

// ResumeFocus is a handoff's restore (REQ-HND-001): the panes keep the sessions the next
// daemon adopted, so nothing is started and nothing is rewritten, and only the focus, which
// the service caches, is read back.
func (s *Service) ResumeFocus(ctx context.Context) error {
	focus, err := s.tree.Focus(ctx)
	if err != nil {
		return err
	}
	if focus.WorkspaceID != "" {
		s.adoptFocus(focus.WorkspaceID, focus.TabID)
	}
	return nil
}

// restorePane gives one restored pane a fresh shell and hands its pending command to the
// session, which shows it at the prompt.
func (s *Service) restorePane(ctx context.Context, pane domain.Pane) (domain.Pane, error) {
	if s.terminals == nil {
		return pane, nil
	}

	params := sessdomain.CreateParams{
		Shell: s.shell, CWD: pane.CWD, Env: pane.Env, Size: defaultPaneSize,
		Pane: location(pane),
		// A shell, never the stored command, and integration on: the pane is running a
		// shell now, so the block lifecycle applies to it — and the prompt marker is what
		// tells the session when it is safe to type the pending command.
		ShellIntegration: true,
	}
	if len(pane.Command) > 0 {
		pane.CommandPending = true
		params.TypeAtPrompt = []byte(shellLine(pane.Command))
	}
	// The screen the pane showed before, if the user opted in (REQ-TERM-010). It goes to
	// the emulator, before the shell writes anything, so a client subscribing sees what it
	// saw last time with the new prompt beneath it.
	params.ReplayScreen = s.restoreScreen(ctx, pane.ID)

	session, effectiveCWD, err := s.createTerminalWithCWDFallback(ctx, pane.ID, params)
	if err != nil {
		return domain.Pane{}, fmt.Errorf("workspaces: restore %s: %w", pane.ID, err)
	}
	if err := s.tree.AttachSession(ctx, pane.ID, session.ID); err != nil {
		_ = s.terminals.Close(ctx, session.ID)
		return domain.Pane{}, err
	}
	pane.SessionID = session.ID
	pane.CWD = effectiveCWD
	return pane, nil
}

// shellLine renders an argv as a line a person would type.
//
// It is only ever shown, never executed by Umbral, so the quoting has one job: to be what the
// user's own shell would run if they pressed Enter. Single quotes with the escape that works
// inside them, which every POSIX shell agrees on — except for an argument holding a character
// that must not be typed as it is, which is written `$'…'` (ansiCQuote).
func shellLine(argv []string) string {
	parts := make([]string, 0, len(argv))
	for _, arg := range argv {
		parts = append(parts, quoteForShell(arg))
	}
	return strings.Join(parts, " ")
}

// quoteForShell wraps an argument so a shell reads it as one word.
//
// A bare word is left bare when it cannot be misread — quoting `ls` as `'ls'` is correct and
// unreadable, and this text exists to be read. Anything else is single-quoted, with an
// embedded single quote written the only way that works there: close, escape, reopen.
func safeInAShellWord(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return true
	case r == '-', r == '_', r == '.', r == '/', r == ':', r == '=':
		return true
	default:
		return false
	}
}

func quoteForShell(arg string) string {
	if arg == "" {
		return "''"
	}
	if strings.IndexFunc(arg, typedUnsafe) >= 0 {
		return ansiCQuote(arg)
	}
	if strings.IndexFunc(arg, func(r rune) bool { return !safeInAShellWord(r) }) < 0 {
		return arg
	}
	return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
}

// typedUnsafe reports a rune that is not typed at a prompt as it is: a control character, which
// the line editor acts on even inside single quotes (a Ctrl-U erases what was typed and a
// carriage return submits what follows, L10 of the 2026-11-30 audit, T-HRD-33), or a format
// or line-separator character, which acts on nothing but can disguise the line the user reads
// before pressing Enter.
func typedUnsafe(r rune) bool {
	return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp)
}

// ansiCQuote writes an argument holding a typedUnsafe rune as `$'…'`, each such rune as visible
// escapes, so what is typed is printable text only. bash and zsh read it as the same word. A
// rune outside ASCII is written as its UTF-8 bytes (`\xHH`), never `\uHHHH`, which a shell
// decodes through the locale and a pane may have none.
func ansiCQuote(arg string) string {
	var b strings.Builder
	b.WriteString("$'")
	for _, r := range arg {
		switch {
		case r == '\\' || r == '\'':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case typedUnsafe(r):
			for _, c := range []byte(string(r)) {
				fmt.Fprintf(&b, `\x%02x`, c)
			}
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('\'')
	return b.String()
}

// rememberFocus persists what the last focus call chose, so it survives a restart.
//
// A failure is logged and not returned: focus is a convenience, and refusing a
// `workspace.focus` because a write to one column failed would turn a cosmetic loss into a
// broken call. The in-memory value is already correct either way.
func (s *Service) rememberFocus(ctx context.Context, workspaceID, tabID string) {
	if err := s.tree.SetFocus(ctx, workspaceID, tabID, time.Now().UTC().UnixMilli()); err != nil {
		s.log.Warn("could not persist focus",
			slog.String("workspace_id", workspaceID), slog.String("tab_id", tabID),
			slog.String("error", err.Error()))
	}
}
