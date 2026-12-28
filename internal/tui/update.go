package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

// handleKey routes a keypress. The control shortcuts belong to the TUI; everything else
// is the session's input, because the whole point of a terminal is that the program inside
// it receives what was typed.
func (m *Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	// The status line is a reply to the last thing that happened, so any key clears it.
	m.status = ""
	m.clearSelection()

	switch msg.String() {
	case "ctrl+q":
		m.quitting = true
		return m, tea.Quit

	case keyTakeOver:
		return m, m.takeOverKey()
	}
	// A held terminal takes every other key (takeover.go).
	if m.held != nil {
		return m, m.heldKey(msg)
	}

	if m.macKeymap && m.macLeader {
		return m.handleMacLeaderKey(msg)
	}

	if m.macKeymap {
		switch msg.String() {
		case keyMacToggle:
			m.showWelcome = false
			return m, m.toggleMode()
		case keyMacLeader:
			if !m.agent.mode || !m.hasAgentSubOverlay() {
				m.macLeader = true
				m.showWelcome = false
				return m, nil
			}
		}
	}

	switch msg.String() {

	case "ctrl+t":
		return m, tea.Batch(m.dismissWelcome(), m.openTabCmd())

	case keyCtrlN:
		if len(m.tabs) > 0 {
			m.current = (m.current + 1) % len(m.tabs)
			return m, m.loadBlocksForFocus()
		}
		return m, nil

	case "ctrl+s":
		return m, tea.Batch(m.dismissWelcome(), m.split())

	case "ctrl+o":
		if t := m.focusedTab(); t != nil && len(t.panes) > 0 {
			t.focused = (t.focused + 1) % len(t.panes)
			return m, m.loadBlocksForFocus()
		}
		return m, nil

	case "ctrl+b":
		m.showBlocks = !m.showBlocks
		cmds := []tea.Cmd{m.dismissWelcome(), m.resize(m.width, m.height)}
		if m.showBlocks {
			cmds = append(cmds, m.loadBlocksForFocus())
		}
		return m, tea.Batch(cmds...)

	case keyCtrlP, "ctrl+shift+up":
		return m, m.jumpBlock(-1)

	case "ctrl+g", "ctrl+shift+down":
		return m, m.jumpBlock(+1)

	case "ctrl+space", "ctrl+@", "f2":
		// REQ-TUI-002 / REQ-TUI-014. A terminal sends ctrl+space as NUL, which Bubble Tea
		// names this way. ctrl+@ covers emulators that decode NUL as ctrl+@, and f2 is an
		// always-reachable fallback when desktop or input-method hotkeys swallow ctrl+space.
		m.showWelcome = false
		return m, m.toggleMode()

	case keyF3:
		// REQ-TUI-014: dedicated full-screen SETUP mode toggle (Settings, Providers, Models,
		// MCP/Skills, Agents, Hooks, Index, Onboarding).
		m.showWelcome = false
		return m, m.toggleSetupMode()

	case keyAltE:
		if !m.agent.mode {
			return m, m.enterSetupMode(setupTabExtensions)
		}

	case keyAltM:
		if !m.agent.mode {
			return m, m.enterSetupMode(setupTabModels)
		}

	case keyAltP:
		if !m.agent.mode {
			return m, m.enterSetupMode(setupTabProviders)
		}

	case keyAltT:
		if !m.agent.mode {
			return m, m.openAgentOverlay(m.openTracesView)
		}

	case keyAltU:
		if !m.agent.mode {
			return m, m.openAgentOverlay(m.openUsageView)
		}

	case keyAltI:
		if !m.agent.mode {
			return m, m.openAgentOverlay(m.openAboutView)
		}

	case keyAltK, keyF1:
		if !m.agent.mode {
			return m, m.openAgentOverlay(m.openPaletteView)
		}

	case keyAltW:
		if !m.agent.mode {
			return m, m.openAgentOverlay(m.openActivityView)
		}

	case keyAltC:
		if !m.agent.mode {
			return m, m.openAgentOverlay(m.openContextUsageView)
		}

	case keyAltG:
		if !m.agent.mode {
			return m, m.enterSetupMode(setupTabAgents)
		}

	case keyAltF:
		if !m.agent.mode {
			return m, m.attachFailedOrSelectedBlock()
		}

	case keyAltH:
		if !m.agent.mode {
			return m, m.openAgentOverlay(m.openTargetSelectorView)
		}

	case keyAltR:
		return m, m.toggleRecordingCmd()

	case keyAltO:
		return m, m.cyclePermissionMode()

	case "alt+a":
		// Only where there is a block to attach: elsewhere it is the shell's ESC a.
		if m.showBlocks {
			return m, m.attachBlock()
		}

	case "alt+s":
		// Only while the focused pane has a suggestion: elsewhere it is the shell's ESC s.
		if p := m.focusedPane(); p != nil && p.suggestion != nil && !m.agent.mode {
			return m, m.acceptSuggestion(p)
		}
	}

	if m.agent.mode {
		return m, m.handleAgentKey(msg)
	}
	// A plugin's binding is ctrl+alt+ and a letter or digit, which no shortcut above takes.
	if cmd, ok := m.pluginKey(msg); ok {
		return m, cmd
	}

	p := m.focusedPane()
	if p == nil || p.exited {
		return m, nil
	}
	// Shell scrollback navigation & explicit clipboard paste (REQ-TUI-014).
	switch msg.String() {
	case "shift+pgup":
		m.scrollFocusedShell(-max(m.bodyHeight()/2, 3))
		return m, nil
	case "shift+pgdown":
		m.scrollFocusedShell(max(m.bodyHeight()/2, 3))
		return m, nil
	case "pgup":
		if m.focusedShellScrollOffset() > 0 {
			m.scrollFocusedShell(-max(m.bodyHeight()/2, 3))
			return m, nil
		}
	case "pgdown":
		if m.focusedShellScrollOffset() > 0 {
			m.scrollFocusedShell(max(m.bodyHeight()/2, 3))
			return m, nil
		}
	case keyEsc:
		if m.focusedShellScrollOffset() > 0 {
			m.scrollPaneToBottom(p)
			return m, nil
		}
	case "ctrl+shift+v":
		return m, m.pasteFromClipboard(false)
	}
	if data := keyBytes(msg); len(data) > 0 {
		m.scrollPaneToBottom(p)
		if msg.String() == keyEnter && m.showWelcome {
			return m, tea.Batch(m.dismissWelcome(), m.inputCmd(p.sessionID, data))
		}
		return m, m.inputCmd(p.sessionID, data)
	}
	return m, nil
}

// keyBytes turns a keypress into what the shell should receive.
//
// Bubble Tea has already decoded the terminal's escape sequences into a key; this turns
// the common ones back into the bytes a PTY expects. It is deliberately small: F0's job is
// a usable terminal for shell work, and the full keyboard — function keys, the Kitty
// protocol, mouse reporting — belongs with the pane tree in T-F0-14 and the agent panel in
// T-F1-20, where there is something to test them against.
func keyBytes(msg tea.KeyPressMsg) []byte {
	switch msg.String() {
	case keyEnter:
		return []byte("\r")
	case keyTab:
		return []byte("\t")
	case keyBackspace:
		return []byte{0x7f}
	case "delete":
		return []byte("\x1b[3~")
	case keyEsc:
		return []byte{0x1b}
	case keyUp:
		return []byte("\x1b[A")
	case keyDown:
		return []byte("\x1b[B")
	case keyRight:
		return []byte("\x1b[C")
	case keyLeft:
		return []byte("\x1b[D")
	case "home":
		return []byte("\x1b[H")
	case "end":
		return []byte("\x1b[F")
	case keySpace:
		return []byte(" ")
	}

	key := tea.Key(msg)
	// A control combination the TUI did not claim goes to the shell: ctrl+c has to reach
	// the program, or a running command could never be interrupted.
	if key.Mod&tea.ModCtrl != 0 && key.Code >= 'a' && key.Code <= 'z' {
		return []byte{byte(key.Code - 'a' + 1)}
	}
	// alt plus a key is ESC and the key, which readline and zsh bind.
	if key.Mod == tea.ModAlt && key.Code >= ' ' && key.Code < 0x7f {
		return []byte{0x1b, byte(key.Code)}
	}
	if key.Text != "" {
		return []byte(key.Text)
	}
	return nil
}

// addTab installs a session created for a new tab and attaches to it.
func (m *Model) addTab(msg tabOpenedMsg) tea.Cmd {
	size := m.paneSize(1)
	screen, err := m.screens(size)
	if err != nil {
		m.status = err.Error()
		return nil
	}
	p := &pane{sessionID: msg.session.ID, cwd: msg.session.CWD, screen: screen, size: size}
	m.tabs = append(m.tabs, &tab{panes: []*pane{p}})
	m.current = len(m.tabs) - 1
	return m.subscribeCmd(p.sessionID)
}

// attach installs a session created for a split.
func (m *Model) attach(msg paneAttachedMsg) tea.Cmd {
	if msg.tab < 0 || msg.tab >= len(m.tabs) {
		return nil
	}
	t := m.tabs[msg.tab]
	if len(t.panes) >= maxPanesPerTab {
		return nil
	}

	size := m.paneSize(len(t.panes) + 1)
	screen, err := m.screens(size)
	if err != nil {
		m.status = err.Error()
		return nil
	}
	p := &pane{sessionID: msg.session.ID, cwd: msg.session.CWD, screen: screen, size: size}
	t.panes = append(t.panes, p)
	t.focused = len(t.panes) - 1

	// The pane that was already there just got narrower.
	cmds := []tea.Cmd{m.subscribeCmd(p.sessionID), m.resize(m.width, m.height)}
	return tea.Batch(cmds...)
}

func (m *Model) split() tea.Cmd {
	t := m.focusedTab()
	if t == nil {
		return nil
	}
	if len(t.panes) >= maxPanesPerTab {
		m.status = fmt.Sprintf("a tab holds %d panes in F0; the pane tree arrives with T-F0-14", maxPanesPerTab)
		return nil
	}
	return m.splitCmd(m.current)
}

// applyBlocks installs a block list, keeping the selection on the block it was on when
// that block is still there. A list that jumped to the newest entry every time a command
// finished would move the selection out from under whoever was reading it.
func (m *Model) applyBlocks(msg blocksLoadedMsg) {
	p := m.paneByID(msg.sessionID)
	if p == nil {
		return
	}
	var selectedID string
	if p.selected >= 0 && p.selected < len(p.blocks) {
		selectedID = p.blocks[p.selected].ID
	}

	p.blocks = msg.blocks
	p.selected = 0
	for i, b := range p.blocks {
		if b.ID == selectedID {
			p.selected = i
			break
		}
	}
}

// jumpBlock moves the selection. The list is newest first, so "previous block" — older —
// is a step towards the end of the slice.
func (m *Model) jumpBlock(direction int) tea.Cmd {
	p := m.focusedPane()
	if p == nil {
		return nil
	}
	if len(p.blocks) == 0 {
		// The list may simply not have been fetched yet, which is the common case before
		// ctrl+b has ever been pressed.
		return m.loadBlocksForFocus()
	}

	next := p.selected - direction
	if next < 0 {
		next = 0
		m.status = "already at the newest block"
	}
	if next >= len(p.blocks) {
		next = len(p.blocks) - 1
		m.status = "already at the oldest block held; `umb block search` finds older ones"
	}
	p.selected = next

	// Jumping is what the block list is for, so make it visible if it is not.
	if !m.showBlocks {
		m.showBlocks = true
		return m.resize(m.width, m.height)
	}
	return nil
}

func (m *Model) loadBlocksForFocus() tea.Cmd {
	p := m.focusedPane()
	if p == nil {
		return nil
	}
	return m.loadBlocksCmd(p.sessionID)
}

// applyEvent folds one daemon event into the model and re-arms the listener.
func (m *Model) applyEvent(msg daemonEventMsg) tea.Cmd {
	ev := msg.event

	switch ev.Kind {
	case ports.EventOutput:
		m.applyOutput(ev)

	case ports.EventBlockClosed:
		// The pane's agent thread starts where its last command ran, which a `cd` moved
		// from where the session started.
		if p := m.paneByID(ev.SessionID); p != nil {
			if ev.CWD != "" {
				p.cwd = ev.CWD
			}
			// The suggestion was for the block before this one.
			p.suggestion, p.lastClosed = nil, ev.BlockID
		}
		// A command finished, so the list changed. Refetching is cheaper to get right
		// than merging: the daemon's ordering is the one the list is defined by.
		if m.showBlocks {
			return tea.Batch(m.loadBlocksCmd(ev.SessionID), m.waitForEvent())
		}

	case ports.EventBlockSuggestion:
		// A suggestion takes seconds: one for a block that is no longer the pane's last is about
		// a command already scrolled past, and is dropped.
		if p := m.paneByID(ev.SessionID); p != nil && ev.BlockID == p.lastClosed {
			p.suggestion = &suggestion{blockID: ev.BlockID, text: ev.Text}
		}

	case ports.EventSessionExited:
		if p := m.paneByID(ev.SessionID); p != nil {
			p.exited = true
		}

	case ports.EventUnsubscribed:
		// The subscription was dropped, not the connection. API Spec §6: subscribe
		// again, and the fresh snapshot carries everything the dropped subscription had
		// not delivered.
		if p := m.paneByID(ev.SessionID); p != nil {
			m.detach(p)
		}
		// A remote host's link dropped (REQ-RMT-002): its session lives on there, and is
		// attached again when `remote.state_changed` says the host is back.
		if ev.Reason == remoteDisconnected {
			host, _, _ := strings.Cut(ev.SessionID, "/")
			m.status = "remote host " + host + " disconnected; waiting for it"
			return m.waitForEvent()
		}
		m.status = "the daemon dropped a subscription; re-attaching"
		return tea.Batch(m.subscribeCmd(ev.SessionID), m.waitForEvent())

	case ports.EventReconnecting:
		// The daemon closed the stream, as it does when a newer one takes its sessions over
		// (REQ-HND-001). The adapter is dialling; the panes stay as they are until it has.
		m.status = "the daemon went away; reconnecting"

	case ports.EventReconnected:
		// Everything this connection held went with it. Each pane attaches again from a fresh
		// snapshot. The thread list is read again, and its envelope seq restarts: the new
		// daemon's counter names nothing of the old one's (API §6). The panel's thread is
		// focused again, since a focus belongs to the connection that sent it (REQ-AGT-016).
		// The block list and the panel's extensions are read again too, for what changed in
		// between.
		m.agent.listedSeq = 0
		m.agent.conn++
		m.agent.viewing = ""
		cmds := []tea.Cmd{m.loadThreadsCmd(), m.syncView(), m.waitForEvent()}
		if m.showBlocks {
			cmds = append(cmds, m.loadBlocksForFocus())
		}
		if m.agent.open {
			cmds = append(cmds, m.loadExtensionsCmd())
		}
		for _, p := range m.allPanes() {
			m.detach(p)
			cmds = append(cmds, m.subscribeCmd(p.sessionID))
		}
		m.status = "reconnected to the daemon"
		return tea.Batch(cmds...)

	case ports.EventThreadDelta, ports.EventToolCall, ports.EventApprovalRequested, ports.EventTurnFinished,
		ports.EventThreadUpdated, ports.EventThreadAutoContinued,
		ports.EventAttentionChanged, ports.EventWorkspaceFocused, ports.EventWorkspaceContextChanged, ports.EventPlanUpdated,
		ports.EventContextCompacted:
		wasOpen := m.agent.open
		relist := m.applyAgentEvent(ev)
		if m.agent.open && !wasOpen {
			// An approval opened the panel: the panes just got narrower, and the extensions
			// view is listed as at every opening.
			return tea.Batch(m.resize(m.width, m.height), m.loadExtensionsCmd(), relist, m.waitForEvent())
		}
		return tea.Batch(relist, m.waitForEvent())

	case ports.EventMcpServerState:
		return tea.Batch(m.loadServersCmd(), m.waitForEvent())

	case ports.EventRemoteState:
		if ev.Status != remoteConnected {
			if ev.Status == "disconnected" {
				m.status = "remote host " + ev.Host + " disconnected; waiting for it"
			}
			return m.waitForEvent()
		}
		// The host is back: every pane of its sessions attaches from a fresh snapshot.
		cmds := []tea.Cmd{m.waitForEvent()}
		for _, p := range m.allPanes() {
			if strings.HasPrefix(p.sessionID, ev.Host+"/") {
				m.detach(p)
				cmds = append(cmds, m.subscribeCmd(p.sessionID))
			}
		}
		if len(cmds) > 1 {
			m.status = "remote host " + ev.Host + " reconnected"
		}
		return tea.Batch(cmds...)

	case ports.EventSkillChanged:
		return tea.Batch(m.loadSkillsCmd(), m.waitForEvent())

	case ports.EventPluginChanged:
		return tea.Batch(m.loadPluginKeysCmd(), m.waitForEvent())

	case ports.EventNotification:
		m.status = ev.Title
		if ev.Text != "" {
			m.status += " — " + ev.Text
		}

	case ports.EventPaneUpdated:
		m.applyPaneStatus(ev)

	case ports.EventPaneStateChanged:
		m.applyPaneStatus(ev)

	case ports.EventDisconnected:
		m.disconnected = true
		if ev.Err != nil {
			m.status = "lost the daemon: " + ev.Err.Error()
		} else {
			m.status = "lost the daemon"
		}
		// No re-arm: the channel is closed and nothing more will come from it.
		return nil
	}

	return m.waitForEvent()
}

// maxPendingChunks caps what a pane holds while it waits for its snapshot. The window is
// milliseconds wide, so anything past this is a snapshot that is not coming; dropping then
// is better than growing, and the screen is correct again as soon as one arrives.
const maxPendingChunks = 256

// applyOutput feeds a chunk to the pane's screen, or holds it until the snapshot lands.
func (m *Model) applyOutput(ev ports.Event) {
	p := m.paneByID(ev.SessionID)
	if p == nil || p.screen == nil {
		return
	}
	if !p.subscribed {
		if len(p.pending) < maxPendingChunks {
			p.pending = append(p.pending, ev)
		}
		return
	}
	// A chunk the snapshot already contained would print twice. The daemon promises not
	// to send one (REQ-API-002), and the client checks rather than trusts, because the
	// consequence is visible corruption of the screen rather than an error.
	if ev.Seq != 0 && ev.Seq <= p.lastSeq {
		return
	}
	if _, err := p.screen.Write(ev.Data); err != nil {
		m.status = err.Error()
		return
	}
	if ev.Seq > p.lastSeq {
		p.lastSeq = ev.Seq
	}
}

// applySubscription installs a snapshot: the screen as the daemon has it, and the sequence
// number everything after it is measured against.
func (m *Model) applySubscription(msg subscribedMsg) {
	p := m.paneByID(msg.sessionID)
	if p == nil || p.screen == nil {
		return
	}
	if _, err := p.screen.Write(msg.snapshot); err != nil {
		m.status = err.Error()
		return
	}
	p.lastSeq = msg.seq
	p.subscribed = true

	// Whatever arrived while the snapshot was in flight, now in order and measured
	// against the seq the snapshot is current as of.
	pending := p.pending
	p.pending = nil
	for _, ev := range pending {
		m.applyOutput(ev)
	}
}

// applyPaneStatus records OSC 7501 attention state and OSC 9;4 progress on the matching
// pane so the top tab strip renders live status icons and progress percentages (REQ-TUI-011).
func (m *Model) applyPaneStatus(ev ports.Event) {
	var target *pane
	if ev.SessionID != "" {
		target = m.paneByID(ev.SessionID)
	}
	if target == nil && ev.PaneID != "" {
		for _, t := range m.tabs {
			for _, p := range t.panes {
				if p.paneID == ev.PaneID {
					target = p
					break
				}
			}
			if target != nil {
				break
			}
		}
	}
	if target == nil {
		return
	}
	if ev.PaneID != "" {
		target.paneID = ev.PaneID
	}
	if ev.AttentionState != "" {
		target.attentionState = ev.AttentionState
	}
	if ev.StateSource != "" || ev.Kind == ports.EventPaneStateChanged {
		target.stateSource = ev.StateSource
	}
	if ev.Kind == ports.EventPaneUpdated {
		target.progressState = ev.ProgressState
		target.progressPercent = ev.ProgressPercent
	}
}

// sessionIDs reports every session the model is showing, for the tests.
func (m *Model) sessionIDs() []string {
	var out []string
	for _, t := range m.tabs {
		for _, p := range t.panes {
			out = append(out, p.sessionID)
		}
	}
	return out
}

// The `session.unsubscribed` reason and the `remote.state_changed` state of a remote host's
// link (API §5.44, §6).
const (
	remoteDisconnected = "remote_disconnected"
	remoteConnected    = "connected"
)

// detach readies a pane for a fresh snapshot. The screen is emptied, because a snapshot only
// reproduces the daemon's screen when it is replayed into an empty emulator: writing it over
// the old screen would leave stale rows underneath. The seq is reset, or the new snapshot's
// own sequence number would be judged against the old stream's, and `subscribed` goes back to
// false so a chunk that arrives before the snapshot waits for it instead of being drawn on a
// blank screen.
func (m *Model) detach(p *pane) {
	if p.screen != nil {
		if err := p.screen.Reset(); err != nil {
			m.status = err.Error()
		}
	}
	p.lastSeq = 0
	p.subscribed = false
	p.pending = nil
}
