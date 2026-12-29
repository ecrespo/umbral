package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// setupTab identifies one section of Umbral Code's unified full-screen SETUP mode (REQ-TUI-014).
type setupTab int

const (
	setupTabSettings setupTab = iota
	setupTabProviders
	setupTabModels
	setupTabExtensions
	setupTabAgents
	setupTabHooks
	setupTabIndex
	setupTabOnboarding
	setupTabCount
)

type setupTabSpec struct {
	tab   setupTab
	label string
}

var setupTabSpecs = []setupTabSpec{
	{tab: setupTabSettings, label: "Settings"},
	{tab: setupTabProviders, label: "Providers"},
	{tab: setupTabModels, label: "Models"},
	{tab: setupTabExtensions, label: "MCP/Skills"},
	{tab: setupTabAgents, label: "Agents"},
	{tab: setupTabHooks, label: "Hooks"},
	{tab: setupTabIndex, label: "Index"},
	{tab: setupTabOnboarding, label: "Onboarding"},
}

const (
	modeNameShell  = "shell"
	modeNameAgent  = "agent"
	modeNameSetup  = "setup"
	modeLabelShell = "SHELL"
	modeLabelAgent = "AGENT"
	modeLabelSetup = "SETUP"
	goosDarwin     = "darwin"
	goosWindows    = "windows"
	clipSelection  = "clipboard"
	keyF3          = "f3"
)

// ActiveMode reports the currently visible full-screen mode: "shell", "agent", or "setup" (REQ-TUI-014).
func (m *Model) ActiveMode() string {
	if m.held != nil {
		return modeNameShell
	}
	if m.isSetupMode() {
		return modeNameSetup
	}
	if m.agent.open && m.agent.mode {
		return modeNameAgent
	}
	return modeNameShell
}

// activeSetupTab returns the active SETUP tab when one of the 8 configuration overlays is open.
func (m *Model) activeSetupTab() (setupTab, bool) {
	a := &m.agent
	switch {
	case a.settingsView != nil:
		return setupTabSettings, true
	case a.providers != nil:
		return setupTabProviders, true
	case a.models != nil:
		return setupTabModels, true
	case a.extensions != nil:
		return setupTabExtensions, true
	case a.agentsMgr != nil:
		return setupTabAgents, true
	case a.hooksMgr != nil:
		return setupTabHooks, true
	case a.indexView != nil:
		return setupTabIndex, true
	case a.onboarding != nil:
		return setupTabOnboarding, true
	default:
		return -1, false
	}
}

func (m *Model) isSetupMode() bool {
	if !m.agent.open {
		return false
	}
	_, ok := m.activeSetupTab()
	return ok
}

// enterShellMode switches the unified full-screen terminal to SHELL mode without shrinking
// or interrupting background agent threads (REQ-TUI-014).
func (m *Model) enterShellMode() tea.Cmd {
	m.clearSelection()
	m.closeAllAgentOverlays()
	m.agent.trust = nil
	m.setupReturnToAgent = false
	return m.closePanel()
}

// enterAgentMode switches the unified full-screen terminal to AGENT chat mode (REQ-TUI-014).
func (m *Model) enterAgentMode() tea.Cmd {
	m.clearSelection()
	m.closeAllAgentOverlays()
	m.setupReturnToAgent = false
	dismissCmd := m.dismissWelcome()
	wasOpen := m.agent.open
	m.agent.open = true
	m.agent.mode = true
	if !wasOpen {
		return tea.Batch(dismissCmd, m.syncView(), m.loadExtensionsCmd(), m.loadThreadsCmd())
	}
	return tea.Batch(dismissCmd, m.syncView())
}

// enterSetupMode opens full-screen SETUP mode on tab (or the last visited tab when tab < 0).
func (m *Model) enterSetupMode(tab setupTab) tea.Cmd {
	m.clearSelection()
	dismissCmd := m.dismissWelcome()
	if !m.isSetupMode() {
		m.setupReturnToAgent = m.agent.open && m.agent.mode
	}
	if tab < 0 || tab >= setupTabCount {
		tab = m.lastSetupTab
	}
	if tab < 0 || tab >= setupTabCount {
		tab = setupTabSettings
	}
	m.lastSetupTab = tab
	wasOpen := m.agent.open
	m.agent.open = true
	m.agent.mode = true
	openCmd := m.openSetupTabCmd(tab)
	if !wasOpen {
		return tea.Batch(dismissCmd, openCmd, m.syncView(), m.loadExtensionsCmd(), m.loadThreadsCmd())
	}
	return tea.Batch(dismissCmd, openCmd)
}

// toggleSetupMode handles F3 / /setup: enters SETUP or returns to the prior mode.
func (m *Model) toggleSetupMode() tea.Cmd {
	if m.isSetupMode() {
		return m.exitSetupMode()
	}
	return m.enterSetupMode(m.lastSetupTab)
}

func (m *Model) exitSetupMode() tea.Cmd {
	m.closeAllAgentOverlays()
	if m.setupReturnToAgent {
		m.setupReturnToAgent = false
		m.agent.open = true
		m.agent.mode = true
		return m.syncView()
	}
	return m.closePanel()
}

func (m *Model) openSetupTabCmd(tab setupTab) tea.Cmd {
	m.closeProvidersView()
	m.closeAllAgentOverlays()
	m.lastSetupTab = tab
	switch tab {
	case setupTabSettings:
		return m.openSettingsView()
	case setupTabProviders:
		return m.openProvidersView()
	case setupTabModels:
		return m.openModelsView("")
	case setupTabExtensions:
		return m.openExtensionsView()
	case setupTabAgents:
		return m.openAgentsManagerView()
	case setupTabHooks:
		return m.openHooksManagerView()
	case setupTabIndex:
		return m.openIndexView()
	case setupTabOnboarding:
		return m.openOnboardingView()
	default:
		return m.openSettingsView()
	}
}

// setupEditingText reports whether the active SETUP section currently holds a focused text
// input so bare keys like `1`..`8` or `[`/`]` are forwarded to the input instead of switching tabs.
func (m *Model) setupEditingText() bool {
	a := &m.agent
	switch {
	case a.settingsView != nil:
		return a.settingsView.editing
	case a.providers != nil:
		return a.providers.keyMode
	case a.extensions != nil:
		return a.extensions.subMode != extModeList
	case a.agentsMgr != nil:
		return a.agentsMgr.creating || a.agentsMgr.importing
	case a.hooksMgr != nil:
		return a.hooksMgr.creating
	case a.indexView != nil:
		return a.indexView.inputMode
	case a.onboarding != nil:
		return a.onboarding.editing
	default:
		return false
	}
}

// handleSetupTabSwitch handles section switching in SETUP mode:
//   - always: Alt+1..8 and Alt+Left/Alt+Right;
//   - when not editing a text field: bare 1..8 and `[` / `]` (avoids Linux/macOS terminal
//     emulators that hijack Alt+1..9 for terminal tabs).
func (m *Model) handleSetupTabSwitch(key string) (tea.Cmd, bool) {
	cur, ok := m.activeSetupTab()
	if !ok {
		return nil, false
	}
	switch key {
	case "alt+1":
		return m.openSetupTabCmd(setupTabSettings), true
	case "alt+2":
		return m.openSetupTabCmd(setupTabProviders), true
	case "alt+3":
		return m.openSetupTabCmd(setupTabModels), true
	case "alt+4":
		return m.openSetupTabCmd(setupTabExtensions), true
	case "alt+5":
		return m.openSetupTabCmd(setupTabAgents), true
	case "alt+6":
		return m.openSetupTabCmd(setupTabHooks), true
	case "alt+7":
		return m.openSetupTabCmd(setupTabIndex), true
	case "alt+8":
		return m.openSetupTabCmd(setupTabOnboarding), true
	case "alt+left":
		next := (cur - 1 + setupTabCount) % setupTabCount
		return m.openSetupTabCmd(next), true
	case "alt+right":
		next := (cur + 1) % setupTabCount
		return m.openSetupTabCmd(next), true
	}
	if m.setupEditingText() {
		return nil, false
	}
	switch key {
	case "1":
		return m.openSetupTabCmd(setupTabSettings), true
	case "2":
		return m.openSetupTabCmd(setupTabProviders), true
	case "3":
		return m.openSetupTabCmd(setupTabModels), true
	case "4":
		return m.openSetupTabCmd(setupTabExtensions), true
	case "5":
		return m.openSetupTabCmd(setupTabAgents), true
	case "6":
		return m.openSetupTabCmd(setupTabHooks), true
	case "7":
		return m.openSetupTabCmd(setupTabIndex), true
	case "8":
		return m.openSetupTabCmd(setupTabOnboarding), true
	case "[":
		next := (cur - 1 + setupTabCount) % setupTabCount
		return m.openSetupTabCmd(next), true
	case "]":
		next := (cur + 1) % setupTabCount
		return m.openSetupTabCmd(next), true
	}
	return nil, false
}

// renderSetupBody renders the full-width SETUP view: a 1-row clickable sub-tab bar plus
// the active setup overlay occupying the rest of the full terminal width and height.
func (m *Model) renderSetupBody(height int) []string {
	width := max(m.width, 20)
	if height < 1 {
		height = 1
	}
	cur, ok := m.activeSetupTab()
	if !ok {
		return padTo(nil, height)
	}
	tabBar := m.renderSetupTabBar(width, cur)
	room := max(height-1, 1)

	var body []string
	switch cur {
	case setupTabSettings:
		body = m.renderSettingsViewLines(width, room)
	case setupTabProviders:
		body = m.renderProvidersLines(width, room)
	case setupTabModels:
		body = m.renderModelsLines(width, room)
	case setupTabExtensions:
		body = m.renderExtensionsLines(width, room)
	case setupTabAgents:
		body = m.renderAgentsManagerLines(width, room)
	case setupTabHooks:
		body = m.renderHooksManagerLines(width, room)
	case setupTabIndex:
		body = m.renderIndexViewLines(width, room)
	case setupTabOnboarding:
		body = m.renderOnboardingLines(width, room)
	}

	out := make([]string, 0, height)
	out = append(out, tabBar)
	for i := range room {
		line := ""
		if i < len(body) {
			line = body[i]
		}
		if m.richChrome {
			line = fitCellWidth(line, width, "")
		} else if ansi.StringWidth(line) > width {
			line = ansi.Truncate(line, width, "")
		}
		out = append(out, line)
	}
	return out
}

func (m *Model) renderSetupTabBar(width int, active setupTab) string {
	var b strings.Builder
	for i, spec := range setupTabSpecs {
		if i > 0 {
			if m.richChrome {
				b.WriteString(bgPanelHdr + " " + sgrReset)
			} else {
				b.WriteByte(' ')
			}
		}
		label := fmt.Sprintf("[%d] %s", i+1, spec.label)
		if m.richChrome {
			if spec.tab == active {
				b.WriteString(bgTabAct + sgrBold + fgWhite + " " + label + " " + sgrReset)
			} else {
				b.WriteString(bgPanelHdr + fgMuted + " " + label + " " + sgrReset)
			}
		} else {
			if spec.tab == active {
				b.WriteString("*" + label + "*")
			} else {
				b.WriteString(" " + label + " ")
			}
		}
	}
	if m.richChrome {
		hint := bgPanelHdr + fgMuted + "  1..8 · [/] · click · f3/esc close" + sgrReset
		row := b.String()
		if ansi.StringWidth(row)+ansi.StringWidth(hint) <= width {
			row += hint
		}
		return fitCellWidth(row, width, bgPanelHdr)
	}
	row := b.String()
	if ansi.StringWidth(row) > width {
		row = ansi.Truncate(row, width, "")
	}
	return row
}

// setupTabHitAt returns the setupTab whose pill covers column x on the setup sub-tab row.
func (m *Model) setupTabHitAt(x int) (setupTab, bool) {
	col := 0
	for i, spec := range setupTabSpecs {
		if i > 0 {
			col++
		}
		label := fmt.Sprintf("[%d] %s", i+1, spec.label)
		pillW := len([]rune(label)) + 2 // leading + trailing space
		if x >= col && x < col+pillW {
			return spec.tab, true
		}
		col += pillW
	}
	return -1, false
}
