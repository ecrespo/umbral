package tui

import (
	"fmt"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"

	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	"github.com/ecrespo/umbral/internal/tui/ports"
)

const (
	// maxResumedTabs bounds how many live daemon shell sessions `--resume` attaches at once.
	maxResumedTabs = 8
	// threadHistoryLimit is the maximum number of persisted messages fetched per thread.
	threadHistoryLimit = 200
)

type (
	sessionsResumedMsg struct {
		sessions []sessdomain.Session
		err      error
	}
	threadHistoryLoadedMsg struct {
		threadID string
		messages []ports.ThreadMessage
		err      error
	}
)

// SetResume configures startup session resumption (`--resume` and/or `--session <id>`).
func (m *Model) SetResume(resume bool, sessionID string) {
	m.resume = resume
	m.resumeSession = strings.TrimSpace(sessionID)
	m.resumeThreadPending = resume || m.resumeSession != ""
	if m.resumeThreadPending {
		m.agent.sessionOnlyThreads = false
	}
}

// SetFreshSession configures a clean-slate startup (no `--resume`): the chat and thread/fork
// list start empty until the user creates threads in this session or explicitly requests
// historical threads via `/threads project` or `/threads all`.
func (m *Model) SetFreshSession(fresh bool) {
	m.agent.sessionOnlyThreads = fresh
	if fresh {
		m.agent.showAllThreads = false
		m.agent.sessionThreads = map[string]bool{}
	}
}

func (m *Model) resumeSessionsCmd() tea.Cmd {
	res, ok := m.daemon.(ports.SessionResumer)
	if !ok {
		return m.openTabCmd()
	}
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		items, err := res.ListSessions(ctx)
		return sessionsResumedMsg{sessions: items, err: err}
	}
}

func (m *Model) sessionsResumed(msg sessionsResumedMsg) tea.Cmd {
	if msg.err != nil {
		m.status = "resume failed: " + oneLine(msg.err.Error())
		return m.openTabCmd()
	}

	alive := make([]sessdomain.Session, 0, len(msg.sessions))
	for _, s := range msg.sessions {
		if s.State == sessdomain.StateAlive {
			alive = append(alive, s)
		}
	}
	// Oldest first so tab numbers stay chronological and the newest tab receives focus.
	sort.SliceStable(alive, func(i, j int) bool {
		return alive[i].CreatedAt.Before(alive[j].CreatedAt)
	})

	var chosen []sessdomain.Session
	if m.resumeSession != "" {
		for _, s := range alive {
			if s.ID == m.resumeSession {
				chosen = []sessdomain.Session{s}
				break
			}
		}
		if len(chosen) == 0 {
			m.status = "session " + oneLine(m.resumeSession) + " not found or exited; opened a fresh shell"
			return m.openTabCmd()
		}
	} else {
		if len(alive) == 0 {
			m.status = "no live sessions to resume; started a new shell"
			return m.openTabCmd()
		}
		if len(alive) > maxResumedTabs {
			alive = alive[len(alive)-maxResumedTabs:]
		}
		chosen = alive
	}

	// Hide startup banner so the restored terminal snapshot fills the window immediately.
	m.showWelcome = false
	var cmds []tea.Cmd
	for _, s := range chosen {
		if cmd := m.addTab(tabOpenedMsg{session: s}); cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	if len(m.tabs) == 0 {
		return m.openTabCmd()
	}
	// Focus the newest resumed tab and resize PTYs to the current terminal geometry.
	m.current = len(m.tabs) - 1
	if len(chosen) == 1 {
		m.status = "resumed live session " + oneLine(chosen[0].ID)
	} else {
		m.status = fmt.Sprintf("resumed %d live sessions", len(chosen))
	}
	cmds = append(cmds, m.resize(m.width, m.height), m.loadBlocksForFocus())
	return tea.Batch(cmds...)
}

func (m *Model) loadThreadHistoryCmd(threadID string) tea.Cmd {
	if threadID == "" {
		return nil
	}
	res, ok := m.daemon.(ports.SessionResumer)
	if !ok {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		msgs, err := res.ThreadMessages(ctx, threadID, threadHistoryLimit)
		return threadHistoryLoadedMsg{threadID: threadID, messages: msgs, err: err}
	}
}

func (m *Model) threadHistoryLoaded(msg threadHistoryLoadedMsg) {
	if msg.err != nil || msg.threadID == "" {
		return
	}
	var v *threadView
	switch {
	case msg.threadID == m.agent.threadID:
		v = &m.agent.threadView
	case m.agent.views != nil && m.agent.views[msg.threadID] != nil:
		v = m.agent.views[msg.threadID]
	default:
		return
	}
	if v.historyLoaded {
		return
	}
	v.historyLoaded = true
	if len(msg.messages) == 0 {
		return
	}

	loaded := make([]entry, 0, len(msg.messages))
	var userPrompts []string
	for _, tm := range msg.messages {
		text := strings.TrimSpace(tm.Content)
		if text == "" {
			continue
		}
		switch tm.Role {
		case "user":
			loaded = append(loaded, entry{kind: entryUser, text: text})
			userPrompts = append(userPrompts, text)
		case "assistant":
			loaded = append(loaded, entry{kind: entryAgent, text: text})
		case "system_note":
			loaded = append(loaded, entry{kind: entryNote, text: "[summary] " + text})
		}
	}
	if len(loaded) > 0 {
		// Prepend persisted messages before any live deltas that arrived while loading,
		// deduplicating an optimistic user prompt already echoed by /fork or send (including
		// rendered `<attachment ...>` blocks appended by the daemon).
		tail := v.entries
		lastLoaded := loaded[len(loaded)-1]
		if lastLoaded.kind == entryUser {
			want := strings.TrimSpace(lastLoaded.text)
			wantBase := want
			if idx := strings.Index(wantBase, "\n\n<attachment "); idx >= 0 {
				wantBase = strings.TrimSpace(wantBase[:idx])
			}
			for i, e := range tail {
				got := strings.TrimSpace(e.text)
				if e.kind == entryUser && (got == want || got == wantBase ||
					strings.HasPrefix(got, want+" [") ||
					(wantBase != "" && strings.HasPrefix(got, wantBase+" ["))) {
					tail = append(append([]entry(nil), tail[:i]...), tail[i+1:]...)
					break
				}
			}
		}
		// Keep optimistic fork / auto-continue lineage dividers above the child's first
		// user prompt rather than trailing after it once history loads.
		var dividers []entry
		var restTail []entry
		for _, e := range tail {
			if e.kind == entryNote && (strings.HasPrefix(e.text, "forked from ") || strings.Contains(e.text, "auto-continued (")) {
				dividers = append(dividers, e)
				continue
			}
			restTail = append(restTail, e)
		}
		if len(dividers) > 0 {
			insertAt := len(loaded)
			for i, e := range loaded {
				if e.kind == entryUser {
					insertAt = i
					break
				}
			}
			merged := make([]entry, 0, len(loaded)+len(dividers)+len(restTail))
			merged = append(merged, loaded[:insertAt]...)
			merged = append(merged, dividers...)
			merged = append(merged, loaded[insertAt:]...)
			merged = append(merged, restTail...)
			v.entries = merged
		} else {
			v.entries = append(loaded, tail...)
		}
	}
	if msg.threadID == m.agent.threadID && len(userPrompts) > 0 {
		m.seedPromptHistory(userPrompts)
	}
}

func (m *Model) seedPromptHistory(prompts []string) {
	a := &m.agent
	for _, p := range prompts {
		if len(a.promptHistory) == 0 || a.promptHistory[len(a.promptHistory)-1] != p {
			a.promptHistory = append(a.promptHistory, p)
		}
	}
}
