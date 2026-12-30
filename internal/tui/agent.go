package tui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/tui/ports"
)

// The agent panel (REQ-TUI-001's agent half, REQ-TUI-002, REQ-TUI-003, REQ-TUI-004): a column
// beside the panes that shows what the agent can reach beyond its built-in tools, the focused
// workspace's threads (REQ-ORC-003), the selected
// thread's turn as it streams, the approvals pending on every thread, and the line the user
// is typing to it. ctrl+space moves input between the shell and the
// panel.

// Key names routed across the panel, shell, and providers view.
const (
	keyEsc       = "esc"
	keyAltE      = "alt+e"
	keyAltM      = "alt+m"
	keyAltP      = "alt+p"
	keyAltT      = "alt+t"
	keyUp        = "up"
	keyDown      = "down"
	keyLeft      = "left"
	keyRight     = "right"
	keyTab       = "tab"
	keySpace     = "space"
	keyEnter     = "enter"
	keyBackspace = "backspace"
)

type entryKind int

const (
	entryUser entryKind = iota
	entryAgent
	entryTool
	entryNote
)

type entry struct {
	kind entryKind
	// id is a tool call's, which its status changes are matched by.
	id   string
	text string
}

// threadView is what the panel shows of one thread: its transcript and its turn. The
// selected thread's is the panel's own; every other thread's is kept in agentPanel.views, so
// switching back finds what arrived meanwhile.
type threadView struct {
	running       bool
	thinking      bool
	historyLoaded bool
	entries       []entry
	// turnTools and turnSkills are the MCP tools the running turn called and the skills it
	// loaded, each once, in the order first used.
	turnTools  []string
	turnSkills []string
	// plan is the thread's live structured checklist (REQ-HRN-006).
	plan []ports.PlanStep
	// lastActivity caches a short one-line summary of the thread's latest live tool call
	// or thinking state so parent views show what every running subagent is doing.
	lastActivity string
	// lastBlockID stores the most recent recorded run_command block ID for /output / Alt+L.
	lastBlockID string
	// scrollOffset is the number of wrapped transcript lines scrolled up from the live bottom (0 = pinned).
	scrollOffset int
}

// agentPanel is the panel's state. The model owns one. Its thread is the selected one: the
// first message creates one when none is selected, and up and down select another of the
// focused workspace's threads (REQ-ORC-003).
type agentPanel struct {
	open bool
	// mode routes the keyboard to the panel instead of the focused shell (REQ-TUI-002).
	mode bool

	threadView
	threadID string
	// views are the transcripts of the threads not selected, by thread id.
	views map[string]*threadView
	// workspace is the daemon's focused workspace, "" for none, and threads every thread it
	// listed with it; the panel lists those of that workspace.
	workspace          string
	threads            []ports.Thread
	showAllThreads     bool
	sessionOnlyThreads bool
	sessionThreads     map[string]bool
	// listedSeq is the snapshot `seq` of the listing applied; an older one arriving later is
	// stale and dropped. conn counts the connections this client has had: a seq is only
	// comparable within one daemon's run, so a listing asked on an earlier connection is
	// dropped whatever its seq (API §6).
	listedSeq uint64
	conn      int
	// viewing is the thread the daemon was last told this client views: the panel's own
	// while the panel is on screen, none otherwise (REQ-AGT-016).
	viewing  string
	creating bool
	// queued is a message typed before the thread existed, sent once it does.
	queued *outgoing

	input  []rune
	cursor int
	// promptHistory stores sent user prompts for readline-style up/down recall.
	promptHistory []string
	histActive    bool
	histIdx       int
	histDraft     []rune

	// approvals are every thread's, answered oldest first, one chord each. answered keeps
	// what was answered here, so a late approval.list cannot bring one back.
	approvals []ports.Approval
	answered  map[string]bool
	showDiff  bool

	// servers and skills are the extensions view (REQ-TUI-004), listed at start, whenever
	// the panel opens and on every mcp.server_state or skill.changed.
	servers []ports.McpServer
	skills  []ports.Skill
	// trust is the open trust view, nil when none is (mcptrust.go).
	trust *trustView
	// providers is the open Providers & Auth view (alt+p), nil when closed (providers.go).
	providers *providersView
	// traces is the open Trace Inspector overlay (alt+t), nil when closed (traces.go).
	traces *tracesView
	// models is the open Provider & Model picker overlay (alt+m), nil when closed (models.go).
	models *modelsView
	// extensions is the open MCPs & Skills manager overlay (alt+e), nil when closed (extensions.go).
	extensions *extensionsView
	// usage is the open Token Usage & Cost overlay (alt+u), nil when closed (usage.go).
	usage *usageView
	// contextPicker is the open Add Context overlay (ctrl+a), nil when closed (context_picker.go).
	contextPicker *contextPickerView
	// about is the open About overlay (alt+i / /about), nil when closed (about.go, REQ-TUI-007).
	about *aboutView
	// palette is the open Command Palette overlay (alt+k / f1 / /palette), nil when closed (palette.go, REQ-TUI-010).
	palette *paletteView
	// activity is the open Activity Switcher overlay (alt+w / /activity / alt+a), nil when closed (activity.go, REQ-TUI-012).
	activity *activityView
	// contextUsage is the open Context Usage Inspector overlay (/context / alt+c), nil when closed (context_view.go, REQ-CTX-008).
	contextUsage *contextUsageView
	// sshTarget is the open Execution Target selector overlay (alt+h, REQ-TUI-008).
	sshTarget       *sshTargetView
	executionTarget string
	// agentsMgr is the open Agents Manager overlay (/agents / alt+g, REQ-TUI-013).
	agentsMgr *agentsManagerView
	// hooksMgr is the open Hooks Manager overlay (/hooks, REQ-TUI-013).
	hooksMgr *hooksManagerView
	// indexView is the open Local Semantic Code Index overlay (/index, REQ-IDX-006).
	indexView *indexOverlayView
	// onboarding is the open 5-step Onboarding Wizard overlay (/onboarding, REQ-ONB-001).
	onboarding *onboardingOverlayView
	// settingsView is the open interactive Settings overlay (/settings, REQ-CFG-007).
	settingsView *settingsOverlayView
	// activeProfile tracks the active primary agent profile for Tab cycling and header display.
	activeProfile string
	profilesCache []ports.AgentProfile
	// workspaceContext holds persistent folders, files, and images attached to the focused workspace.
	workspaceContext []ports.WorkspaceContextItem
	// pendingAttachments holds per-message file, image, or block attachments queued via ctrl+a.
	pendingAttachments []ports.Attachment
}

type outgoing struct {
	text        string
	attachments []ports.Attachment
}

// The messages the panel's commands send back.
type (
	threadCreatedMsg   struct{ threadID string }
	threadFailedMsg    struct{ err error }
	sentMsg            struct{ err error }
	threadCompactedMsg struct {
		threadID string
		res      ports.CompactResult
		err      error
	}
	blockOutputLoadedMsg struct {
		threadID string
		blockID  string
		output   string
		err      error
	}
	// cancelledMsg is thread.cancel's answer; stopped is false when no turn was running.
	cancelledMsg struct {
		threadID string
		stopped  bool
	}
	approvalsLoadedMsg struct {
		approvals []ports.Approval
		err       error
	}
	respondFailedMsg struct {
		approval ports.Approval
		err      error
	}
	serversLoadedMsg struct {
		servers []ports.McpServer
		err     error
	}
	skillsLoadedMsg struct {
		skills []ports.Skill
		err    error
	}
	threadsLoadedMsg struct {
		list ports.ThreadList
		err  error
		// conn is the connection the listing was asked on (agentState.conn).
		conn int
	}
)

// AgentMode reports whether keys go to the agent panel.
func (m *Model) AgentMode() bool { return m.agent.mode }

// AgentPanelOpen reports whether the panel is shown.
func (m *Model) AgentPanelOpen() bool { return m.agent.open }

// AgentInput is the line being typed to the agent.
func (m *Model) AgentInput() string { return string(m.agent.input) }

// AgentRunning reports whether the panel's thread has a turn running.
func (m *Model) AgentRunning() bool { return m.agent.running }

// PendingApprovals are the approvals waiting for an answer, oldest first.
func (m *Model) PendingApprovals() []ports.Approval {
	return append([]ports.Approval(nil), m.agent.approvals...)
}

// agentPanelWidth is the full-screen width used by AGENT, SETUP, and held views (REQ-TUI-014).
func (m *Model) agentPanelWidth() int {
	if !m.agent.open && m.held == nil {
		return 0
	}
	return max(m.width, 20)
}

// toggleMode is ctrl+space / f2 / ctrl+f: toggles full-screen mode between SHELL and AGENT
// in the same terminal without splitting the screen (REQ-TUI-002, REQ-TUI-014).
func (m *Model) toggleMode() tea.Cmd {
	if m.isSetupMode() {
		return m.enterAgentMode()
	}
	if m.agent.mode && m.agent.open {
		return m.enterShellMode()
	}
	return m.enterAgentMode()
}

// openAgentOverlay opens an overlay (traces, usage, palette, activity, context, about, or
// setup view) full-screen, remembering whether to return to AGENT or SHELL on close.
func (m *Model) openAgentOverlay(openFn func() tea.Cmd) tea.Cmd {
	m.showWelcome = false
	m.clearSelection()
	if !m.isSetupMode() {
		m.setupReturnToAgent = m.agent.open && m.agent.mode
	}
	m.agent.mode = true
	wasOpen := m.agent.open
	m.agent.open = true
	cmds := []tea.Cmd{openFn()}
	if !wasOpen {
		cmds = append(cmds, m.syncView(), m.loadExtensionsCmd(), m.loadThreadsCmd())
	}
	return tea.Batch(cmds...)
}

// closePanel hides the full-screen agent/setup view and gives the keyboard back to SHELL.
func (m *Model) closePanel() tea.Cmd {
	m.agent.open, m.agent.mode = false, false
	m.setupReturnToAgent = false
	return m.syncView()
}

// syncView tells the daemon which thread this client views, when that changed: a thread the
// panel shows is seen, so its finished turns are not left `done` (REQ-AGT-016).
func (m *Model) syncView() tea.Cmd {
	a := &m.agent
	want := ""
	if a.open {
		want = a.threadID
	}
	if want == a.viewing {
		return nil
	}
	a.viewing = want
	return m.focusCmd(want)
}

// attachBlock is "attach to agent" on the selected block (REQ-TUI-003): the panel opens in
// agent mode with `@block:<id>` in the input, ready for the user to say what to do with it.
func (m *Model) attachBlock() tea.Cmd {
	blk, ok := m.SelectedBlock()
	if !ok {
		m.status = "no block selected: ctrl+b opens the block list"
		return nil
	}
	m.agent.setInput("@block:" + blk.ID + " ")
	m.agent.mode = true
	if !m.agent.open {
		m.agent.open = true
		return tea.Batch(m.resize(m.width, m.height), m.syncView(), m.loadExtensionsCmd(), m.loadThreadsCmd())
	}
	return nil
}

// acceptSuggestion is alt+s on the focused pane's suggestion (REQ-AAI-002): the panel opens in
// agent mode on a new thread of the focused workspace, created at once, with the block and the
// suggestion in the input as a draft. Nothing is sent.
func (m *Model) acceptSuggestion(p *pane) tea.Cmd {
	a := &m.agent
	if a.creating {
		m.status = "a thread is being created: wait for it"
		return nil
	}
	sg := p.suggestion
	p.suggestion = nil
	if a.threadID != "" {
		kept := a.threadView
		if a.views == nil {
			a.views = map[string]*threadView{}
		}
		a.views[a.threadID] = &kept
	}
	a.threadView, a.threadID, a.queued = threadView{}, "", nil
	a.setInput("@block:" + sg.blockID + " " + inert(oneLine(sg.text)))
	a.mode, a.creating = true, true
	cmds := []tea.Cmd{m.createThreadCmd(p.cwd, a.workspace), m.syncView()}
	if !a.open {
		a.open = true
		cmds = append(cmds, m.resize(m.width, m.height), m.loadExtensionsCmd(), m.loadThreadsCmd())
	}
	return tea.Batch(cmds...)
}

// handleAgentKey is a keypress in agent mode that the TUI's own shortcuts did not claim.
//
// Approvals are answered with control chords, never letters: an approval can arrive while
// the user is typing, and the next letter of a word must not approve a write or persist an
// `always` rule. Everything printable is typed.
func (m *Model) handleAgentKey(msg tea.KeyPressMsg) tea.Cmd {
	a := &m.agent
	key := msg.String()

	if len(a.approvals) > 0 {
		switch key {
		case "ctrl+y":
			return m.answer("approve", "once")
		case "ctrl+r":
			return m.answer("approve", "thread")
		case "ctrl+l":
			return m.answer("approve", "always")
		case "ctrl+x":
			return m.answer("deny", "once")
		case "ctrl+e":
			a.showDiff = !a.showDiff
			return nil
		}
	}

	if m.isSetupMode() {
		if cmd, ok := m.handleSetupTabSwitch(key); ok {
			return cmd
		}
	}

	wasSetup := m.isSetupMode()
	finishSub := func(cmd tea.Cmd) tea.Cmd {
		if wasSetup && !m.isSetupMode() && !m.setupReturnToAgent {
			return tea.Batch(cmd, m.closePanel())
		}
		return cmd
	}

	if a.providers != nil {
		return finishSub(m.handleProvidersKey(msg))
	}
	if a.traces != nil {
		return m.handleTracesKey(msg)
	}
	if a.models != nil {
		return finishSub(m.handleModelsKey(msg))
	}
	if a.extensions != nil {
		return finishSub(m.handleExtensionsKey(msg))
	}
	if a.usage != nil {
		return m.handleUsageKey(msg)
	}
	if a.contextPicker != nil {
		return m.handleContextPickerKey(msg)
	}
	if a.about != nil {
		return m.handleAboutKey(msg)
	}
	if a.palette != nil {
		return m.handlePaletteKey(msg)
	}
	if a.activity != nil {
		return m.handleActivityKey(msg)
	}
	if a.contextUsage != nil {
		return m.handleContextUsageKey(msg)
	}
	if a.sshTarget != nil {
		return m.handleTargetSelectorKey(msg)
	}
	if a.agentsMgr != nil {
		return finishSub(m.handleAgentsManagerKey(msg))
	}
	if a.hooksMgr != nil {
		return finishSub(m.handleHooksManagerKey(msg))
	}
	if a.indexView != nil {
		return finishSub(m.handleIndexViewKey(msg))
	}
	if a.onboarding != nil {
		return finishSub(m.handleOnboardingKey(msg))
	}
	if a.settingsView != nil {
		return finishSub(m.handleSettingsViewKey(msg))
	}

	switch key {
	case "ctrl+shift+v":
		return m.pasteFromClipboard(false)
	case "alt+v":
		m.attachClipboardImage()
		return nil
	case "alt+l":
		return m.handleOutputSlash()
	case keyAltG:
		return m.enterSetupMode(setupTabAgents)
	case keyAltO, keyShiftTab:
		return m.cyclePermissionMode()
	case keyTab:
		if len(a.input) == 0 {
			return m.cyclePrimaryAgentProfile()
		}
		return nil
	case keyAltK, keyF1:
		return m.openPaletteView()
	case keyAltW:
		return m.openActivityView()
	case keyAltC:
		return m.openContextUsageView()
	case keyAltF:
		return m.attachFailedOrSelectedBlock()
	case keyAltH:
		return m.openTargetSelectorView()
	case keyAltI:
		return m.openAboutView()
	case keyAltR:
		return m.toggleRecordingCmd()
	case keyCtrlA:
		return m.openContextPicker()
	case keyAltE:
		return m.openExtensionsView()
	case keyAltM:
		return m.openModelsView("")
	case keyAltP:
		return m.openProvidersView()
	case keyAltT:
		return m.openTracesView()
	case keyAltU:
		return m.openUsageView()
	case "ctrl+w":
		return m.nextHeldServer()
	case "ctrl+v":
		// When the MCP trust view is open, ctrl+v trusts the shown digest (ignoring repeats);
		// otherwise in AGENT chat, ctrl+v pastes text or a screenshot image from the clipboard.
		if a.trust != nil {
			if !msg.IsRepeat {
				return m.trustShown()
			}
			return nil
		}
		return m.pasteFromClipboard(false)
	case keyUp:
		if len(a.promptHistory) > 0 {
			m.historyStep(-1)
			return nil
		}
		return m.selectThread(-1)
	case keyDown:
		if a.histActive {
			m.historyStep(+1)
			return nil
		}
		return m.selectThread(+1)
	case "alt+up":
		return m.selectThread(-1)
	case "alt+down":
		return m.selectThread(+1)
	case "pgup", "ctrl+u":
		m.scrollAgent(max(m.bodyHeight()/3, 5))
		return nil
	case "pgdown", "ctrl+d":
		m.scrollAgent(-max(m.bodyHeight()/3, 5))
		return nil
	case "shift+up":
		m.scrollAgent(1)
		return nil
	case "shift+down":
		m.scrollAgent(-1)
		return nil
	case keyLeft:
		a.clampCursor()
		if a.cursor > 0 {
			a.cursor--
		}
		return nil
	case keyRight:
		a.clampCursor()
		if a.cursor < len(a.input) {
			a.cursor++
		}
		return nil
	case "home":
		a.cursor = 0
		return nil
	case "end", "ctrl+e":
		a.cursor = len(a.input)
		return nil
	case keyEnter:
		return m.sendInput()
	case "alt+backspace":
		m.popLastAttachment()
		return nil
	case keyBackspace:
		a.histActive, a.histDraft = false, nil
		if len(a.input) == 0 && len(a.pendingAttachments) > 0 {
			m.popLastAttachment()
			return nil
		}
		a.backspace()
		return nil
	case "delete":
		a.histActive, a.histDraft = false, nil
		a.deleteForward()
		return nil
	case "ctrl+c":
		if a.running || len(a.approvals) > 0 {
			return m.cancelTurn()
		}
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return nil
	case keyEsc:
		if a.trust != nil {
			a.trust = nil
			return nil
		}
		if len(a.input) > 0 {
			a.clearInput()
			a.histActive, a.histDraft = false, nil
			return nil
		}
		if a.scrollOffset > 0 {
			a.scrollOffset = 0
			return nil
		}
		return m.closePanel()
	case keySpace:
		a.histActive, a.histDraft = false, nil
		a.insertRunes([]rune{' '})
		return nil
	}
	if text := tea.Key(msg).Text; text != "" {
		a.histActive, a.histDraft = false, nil
		a.insertRunes([]rune(text))
	}
	return nil
}

func (a *agentPanel) clampCursor() {
	if a.cursor < 0 {
		a.cursor = 0
	}
	if a.cursor > len(a.input) {
		a.cursor = len(a.input)
	}
}

func (a *agentPanel) setInput(s string) {
	a.input = []rune(s)
	a.cursor = len(a.input)
}

func (a *agentPanel) clearInput() {
	a.input = nil
	a.cursor = 0
}

func (a *agentPanel) insertRunes(rs []rune) {
	if len(rs) == 0 {
		return
	}
	a.clampCursor()
	out := make([]rune, 0, len(a.input)+len(rs))
	out = append(out, a.input[:a.cursor]...)
	out = append(out, rs...)
	out = append(out, a.input[a.cursor:]...)
	a.input = out
	a.cursor += len(rs)
}

func (a *agentPanel) backspace() {
	a.clampCursor()
	if a.cursor == 0 {
		return
	}
	a.input = append(a.input[:a.cursor-1], a.input[a.cursor:]...)
	a.cursor--
}

func (a *agentPanel) deleteForward() {
	a.clampCursor()
	if a.cursor >= len(a.input) {
		return
	}
	a.input = append(a.input[:a.cursor], a.input[a.cursor+1:]...)
}

// historyStep walks backward (delta < 0) or forward (delta > 0) through sent prompts,
// preserving any unsent draft so pressing down past the newest prompt restores it.
func (m *Model) historyStep(delta int) {
	a := &m.agent
	if len(a.promptHistory) == 0 {
		return
	}
	if delta < 0 {
		if !a.histActive {
			a.histDraft = append([]rune(nil), a.input...)
			a.histActive = true
			a.histIdx = len(a.promptHistory) - 1
		} else if a.histIdx > 0 {
			a.histIdx--
		}
		a.setInput(a.promptHistory[a.histIdx])
		return
	}
	if !a.histActive {
		return
	}
	if a.histIdx < len(a.promptHistory)-1 {
		a.histIdx++
		a.setInput(a.promptHistory[a.histIdx])
		return
	}
	a.histActive = false
	a.setInput(string(a.histDraft))
	a.histDraft = nil
}

// paste is text pasted in agent mode: if the pasted payload is raw binary image bytes or
// a single existing local image file path (e.g. dragged into the terminal), attach it
// directly as an image chip; otherwise insert it as one line of the input without control
// characters.
func (m *Model) paste(text string) {
	if ext, ok := detectImageExt([]byte(text)); ok {
		m.saveAndQueueImageBytes([]byte(text), ext)
		return
	}
	if strings.ContainsRune(text, '\x00') {
		m.status = "ignored binary paste (use Alt+V or /screenshot to attach images)"
		return
	}
	if abs, ok := resolveImagePath(text); ok {
		m.queueImageAttachment(abs)
		return
	}
	text = strings.ReplaceAll(sanitize(text), "\n", " ")
	m.agent.histActive, m.agent.histDraft = false, nil
	m.agent.insertRunes([]rune(text))
}

// sendInput sends the typed line, creating the thread on the first message.
func (m *Model) sendInput() tea.Cmd {
	a := &m.agent
	text := strings.TrimSpace(string(a.input))
	if text == "" {
		return nil
	}
	if text == "/about" {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.openAboutView()
	}
	if text == "/palette" {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.openPaletteView()
	}
	if text == "/activity" {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.openActivityView()
	}
	if text == "/context" {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.openContextUsageView()
	}
	if strings.HasPrefix(text, "/context ") {
		arg := strings.TrimSpace(strings.TrimPrefix(text, "/context "))
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		if strings.EqualFold(arg, "compact") || strings.HasPrefix(strings.ToLower(arg), "compact ") {
			if a.threadID == "" {
				m.status = statusNoThreadCompact
				return nil
			}
			if a.running || a.queued != nil {
				m.status = "a turn is running: wait for it before compacting"
				return nil
			}
			focus := strings.TrimSpace(strings.TrimPrefix(arg, "compact"))
			m.status = statusCompactingContext
			return m.compactThreadCmd(a.threadID, focus)
		}
		return m.openContextUsageView()
	}
	if text == "/output" {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.handleOutputSlash()
	}
	if text == "/screenshot" || text == "/paste-image" || text == "/img" || text == "/image" ||
		strings.HasPrefix(text, "/img ") || strings.HasPrefix(text, "/image ") {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		cmdName, arg, _ := strings.Cut(text, " ")
		m.handleImageSlash(cmdName, arg)
		return nil
	}
	if text == "/unattach" || text == "/clear-attachments" {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		m.clearPendingAttachments()
		return nil
	}
	if text == "/target" {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.openTargetSelectorView()
	}
	if text == "/agents" {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.openAgentsManagerView()
	}
	if text == "/agents init" || strings.HasPrefix(text, "/agents init ") {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.handleAgentsInitSlash(strings.TrimPrefix(text, "/agents init"))
	}
	if text == "/hooks" {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.openHooksManagerView()
	}
	if text == "/index" {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.openIndexView()
	}
	if text == "/onboarding" {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.openOnboardingView()
	}
	if text == "/setup" {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.enterSetupMode(m.lastSetupTab)
	}
	if text == "/settings" {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.enterSetupMode(setupTabSettings)
	}
	if text == "/models" {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.enterSetupMode(setupTabModels)
	}
	if text == "/providers" || text == "/auth" {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.enterSetupMode(setupTabProviders)
	}
	if text == "/mcp" || text == "/skills" || text == "/extensions" {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.enterSetupMode(setupTabExtensions)
	}
	if text == "/traces" {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.openTracesView()
	}
	if text == "/usage" {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.openUsageView()
	}
	if text == "/auto" {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.setPermissionMode(modeAutoEdit)
	}
	if text == "/mode" || strings.HasPrefix(text, "/mode ") {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.handleModeSlash(strings.TrimPrefix(text, "/mode"))
	}
	if text == "/budget" || strings.HasPrefix(text, "/budget ") {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.handleBudgetSlash(strings.TrimPrefix(text, "/budget"))
	}
	if text == "/threads" || strings.HasPrefix(text, "/threads ") {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.handleThreadsSlash(strings.TrimPrefix(text, "/threads"))
	}
	if text == "/project" || strings.HasPrefix(text, "/project ") {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.handleProjectSlash(strings.TrimPrefix(text, "/project"))
	}
	if text == "/new" || strings.HasPrefix(text, "/new ") {
		rest := strings.TrimSpace(strings.TrimPrefix(text, "/new"))
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.handleNewThreadSlash(rest)
	}
	if text == "/help" || text == "/?" {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.handleHelpSlash()
	}
	if strings.HasPrefix(text, "!") {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		a.scrollOffset = 0
		return m.handleBangCommand(strings.TrimPrefix(text, "!"))
	}
	if text == "/fork" || strings.HasPrefix(text, "/fork ") {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		a.scrollOffset = 0
		return m.handleForkSlash(strings.TrimPrefix(text, "/fork"))
	}
	if text == "/autocontinue" || strings.HasPrefix(text, "/autocontinue ") {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.handleAutoContinueSlash(strings.TrimPrefix(text, "/autocontinue"))
	}
	if text == "/copy" || strings.HasPrefix(text, "/copy ") {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.handleCopySlash(strings.TrimPrefix(text, "/copy"))
	}
	if text == "/mouse" {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		m.mouseScroll = !m.mouseScroll
		if m.mouseScroll {
			m.status = "mouse wheel scroll: ON (hold Option/Shift to select text; /mouse to turn off)"
		} else {
			m.status = "mouse wheel scroll: OFF (native mouse select & copy enabled; use ctrl+u/d to scroll)"
		}
		return nil
	}
	if text == "/agent" || strings.HasPrefix(text, "/agent ") {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.switchActiveAgentProfile(strings.TrimPrefix(text, "/agent"))
	}
	if text == "/record" || strings.HasPrefix(text, "/record ") {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		return m.handleRecordSlashCommand(strings.TrimPrefix(text, "/record"))
	}
	if text == "/compact" || strings.HasPrefix(text, "/compact ") {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		if a.threadID == "" {
			m.status = statusNoThreadCompact
			return nil
		}
		text = expandAgentMention(text)
		if a.running || a.queued != nil {
			m.status = "a turn is running: wait for it before compacting"
			return nil
		}
		focus := strings.TrimSpace(strings.TrimPrefix(text, "/compact"))
		m.status = statusCompactingContext
		return m.compactThreadCmd(a.threadID, focus)
	}
	if rest, ok := strings.CutPrefix(text, "/skill "); ok {
		parts := strings.SplitN(strings.TrimSpace(rest), " ", 2)
		if len(parts) > 0 && parts[0] != "" {
			if len(parts) == 2 && strings.TrimSpace(parts[1]) != "" {
				text = fmt.Sprintf("Load skill `%s` via `skill_load` and apply it to: %s", parts[0], strings.TrimSpace(parts[1]))
			} else {
				text = fmt.Sprintf("Load skill `%s` via `skill_load` and summarize how to use it for this workspace.", parts[0])
			}
		}
	} else if cmdTok, isSlash := unknownSlashCommand(text); isSlash {
		a.clearInput()
		a.histActive, a.histDraft = false, nil
		hint := "type /help for commands"
		if sug := suggestSlashCommand(cmdTok); sug != "" {
			hint = fmt.Sprintf("did you mean %s? (type /help)", sug)
		}
		note := fmt.Sprintf("unknown slash command %q — %s", cmdTok, hint)
		a.entries = append(a.entries, entry{kind: entryNote, text: note})
		a.scrollOffset = 0
		m.status = note
		return nil
	}
	text = expandAgentMention(text)
	if a.running || a.queued != nil {
		m.status = "a turn is running: wait for it, or ctrl+c to stop it"
		return nil
	}
	atts := parseAttachments(text)
	var queued []ports.Attachment
	if len(a.pendingAttachments) > 0 {
		queued = append(queued, a.pendingAttachments...)
		atts = append(atts, a.pendingAttachments...)
		a.pendingAttachments = nil
	}
	out := outgoing{text: text, attachments: atts}
	if len(a.promptHistory) == 0 || a.promptHistory[len(a.promptHistory)-1] != text {
		a.promptHistory = append(a.promptHistory, text)
	}
	a.histActive, a.histDraft = false, nil
	a.scrollOffset = 0
	a.clearInput()
	a.entries = append(a.entries, entry{kind: entryUser, text: formatUserTranscript(text, queued)})
	a.running = true

	if a.threadID != "" {
		return m.sendCmd(a.threadID, out)
	}
	a.queued = &out
	if a.creating {
		return nil
	}
	a.creating = true
	cwd := ""
	if p := m.focusedPane(); p != nil {
		cwd = p.cwd
	}
	if cwd == "" {
		cwd = m.startCWD
	}
	if cwd == "" {
		for _, it := range a.workspaceContext {
			if it.Kind == ctxPickKindFolder && it.Path != "" {
				cwd = it.Path
				break
			}
		}
	}
	return m.createThreadCmd(cwd, a.workspace)
}

// threadCreated installs the thread and sends what was waiting for it.
func (m *Model) threadCreated(msg threadCreatedMsg) tea.Cmd {
	a := &m.agent
	a.threadID, a.creating = msg.threadID, false
	a.markSessionThread(msg.threadID)
	view := tea.Batch(m.syncView(), m.loadThreadsCmd())
	if a.queued == nil {
		return view
	}
	out := *a.queued
	a.queued = nil
	return tea.Batch(view, m.sendCmd(a.threadID, out))
}

func (m *Model) agentFailed(err error) {
	a := &m.agent
	a.creating, a.running, a.queued = false, false, nil
	a.entries = append(a.entries, entry{kind: entryNote, text: "not sent: " + err.Error()})
	m.status = err.Error()
}

// formatUserTranscript appends visible badges for queued attachments (pasted screenshots,
// picker files/blocks) that are not already written inline in the prompt text.
func formatUserTranscript(text string, queued []ports.Attachment) string {
	if len(queued) == 0 {
		return text
	}
	labels := make([]string, 0, len(queued))
	for _, att := range queued {
		name := filepath.Base(att.Ref)
		if name == "" || name == "." {
			name = att.Ref
		}
		switch att.Kind {
		case ctxPickKindImage:
			labels = append(labels, "🖼 "+name)
		case ctxPickKindFile, attKindDir:
			labels = append(labels, "@"+name)
		case ctxPickKindBlock:
			labels = append(labels, "block:"+att.Ref)
		default:
			labels = append(labels, att.Kind+":"+name)
		}
	}
	return text + " [" + strings.Join(labels, ", ") + "]"
}

func approvalSafePrefix(apr ports.Approval) string {
	if apr.Risk != string(secdomain.RiskExec) ||
		apr.Reason == secdomain.ReasonDestructive ||
		apr.Reason == secdomain.ReasonTainted ||
		strings.HasPrefix(apr.Summary, "[SSH:") ||
		strings.HasPrefix(apr.Reason, "[SSH:") {
		return ""
	}
	return secdomain.SafeExecApprovalPrefix(apr.Summary)
}

func approvalRememberable(apr ports.Approval) bool {
	if strings.HasPrefix(apr.Summary, "[SSH:") ||
		strings.HasPrefix(apr.Reason, "[SSH:") ||
		apr.Reason == secdomain.ReasonDestructive ||
		strings.ContainsAny(apr.Summary, "*?") {
		return false
	}
	return apr.Risk != string(secdomain.RiskExec) || len(secdomain.CommandParts(apr.Summary)) == 1
}

// answer replies to the oldest pending approval.
func (m *Model) answer(decision, scope string) tea.Cmd {
	a := &m.agent
	apr := a.approvals[0]
	a.approvals = a.approvals[1:]
	a.showDiff = false
	if a.answered == nil {
		a.answered = map[string]bool{}
	}
	a.answered[apr.ID] = true
	pattern := ""
	if decision == "approve" && scope == "thread" {
		pattern = approvalSafePrefix(apr)
	}
	verb := map[string]string{"approve": "approved", "deny": "denied"}[decision]
	switch scope {
	case "always":
		if approvalRememberable(apr) {
			verb += " always"
		} else {
			verb += " once (cannot be remembered)"
		}
	case "thread":
		switch {
		case pattern != "":
			verb += fmt.Sprintf(" for this thread (%s)", pattern)
		case approvalRememberable(apr):
			verb += " for this thread"
		default:
			verb += " once (cannot be remembered)"
		}
	}
	note := entry{kind: entryNote, text: fmt.Sprintf("%s %s %s", verb, apr.Tool, truncate(oneLine(apr.Summary), 120))}
	if apr.ThreadID == "" || apr.ThreadID == a.threadID {
		a.entries = append(a.entries, note)
	} else {
		v := m.viewOf(apr.ThreadID)
		v.entries = append(v.entries, note)
	}
	return m.respondCmd(apr, decision, scope, pattern)
}

// cancelTurn is ctrl+c: it stops the turn whose approval is shown, or else the panel's own.
// A message still waiting for its thread is taken back instead: there is no turn yet.
func (m *Model) cancelTurn() tea.Cmd {
	a := &m.agent
	if a.queued != nil {
		a.queued, a.running = nil, false
		a.entries = append(a.entries, entry{kind: entryNote, text: "not sent: stopped before the thread existed"})
		return nil
	}
	target := a.threadID
	if len(a.approvals) > 0 {
		target = a.approvals[0].ThreadID
	}
	if target == "" {
		return nil
	}
	m.status = "stopping the turn"
	return m.cancelCmd(target)
}

// cancelled is thread.cancel's answer. One that stopped nothing means the panel missed the
// turn's end, which a lossy bus or a reconnect can do; waiting for it would refuse every
// later message.
//
// Its approvals go too: with no turn, nothing is waiting on them.
func (m *Model) cancelled(msg cancelledMsg) {
	a := &m.agent
	if msg.stopped {
		return
	}
	m.dropApprovals(msg.threadID)
	if msg.threadID != a.threadID {
		if v, ok := a.views[msg.threadID]; ok {
			v.running, v.thinking = false, false
		}
		return
	}
	if !a.running {
		return
	}
	a.running, a.thinking = false, false
	a.entries = append(a.entries, entry{kind: entryNote, text: "no turn was running"})
}

// dropApprovals takes a thread's approvals off the panel.
func (m *Model) dropApprovals(threadID string) {
	a := &m.agent
	kept := a.approvals[:0]
	for _, apr := range a.approvals {
		if apr.ThreadID != threadID {
			kept = append(kept, apr)
		}
	}
	a.approvals = kept
	if len(kept) == 0 {
		a.showDiff = false
	}
}

// respondFailed is an answer that did not go through. One the daemon never took — a
// timeout, a lost connection — puts the approval back, to be answered again; one it says
// was already decided or has expired leaves nothing to answer.
func (m *Model) respondFailed(msg respondFailedMsg) {
	a := &m.agent
	if errors.Is(msg.err, ports.ErrApprovalGone) {
		a.entries = append(a.entries, entry{kind: entryNote, text: "already decided or expired: " + msg.approval.Tool + " " + msg.approval.Summary})
		return
	}
	delete(a.answered, msg.approval.ID)
	a.approvals = append([]ports.Approval{msg.approval}, a.approvals...)
	m.status = "the answer did not go through: " + msg.err.Error()
}

// addApproval queues one approval, once: approval.list and approval.requested can both
// carry it.
func (m *Model) addApproval(apr ports.Approval) {
	a := &m.agent
	if a.answered[apr.ID] {
		return
	}
	for _, have := range a.approvals {
		if have.ID == apr.ID {
			return
		}
	}
	a.approvals = append(a.approvals, apr)
	a.open = true
}

// approvalsLoaded is approval.list's answer at start: what is still waiting from before
// this run, of any thread.
func (m *Model) approvalsLoaded(msg approvalsLoadedMsg) tea.Cmd {
	if msg.err != nil {
		m.status = "approvals: " + msg.err.Error()
		return nil
	}
	wasOpen := m.agent.open
	for _, apr := range msg.approvals {
		m.addApproval(apr)
	}
	if m.agent.open && !wasOpen {
		return tea.Batch(m.resize(m.width, m.height), m.loadExtensionsCmd())
	}
	return nil
}

// threadsLoaded replaces the listing. A failed one keeps the last and says so.
//
// Listings run concurrently, so one older than the listing applied is dropped. A thread the
// listing shows running is running in its view too, whoever started the turn; one shown idle
// is left to its own turn's end, since a send of this panel may not be listed yet. The views
// of threads no longer listed are dropped, which bounds them: an ephemeral thread, `umb ai`'s,
// is never listed.
func (m *Model) threadsLoaded(msg threadsLoadedMsg) tea.Cmd {
	a := &m.agent
	if msg.err != nil {
		m.status = "threads: " + msg.err.Error()
		return nil
	}
	if msg.conn != a.conn || msg.list.Seq < a.listedSeq {
		return nil
	}
	a.listedSeq = msg.list.Seq
	prevTokens := make(map[string]int64, len(a.threads))
	for _, prev := range a.threads {
		if prev.TokensUsed > 0 {
			prevTokens[prev.ID] = prev.TokensUsed
		}
	}
	nextThreads := make([]ports.Thread, len(msg.list.Threads))
	copy(nextThreads, msg.list.Threads)
	for i := range nextThreads {
		if nextThreads[i].State == "running" && prevTokens[nextThreads[i].ID] > nextThreads[i].TokensUsed {
			nextThreads[i].TokensUsed = prevTokens[nextThreads[i].ID]
		}
	}
	a.workspace, a.threads = msg.list.WorkspaceID, nextThreads
	for id := range a.views {
		if _, ok := m.listed(id); !ok {
			delete(a.views, id)
		}
	}
	for id, v := range a.views {
		if m.listedRunning(id) {
			v.running = true
		}
	}
	if a.threadID != "" && m.listedRunning(a.threadID) {
		a.running = true
	}
	if m.resumeThreadPending && a.threadID == "" {
		m.resumeThreadPending = false
		if shown := m.shownThreads(); len(shown) > 0 {
			return m.switchTo(shown[0].ID)
		}
	}
	return nil
}

// handleThreadsSlash switches the AGENT thread list between current-session isolation
// (`session`, clean fresh start), current-project history (`project`), and all projects (`all`).
func (m *Model) handleThreadsSlash(raw string) tea.Cmd {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		switch {
		case m.agent.sessionOnlyThreads && !m.agent.showAllThreads:
			m.agent.sessionOnlyThreads = false
			m.agent.showAllThreads = false
		case !m.agent.showAllThreads:
			m.agent.showAllThreads = true
		default:
			m.agent.sessionOnlyThreads = false
			m.agent.showAllThreads = false
		}
	case "session", "fresh", "clean":
		m.agent.sessionOnlyThreads = true
		m.agent.showAllThreads = false
	case providerFilterAll:
		m.agent.sessionOnlyThreads = false
		m.agent.showAllThreads = true
	case "project", "local", "cwd":
		m.agent.sessionOnlyThreads = false
		m.agent.showAllThreads = false
	default:
		m.status = "usage: /threads [session|project|all]"
		return nil
	}
	switch {
	case m.agent.showAllThreads:
		m.status = "threads: showing all projects (/threads project or /threads session to filter)"
	case m.agent.sessionOnlyThreads:
		m.status = "threads: current session only (/threads project to show history)"
	case m.activeProjectDir() != "":
		m.status = "threads: scoped to " + filepath.Base(m.activeProjectDir()) + " (/threads all for all)"
	default:
		m.status = "threads: scoped to current project"
	}
	return nil
}

// handleHelpSlash prints a concise reference of AGENT slash commands and shortcuts
// directly into the active transcript, even while a turn is running.
func (m *Model) handleHelpSlash() tea.Cmd {
	help := strings.Join([]string{
		"umbral-code slash commands:",
		"  /autocontinue [on|off|1..10]  toggle or set auto-fork hop cap (live)",
		"  /new [prompt]                 start a fresh top-level thread",
		"  /fork [prompt]                fork thread with fresh token budget",
		"  /budget [+200k|500k]          extend active thread token budget",
		"  /compact [focus]              compact thread context now",
		"  /context                      inspect context window & loaded rules/skills",
		"  /mode [normal|auto-edit|ask]  switch permission mode (/auto = auto-edit)",
		"  /threads [session|project|all] filter thread list (this session, project, or all)",
		"  /project [show|init|reset]    inspect or save per-project model overrides",
		"  /output  (alt+l)              show last run_command block output",
		"  /copy [cmd]                   copy last response (or fenced code block)",
		"  /setup /settings /models /providers /agents /hooks /index /traces /usage",
		"  !<command>                    run shell command directly in focused pane",
	}, "\n")
	m.agent.entries = append(m.agent.entries, entry{kind: entryNote, text: help})
	m.agent.scrollOffset = 0
	m.status = "slash commands listed above"
	return nil
}

var knownSlashCommandNames = strings.Fields(
	"activity agent agents auth auto autocontinue budget clear-attachments compact context copy extensions " +
		"fork help hooks image img index mcp mode models mouse new onboarding output palette paste-image " +
		"project providers record screenshot settings setup skill skills target threads traces unattach usage",
)

// handleNewThreadSlash detaches the active thread view and prepares a fresh top-level thread
// (optionally sending prompt immediately).
func (m *Model) handleNewThreadSlash(prompt string) tea.Cmd {
	a := &m.agent
	if a.creating {
		m.status = "a thread is being created: wait for it"
		return nil
	}
	if a.threadID != "" {
		kept := a.threadView
		if a.views == nil {
			a.views = map[string]*threadView{}
		}
		a.views[a.threadID] = &kept
	}
	a.threadView, a.threadID, a.queued = threadView{}, "", nil
	a.scrollOffset = 0
	a.sessionOnlyThreads = true
	a.showAllThreads = false
	a.sessionThreads = map[string]bool{}
	if prompt != "" {
		a.setInput(prompt)
		return m.sendInput()
	}
	m.status = "fresh thread ready — chat & forks clean (/threads project for history)"
	return m.syncView()
}

func (a *agentPanel) markSessionThread(id string) {
	if id == "" {
		return
	}
	if a.sessionThreads == nil {
		a.sessionThreads = map[string]bool{}
	}
	a.sessionThreads[id] = true
}

// unknownSlashCommand reports whether text starts with a bare unrecognized `/command`
// token (e.g. `/autoontinue 6`), while allowing absolute file paths like `/home/user/file.py`.
func unknownSlashCommand(text string) (string, bool) {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 0 {
		return "", false
	}
	tok := fields[0]
	if len(tok) < 2 || tok[0] != '/' {
		return "", false
	}
	// Paths like /home/user/... or /tmp/foo.txt contain a second slash or dot extension.
	if strings.Contains(tok[1:], "/") || strings.Contains(tok[1:], ".") {
		return "", false
	}
	for _, r := range tok[1:] {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' {
			return "", false
		}
	}
	return tok, true
}

func suggestSlashCommand(typo string) string {
	low := strings.TrimPrefix(strings.ToLower(typo), "/")
	best, bestDist := "", 4
	for _, cand := range knownSlashCommandNames {
		d := editDistance(low, cand)
		if d < bestDist {
			bestDist = d
			best = cand
		}
	}
	if best == "" {
		return ""
	}
	return "/" + best
}

func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	curr := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		curr[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			curr[j] = min(prev[j]+1, min(curr[j-1]+1, prev[j-1]+cost))
		}
		prev, curr = curr, prev
	}
	return prev[len(rb)]
}

// activeProjectDir returns the current project directory for scoping AGENT threads:
// the focused shell pane's CWD when known, falling back to launch initialCWD.
func (m *Model) activeProjectDir() string {
	if dir := strings.TrimSpace(m.sessionStartCWD()); dir != "" {
		return filepath.Clean(dir)
	}
	return ""
}

// threadMatchesProject reports whether a thread whose CWD is threadCWD belongs to projectDir
// (exact directory match or subdirectory). Empty projectDir or threadCWD matches everything so
// synthetic unit-test threads without CWDs remain unaffected.
func threadMatchesProject(threadCWD, projectDir string) bool {
	if projectDir == "" || strings.TrimSpace(threadCWD) == "" {
		return true
	}
	tc := filepath.Clean(threadCWD)
	pc := filepath.Clean(projectDir)
	if tc == pc {
		return true
	}
	rel, err := filepath.Rel(pc, tc)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// shownThreads are the threads the panel lists: the focused workspace's, or with none focused
// those of no workspace (REQ-ORC-003), scoped to the current project directory unless
// `/threads all` is enabled, with child subagent threads grouped directly under their parent.
func (m *Model) shownThreads() []ports.Thread {
	a := &m.agent
	projectDir := ""
	if !a.showAllThreads {
		projectDir = m.activeProjectDir()
	}
	var filtered []ports.Thread
	selected := false
	shownIDs := map[string]bool{}
	for _, t := range a.threads {
		if t.ID == a.threadID {
			selected = true
			filtered = append(filtered, t)
			shownIDs[t.ID] = true
			continue
		}
		if a.sessionOnlyThreads && !a.showAllThreads {
			if a.sessionThreads[t.ID] {
				filtered = append(filtered, t)
				shownIDs[t.ID] = true
			}
			continue
		}
		if t.WorkspaceID == a.workspace && threadMatchesProject(t.CWD, projectDir) {
			filtered = append(filtered, t)
			shownIDs[t.ID] = true
		}
	}
	// Also keep any descendant subagent or forked child whose parent is shown.
	for changed := true; changed; {
		changed = false
		for _, t := range a.threads {
			if t.ParentThreadID != "" && shownIDs[t.ParentThreadID] && !shownIDs[t.ID] {
				filtered = append(filtered, t)
				shownIDs[t.ID] = true
				changed = true
			}
		}
	}
	if !selected && a.threadID != "" {
		filtered = append(filtered, ports.Thread{ID: a.threadID, WorkspaceID: a.workspace})
		shownIDs[a.threadID] = true
	}

	// Group child subagents directly underneath their parent while preserving daemon order.
	childrenByParent := map[string][]ports.Thread{}
	var roots []ports.Thread
	for _, t := range filtered {
		if t.ParentThreadID != "" && shownIDs[t.ParentThreadID] {
			childrenByParent[t.ParentThreadID] = append(childrenByParent[t.ParentThreadID], t)
			continue
		}
		roots = append(roots, t)
	}
	shown := make([]ports.Thread, 0, len(filtered))
	visited := make(map[string]bool, len(filtered))
	var appendWithKids func(t ports.Thread, depth int)
	appendWithKids = func(t ports.Thread, depth int) {
		if visited[t.ID] || depth >= 32 {
			return
		}
		visited[t.ID] = true
		shown = append(shown, t)
		for _, kid := range childrenByParent[t.ID] {
			appendWithKids(kid, depth+1)
		}
	}
	for _, r := range roots {
		appendWithKids(r, 0)
	}
	for _, t := range filtered {
		if !visited[t.ID] {
			visited[t.ID] = true
			shown = append(shown, t)
		}
	}
	return shown
}

// selectThread is up or down in agent mode: the panel moves to the previous or next listed
// thread, which becomes the one viewed, shown and sent to. With none selected, down takes the
// first and up the last.
func (m *Model) selectThread(step int) tea.Cmd {
	a := &m.agent
	shown := m.shownThreads()
	if len(shown) == 0 {
		return nil
	}
	if a.creating || a.queued != nil {
		m.status = "the thread is being created: wait for it"
		return nil
	}
	at := slices.IndexFunc(shown, func(t ports.Thread) bool { return t.ID == a.threadID })
	switch {
	case at < 0 && step > 0:
		at = 0
	case at < 0:
		at = len(shown) - 1
	default:
		at = (at + step + len(shown)) % len(shown)
	}
	return m.switchTo(shown[at].ID)
}

// switchTo selects a thread: the current view is kept, and the selected thread's is the one
// it last had, or a fresh one that knows from the listing whether a turn is running.
func (m *Model) switchTo(threadID string) tea.Cmd {
	a := &m.agent
	if threadID == a.threadID {
		return nil
	}
	if a.threadID != "" {
		kept := a.threadView
		if a.views == nil {
			a.views = map[string]*threadView{}
		}
		a.views[a.threadID] = &kept
	}
	a.threadView = *m.viewOf(threadID)
	delete(a.views, threadID)
	a.threadID = threadID
	cmds := []tea.Cmd{m.syncView()}
	if !a.historyLoaded && len(a.entries) == 0 {
		if cmd := m.loadThreadHistoryCmd(threadID); cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	return tea.Batch(cmds...)
}

// visibleThreads slices shownThreads into an anchored window of at most maxThreadRows so
// the actively selected thread (e.g. a deep /fork chain) is always visible and clickable.
func (m *Model) visibleThreads() (window []ports.Thread, hiddenBefore, hiddenAfter int) {
	shown := m.shownThreads()
	if len(shown) <= maxThreadRows {
		return shown, 0, 0
	}
	start := 0
	if m.agent.threadID != "" {
		if idx := slices.IndexFunc(shown, func(t ports.Thread) bool { return t.ID == m.agent.threadID }); idx >= maxThreadRows {
			start = idx - maxThreadRows + 1
		}
	}
	end := min(start+maxThreadRows, len(shown))
	return shown[start:end], start, len(shown) - end
}

// threadLines are the thread list's rows: the selected one marked, each with its attention
// state, `queued`, its worktree, the external agent hosting it and `unobserved`, and its
// pending approvals, at most maxThreadRows of them. A selected hosted thread adds a line saying
// what Umbral does not record of it (REQ-ACP-007).
func (m *Model) threadLines(width int) []string {
	shown := m.shownThreads()
	if len(shown) == 0 {
		return nil
	}
	window, hiddenBefore, hiddenAfter := m.visibleThreads()
	pending := map[string]int{}
	for _, apr := range m.agent.approvals {
		pending[apr.ThreadID]++
	}
	children := map[string]int{}
	for _, t := range shown {
		if t.ParentThreadID != "" {
			children[t.ParentThreadID]++
		}
	}
	var rows []string
	for _, t := range window {
		mark := "  "
		if t.ID == m.agent.threadID {
			mark = "> "
		}
		if t.ParentThreadID != "" {
			mark += "↳ "
		}
		attention := t.Attention
		if attention == "" {
			attention = "unknown"
		}
		if pending[t.ID] > 0 {
			attention = stateBlocked
		} else if (attention == stateIdle || attention == "unknown") && m.threadViewRunning(t.ID) {
			attention = "working"
		}
		parts := []string{t.ID, attention}
		if n := children[t.ID]; n > 0 {
			parts = append(parts, fmt.Sprintf("subagents:%d", n))
		}
		if t.Agent != "" {
			parts = append(parts, oneLine(t.Agent)+" "+oneLine(t.EgressVisibility))
		} else if t.Sandbox != "" {
			// Umbral's own thread in full-auto: whether the kernel bounds what runs unasked.
			parts = append(parts, "full-auto "+oneLine(t.Sandbox))
		}
		if t.Queued {
			parts = append(parts, "queued")
		}
		if t.WorktreeID != "" {
			parts = append(parts, t.WorktreeID)
		} else {
			parts = append(parts, "no worktree")
		}
		switch n := pending[t.ID]; n {
		case 0:
		case 1:
			parts = append(parts, "⚠ 1 approval")
		default:
			parts = append(parts, fmt.Sprintf("⚠ %d approvals", n))
		}
		if t.ParentThreadID != "" {
			if act := m.threadLiveActivity(t.ID); act != "" {
				parts = append(parts, act)
			}
		}
		if title := oneLine(t.Title); title != "" {
			parts = append(parts, title)
		}
		rows = append(rows, truncate(mark+strings.Join(parts, " · "), width))
	}
	switch {
	case hiddenBefore > 0 && hiddenAfter > 0:
		rows = append(rows, fmt.Sprintf("  … %d earlier · %d more", hiddenBefore, hiddenAfter))
	case hiddenBefore > 0:
		rows = append(rows, fmt.Sprintf("  … %d earlier", hiddenBefore))
	case hiddenAfter > 0:
		rows = append(rows, fmt.Sprintf("  … %d more", hiddenAfter))
	}
	for _, t := range shown {
		if t.ID == m.agent.threadID && t.Agent != "" {
			for _, line := range wrap(hostedNotice(oneLine(t.Agent), t.Sandbox, t.EgressVisibility), width-2) {
				rows = append(rows, "  "+line)
			}
		}
	}
	return rows
}

func (m *Model) threadViewRunning(threadID string) bool {
	if threadID == m.agent.threadID {
		return m.agent.running
	}
	if m.agent.views != nil {
		if tv := m.agent.views[threadID]; tv != nil {
			return tv.running
		}
	}
	return false
}

func (m *Model) threadLiveActivity(threadID string) string {
	var tv *threadView
	if threadID == m.agent.threadID {
		tv = &m.agent.threadView
	} else if m.agent.views != nil {
		tv = m.agent.views[threadID]
	}
	if tv == nil || !tv.running {
		return ""
	}
	if tv.lastActivity != "" {
		return truncate(oneLine(tv.lastActivity), 48)
	}
	if tv.thinking {
		return "thinking…"
	}
	return ""
}

// threadRowHitAt returns the thread ID displayed at body row bodyY in AGENT mode so
// clicking any parent or child subagent row jumps directly to its live transcript.
func (m *Model) threadRowHitAt(bodyY int) (string, bool) {
	if !m.agent.open || !m.agent.mode || m.isSetupMode() || m.hasAgentSubOverlay() || m.agent.trust != nil {
		return "", false
	}
	width := m.agentPanelWidth()
	startRow := 1 + len(m.extensionLines(width))
	idx := bodyY - startRow
	if idx < 0 || idx >= maxThreadRows {
		return "", false
	}
	window, _, _ := m.visibleThreads()
	if idx >= len(window) {
		return "", false
	}
	return window[idx].ID, true
}

// planLines renders the active thread's live structured checklist strip (REQ-HRN-006).
func (m *Model) planLines(width int) []string {
	steps := m.agent.plan
	if len(steps) == 0 && m.agent.threadID != "" {
		if t, ok := m.listed(m.agent.threadID); ok {
			steps = t.Plan
		}
	}
	if len(steps) == 0 {
		return nil
	}
	done := 0
	items := make([]string, 0, len(steps))
	for _, s := range steps {
		icon := "[ ]"
		switch s.Status {
		case stateDone:
			icon = "[x]"
			done++
		case "in_progress":
			icon = "[~]"
		case stateBlocked:
			icon = "[!]"
		}
		items = append(items, icon+" "+oneLine(s.Title))
	}
	return wrapItems(fmt.Sprintf("plan %d/%d: ", done, len(steps)), items, width)
}

// maxThreadRows bounds the thread list, so the transcript keeps the panel's height.
const maxThreadRows = 6

// serversLoaded and skillsLoaded replace the extensions view's lists. A failed listing
// keeps the last one and says so: the daemon is answering, only not this.
func (m *Model) serversLoaded(msg serversLoadedMsg) {
	if msg.err != nil {
		m.status = "mcp servers: " + msg.err.Error()
		return
	}
	m.agent.servers = msg.servers
}

func (m *Model) skillsLoaded(msg skillsLoadedMsg) {
	if msg.err != nil {
		m.status = "skills: " + msg.err.Error()
		return
	}
	m.agent.skills = msg.skills
}

// applyAgentEvent folds one of the agent's notifications into the panel. Approvals are
// every thread's, and a turn's end takes its thread's away. A transcript event goes to its
// thread's view, the panel's own when it is the selected thread. It returns the listing to
// run again, when the event changed what the list shows (REQ-ORC-003).
func (m *Model) applyAgentEvent(ev ports.Event) tea.Cmd {
	a := &m.agent
	switch ev.Kind {
	case ports.EventApprovalRequested:
		m.addApproval(ev.Approval)
		return m.loadThreadsCmd()

	case ports.EventAttentionChanged, ports.EventWorkspaceFocused:
		return tea.Batch(m.loadThreadsCmd(), m.loadWorkspaceContextCmd())
	case ports.EventWorkspaceContextChanged:
		return m.loadWorkspaceContextCmd()

	case ports.EventThreadUpdated:
		if ev.Thread != nil {
			for i := range a.threads {
				if a.threads[i].ID == ev.Thread.ID {
					t := *ev.Thread
					if t.BudgetTokens == 0 {
						t.BudgetTokens = a.threads[i].BudgetTokens
					}
					if t.Attention == "" {
						t.Attention = a.threads[i].Attention
					}
					if t.Title == "" {
						t.Title = a.threads[i].Title
					}
					a.threads[i] = t
					break
				}
			}
		}
		return nil

	case ports.EventThreadAutoContinued:
		if ev.ChildThreadID == "" {
			return m.loadThreadsCmd()
		}
		if !a.sessionOnlyThreads || a.threadID == ev.ParentThreadID ||
			(ev.RootThreadID != "" && a.threadID == ev.RootThreadID) ||
			a.sessionThreads[ev.ParentThreadID] || (ev.RootThreadID != "" && a.sessionThreads[ev.RootThreadID]) {
			a.markSessionThread(ev.ChildThreadID)
		}
		note := fmt.Sprintf("── ⟳ auto-continued (hop %d/%d · %s) → %s (fresh budget) ──",
			ev.Hop, ev.MaxHops, nonEmptyOr(ev.Reason, "budget"), ev.ChildThreadID)
		if a.threadID == ev.ParentThreadID || (ev.RootThreadID != "" && a.threadID == ev.RootThreadID) {
			focusCmd := m.switchTo(ev.ChildThreadID)
			a.entries = append(a.entries, entry{kind: entryNote, text: note})
			a.running = true
			a.scrollOffset = 0
			m.status = fmt.Sprintf("auto-continued (hop %d/%d) → %s", ev.Hop, ev.MaxHops, ev.ChildThreadID)
			return tea.Batch(focusCmd, m.loadThreadsCmd())
		}
		v := m.viewOf(ev.ChildThreadID)
		v.entries = append(v.entries, entry{kind: entryNote, text: note})
		v.running = true
		return m.loadThreadsCmd()

	case ports.EventTurnFinished:
		// A turn that ended leaves nothing of its own to answer: a cancel expires what was
		// waiting (API §5.25), and answering it would be a CONFLICT.
		m.dropApprovals(ev.ThreadID)
	}
	if ev.ThreadID == "" {
		return nil
	}

	// A held turn that started announces nothing but its first event: list again to drop
	// its `queued` mark. Also relist on delegate_subagent or context compaction so live
	// subagents and token/budget percentages stay up to date.
	var relist tea.Cmd
	if ev.Kind == ports.EventTurnFinished || ev.Kind == ports.EventContextCompacted ||
		m.listedQueued(ev.ThreadID) || (ev.Kind == ports.EventToolCall && ev.Tool == "delegate_subagent") {
		relist = m.loadThreadsCmd()
	}
	if ev.Kind == ports.EventTurnFinished && (ev.InTokens > 0 || ev.OutTokens > 0) {
		for i := range a.threads {
			if a.threads[i].ID == ev.ThreadID {
				a.threads[i].TokensUsed += ev.InTokens + ev.OutTokens
				break
			}
		}
	}
	if ev.ThreadID == a.threadID {
		a.apply(ev)
	} else {
		m.viewOf(ev.ThreadID).apply(ev)
	}
	if ev.Kind == ports.EventTurnFinished && ev.StopReason == stopReasonBudget {
		note := entry{
			kind: entryNote,
			text: "budget reached before final answer · /budget +200k to extend, or /fork to continue",
		}
		if ev.ThreadID == a.threadID {
			a.entries = append(a.entries, note)
			m.status = "budget reached · type /budget +200k or /fork to continue"
		} else {
			v := m.viewOf(ev.ThreadID)
			v.entries = append(v.entries, note)
		}
	}
	if ev.Kind == ports.EventTurnFinished && isErrorStopReason(ev.StopReason) && ev.TurnID != "" {
		return tea.Batch(relist, m.loadTurnErrorCmd(ev.ThreadID, ev.TurnID, ev.StopReason))
	}
	return relist
}

type turnErrorLoadedMsg struct {
	threadID   string
	stopReason string
	detail     string
}

const stopReasonBudget = "budget"

func isErrorStopReason(reason string) bool {
	switch strings.TrimSpace(reason) {
	case "", "end_turn", tuiOAuthCancelled, "max_steps", stopReasonBudget:
		return false
	default:
		return true
	}
}

func extractTraceError(det ports.TraceDetail) string {
	var fallback string
	for _, sp := range det.Spans {
		if sp.Kind == "compact" {
			continue
		}
		msg := strings.TrimSpace(sp.Error)
		if msg == "" {
			continue
		}
		if sp.Kind == "llm" {
			return msg
		}
		if fallback == "" {
			fallback = msg
		}
	}
	return fallback
}

func (m *Model) loadTurnErrorCmd(threadID, turnID, stopReason string) tea.Cmd {
	daemon := m.daemon
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		det, err := daemon.TraceGet(ctx, turnID)
		if err != nil {
			return turnErrorLoadedMsg{threadID: threadID, stopReason: stopReason}
		}
		return turnErrorLoadedMsg{
			threadID:   threadID,
			stopReason: stopReason,
			detail:     extractTraceError(det),
		}
	}
}

func (m *Model) turnErrorLoaded(msg turnErrorLoadedMsg) {
	clean := truncate(oneLine(msg.detail), 240)
	if clean == "" {
		return
	}
	errEntry := entry{kind: entryNote, text: "error: " + clean}
	var hintEntry *entry
	if msg.stopReason == "provider_error" {
		e := entry{
			kind: entryNote,
			text: fmt.Sprintf("hint: %s switch model · %s traces", m.chordHint("m"), m.chordHint("t")),
		}
		hintEntry = &e
	}
	if msg.threadID == m.agent.threadID {
		m.agent.entries = append(m.agent.entries, errEntry)
		if hintEntry != nil {
			m.agent.entries = append(m.agent.entries, *hintEntry)
		}
		m.status = oneLine(msg.stopReason) + ": " + truncate(clean, 120)
		return
	}
	v := m.viewOf(msg.threadID)
	v.entries = append(v.entries, errEntry)
	if hintEntry != nil {
		v.entries = append(v.entries, *hintEntry)
	}
}

// viewOf is a thread's kept view, made when the panel first hears of it.
func (m *Model) viewOf(threadID string) *threadView {
	a := &m.agent
	if a.views == nil {
		a.views = map[string]*threadView{}
	}
	v, ok := a.views[threadID]
	if !ok {
		v = &threadView{running: m.listedRunning(threadID)}
		a.views[threadID] = v
	}
	return v
}

// listedRunning and listedQueued read the thread's last listing.
func (m *Model) listedRunning(threadID string) bool {
	t, ok := m.listed(threadID)
	return ok && (t.State == statusRunning || t.State == "awaiting_approval")
}

func (m *Model) listedQueued(threadID string) bool {
	t, ok := m.listed(threadID)
	return ok && t.Queued
}

func (m *Model) listed(threadID string) (ports.Thread, bool) {
	for _, t := range m.agent.threads {
		if t.ID == threadID {
			return t, true
		}
	}
	return ports.Thread{}, false
}

// apply folds a transcript event into one thread's view.
func (a *threadView) apply(ev ports.Event) {
	switch ev.Kind {
	case ports.EventThreadDelta:
		// Deltas and tool calls come only from a running turn, which this panel may not
		// have started.
		a.running = true
		if ev.Reasoning {
			a.thinking = true
			a.lastActivity = "thinking…"
			return
		}
		a.thinking = false
		if n := len(a.entries); n > 0 && a.entries[n-1].kind == entryAgent {
			a.entries[n-1].text += ev.Text
			return
		}
		a.entries = append(a.entries, entry{kind: entryAgent, text: ev.Text})

	case ports.EventPlanUpdated:
		a.plan = append([]ports.PlanStep(nil), ev.PlanSteps...)
	case ports.EventToolCall:
		a.running, a.thinking = true, false
		// An MCP tool was called when its call reached the server, whatever it answered; a
		// skill was loaded only when skill_load succeeded. A call refused or malformed did
		// neither, and a failed skill_load may name a skill that does not exist.
		switch {
		case strings.HasPrefix(ev.Tool, "mcp_") && (ev.Status == statusOK || ev.Status == statusError):
			a.turnTools = appendOnce(a.turnTools, ev.Tool)
		case ev.Tool == "skill_load" && ev.Status == statusOK && ev.Skill != "":
			a.turnSkills = appendOnce(a.turnSkills, oneLine(ev.Skill))
		}
		status := ev.Status
		if ev.Tool == "run_command" && (status == "pending" || status == statusRunning) {
			status = "running… (ctrl+] watch live)"
		}
		line := ev.Tool + ": " + status
		if summary := oneLine(ev.ArgSummary); summary != "" {
			line = fmt.Sprintf("%s (%s): %s", ev.Tool, truncate(summary, 96), status)
		}
		if res := oneLine(ev.ResultSummary); res != "" && (ev.Status == statusOK || ev.Status == statusError) {
			line += " — " + truncate(res, 120)
		}
		if ev.BlockID != "" {
			a.lastBlockID = ev.BlockID
		}
		a.lastActivity = "⚙ " + line
		// A call's status changes in place, on its own row, rather than adding a row per
		// change.
		for i := len(a.entries) - 1; i >= 0; i-- {
			if a.entries[i].kind == entryTool && a.entries[i].id == ev.ToolCallID {
				a.entries[i].text = line
				return
			}
		}
		a.entries = append(a.entries, entry{kind: entryTool, id: ev.ToolCallID, text: line})

	case ports.EventTurnFinished:
		a.running, a.thinking, a.lastActivity = false, false, ""
		if len(a.turnTools) > 0 || len(a.turnSkills) > 0 {
			a.entries = append(a.entries, entry{kind: entryNote, text: "mcp tools: " + listOrNone(a.turnTools) + " · skills loaded: " + listOrNone(a.turnSkills)})
		}
		a.turnTools, a.turnSkills = nil, nil
		a.entries = append(a.entries, entry{kind: entryNote, text: "turn ended: " + ev.StopReason})

	case ports.EventContextCompacted:
		note := fmt.Sprintf("✦ context compacted: %d → %d tokens", ev.BeforeTokens, ev.AfterTokens)
		if n := len(a.entries); n == 0 || a.entries[n-1].kind != entryNote || a.entries[n-1].text != note {
			a.entries = append(a.entries, entry{kind: entryNote, text: note})
		}
	}
}

func (m *Model) compactThreadCmd(threadID, focus string) tea.Cmd {
	compactor, ok := m.daemon.(ports.ThreadCompactor)
	if !ok {
		return func() tea.Msg {
			return threadCompactedMsg{threadID: threadID, err: errors.New("daemon client does not support thread.compact")}
		}
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		res, err := compactor.CompactThread(ctx, threadID, focus)
		return threadCompactedMsg{threadID: threadID, res: res, err: err}
	}
}

func (m *Model) threadCompacted(msg threadCompactedMsg) {
	if msg.err != nil {
		m.status = "compact failed: " + msg.err.Error()
		m.agent.entries = append(m.agent.entries, entry{kind: entryNote, text: "compact failed: " + msg.err.Error()})
		return
	}
	var note string
	if msg.res.Compacted {
		note = fmt.Sprintf("✦ context compacted: %d → %d tokens", msg.res.BeforeTokens, msg.res.AfterTokens)
	} else {
		note = fmt.Sprintf("✦ context already compact (< 4 messages, %d tokens)", msg.res.BeforeTokens)
	}
	m.status = note
	if msg.threadID == m.agent.threadID {
		if n := len(m.agent.entries); n == 0 || m.agent.entries[n-1].kind != entryNote || m.agent.entries[n-1].text != note {
			m.agent.entries = append(m.agent.entries, entry{kind: entryNote, text: note})
		}
	}
}

func appendOnce(list []string, s string) []string {
	if slices.Contains(list, s) {
		return list
	}
	return append(list, s)
}

func listOrNone(list []string) string {
	if len(list) == 0 {
		return progressStateOff
	}
	return strings.Join(list, ", ")
}

// statusOK is API §4's ToolCall status of a call that succeeded.
const (
	statusOK              = "ok"
	statusError           = "error"
	statusRunning         = "running"
	statusNoThreadCompact = "no active thread to compact"
)

// extensionRows bounds each of the extensions view's lists, so 64 skills cannot push the
// transcript off the panel; what does not fit is counted as `… n more`.
const extensionRows = 2

// extensionLines is the extensions view (REQ-TUI-004): every MCP server with its state,
// and its last error when it has one, and every skill, on or off.
func (m *Model) extensionLines(width int) []string {
	a := &m.agent
	servers := make([]string, 0, len(a.servers))
	for _, s := range a.servers {
		line := oneLine(s.Name) + " " + oneLine(s.State)
		// Held tools are not offered: the row says so, and its last error, which says the
		// same with `umb mcp trust`, gives way to the panel's own key.
		if n := len(s.Held); n > 0 {
			key := "ctrl+w"
			if !a.mode {
				key = "ctrl+space, ctrl+w"
			}
			line += ", " + tools(n) + " held (" + key + ")"
		} else if s.LastError != "" {
			line += " (" + truncate(oneLine(s.LastError), 40) + ")"
		}
		servers = append(servers, line)
	}
	skills := make([]string, 0, len(a.skills))
	for _, s := range a.skills {
		state := stateOff
		if s.Enabled {
			state = stateOn
		}
		skills = append(skills, oneLine(s.Name)+" "+state)
	}
	return append(wrapItems("mcp: ", servers, width), wrapItems("skills: ", skills, width)...)
}

// oneLine is text a remote side or the model chose, made safe for one row: sanitized, then
// every run of whitespace, newlines included, one space.
func oneLine(s string) string { return strings.Join(strings.Fields(sanitize(s)), " ") }

// itemRow is one row of wrapItems: a prefix and the items on it.
type itemRow struct {
	prefix string
	items  []string
}

func (r itemRow) String() string { return r.prefix + strings.Join(r.items, " · ") }

func (r itemRow) with(item string) itemRow {
	return itemRow{prefix: r.prefix, items: append(slices.Clone(r.items), item)}
}

// wrapItems lays items out after label, separated by " · ", breaking rows between items so
// that a name is never split from its state, in at most extensionRows rows.
func wrapItems(label string, items []string, width int) []string {
	if len(items) == 0 {
		items = []string{"none"}
	}
	runes := func(s string) int { return len([]rune(s)) }
	rows := []itemRow{{prefix: label}}
	for _, item := range items {
		item = truncate(item, max(width-runes(label), 1))
		last := &rows[len(rows)-1]
		if next := last.with(item); len(last.items) == 0 || runes(next.String()) <= width {
			*last = next
			continue
		}
		rows = append(rows, itemRow{prefix: "  ", items: []string{item}})
	}
	if len(rows) > extensionRows {
		shown := 0
		for _, r := range rows[:extensionRows] {
			shown += len(r.items)
		}
		rows = rows[:extensionRows]
		last := &rows[extensionRows-1]
		for {
			next := last.with(fmt.Sprintf("… %d more", len(items)-shown))
			if len(last.items) == 0 || runes(next.String()) <= width {
				*last = next
				break
			}
			last.items = last.items[:len(last.items)-1]
			shown--
		}
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, truncate(r.String(), width))
	}
	return out
}

const attKindDir = "dir"

// attachmentPrefixes are the input's tokens for thread.send's attachment kinds:
// REQ-CTX-002's `@directory`, and `@dir` for short.
var attachmentPrefixes = []struct{ prefix, kind string }{
	{"@block:", ctxPickKindBlock}, {"@file:", ctxPickKindFile}, {"@directory:", attKindDir}, {"@dir:", attKindDir},
}

// inert is model text placed in the input with no attachment token of its own: a suggestion
// was written by a model that read a command's output, and `@file:~/.ssh/id_rsa` in it must not
// attach a file when the user sends the draft. The `@` of such a word is followed by a space.
func inert(text string) string {
	words := strings.Fields(text)
	for i, w := range words {
		if len(parseAttachments(w)) > 0 {
			words[i] = "@ " + strings.TrimPrefix(w, "@")
		}
	}
	return strings.Join(words, " ")
}

// parseAttachments finds `@block:<id>`, `@file:<path>` and `@directory:<path>` in the text,
// which is how the input names what thread.send carries as attachments (REQ-CTX-002).
func parseAttachments(text string) []ports.Attachment {
	var out []ports.Attachment
	for _, word := range strings.Fields(text) {
		for _, p := range attachmentPrefixes {
			ref, ok := strings.CutPrefix(word, p.prefix)
			if !ok {
				continue
			}
			if ref = strings.TrimRight(ref, ",;:)!?\"'"); ref != "" {
				out = append(out, ports.Attachment{Kind: p.kind, Ref: ref})
			}
			break
		}
	}
	return out
}

// renderAgentPanel draws the panel's column: a header, the transcript's tail, the pending
// approval, and the input line. It is never taller than height: a long diff is cut to the
// room left, so the keys that answer and the input line stay on screen.
func (m *Model) renderAgentPanel(height int) []string {
	a := &m.agent
	width := m.agentPanelWidth()

	state := stateIdle
	switch {
	case len(a.approvals) > 0:
		state = "waiting for you"
	case a.thinking:
		state = "thinking"
	case a.running:
		state = stateWorking
	}
	header := "agent · " + state
	if mode := m.SelectedMode(); mode != modeNormal {
		header += " · " + mode
	}
	if a.threadID != "" {
		header += " · " + a.threadID
	} else if m.selectedModel != "" {
		header += " · " + oneLine(m.selectedModel)
	}
	if used, budget, pct, ok := m.activeThreadTokenSummary(); ok {
		header += fmt.Sprintf(" · %s / %s tok (%d%%)", formatCompactTokens(used), formatCompactTokens(budget), pct)
	}

	var approval, diff, keys []string
	if len(a.approvals) > 0 {
		apr := a.approvals[0]
		prefix := ""
		summary := apr.Summary
		if strings.HasPrefix(summary, "[SSH:") {
			if idx := strings.Index(summary, "]"); idx > 0 {
				prefix = summary[:idx+1] + " "
				summary = strings.TrimSpace(summary[idx+1:])
			}
		} else if strings.HasPrefix(apr.Reason, "[SSH:") {
			if idx := strings.Index(apr.Reason, "]"); idx > 0 {
				prefix = apr.Reason[:idx+1] + " "
			}
		}
		riskLabel := apr.Risk
		if r := strings.TrimSpace(apr.Reason); r != "" && r != secdomain.ReasonPolicy && !strings.HasPrefix(r, "[SSH:") {
			riskLabel += " · " + r
		}
		line := fmt.Sprintf("%sapprove %s (%s): %s", prefix, apr.Tool, riskLabel, summary)
		if apr.ThreadID != a.threadID {
			line += " · " + apr.ThreadID
		}
		approval = append([]string{strings.Repeat("─", width)}, wrap(sanitize(line), width)...)
		pfx := approvalSafePrefix(apr)
		remember := approvalRememberable(apr)
		if apr.Reason == secdomain.ReasonTainted {
			approval = append(approval, wrap("tainted thread (REQ-SEC-006): Exec always asks · ctrl+n starts a clean thread", width)...)
		} else if !remember && pfx == "" && apr.Risk == string(secdomain.RiskExec) && apr.Reason != secdomain.ReasonDestructive && len(secdomain.CommandParts(apr.Summary)) > 1 {
			approval = append(approval, wrap("compound command (&& / |): cannot be saved as always · approve once", width)...)
		}
		if a.showDiff && apr.Diff != "" {
			for _, line := range strings.Split(strings.TrimSuffix(sanitize(apr.Diff), "\n"), "\n") {
				diff = append(diff, wrap(line, width)...)
			}
		}
		var hintParts []string
		if remember || pfx != "" {
			hintParts = append(hintParts, "ctrl+y approve")
			if pfx != "" {
				hintParts = append(hintParts, fmt.Sprintf("ctrl+r thread (%s)", pfx))
			} else if remember {
				hintParts = append(hintParts, "ctrl+r for this thread")
			}
			if remember {
				hintParts = append(hintParts, "ctrl+l always")
			}
		} else {
			hintParts = append(hintParts, "ctrl+y approve once")
		}
		hintParts = append(hintParts, "ctrl+x deny")
		if apr.Diff != "" {
			hintParts = append(hintParts, "ctrl+e diff")
		}
		if n := len(a.approvals); n > 1 {
			hintParts = append(hintParts, fmt.Sprintf("%d more", n-1))
		}
		keys = wrap(strings.Join(hintParts, " · "), width)
	}
	input := []string{strings.Repeat("─", width)}
	if used, budget, pct, ok := m.activeThreadTokenSummary(); ok && pct >= 75 {
		input = append(input, truncate(fmt.Sprintf(
			"⚠ Budget at %d%% (%s / %s tok) — /compact · %s /context · /budget +200k · /fork · /new",
			pct, formatCompactTokens(used), formatCompactTokens(budget), m.chordHint("c"),
		), width))
	}
	if badge := m.ExecutionTargetBadge(); badge != "" {
		input = append(input, truncate("target: "+badge+" · "+m.chordHint("h")+" switch", width))
	}
	if chips := m.contextChipLines(width); len(chips) > 0 {
		input = append(input, chips...)
	}
	if a.mode {
		a.clampCursor()
		line := "> " + string(a.input)
		if a.cursor == len(a.input) {
			line += "█"
		}
		input = append(input, wrap(line, width)...)
	} else {
		input = append(input, m.toggleKeyHint()+" to type here")
	}

	// The approval takes what the header, its keys and the input leave, keeping its head:
	// the tool, its risk and the start of what it does are what is being approved.
	room := height - 1 - len(keys) - len(input)
	if len(approval) > room && room >= 2 {
		approval = append(approval[:room-1], fmt.Sprintf("… %d more lines", len(approval)-room+1))
	}
	// The diff takes what is left after that.
	room -= len(approval)
	if len(diff) > room {
		cut := max(room-1, 0)
		more := fmt.Sprintf("… %d more lines", len(diff)-cut)
		diff = append(diff[:cut], more)
		if room < 1 {
			diff = nil
		}
	}
	bottom := append(append(append(approval, diff...), keys...), input...)

	var body []string
	for _, e := range a.entries {
		body = append(body, m.agentEntryLines(e, width)...)
	}
	top := append(append([]string{truncate(header, width)}, m.extensionLines(width)...), m.threadLines(width)...)
	top = append(top, m.planLines(width)...)
	room = max(height-len(top)-len(bottom), 0)
	switch {
	case a.trust != nil:
		// The trust view takes the transcript's room, cut from its end: what is asked and
		// the keys stay on screen, and a cut is recorded so it is not trusted from here.
		body = m.fitTrustLines(m.trustLines(width), room, width)
	case a.providers != nil:
		body = m.renderProvidersLines(width, room)
	case a.traces != nil:
		body = m.renderTracesLines(width, room)
	case a.models != nil:
		body = m.renderModelsLines(width, room)
	case a.extensions != nil:
		body = m.renderExtensionsLines(width, room)
	case a.usage != nil:
		body = m.renderUsageLines(width, room)
	case a.contextPicker != nil:
		body = m.renderContextPickerLines(width, room)
	case a.about != nil:
		body = m.renderAboutLines(width, room)
	case a.palette != nil:
		body = m.renderPaletteLines(width, room)
	case a.activity != nil:
		body = m.renderActivityLines(width, room)
	case a.contextUsage != nil:
		body = m.renderContextUsageLines(width, room)
	case a.sshTarget != nil:
		body = m.renderTargetSelectorLines(width, room)
	case a.agentsMgr != nil:
		body = m.renderAgentsManagerLines(width, room)
	case a.hooksMgr != nil:
		body = m.renderHooksManagerLines(width, room)
	case a.indexView != nil:
		body = m.renderIndexViewLines(width, room)
	case a.onboarding != nil:
		body = m.renderOnboardingLines(width, room)
	case a.settingsView != nil:
		body = m.renderSettingsViewLines(width, room)
	case m.richChrome && len(body) == 0 && len(a.approvals) == 0 && room >= 5:
		a.scrollOffset = 0
		body = agentEmptyArt(width, m.selectedModel, m.hostOSLabel(), m.agentEmptyHint())
	case len(body) > room:
		maxOff := len(body) - room
		off := clamp(a.scrollOffset, 0, maxOff)
		a.scrollOffset = off
		if off > 0 && room >= 3 {
			start := maxOff - off
			banner := truncate(fmt.Sprintf("↑ scrolled up (%d below · ctrl+u/d · esc live)", off), width)
			body = append([]string{banner}, body[start:start+room-1]...)
		} else {
			start := maxOff - off
			body = body[start : start+room]
		}
	default:
		a.scrollOffset = 0
	}

	rows := append(top, body...)
	for len(rows) < height-len(bottom) {
		rows = append(rows, "")
	}
	rows = append(rows, bottom...)
	if len(rows) > height {
		// A window too short even for the approval and the input: the bottom is what
		// matters.
		rows = rows[len(rows)-height:]
	}
	return rows
}

func (m *Model) agentEntryLines(e entry, width int) []string {
	if e.kind == entryAgent {
		return renderMarkdown(e.text, width, m.richChrome)
	}
	prefix := map[entryKind]string{entryUser: "you: ", entryTool: "⚙ ", entryNote: "— "}[e.kind]
	var out []string
	for _, line := range strings.Split(sanitize(prefix+e.text), "\n") {
		out = append(out, wrap(line, width)...)
	}
	return out
}

func (m *Model) agentMaxScrollOffset() int {
	a := &m.agent
	width := m.agentPanelWidth()
	var total int
	for _, e := range a.entries {
		total += len(m.agentEntryLines(e, width))
	}
	topLen := 1 + len(m.extensionLines(width)) + len(m.threadLines(width)) + len(m.planLines(width))
	bottomLen := 2 // divider + input line minimum
	room := max(m.bodyHeight()-topLen-bottomLen, 1)
	if total <= room {
		return 0
	}
	return total - room
}

func (m *Model) scrollAgent(delta int) {
	maxOff := m.agentMaxScrollOffset()
	m.agent.scrollOffset = clamp(m.agent.scrollOffset+delta, 0, maxOff)
}

func (m *Model) handleMouseWheel(mouse tea.Mouse) {
	if m.held != nil {
		return
	}
	if m.ActiveMode() == modeNameShell {
		switch mouse.Button {
		case tea.MouseWheelUp:
			m.scrollFocusedShell(-3)
		case tea.MouseWheelDown:
			m.scrollFocusedShell(3)
		}
		return
	}
	if !m.agent.open || m.isSetupMode() || m.agent.trust != nil || m.hasAgentSubOverlay() {
		return
	}
	switch mouse.Button {
	case tea.MouseWheelUp:
		m.scrollAgent(3)
	case tea.MouseWheelDown:
		m.scrollAgent(-3)
	}
}

// sanitize makes text from the model or a tool's target safe to draw: escape sequences,
// other control characters and invisible format characters are dropped, since they would drive the terminal rather than be
// shown, and tabs become spaces, since the panel measures a row in runes.
func sanitize(s string) string {
	const tabStop = 8
	var b strings.Builder
	r := []rune(s)
	col := 0
	for i := 0; i < len(r); i++ {
		c := r[i]
		switch {
		case c == '\n':
			b.WriteRune(c)
			col = 0
		case c == '\t':
			n := tabStop - col%tabStop
			b.WriteString(strings.Repeat(" ", n))
			col += n
		case c == 0x1b && i+1 < len(r) && r[i+1] == '[', c == 0x9b:
			// CSI: parameters up to a final byte in @ through ~.
			if c == 0x1b {
				i++
			}
			for i+1 < len(r) && (r[i+1] < 0x40 || r[i+1] > 0x7e) {
				i++
			}
			i++
		case c == 0x1b && i+1 < len(r) && r[i+1] == ']', c == 0x9d:
			// OSC: up to and including BEL or ST, or to the end of an unterminated one.
			for i+1 < len(r) {
				next := r[i+1]
				if next == 0x07 || next == 0x9c {
					i++
					break
				}
				if next == 0x1b && i+2 < len(r) && r[i+2] == '\\' {
					i += 2
					break
				}
				i++
			}
		case c == 0x1b:
			// Any other escape: it and the character it introduces.
			i++
		case c < 0x20, c == 0x7f, c >= 0x80 && c < 0xa0, unicode.Is(unicode.Cf, c):
			// Format characters too: a bidi override or a zero-width space would show a
			// command in an order other than the one it runs in.
		default:
			b.WriteRune(c)
			col++
		}
	}
	return b.String()
}

// wrap breaks text into rows of at most width runes, splitting explicit newlines first so no
// returned row ever contains an embedded '\n' that could bleed across adjacent TUI columns.
func wrap(line string, width int) []string {
	parts := strings.Split(strings.ReplaceAll(line, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.ReplaceAll(part, "\r", "")
		out = append(out, wrapSingleLine(part, width)...)
	}
	return out
}

func wrapSingleLine(line string, width int) []string {
	r := []rune(line)
	if width < 1 || len(r) <= width {
		return []string{line}
	}
	var out []string
	for len(r) > width {
		cut := width
		for i := width; i > 0; i-- {
			if r[i] == ' ' {
				cut = i
				break
			}
		}
		out = append(out, strings.TrimRight(string(r[:cut]), " "))
		r = r[cut:]
		for len(r) > 0 && r[0] == ' ' {
			r = r[1:]
		}
	}
	return append(out, string(r))
}

func truncate(s string, width int) string {
	r := []rune(s)
	if len(r) <= width {
		return s
	}
	return string(r[:width-1]) + "…"
}

// The values of a hosted thread's `sandbox` (API §4 Thread).
const sandboxConfined, sandboxUnconfined = "confined", "unconfined"

// egressConfined is the `egress_visibility` of a hosted thread behind its relay whose network
// the kernel enforces (API §4 Thread).
const egressConfined = "confined"

// hostedNotice is what the panel says of a thread an external agent runs (REQ-ACP-007), and
// whether the kernel confines that agent (REQ-SBX-003). A daemon that does not say is read as
// before the sandbox existed.
func hostedNotice(agent, sandbox, egress string) string {
	if egress == egressConfined {
		// Behind its relay, in a network the kernel enforces (REQ-ACP-007, REQ-SBX-008).
		return agent + " runs this thread behind Umbral's relay: its model calls go through Umbral and are recorded when they leave the machine, and it reaches nothing else over the network but its relay's port and its own port — on Linux both on any host, and on macOS its own port can be reached from outside the machine — and a terminal it opens unasked in full-auto has no network; Umbral does not record its file reads. The kernel confines " + agent + ": it can write this thread's directory only, so it cannot commit, and cannot read Umbral's data or any other thread's worktree; it can still read the repository's main copy"
	}
	head := agent + " runs this thread: Umbral does not record its own network traffic or file reads; "
	switch sandbox {
	case sandboxConfined:
		return head + "the kernel confines " + agent + ": it can write this thread's directory only, so it cannot commit, and cannot read Umbral's data or any other thread's worktree; it can still read the repository's main copy and reach the network"
	case sandboxUnconfined:
		return head + agent + " can read the repository's main copy and every other thread's worktree, and runs unconfined: nothing but its own asking keeps it from other files"
	default:
		return head + agent + " can read the repository's main copy and every other thread's worktree"
	}
}
