package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// macOS-only conflict-free keybindings for Umbral Code (REQ-TUI-002).
//
// On macOS, F1/F2 default to display brightness, Ctrl+Space defaults to the system Input Source
// switcher, and keyboards have Option (which emits Unicode symbols / dead keys like µ, π, ´, ¨, ˆ)
// instead of Alt. When macKeymap is active (default on runtime.GOOS == "darwin"), Ctrl+F toggles
// Agent/Shell directly and Ctrl+K acts as a leader chord prefix mirroring every Alt+<key> action
// with the exact same letter — working identically across US, Spanish, and Latin American Mac
// keyboards in every terminal emulator. Linux and Windows remain completely unchanged.
const (
	keyMacToggle = "ctrl+f"
	keyMacLeader = "ctrl+k"
)

// SetMacKeymap overrides whether macOS-specific keybindings and shortcut hints are enabled.
// Production builds default this to runtime.GOOS == "darwin"; tests toggle it to cover both
// platforms deterministically on any OS.
func (m *Model) SetMacKeymap(on bool) {
	m.macKeymap = on
	if !on {
		m.macLeader = false
	}
}

func (m *Model) hasAgentSubOverlay() bool {
	a := &m.agent
	return a.providers != nil ||
		a.traces != nil ||
		a.models != nil ||
		a.extensions != nil ||
		a.usage != nil ||
		a.contextPicker != nil ||
		a.about != nil ||
		a.palette != nil ||
		a.activity != nil ||
		a.contextUsage != nil ||
		a.sshTarget != nil ||
		a.agentsMgr != nil ||
		a.hooksMgr != nil ||
		a.indexView != nil ||
		a.onboarding != nil ||
		a.settingsView != nil
}

// handleMacLeaderKey consumes the second keypress after Ctrl+K on macOS and routes it to the
// same action bound to Alt+<key> on Linux/Windows.
func (m *Model) handleMacLeaderKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	m.macLeader = false
	key := strings.ToLower(msg.String())

	switch key {
	case keyEsc:
		return m, nil
	case "k", keyMacLeader, keySpace:
		return m, m.openAgentOverlay(m.openPaletteView)
	case "m":
		return m, m.enterSetupMode(setupTabModels)
	case "p":
		return m, m.enterSetupMode(setupTabProviders)
	case "e":
		return m, m.enterSetupMode(setupTabExtensions)
	case ",":
		return m, m.enterSetupMode(m.lastSetupTab)
	case "t":
		return m, m.openAgentOverlay(m.openTracesView)
	case "u":
		return m, m.openAgentOverlay(m.openUsageView)
	case "i":
		return m, m.openAgentOverlay(m.openAboutView)
	case "r":
		return m, m.toggleRecordingCmd()
	case "o":
		return m, m.cyclePermissionMode()
	case "y":
		return m, m.handleCopySlash("cmd")
	case "v":
		if m.agent.mode && m.agent.open {
			m.attachClipboardImage()
		}
		return m, nil
	case "w":
		return m, m.openAgentOverlay(m.openActivityView)
	case "c":
		return m, m.openAgentOverlay(m.openContextUsageView)
	case "g":
		return m, m.enterSetupMode(setupTabAgents)
	case "h":
		return m, m.openAgentOverlay(m.openTargetSelectorView)
	case "f":
		return m, m.attachFailedOrSelectedBlock()
	case "a":
		if m.showBlocks {
			return m, m.attachBlock()
		}
		return m, nil
	case "s":
		if p := m.focusedPane(); p != nil && p.suggestion != nil && !m.agent.mode {
			return m, m.acceptSuggestion(p)
		}
		return m, nil
	case keyUp:
		if m.agent.mode {
			return m, m.selectThread(-1)
		}
		return m, nil
	case keyDown:
		if m.agent.mode {
			return m, m.selectThread(+1)
		}
		return m, nil
	case "x":
		if m.agent.mode {
			return m, m.takeOverKey()
		}
		return m, nil
	default:
		m.status = "unknown chord: ctrl+k " + oneLine(key)
		return m, nil
	}
}

func (m *Model) toggleKeyHint() string {
	if m.macKeymap {
		return "ctrl+f"
	}
	return "f2 / ctrl+space"
}

func (m *Model) paletteToggleHint() string {
	if m.macKeymap {
		return "ctrl+f"
	}
	return "ctrl+space / f2"
}

func (m *Model) chordHint(letter string) string {
	if m.macKeymap {
		return "ctrl+k " + letter
	}
	return "alt+" + letter
}

func (m *Model) welcomeRow3Hint() string {
	if m.macKeymap {
		return fgMuted + "  (" + sgrReset + fgGold + "ctrl+k m" + sgrReset + fgMuted + " switch · " + sgrReset + fgGold + "ctrl+k p" + sgrReset + fgMuted + " providers)" + sgrReset
	}
	return fgMuted + "  (" + sgrReset + fgGold + "alt+m" + sgrReset + fgMuted + " switch · " + sgrReset + fgGold + "alt+p" + sgrReset + fgMuted + " providers)" + sgrReset
}

func (m *Model) welcomeRow4Hint() string {
	if m.macKeymap {
		return fgGold + "ctrl+f" + sgrReset + fgMuted + " agent · " +
			fgGold + "ctrl+k ," + sgrReset + fgMuted + " setup · " +
			fgGold + "ctrl+k k" + sgrReset + fgMuted + " menu · " +
			fgGold + "ctrl+k m" + sgrReset + fgMuted + " models · " +
			fgGold + "ctrl+k p" + sgrReset + fgMuted + " auth · " +
			fgGold + "ctrl+b" + sgrReset + fgMuted + " blocks" + sgrReset
	}
	return fgGold + "f2/ctrl+space" + sgrReset + fgMuted + " agent · " +
		fgGold + "f3" + sgrReset + fgMuted + " setup · " +
		fgGold + "alt+m" + sgrReset + fgMuted + " models · " +
		fgGold + "alt+p" + sgrReset + fgMuted + " providers · " +
		fgGold + "alt+t" + sgrReset + fgMuted + " traces · " +
		fgGold + "ctrl+b" + sgrReset + fgMuted + " blocks" + sgrReset
}

func (m *Model) agentEmptyHint() string {
	if m.macKeymap {
		return "ctrl+k k menu · m models · p auth"
	}
	return "alt+m models · alt+p providers · alt+t traces"
}

func (m *Model) macLeaderStatusHint() string {
	return "m models · p auth · o mode · y copy cmd · e mcp · t traces · u usage · r rec · k menu · ↑/↓ thr · esc"
}

func (m *Model) shellStatusHint() string {
	if m.macKeymap {
		return "ctrl+f agent · ctrl+k , setup · ctrl+k k menu · ctrl+k m models · ctrl+k p auth · " +
			"wheel/shift+pgup scroll · ctrl+b blocks · ctrl+q quit"
	}
	return "f2/ctrl+space agent · f3 setup · alt+m models · alt+p auth · alt+t traces · " +
		"wheel/shift+pgup scroll · drag copy · rclick paste · ctrl+q quit"
}

func (m *Model) agentStatusHint() string {
	if m.macKeymap {
		return "ctrl+f shell · ctrl+k c context · /compact · /output · ctrl+k ↑/↓ thread · esc"
	}
	return "f2/ctrl+space shell · alt+c context · /compact · alt+l output · ctrl+] watch · esc"
}

func (m *Model) approvalStatusHint() string {
	if m.macKeymap {
		return "the agent is waiting for an approval: ctrl+f, then ctrl+y or ctrl+x"
	}
	return "the agent is waiting for an approval: f2/ctrl+space, then ctrl+y or ctrl+x"
}

func (m *Model) suggestionStatusHint(text string) string {
	if m.macKeymap {
		return "suggestion: " + oneLine(text) + " · ctrl+k s accept"
	}
	return "suggestion: " + oneLine(text) + " · alt+s accept"
}
