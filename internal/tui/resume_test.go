package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	"github.com/ecrespo/umbral/internal/tui/ports"
)

func (f *fakeDaemon) ListSessions(_ context.Context) ([]sessdomain.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]sessdomain.Session(nil), f.liveSessions...), nil
}

func (f *fakeDaemon) ThreadMessages(_ context.Context, threadID string, _ int) ([]ports.ThreadMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.threadMessages == nil {
		return nil, nil
	}
	return append([]ports.ThreadMessage(nil), f.threadMessages[threadID]...), nil
}

// TestResumeReattachesLiveSessionsAndLoadsLatestThreadHistory_REQ_TERM_003 verifies that
// `--resume` re-attaches to live daemon shell sessions without creating a duplicate session,
// restores the newest live tab as focused, auto-selects the most recent thread, displays its
// persisted transcript in the agent panel, and seeds up/down prompt history from its user turns.
func TestResumeReattachesLiveSessionsAndLoadsLatestThreadHistory_REQ_TERM_003(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.m.SetRichChrome(true)
	h.m.SetResume(true, "")
	h.daemon.liveSessions = []sessdomain.Session{
		{ID: "ses_dead", CWD: "/old", State: sessdomain.StateExited, CreatedAt: time.Unix(100, 0)},
		{ID: "ses_live_1", CWD: "/proj/a", State: sessdomain.StateAlive, CreatedAt: time.Unix(200, 0)},
		{ID: "ses_live_2", CWD: "/proj/b", State: sessdomain.StateAlive, CreatedAt: time.Unix(300, 0)},
	}
	h.daemon.setThreads(ports.ThreadList{
		WorkspaceID: "w1",
		Threads: []ports.Thread{
			{ID: "thr_prev", WorkspaceID: "w1", Attention: "idle", State: "idle"},
		},
	})
	h.daemon.threadMessages = map[string][]ports.ThreadMessage{
		"thr_prev": {
			{ID: "msg_1", Role: "user", Content: "check disk usage"},
			{ID: "msg_2", Role: "assistant", Content: "Root filesystem is at 42%."},
			{ID: "msg_3", Role: "user", Content: "show large files"},
			{ID: "msg_4", Role: "assistant", Content: "No files over 100MB found."},
		},
	}

	h.step(tea.WindowSizeMsg{Width: 120, Height: 30})
	h.drain(h.m.Init(), 0)

	// No new shell session should have been created; both alive sessions become tabs and dead is skipped.
	h.daemon.mu.Lock()
	createdSessions := h.daemon.sessions
	subscribed := append([]string(nil), h.daemon.subscribed...)
	h.daemon.mu.Unlock()
	if createdSessions != 0 {
		t.Fatalf("expected 0 new sessions created on --resume, got %d", createdSessions)
	}
	if len(h.m.tabs) != 2 {
		t.Fatalf("expected 2 resumed tabs (alive only), got %d", len(h.m.tabs))
	}
	if h.m.focusedPane().sessionID != "ses_live_2" {
		t.Fatalf("focused session = %q, want newest alive ses_live_2", h.m.focusedPane().sessionID)
	}
	if len(subscribed) != 2 {
		t.Fatalf("subscribed = %v, want both alive sessions", subscribed)
	}

	// Opening agent panel displays the persisted conversation transcript from thr_prev.
	h.step(ctrlSpace())
	plain := ansi.Strip(h.m.View().Content)
	for _, want := range []string{"check disk usage", "Root filesystem is at 42%.", "show large files", "No files over 100MB found."} {
		if !strings.Contains(plain, want) {
			t.Fatalf("resumed agent panel missing persisted message %q:\n%s", want, plain)
		}
	}

	// Up arrow immediately recalls persisted user prompts from the resumed thread!
	h.step(keyPress(t, "up"))
	if got := h.m.AgentInput(); got != "show large files" {
		t.Fatalf("after 1st up on resumed thread: input = %q, want %q", got, "show large files")
	}
	h.step(keyPress(t, "up"))
	if got := h.m.AgentInput(); got != "check disk usage" {
		t.Fatalf("after 2nd up on resumed thread: input = %q, want %q", got, "check disk usage")
	}
}

// TestResumeFallsBackToNewSessionWhenNoneAlive_REQ_TERM_003 verifies that `--resume` starts
// a fresh session cleanly when no live daemon sessions exist.
func TestResumeFallsBackToNewSessionWhenNoneAlive_REQ_TERM_003(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.m.SetResume(true, "")
	h.daemon.liveSessions = []sessdomain.Session{
		{ID: "ses_dead", CWD: "/old", State: sessdomain.StateExited, CreatedAt: time.Unix(100, 0)},
	}

	h.step(tea.WindowSizeMsg{Width: 120, Height: 30})
	h.drain(h.m.Init(), 0)

	if len(h.m.tabs) != 1 {
		t.Fatalf("expected fallback to 1 new tab, got %d", len(h.m.tabs))
	}
	h.daemon.mu.Lock()
	createdSessions := h.daemon.sessions
	h.daemon.mu.Unlock()
	if createdSessions != 1 {
		t.Fatalf("expected 1 new session created as fallback, got %d", createdSessions)
	}
}

// TestSelectingThreadLoadsVisibleHistoryFromDaemon_REQ_TUI_002 verifies that switching to an
// existing thread in the agent panel fetches and displays its persisted messages from the daemon.
func TestSelectingThreadLoadsVisibleHistoryFromDaemon_REQ_TUI_002(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.daemon.setThreads(ports.ThreadList{
		WorkspaceID: "w1",
		Threads: []ports.Thread{
			{ID: "thr_old", WorkspaceID: "w1", Attention: "idle", State: "idle"},
		},
	})
	h.daemon.threadMessages = map[string][]ports.ThreadMessage{
		"thr_old": {
			{ID: "m1", Role: "user", Content: "earlier prompt"},
			{ID: "m2", Role: "assistant", Content: "earlier answer"},
		},
	}
	h.openSession()
	h.step(ctrlSpace())
	h.step(keyPress(t, "down"))

	view := h.m.View().Content
	if !strings.Contains(view, "earlier prompt") || !strings.Contains(view, "earlier answer") {
		t.Fatalf("switching to thr_old did not render its persisted history:\n%s", view)
	}
}

// TestFreshSessionStartsWithCleanChatAndForkListWhileResumeRestoresAll_REQ_TERM_003 verifies:
//  1. A fresh session (no `--resume`, SetFreshSession(true)) hides historical threads and
//     forks from previous runs so chat and thread/fork lists open completely clean.
//  2. Creating, forking, or spawning subagents during the fresh session shows ONLY this
//     session's threads and descendants.
//  3. `/threads project` reveals historical threads/forks on demand, and `/new` cleans the
//     chat and fork list again.
//  4. `--resume` (`SetResume(true, "")`) restores the full historical thread/fork list.
func TestFreshSessionStartsWithCleanChatAndForkListWhileResumeRestoresAll_REQ_TERM_003(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.m.SetFreshSession(true)
	h.daemon.setThreads(ports.ThreadList{
		WorkspaceID: "w1",
		Threads: []ports.Thread{
			{ID: "thr_hist_root", WorkspaceID: "w1", Attention: "idle", State: "idle", Title: "Old session"},
			{ID: "thr_hist_fork", WorkspaceID: "w1", ParentThreadID: "thr_hist_root", Attention: "idle", State: "idle", Title: "fork: Old session"},
		},
	})

	h.openSession()
	h.step(ctrlSpace())

	// Fresh launch: zero historical threads or forks shown.
	if got := h.m.shownThreads(); len(got) != 0 {
		t.Fatalf("fresh session shownThreads = %+v, want 0 historical threads", got)
	}

	// Send a prompt in this fresh session -> creates thr_fake; simulate a subagent + fork.
	h.typeText("start new task")
	h.step(keyPress(t, "enter"))
	updated := ports.ThreadList{
		Seq:         2,
		WorkspaceID: "w1",
		Threads: []ports.Thread{
			{ID: "thr_hist_root", WorkspaceID: "w1", Attention: "idle", State: "idle", Title: "Old session"},
			{ID: "thr_hist_fork", WorkspaceID: "w1", ParentThreadID: "thr_hist_root", Attention: "idle", State: "idle", Title: "fork: Old session"},
			{ID: "thr_fake", WorkspaceID: "w1", Attention: "working", State: "running", Title: "start new task"},
			{ID: "thr_sub_new", WorkspaceID: "w1", ParentThreadID: "thr_fake", Attention: "working", State: "running", Title: "@coder: work"},
		},
	}
	h.daemon.setThreads(updated)
	h.step(threadsLoadedMsg{conn: h.m.agent.conn, list: updated})

	shown := h.m.shownThreads()
	if len(shown) != 2 || shown[0].ID != "thr_fake" || shown[1].ID != "thr_sub_new" {
		t.Fatalf("fresh session shownThreads after send = %+v, want [thr_fake, thr_sub_new]", shown)
	}

	// `/threads project` reveals historical threads & forks on demand.
	h.m.handleThreadsSlash("project")
	if got := len(h.m.shownThreads()); got != 4 {
		t.Fatalf("after /threads project: got %d threads, want 4", got)
	}

	// `/new` resets back to a clean chat + clean thread/fork list.
	h.m.handleNewThreadSlash("")
	if got := len(h.m.shownThreads()); got != 0 {
		t.Fatalf("after /new: got %d threads, want 0", got)
	}
	if h.m.agent.threadID != "" || len(h.m.agent.entries) != 0 {
		t.Fatalf("after /new: threadID=%q entries=%d, want clean empty chat", h.m.agent.threadID, len(h.m.agent.entries))
	}

	// SetResume(true, "") disables session-only filtering so all historical threads appear.
	h.m.SetResume(true, "")
	if got := len(h.m.shownThreads()); got != 4 {
		t.Fatalf("after SetResume(true): got %d threads, want 4 historical+session threads", got)
	}
}
