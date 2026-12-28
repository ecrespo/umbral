package tui

import (
	"fmt"
	"sort"

	tea "charm.land/bubbletea/v2"
)

const keyAltW = "alt+w"

type activityItem struct {
	kind        string
	id          string
	title       string
	attention   string
	urgencyRank int
	run         func() tea.Cmd
}

type activityView struct {
	items    []activityItem
	selected int
}

// ActivityViewOpen reports whether the Activity Switcher overlay is open (REQ-TUI-012).
func (m *Model) ActivityViewOpen() bool { return m.agent.activity != nil }

func (m *Model) openActivityView() tea.Cmd {
	m.agent.trust = nil
	m.agent.providers = nil
	m.agent.traces = nil
	m.agent.models = nil
	m.agent.extensions = nil
	m.agent.usage = nil
	m.agent.contextPicker = nil
	m.agent.about = nil
	m.agent.palette = nil
	m.agent.contextUsage = nil
	m.agent.sshTarget = nil

	m.agent.activity = &activityView{
		items: m.buildActivityItems(),
	}
	return nil
}

func (m *Model) buildActivityItems() []activityItem {
	var out []activityItem

	for _, thr := range m.agent.threads {
		att := thr.Attention
		if att == "" {
			switch thr.State {
			case statusRunning:
				att = stateWorking
			case "awaiting_approval":
				att = stateBlocked
			}
		}
		rank, ok := tuiActivityRank(att)
		if !ok {
			continue
		}
		thrID := thr.ID
		title := oneLine(thr.Title)
		if title == "" {
			title = thrID
		}
		if thr.Agent != "" {
			title += " [" + oneLine(thr.Agent) + "]"
		}
		out = append(out, activityItem{
			kind:        kindThread,
			id:          thrID,
			title:       title,
			attention:   att,
			urgencyRank: rank,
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

	for ti, t := range m.tabs {
		for pi, p := range t.panes {
			rank, ok := tuiActivityRank(p.attentionState)
			if !ok {
				continue
			}
			tabIdx, paneIdx := ti, pi
			label := fmt.Sprintf("Tab %d · Pane %d", ti+1, pi+1)
			if p.cwd != "" {
				label += " · " + oneLine(p.cwd)
			}
			if p.stateSource != "" {
				label += " (" + oneLine(p.stateSource) + ")"
			}
			out = append(out, activityItem{
				kind:        "Pane",
				id:          fmt.Sprintf("tab:%d:pane:%d", ti, pi),
				title:       label,
				attention:   p.attentionState,
				urgencyRank: rank,
				run: func() tea.Cmd {
					if tabIdx < len(m.tabs) {
						m.current = tabIdx
						if paneIdx < len(m.tabs[tabIdx].panes) {
							m.tabs[tabIdx].focused = paneIdx
						}
					}
					m.agent.mode = false
					return m.loadBlocksForFocus()
				},
			})
		}
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].urgencyRank != out[j].urgencyRank {
			return out[i].urgencyRank < out[j].urgencyRank
		}
		if out[i].kind != out[j].kind {
			return out[i].kind == kindThread
		}
		return out[i].id < out[j].id
	})
	return out
}

func tuiActivityRank(att string) (int, bool) {
	switch att {
	case stateBlocked:
		return 0, true
	case stateWorking:
		return 1, true
	case stateDone:
		return 2, true
	default:
		return 9, false
	}
}

func tuiActivityIcon(att string) string {
	switch att {
	case stateBlocked:
		return "⚠"
	case stateWorking:
		return "●"
	case stateDone:
		return "✓"
	default:
		return "·"
	}
}

func (m *Model) handleActivityKey(msg tea.KeyPressMsg) tea.Cmd {
	av := m.agent.activity
	if av == nil {
		return nil
	}
	switch msg.String() {
	case keyEsc, "q", keyAltW:
		m.agent.activity = nil
		return nil
	case keyUp, keyCtrlP, "k":
		if len(av.items) > 0 {
			av.selected = (av.selected - 1 + len(av.items)) % len(av.items)
		}
		return nil
	case keyDown, keyCtrlN, "j":
		if len(av.items) > 0 {
			av.selected = (av.selected + 1) % len(av.items)
		}
		return nil
	case keyEnter:
		if len(av.items) == 0 || av.selected < 0 || av.selected >= len(av.items) {
			m.agent.activity = nil
			return nil
		}
		fn := av.items[av.selected].run
		m.agent.activity = nil
		if fn != nil {
			return fn()
		}
		return nil
	}
	return nil
}

func (m *Model) renderActivityLines(width, room int) []string {
	av := m.agent.activity
	if av == nil {
		return nil
	}
	lines := []string{
		truncate("Activity Switcher  (↑/↓ move · enter jump · esc/q close)", width),
		"",
	}
	if len(av.items) == 0 {
		lines = append(lines, truncate("  All quiet — no blocked, working, or done items.", width))
		return lines
	}
	maxRows := room - len(lines)
	if maxRows < 1 {
		maxRows = len(av.items)
	}
	start := 0
	if av.selected >= maxRows {
		start = av.selected - maxRows + 1
	}
	end := min(len(av.items), start+maxRows)
	for i := start; i < end; i++ {
		it := av.items[i]
		mark := "  "
		if i == av.selected {
			mark = "▸ "
		}
		row := fmt.Sprintf("%s%s [%s] %s  (%s)", mark, tuiActivityIcon(it.attention), it.kind, it.title, it.attention)
		lines = append(lines, truncate(row, width))
	}
	return lines
}
