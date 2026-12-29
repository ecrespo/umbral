// Package tui is the Bubble Tea v2 client: tabs, splits, a block list and the keys that
// move between them (REQ-TUI-001).
//
// It knows no wire format. Everything it needs from `umbrald` is the narrow `ports.Daemon`
// interface, and everything it draws comes from `ports.Screen`; `cmd/umbral-code` picks the
// implementations, the same way `cmd/umbrald` wires the daemon's adapters.
package tui

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	"github.com/ecrespo/umbral/internal/tui/ports"
)

// callTimeout bounds one request to the daemon. A TUI that blocked forever on a wedged
// daemon would stop redrawing, which looks like a hung terminal rather than a hung daemon.
const callTimeout = 5 * time.Second

// Layout limits. Two panes per tab is what "splits" means in F0: the pane tree arrives
// with T-F0-14, and building half of it here would be work thrown away.
const (
	maxPanesPerTab = 2
	// blockListWidth is the block list's column when it is open.
	blockListWidth = 34
	// blockListLimit is how many blocks the list holds. It is a screenful, not a
	// history: `block.search` is what finds an old one.
	blockListLimit = 200
)

// Model is the whole client.
type Model struct {
	daemon  ports.Daemon
	screens ports.ScreenFactory
	// focus orders the panel's thread.focus calls (commands.go).
	focus *focusOrder

	tabs    []*tab
	current int

	width, height int

	// showBlocks toggles the block list column.
	showBlocks bool
	// richChrome turns on ANSI-styled Umbral chrome, vertical dividers, and the startup
	// welcome banner (enabled by cmd/umbral-code unless NO_COLOR is set).
	richChrome bool
	// showWelcome renders the startup Umbral arch logo banner until the first command or panel open.
	showWelcome bool
	// hostOS caches the host OS/architecture label for the welcome banner and agent panel.
	hostOS string
	// selectedModel holds the active provider/model (e.g. "ollama/gpt-oss:20b").
	selectedModel string
	// modelUserSelected records whether the user explicitly picked a model via Alt+M in this session.
	modelUserSelected bool
	// projectModels caches the loaded per-project `.umbral/models(.local).toml` summary (DD-047).
	projectModels *ports.ProjectModelsView
	// selectedMode holds the active thread permission mode ("normal", "auto-edit", or "ask").
	selectedMode string
	// startCWD is the caller's working directory captured at launch (os.Getwd() / -cwd, REQ-TUI-014).
	startCWD string
	// repoPrefsPath is the local state file persisting per-repository model selections.
	repoPrefsPath string
	// lastSetupTab remembers the last visited SETUP tab; setupReturnToAgent records whether
	// SETUP was opened from AGENT mode so Esc/F3 returns cleanly to the prior mode.
	lastSetupTab       setupTab
	setupReturnToAgent bool
	// resume / resumeSession control startup re-attachment to live daemon sessions (`--resume`).
	resume              bool
	resumeSession       string
	resumeThreadPending bool

	// agent is the agent panel (agent.go).
	agent agentPanel
	// held is a thread's terminal the user took over, shown in place of the panel, and
	// heldThread that thread (takeover.go).
	held       *pane
	heldThread string

	// pluginKeys are the installed plugins' bindings by key (plugins.go).
	pluginKeys map[string]ports.PluginKey

	// status is the one-line message under the panes: what just happened, or what went
	// wrong. Empty means the key hints are shown instead.
	status string

	// disconnected is set when the stream ends. The panes keep their last screen rather
	// than going blank, because a frozen screen with a banner is more useful than an
	// empty one.
	disconnected bool

	// activeRecID / activeRecState track live session recording state (recording.go, REQ-REC-004).
	activeRecID    string
	activeRecState string

	// noOnboarding suppresses automatic first-run Onboarding overlay (--no-onboarding, REQ-ONB-003).
	noOnboarding bool

	// macKeymap enables macOS-only conflict-free shortcuts (Ctrl+F toggle, Ctrl+K leader chord)
	// when running on darwin; macLeader tracks the pending Ctrl+K chord state (keymap_macos.go).
	macKeymap bool
	macLeader bool
	// mouseScroll enables in-app mouse handling (wheel scroll in SHELL/AGENT, left-drag
	// selection with OS clipboard/OSC 52 copy, right/middle-click paste, and clickable
	// header mode/tab pills). Enabled by default (REQ-TUI-014); `/mouse` toggles it.
	mouseScroll bool
	sel         textSelection

	// clipboardWrite / clipboardRead / clipboardImageRead override OS clipboard I/O in tests.
	clipboardWrite     func(string) error
	clipboardRead      func() (string, error)
	clipboardImageRead func() ([]byte, string, error)
	screenshotCache    string
	screenshotDirs     []string

	quitting bool
}

// tab is one screenful: up to two panes and which of them has focus.
type tab struct {
	panes   []*pane
	focused int
}

// pane is one session, its screen, and the block list that belongs to it.
type pane struct {
	paneID    string
	sessionID string
	// cwd is where a thread created from this pane works: the directory of the pane's
	// last command, or the session's starting one before it has run any.
	cwd    string
	screen ports.Screen
	size   sessdomain.Size

	// OSC 7501 attention status and OSC 9;4 progress bar state (REQ-INT-007, REQ-INT-008, REQ-TUI-011).
	attentionState  string
	stateSource     string
	progressState   string
	progressPercent int

	blocks   []sessdomain.Block
	selected int

	// lastSeq is the highest `session.output` sequence applied. A chunk at or below it
	// is one the snapshot already contained (REQ-API-002), and applying it again would
	// print the same bytes twice.
	lastSeq uint64

	// subscribed says whether the snapshot has arrived. Until it has, output is held in
	// pending rather than drawn.
	//
	// The daemon writes the subscribe reply before any notification (REQ-TERM-004), but
	// the two reach this model as independent Bubble Tea messages produced by different
	// goroutines, so the wire order is not the arrival order. Drawing a chunk first and
	// then the snapshot would overwrite live output with an older screen, which is the
	// client-side mirror of the gap T-F0-06 had on the daemon side.
	subscribed bool
	pending    []ports.Event

	exited bool

	// suggestion is Active AI's newest one line for this session's last failed block, until
	// it is accepted or another block closes (REQ-AAI-002).
	suggestion *suggestion
	// lastClosed is the pane's newest closed block, the only one a suggestion is kept for.
	lastClosed string
}

// suggestion is a `block.suggestion` kept for its pane.
type suggestion struct {
	blockID, text string
}

// New builds the model. It does not talk to the daemon: Init does, so that a failure is a
// message the model can show rather than an error before the program starts.
func New(daemon ports.Daemon, screens ports.ScreenFactory) *Model {
	return &Model{
		daemon:      daemon,
		screens:     screens,
		focus:       &focusOrder{},
		hostOS:      detectHostOS(),
		macKeymap:   runtime.GOOS == goosDarwin,
		mouseScroll: true,
		// A sensible size until the terminal reports its own, so the first session is
		// created with something valid rather than 0x0.
		width:  80,
		height: 24,
	}
}

// SetRichChrome enables or disables Umbral's styled ANSI chrome, persistent 2-line top
// header, and startup threshold-arch logo card. cmd/umbral-code enables this by default
// unless NO_COLOR is set (REQ-TUI-014).
func (m *Model) SetRichChrome(on bool) {
	m.richChrome = on
	m.showWelcome = on
}

// SetStartCWD sets the working directory inherited by the initial shell session (REQ-TUI-014).
func (m *Model) SetStartCWD(cwd string) {
	m.startCWD = strings.TrimSpace(cwd)
	m.restoreRepoModel(m.startCWD)
}

// StartCWD reports the configured launch working directory.
func (m *Model) StartCWD() string { return m.startCWD }

// sessionStartCWD picks the directory for a new shell tab or split: the focused pane's
// current directory when present, otherwise the client's launch CWD.
func (m *Model) sessionStartCWD() string {
	if p := m.focusedPane(); p != nil && strings.TrimSpace(p.cwd) != "" {
		return p.cwd
	}
	return m.startCWD
}

// Init opens the first session (or resumes live ones when --resume is set) and starts
// listening for daemon events.
func (m *Model) Init() tea.Cmd {
	firstTab := m.openTabCmd()
	if m.resume || m.resumeSession != "" {
		firstTab = m.resumeSessionsCmd()
	}
	return tea.Batch(
		firstTab,
		m.waitForEvent(),
		m.loadApprovalsCmd(),
		m.loadExtensionsCmd(),
		m.loadThreadsCmd(),
		m.loadPluginKeysCmd(),
		m.loadDefaultModelCmd(),
		m.loadProjectModelsCmd(false),
		m.checkOnboardingCmd(),
	)
}

// Update is the single place the model changes.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		return m, m.resize(msg.Width, msg.Height)

	case tea.KeyPressMsg:
		return m.handleKey(msg)

	case tea.MouseClickMsg:
		return m, m.handleMouseClick(msg.Mouse())

	case tea.MouseMotionMsg:
		m.handleMouseMotion(msg.Mouse())
		return m, nil

	case tea.MouseReleaseMsg:
		return m, m.handleMouseRelease(msg.Mouse())

	case tea.MouseWheelMsg:
		m.handleMouseWheel(msg.Mouse())
		return m, nil

	case tabOpenedMsg:
		return m, m.addTab(msg)

	case sessionsResumedMsg:
		return m, m.sessionsResumed(msg)

	case threadHistoryLoadedMsg:
		m.threadHistoryLoaded(msg)
		return m, nil

	case paneAttachedMsg:
		return m, m.attach(msg)

	case subscribedMsg:
		m.applySubscription(msg)
		return m, nil

	case blocksLoadedMsg:
		m.applyBlocks(msg)
		return m, nil

	case daemonEventMsg:
		return m, m.applyEvent(msg)

	case errorMsg:
		m.status = msg.err.Error()
		return m, nil

	case threadCreatedMsg:
		return m, m.threadCreated(msg)

	case threadFailedMsg:
		m.agentFailed(msg.err)
		return m, nil

	case sentMsg:
		if msg.err != nil {
			m.agentFailed(msg.err)
		}
		return m, nil

	case cancelledMsg:
		m.cancelled(msg)
		return m, nil

	case threadCompactedMsg:
		m.threadCompacted(msg)
		cmds := []tea.Cmd{m.loadThreadsCmd()}
		if m.agent.contextUsage != nil && m.agent.threadID != "" && msg.err == nil {
			m.agent.contextUsage.loading = true
			cmds = append(cmds, m.inspectContextCmd(m.agent.threadID))
		}
		return m, tea.Batch(cmds...)

	case blockOutputLoadedMsg:
		m.blockOutputLoaded(msg)
		return m, nil

	case contextUsageLoadedMsg:
		m.contextUsageLoaded(msg)
		return m, nil

	case contextIndexLoadedMsg:
		m.contextIndexLoaded(msg)
		return m, nil

	case indexStatusLoadedMsg:
		m.indexStatusLoaded(msg)
		return m, nil

	case indexBuiltMsg:
		return m, m.indexBuilt(msg)

	case indexSearchLoadedMsg:
		m.indexSearchLoaded(msg)
		return m, nil

	case indexClearedMsg:
		return m, m.indexCleared(msg)

	case onboardingCheckMsg:
		m.onboardingChecked(msg)
		return m, nil

	case onboardingLoadedMsg:
		m.onboardingLoaded(msg)
		return m, nil

	case onboardingCompletedMsg:
		return m, m.onboardingCompleted(msg)

	case settingsLoadedMsg:
		m.settingsViewLoaded(msg)
		return m, nil

	case settingsSavedMsg:
		m.settingsViewSaved(msg)
		return m, nil

	case agentProfilesLoadedMsg:
		m.agentProfilesLoaded(msg)
		return m, nil

	case agentProfileActionMsg:
		return m, m.agentProfileActionDone(msg)

	case hooksLoadedMsg:
		m.hooksLoaded(msg)
		return m, nil

	case hookActionMsg:
		return m, m.hookActionDone(msg)

	case hookTestDoneMsg:
		m.hookTestDone(msg)
		return m, nil

	case respondFailedMsg:
		m.respondFailed(msg)
		return m, nil

	case threadsLoadedMsg:
		return m, m.threadsLoaded(msg)

	case approvalsLoadedMsg:
		return m, m.approvalsLoaded(msg)

	case serversLoadedMsg:
		m.serversLoaded(msg)
		return m, nil

	case mcpToolsLoadedMsg:
		m.mcpToolsLoaded(msg)
		return m, nil

	case mcpTrustedMsg:
		return m, m.mcpTrusted(msg)

	case providersLoadedMsg:
		m.providersLoaded(msg)
		return m, nil

	case providerOpDoneMsg:
		return m, m.providerOpDone(msg)

	case providerOAuthStartedMsg:
		return m, m.providerOAuthStarted(msg)

	case providerOAuthTickMsg:
		return m, m.pollProviderOAuthCmd(msg.flowID)

	case providerOAuthPolledMsg:
		return m, m.providerOAuthPolled(msg)

	case providerTestedMsg:
		m.providerTested(msg)
		return m, nil

	case tracesLoadedMsg:
		m.tracesLoaded(msg)
		return m, nil

	case traceDetailLoadedMsg:
		m.traceDetailLoaded(msg)
		return m, nil

	case traceAnnotatedMsg:
		return m, m.traceAnnotated(msg)

	case turnErrorLoadedMsg:
		m.turnErrorLoaded(msg)
		return m, nil

	case threadModeUpdatedMsg:
		return m, m.threadModeUpdated(msg)

	case threadBudgetUpdatedMsg:
		return m, m.threadBudgetUpdated(msg)

	case threadForkedMsg:
		return m, m.threadForked(msg)

	case autoContinueUpdatedMsg:
		m.autoContinueUpdated(msg)
		return m, nil

	case modelsLoadedMsg:
		m.modelsLoaded(msg)
		return m, nil

	case defaultModelLoadedMsg:
		m.defaultModelLoaded(msg)
		return m, nil

	case projectModelsLoadedMsg:
		m.projectModelsLoaded(msg)
		return m, nil

	case modelSelectedMsg:
		m.modelSelected(msg)
		return m, nil

	case skillInspectedMsg:
		m.skillInspected(msg)
		return m, nil

	case extOpDoneMsg:
		return m, m.extOpDone(msg)

	case usageLoadedMsg:
		m.usageLoaded(msg)
	case recordingUpdatedMsg:
		m.recordingUpdated(msg)
		return m, nil

	case sshHostsLoadedMsg:
		m.sshHostsLoaded(msg)
		return m, nil

	case sshHostTestedMsg:
		m.sshHostTested(msg)
		return m, nil

	case sshHostTrustedMsg:
		return m, m.sshHostTrusted(msg)

	case wsContextLoadedMsg:
		m.wsContextLoaded(msg)
		return m, nil

	case wsContextAddedMsg:
		return m, m.wsContextAdded(msg)

	case wsContextMutatedMsg:
		return m, m.wsContextMutated(msg)

	case skillsLoadedMsg:
		m.skillsLoaded(msg)
		return m, nil

	case pluginKeysLoadedMsg:
		m.pluginKeysLoaded(msg)
		return m, nil

	case takenOverMsg:
		return m, m.tookOver(msg)

	case handedBackMsg:
		if msg.err != nil {
			m.status = msg.err.Error()
		}
		return m, nil

	case tea.PasteMsg:
		m.clearSelection()
		if m.agent.mode && m.agent.open && !m.isSetupMode() {
			if m.agent.extensions != nil {
				m.pasteExtensions(msg.Content)
				return m, nil
			}
			m.paste(msg.Content)
			return m, nil
		}
		if m.isSetupMode() || msg.Content == "" {
			return m, nil
		}
		pasted := []byte("\x1b[200~" + msg.Content + "\x1b[201~")
		if m.held != nil {
			return m, m.inputCmd(m.held.sessionID, pasted)
		}
		if p := m.focusedPane(); p != nil && !p.exited {
			m.scrollPaneToBottom(p)
			return m, m.inputCmd(p.sessionID, pasted)
		}
		return m, nil
	}
	return m, nil
}

// View draws the frame: the persistent fixed header, the full-width active mode body
// (SHELL, AGENT, or SETUP), and the bottom status bar — strictly bounded to m.height rows
// and m.width columns so host emulators never line-wrap or scroll the header away (REQ-TUI-014).
func (m *Model) View() tea.View {
	if m.quitting {
		return tea.NewView("")
	}

	var b strings.Builder
	if m.richChrome {
		b.WriteString(m.renderStyledHeader())
	} else {
		b.WriteString(m.renderTabBar())
	}
	b.WriteByte('\n')

	if m.welcomeHeight() > 0 {
		for _, line := range m.renderWelcomeBanner() {
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}

	body := m.renderBody()
	b.WriteString(body)
	if !strings.HasSuffix(body, "\n") {
		b.WriteByte('\n')
	}
	if m.richChrome {
		b.WriteString(m.renderStyledStatusBar())
	} else {
		b.WriteString(truncate(m.renderStatus(), max(m.width, 20)))
	}

	v := tea.NewView(b.String())
	v.AltScreen = true
	if m.mouseScroll {
		v.MouseMode = tea.MouseModeCellMotion
	} else {
		v.MouseMode = tea.MouseModeNone
	}
	v.Cursor = m.viewCursor()
	v.WindowTitle = m.windowTitle()
	return v
}

func (m *Model) dismissWelcome() tea.Cmd {
	if !m.showWelcome {
		return nil
	}
	m.showWelcome = false
	return m.resize(m.width, m.height)
}

func (m *Model) viewCursor() *tea.Cursor {
	topRows := m.headerHeight() + m.welcomeHeight()
	if m.held != nil {
		if m.held.screen == nil {
			return nil
		}
		cx, cy, err := m.held.screen.Cursor()
		if err != nil {
			return nil
		}
		x := clamp(int(cx), 0, max(int(m.held.size.Cols)-1, 0))
		y := topRows + clamp(int(cy), 0, max(int(m.held.size.Rows)-1, 0))
		return tea.NewCursor(x, y)
	}
	if m.agent.mode && m.agent.open {
		if m.isSetupMode() || m.agent.trust != nil || m.hasAgentSubOverlay() {
			return nil
		}
		pw := max(m.agentPanelWidth(), 1)
		m.agent.clampCursor()
		line := "> " + string(m.agent.input)
		if m.agent.cursor == len(m.agent.input) {
			line += "█"
		}
		wrapped := wrap(line, pw)
		pos := 2 + m.agent.cursor
		lineRow := pos / pw
		lineCol := pos % pw
		if lineRow >= len(wrapped) {
			lineRow = len(wrapped) - 1
			lineCol = pw - 1
		}
		y := topRows + max(m.bodyHeight()-len(wrapped)+lineRow, 0)
		return tea.NewCursor(min(lineCol, pw-1), y)
	}
	t := m.focusedTab()
	if t == nil || len(t.panes) == 0 {
		return nil
	}
	p := m.focusedPane()
	if p == nil || p.screen == nil || p.exited || m.focusedShellScrollOffset() > 0 {
		return nil
	}
	paneX := 0
	for i := 0; i < t.focused && i < len(t.panes); i++ {
		paneX += int(t.panes[i].size.Cols) + 1
	}
	cx, cy, err := p.screen.Cursor()
	if err != nil {
		return nil
	}
	x := paneX + clamp(int(cx), 0, max(int(p.size.Cols)-1, 0))
	y := topRows + clamp(int(cy), 0, max(int(p.size.Rows)-1, 0))
	return tea.NewCursor(x, y)
}

// CurrentTab reports which tab has focus. It exists for the tests, which have no screen to
// look at and should assert on state rather than on rendered text.
func (m *Model) CurrentTab() int { return m.current }

// SelectedBlock reports the focused pane's selected block, or false when the pane has no
// blocks yet. This is what `TestTUIBlockNavigation_REQ_TUI_001` asserts on.
func (m *Model) SelectedBlock() (sessdomain.Block, bool) {
	p := m.focusedPane()
	if p == nil || len(p.blocks) == 0 {
		return sessdomain.Block{}, false
	}
	if p.selected < 0 || p.selected >= len(p.blocks) {
		return sessdomain.Block{}, false
	}
	return p.blocks[p.selected], true
}

// Status reports the status line, for the tests.
func (m *Model) Status() string { return m.status }

// Disconnected reports whether the daemon connection ended.
func (m *Model) Disconnected() bool { return m.disconnected }

func (m *Model) focusedTab() *tab {
	if m.current < 0 || m.current >= len(m.tabs) {
		return nil
	}
	return m.tabs[m.current]
}

func (m *Model) focusedPane() *pane {
	t := m.focusedTab()
	if t == nil || t.focused < 0 || t.focused >= len(t.panes) {
		return nil
	}
	return t.panes[t.focused]
}

// paneByID finds a pane across every tab, because a notification names a session and says
// nothing about which tab is showing it.
func (m *Model) paneByID(sessionID string) *pane {
	if m.held != nil && m.held.sessionID == sessionID {
		return m.held
	}
	for _, t := range m.tabs {
		for _, p := range t.panes {
			if p.sessionID == sessionID {
				return p
			}
		}
	}
	return nil
}

// allPanes is every pane the model draws a session in: each tab's, and the held one.
func (m *Model) allPanes() []*pane {
	var out []*pane
	if m.held != nil {
		out = append(out, m.held)
	}
	for _, t := range m.tabs {
		out = append(out, t.panes...)
	}
	return out
}

// paneSize is how big one shell pane is, given how many share the tab and whether the block
// list is open. Under DD-044 (REQ-TUI-014), AGENT and SETUP render full-screen in their own
// modes instead of shrinking shell panes.
func (m *Model) paneSize(paneCount int) sessdomain.Size {
	width := m.width
	if m.showBlocks {
		width -= blockListWidth + 1
	}
	if paneCount > 1 {
		// One column of separator between the panes.
		width = (width - (paneCount - 1)) / paneCount
	}
	height := m.bodyHeight()

	return clampSize(width, height)
}

// clampSize keeps a size inside the API Spec §5.9 bounds. A terminal smaller than the
// minimum is a real situation — a split in a short window — and the daemon would reject
// the resize, so the client clamps and draws what fits rather than failing.
func clampSize(width, height int) sessdomain.Size {
	const (
		minCols, maxCols = 20, 1000
		minRows, maxRows = 5, 500
	)
	return sessdomain.Size{
		Cols: uint16(clamp(width, minCols, maxCols)),
		Rows: uint16(clamp(height, minRows, maxRows)),
	}
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (m *Model) resize(width, height int) tea.Cmd {
	m.width, m.height = width, height

	var cmds []tea.Cmd
	for _, t := range m.tabs {
		size := m.paneSize(len(t.panes))
		for _, p := range t.panes {
			if p.size == size || p.screen == nil {
				continue
			}
			if err := p.screen.Resize(size); err != nil {
				m.status = err.Error()
				continue
			}
			p.size = size
			cmds = append(cmds, m.resizeSessionCmd(p.sessionID, size))
		}
	}
	return tea.Batch(cmds...)
}

func (m *Model) renderTabBar() string {
	var b strings.Builder
	mode := m.ActiveMode()
	for i, spec := range []struct{ id, label string }{
		{modeNameShell, modeLabelShell},
		{modeNameAgent, modeLabelAgent},
		{modeNameSetup, modeLabelSetup},
	} {
		if i > 0 {
			b.WriteByte(' ')
		}
		if spec.id == mode {
			b.WriteString("[" + spec.label + "]")
		} else {
			b.WriteString(" " + spec.label + " ")
		}
	}
	b.WriteString(" | ")
	if len(m.tabs) == 0 {
		b.WriteString("umbral · no sessions")
	} else {
		for i := range m.tabs {
			if i > 0 {
				b.WriteString(" ")
			}
			label := fmt.Sprintf(" %d ", i+1)
			if i == m.current {
				b.WriteString("[" + strings.TrimSpace(label) + "]")
			} else {
				b.WriteString(" " + strings.TrimSpace(label) + " ")
			}
		}
	}
	if m.disconnected {
		b.WriteString("   — disconnected from umbrald —")
	}
	return truncate(b.String(), max(m.width, 20))
}

// renderBody draws the active full-screen mode (SHELL, AGENT, SETUP, or held terminal),
// applying any live mouse text selection highlight and strictly clamping to m.width × bh.
func (m *Model) renderBody() string {
	rows := m.renderBodyRaw()
	if m.sel.hasRange() {
		rows = m.applySelectionHighlight(rows)
	}
	width := max(m.width, 20)
	for i, line := range rows {
		if ansi.StringWidth(line) > width {
			rows[i] = ansi.Truncate(line, width, "") + sgrReset
		}
	}
	return strings.Join(rows, "\n") + "\n"
}

// renderBodyRaw returns exactly m.bodyHeight() lines for the active full-screen mode.
func (m *Model) renderBodyRaw() []string {
	bh := m.bodyHeight()
	width := max(m.width, 20)

	switch {
	case m.held != nil:
		return padTo(m.renderHeld(), bh)
	case m.isSetupMode():
		return padTo(m.renderSetupBody(bh), bh)
	case m.agent.open:
		ap := m.renderAgentPanel(bh)
		if m.richChrome {
			ap = styleAgentRows(ap, width)
		}
		return padTo(ap, bh)
	}

	t := m.focusedTab()
	if t == nil || len(t.panes) == 0 {
		return padTo([]string{"starting a session…"}, bh)
	}

	columns := make([][]string, 0, len(t.panes)+1)
	widths := make([]int, 0, len(t.panes)+1)
	focusCol := t.focused
	for _, p := range t.panes {
		columns = append(columns, m.renderPane(p))
		widths = append(widths, int(p.size.Cols))
	}
	if m.showBlocks {
		bl := m.renderBlockList()
		if m.richChrome {
			bl = styleBlockRows(bl, blockListWidth)
		}
		columns = append(columns, bl)
		widths = append(widths, blockListWidth)
	}
	var joined string
	if m.richChrome {
		joined = joinStyledColumns(columns, widths, bh, focusCol)
	} else {
		joined = joinColumns(columns, bh)
	}
	rows := strings.Split(strings.TrimSuffix(joined, "\n"), "\n")
	return padTo(rows, bh)
}

func (m *Model) renderPane(p *pane) []string {
	if p.screen == nil {
		return padTo([]string{"attaching…"}, int(p.size.Rows))
	}
	lines, err := p.screen.Lines()
	if err != nil {
		return padTo([]string{err.Error()}, int(p.size.Rows))
	}
	if p.exited {
		lines = append([]string{"— session exited —"}, lines...)
	}
	return padTo(lines, int(p.size.Rows))
}

func (m *Model) renderBlockList() []string {
	p := m.focusedPane()
	if p == nil {
		return nil
	}
	rows := make([]string, 0, len(p.blocks)+1)
	rows = append(rows, "blocks")
	for i, blk := range p.blocks {
		marker := "  "
		if i == p.selected {
			marker = "> "
		}
		exit := "  ·"
		if blk.ExitCode != nil {
			exit = fmt.Sprintf("%3d", *blk.ExitCode)
		}
		// A block's command is the OSC 633;E text, which any program's output can forge: it is
		// made one printable line, as every other untrusted string the TUI draws, and cut by
		// runes (REQ-TUI-001, T-HRD-38).
		cmd := truncate(oneLine(blk.Command), blockListWidth-8)
		rows = append(rows, fmt.Sprintf("%s%s %s", marker, exit, cmd))
	}
	return rows
}

func (m *Model) renderStatus() string {
	if m.macKeymap && m.macLeader {
		return m.macLeaderStatusHint()
	}
	if m.status != "" {
		// A status can carry a daemon's error text or a plugin's name and command.
		return oneLine(m.status)
	}
	if m.held != nil {
		return "the agent's terminal is yours · every key goes to it · ctrl+] hand it back · ctrl+q quit"
	}
	if m.isSetupMode() {
		return "setup · 1..8 or [/] switch section · f3/esc back · click header to switch mode"
	}
	if m.agent.mode {
		return m.agentStatusHint()
	}
	if off := m.focusedShellScrollOffset(); off > 0 {
		return fmt.Sprintf("shell scrollback (↑ %d lines) · wheel or shift+pgup/dn · esc or type to return to live", off)
	}
	if len(m.agent.approvals) > 0 {
		return m.approvalStatusHint()
	}
	if p := m.focusedPane(); p != nil && p.suggestion != nil {
		return m.suggestionStatusHint(p.suggestion.text)
	}
	return m.shellStatusHint()
}

// joinColumns places rendered columns side by side, separated by a single space, and pads
// every column to the same height so the second one does not climb into the first.
func joinColumns(columns [][]string, height int) string {
	if height < 1 {
		height = 1
	}
	widths := make([]int, len(columns))
	for i, col := range columns {
		for _, line := range col {
			if n := len([]rune(line)); n > widths[i] {
				widths[i] = n
			}
		}
	}

	var b strings.Builder
	for row := range height {
		for i, col := range columns {
			if i > 0 {
				b.WriteString(" ")
			}
			line := ""
			if row < len(col) {
				line = col[row]
			}
			b.WriteString(line)
			// Pad every column but the last: trailing spaces on the last one are just
			// bytes the terminal has to draw.
			if i < len(columns)-1 {
				b.WriteString(strings.Repeat(" ", widths[i]-len([]rune(line))))
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func padTo(lines []string, rows int) []string {
	if rows < 1 {
		rows = 1
	}
	if len(lines) > rows {
		return lines[len(lines)-rows:]
	}
	out := make([]string, rows)
	copy(out, lines)
	return out
}

// withTimeout is the context every daemon call gets.
func withTimeout() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), callTimeout)
}
