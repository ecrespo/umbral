package tui

import (
	"fmt"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
)

const (
	keyAltK          = "alt+k"
	keyF1            = "f1"
	keyAltF          = "alt+f"
	keyCtrlP         = "ctrl+p"
	keyCtrlN         = "ctrl+n"
	catSlash         = "Slash"
	catOverlay       = "Overlay"
	kindThread       = "Thread"
	stateBlocked     = "blocked"
	stateIdle        = "idle"
	stateWorking     = "working"
	stateDone        = "done"
	progressStateOff = "none"
)

type paletteItem struct {
	id       string
	category string
	title    string
	shortcut string
	run      func() tea.Cmd
}

type paletteView struct {
	query    []rune
	all      []paletteItem
	filtered []paletteItem
	selected int
}

// PaletteOpen reports whether the Umbral Code Command Palette overlay is currently open (REQ-TUI-010).
func (m *Model) PaletteOpen() bool { return m.agent.palette != nil }

func (m *Model) openPaletteView() tea.Cmd {
	m.agent.trust = nil
	m.agent.providers = nil
	m.agent.traces = nil
	m.agent.models = nil
	m.agent.extensions = nil
	m.agent.usage = nil
	m.agent.contextPicker = nil
	m.agent.about = nil
	m.agent.activity = nil
	m.agent.contextUsage = nil
	m.agent.sshTarget = nil
	m.agent.agentsMgr = nil
	m.agent.hooksMgr = nil
	m.agent.indexView = nil
	m.agent.onboarding = nil
	m.agent.settingsView = nil

	pv := &paletteView{
		all: m.buildPaletteItems(),
	}
	pv.refilter()
	m.agent.palette = pv
	return nil
}

func (m *Model) buildPaletteItems() []paletteItem {
	items := []paletteItem{
		{
			id: "cmd.toggle_agent", category: "Action", title: "Toggle Agent / Shell Mode", shortcut: m.paletteToggleHint(),
			run: func() tea.Cmd { return m.toggleMode() },
		},
		{
			id: "cmd.blocks", category: "Action", title: "Toggle Command Blocks Panel", shortcut: "ctrl+b",
			run: func() tea.Cmd {
				m.showBlocks = !m.showBlocks
				cmds := []tea.Cmd{m.resize(m.width, m.height)}
				if m.showBlocks {
					cmds = append(cmds, m.loadBlocksForFocus())
				}
				return tea.Batch(cmds...)
			},
		},
		{
			id: "cmd.attach_failed", category: "Block", title: "Attach Last Failed / Selected Block to Agent", shortcut: m.chordHint("f"),
			run: func() tea.Cmd { return m.attachFailedOrSelectedBlock() },
		},
		{
			id: "cmd.new_tab", category: "Terminal", title: "New Tab", shortcut: "ctrl+t",
			run: func() tea.Cmd { return m.openTabCmd() },
		},
		{
			id: "cmd.split", category: "Terminal", title: "Split Pane", shortcut: "ctrl+s",
			run: func() tea.Cmd { return m.split() },
		},
		{
			id: "cmd.compact", category: catSlash, title: "/compact — Compact Active Thread Context", shortcut: "/compact",
			run: func() tea.Cmd {
				if m.agent.threadID == "" {
					m.status = statusNoThreadCompact
					return nil
				}
				m.status = statusCompactingContext
				return m.compactThreadCmd(m.agent.threadID, "")
			},
		},
		{
			id: "cmd.record", category: catSlash, title: "/record — Start / Stop Session Recording", shortcut: m.chordHint("r"),
			run: func() tea.Cmd { return m.toggleRecordingCmd() },
		},
		{
			id: "cmd.target", category: catSlash, title: "/target — Execution Target (Local / SSH)", shortcut: m.chordHint("h"),
			run: func() tea.Cmd { return m.openTargetSelectorView() },
		},
		{
			id: "cmd.about", category: catSlash, title: "/about — About Umbral Code", shortcut: m.chordHint("i"),
			run: func() tea.Cmd { return m.openAboutView() },
		},
		{
			id: "cmd.activity", category: catSlash, title: "/activity — Activity Switcher (Blocked / Working / Done)", shortcut: m.chordHint("w"),
			run: func() tea.Cmd { return m.openActivityView() },
		},
		{
			id: "cmd.agents", category: catSlash, title: "/agents — Manage Agent & Subagent Profiles", shortcut: m.chordHint("g"),
			run: func() tea.Cmd { return m.openAgentsManagerView() },
		},
		{
			id: "cmd.hooks", category: catSlash, title: "/hooks — Manage Declarative Lifecycle Hooks", shortcut: "/hooks",
			run: func() tea.Cmd { return m.openHooksManagerView() },
		},
		{
			id: "cmd.index", category: catSlash, title: "/index — Local Semantic Code Index (Build / Search / Clear)", shortcut: "/index",
			run: func() tea.Cmd { return m.openIndexView() },
		},
		{
			id: "cmd.onboarding", category: catSlash, title: "/onboarding — Guided Setup Wizard", shortcut: "/onboarding",
			run: func() tea.Cmd { return m.openOnboardingView() },
		},
		{
			id: "cmd.settings", category: catSlash, title: "/settings — Interactive Settings (config.toml & models.toml)", shortcut: "/settings",
			run: func() tea.Cmd { return m.openSettingsView() },
		},
		{
			id: "cmd.context", category: catSlash, title: "/context — Context Usage Breakdown", shortcut: m.chordHint("c"),
			run: func() tea.Cmd { return m.openContextUsageView() },
		},
		{
			id: "cmd.models", category: catOverlay, title: "Select Model & Provider", shortcut: m.chordHint("m"),
			run: func() tea.Cmd { return m.openModelsView("") },
		},
		{
			id: "cmd.providers", category: catOverlay, title: "Providers & Authentication", shortcut: m.chordHint("p"),
			run: func() tea.Cmd { return m.openProvidersView() },
		},
		{
			id: "cmd.extensions", category: catOverlay, title: "MCP Servers & Skills", shortcut: m.chordHint("e"),
			run: func() tea.Cmd { return m.openExtensionsView() },
		},
		{
			id: "cmd.traces", category: catOverlay, title: "Trace Inspector", shortcut: m.chordHint("t"),
			run: func() tea.Cmd { return m.openTracesView() },
		},
		{
			id: "cmd.usage", category: catOverlay, title: "Token Usage & Cost", shortcut: m.chordHint("u"),
			run: func() tea.Cmd { return m.openUsageView() },
		},
		{
			id: "cmd.context", category: catOverlay, title: "Add Context (Files / Folders / Images)", shortcut: "ctrl+a",
			run: func() tea.Cmd { return m.openContextPicker() },
		},
	}

	for ti, t := range m.tabs {
		for pi, p := range t.panes {
			tabIdx, paneIdx := ti, pi
			label := fmt.Sprintf("Tab %d · Pane %d", ti+1, pi+1)
			if p.cwd != "" {
				label += " · " + oneLine(p.cwd)
			}
			items = append(items, paletteItem{
				id:       fmt.Sprintf("pane.%d.%d", ti, pi),
				category: "Pane",
				title:    label,
				shortcut: "ctrl+n/o",
				run: func() tea.Cmd {
					if tabIdx < len(m.tabs) {
						m.current = tabIdx
						if paneIdx < len(m.tabs[tabIdx].panes) {
							m.tabs[tabIdx].focused = paneIdx
						}
					}
					return m.loadBlocksForFocus()
				},
			})
		}
	}

	for _, thr := range m.agent.threads {
		thrID := thr.ID
		title := oneLine(thr.Title)
		if title == "" {
			title = thrID
		}
		if thr.Attention != "" && thr.Attention != stateIdle {
			title += " [" + oneLine(thr.Attention) + "]"
		}
		items = append(items, paletteItem{
			id:       "thread." + thrID,
			category: kindThread,
			title:    title,
			run: func() tea.Cmd {
				m.agent.mode = true
				m.agent.open = true
				for i, candidate := range m.agent.threads {
					if candidate.ID == thrID {
						return m.selectThread(i - m.currentThreadIndex())
					}
				}
				return nil
			},
		})
	}

	for _, sk := range m.agent.skills {
		name := oneLine(sk.Name)
		if name == "" {
			continue
		}
		items = append(items, paletteItem{
			id:       "skill." + name,
			category: "Skill",
			title:    "/skill " + name,
			run: func() tea.Cmd {
				m.agent.mode = true
				m.agent.open = true
				m.agent.setInput("/skill " + name + " ")
				return nil
			},
		})
	}
	items = append(items,
		paletteItem{
			id: "cmd.mode", category: catSlash, title: "/mode — Cycle Permission Mode (normal / auto-edit / ask)", shortcut: m.chordHint("o"),
			run: func() tea.Cmd { return m.cyclePermissionMode() },
		},
		paletteItem{
			id: "cmd.budget", category: catSlash, title: "/budget — Extend Active Thread Token Budget (+200k)", shortcut: "/budget",
			run: func() tea.Cmd { return m.handleBudgetSlash("") },
		},
		paletteItem{
			id: "cmd.fork", category: catSlash, title: "/fork — Fork Active Thread with Fresh Token Budget", shortcut: "/fork",
			run: func() tea.Cmd { return m.handleForkSlash("") },
		},
		paletteItem{
			id: "cmd.copy_cmd", category: catSlash, title: "/copy cmd — Copy Last Assistant Command Block", shortcut: m.chordHint("y"),
			run: func() tea.Cmd { return m.handleCopySlash("cmd") },
		},
	)
	return items
}

func (m *Model) currentThreadIndex() int {
	for i, t := range m.agent.threads {
		if t.ID == m.agent.threadID {
			return i
		}
	}
	return 0
}

func (pv *paletteView) refilter() {
	q := strings.ToLower(strings.TrimSpace(string(pv.query)))
	type scored struct {
		item  paletteItem
		score int
		order int
	}
	matches := make([]scored, 0, len(pv.all))
	for i, it := range pv.all {
		haystack := strings.ToLower(it.category + " " + it.title + " " + it.shortcut)
		if sc, ok := fuzzyMatchTUI(q, haystack); ok {
			matches = append(matches, scored{item: it, score: sc, order: i})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return matches[i].order < matches[j].order
	})
	pv.filtered = make([]paletteItem, 0, len(matches))
	for _, m := range matches {
		pv.filtered = append(pv.filtered, m.item)
	}
	if pv.selected >= len(pv.filtered) {
		pv.selected = 0
	}
}

func fuzzyMatchTUI(q, target string) (int, bool) {
	if q == "" {
		return 1, true
	}
	if strings.HasPrefix(target, q) {
		return 1000 - len(target), true
	}
	if idx := strings.Index(target, q); idx >= 0 {
		return 500 - idx, true
	}
	qr := []rune(q)
	tr := []rune(target)
	qi := 0
	score := 100
	last := -1
	for ti, r := range tr {
		if qi < len(qr) && r == qr[qi] {
			if last >= 0 && ti == last+1 {
				score += 15
			}
			last = ti
			qi++
		}
	}
	if qi < len(qr) {
		return 0, false
	}
	return score - (len(tr) - len(qr)), true
}

func (m *Model) handlePaletteKey(msg tea.KeyPressMsg) tea.Cmd {
	pv := m.agent.palette
	if pv == nil {
		return nil
	}
	switch msg.String() {
	case keyEsc, keyAltK, keyF1:
		m.agent.palette = nil
		return nil
	case keyUp, keyCtrlP:
		if len(pv.filtered) > 0 {
			pv.selected = (pv.selected - 1 + len(pv.filtered)) % len(pv.filtered)
		}
		return nil
	case keyDown, keyCtrlN:
		if len(pv.filtered) > 0 {
			pv.selected = (pv.selected + 1) % len(pv.filtered)
		}
		return nil
	case keyEnter:
		if len(pv.filtered) == 0 || pv.selected < 0 || pv.selected >= len(pv.filtered) {
			m.agent.palette = nil
			return nil
		}
		fn := pv.filtered[pv.selected].run
		m.agent.palette = nil
		if fn != nil {
			return fn()
		}
		return nil
	case keyBackspace:
		if len(pv.query) > 0 {
			pv.query = pv.query[:len(pv.query)-1]
			pv.selected = 0
			pv.refilter()
		}
		return nil
	default:
		if txt := msg.Key().Text; txt != "" {
			for _, r := range txt {
				if r >= 0x20 && r != 0x7f {
					pv.query = append(pv.query, r)
				}
			}
			pv.selected = 0
			pv.refilter()
		}
		return nil
	}
}

func (m *Model) renderPaletteLines(width, room int) []string {
	pv := m.agent.palette
	if pv == nil {
		return nil
	}
	lines := []string{
		truncate("Command Palette  (↑/↓ move · enter run · esc close)", width),
		truncate("> "+string(pv.query), width),
		"",
	}
	if len(pv.filtered) == 0 {
		lines = append(lines, truncate("  No matching commands.", width))
		return lines
	}
	maxRows := room - len(lines)
	if maxRows < 1 {
		maxRows = len(pv.filtered)
	}
	start := 0
	if pv.selected >= maxRows {
		start = pv.selected - maxRows + 1
	}
	end := min(len(pv.filtered), start+maxRows)
	for i := start; i < end; i++ {
		it := pv.filtered[i]
		mark := "  "
		if i == pv.selected {
			mark = "▸ "
		}
		row := fmt.Sprintf("%s[%s] %s", mark, it.category, it.title)
		if it.shortcut != "" {
			row += "  (" + it.shortcut + ")"
		}
		lines = append(lines, truncate(row, width))
	}
	return lines
}

// attachFailedOrSelectedBlock attaches the currently selected block (when the blocks column
// is open) or the most recent failed OSC 133 block (exit_code != 0, falling back to the
// newest block) directly into the agent composer as `@block:<id>` (REQ-TUI-011).
func (m *Model) attachFailedOrSelectedBlock() tea.Cmd {
	if m.showBlocks {
		if _, ok := m.SelectedBlock(); ok {
			return m.attachBlock()
		}
	}
	p := m.focusedPane()
	if p == nil || len(p.blocks) == 0 {
		m.status = "no recorded blocks in this pane"
		return nil
	}
	chosen := p.blocks[0]
	for _, b := range p.blocks {
		if b.ExitCode != nil && *b.ExitCode != 0 {
			chosen = b
			break
		}
	}
	m.agent.setInput("@block:" + chosen.ID + " ")
	m.agent.mode = true
	if !m.agent.open {
		m.agent.open = true
		return tea.Batch(m.resize(m.width, m.height), m.syncView(), m.loadExtensionsCmd(), m.loadThreadsCmd())
	}
	return nil
}
