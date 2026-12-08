package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

const keyAltU = "alt+u"

var usagePeriods = []string{"today", "7d", "30d", "all"}

type usageView struct {
	periodIdx int
	loading   bool
	note      string
	summary   ports.UsageSummary
}

type usageLoadedMsg struct {
	summary ports.UsageSummary
	err     error
}

// UsageViewOpen reports whether the Token Usage overlay (alt+u) is open.
func (m *Model) UsageViewOpen() bool { return m.agent.usage != nil }

func (m *Model) openUsageView() tea.Cmd {
	m.agent.trust = nil
	m.agent.providers = nil
	m.agent.traces = nil
	m.agent.models = nil
	m.agent.extensions = nil
	m.agent.about = nil
	m.agent.usage = &usageView{periodIdx: 2, loading: true} // default: 30d
	return m.loadUsageCmd(usagePeriods[2])
}

func (m *Model) loadUsageCmd(period string) tea.Cmd {
	reader, ok := m.daemon.(ports.UsageReader)
	if !ok {
		return func() tea.Msg {
			return usageLoadedMsg{err: fmt.Errorf("usage summary is not supported by this daemon")}
		}
	}
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		sum, err := reader.UsageSummary(ctx, period)
		return usageLoadedMsg{summary: sum, err: err}
	}
}

func (m *Model) usageLoaded(msg usageLoadedMsg) {
	uv := m.agent.usage
	if uv == nil {
		return
	}
	uv.loading = false
	if msg.err != nil {
		uv.note = oneLine(msg.err.Error())
		return
	}
	uv.note = ""
	uv.summary = msg.summary
}

func (m *Model) handleUsageKey(msg tea.KeyPressMsg) tea.Cmd {
	uv := m.agent.usage
	if uv == nil {
		return nil
	}
	switch msg.String() {
	case keyEsc, keyAltU:
		m.agent.usage = nil
		return nil
	case keyLeft, "h":
		uv.periodIdx = (uv.periodIdx + len(usagePeriods) - 1) % len(usagePeriods)
		uv.loading = true
		return m.loadUsageCmd(usagePeriods[uv.periodIdx])
	case keyRight, "l", "tab":
		uv.periodIdx = (uv.periodIdx + 1) % len(usagePeriods)
		uv.loading = true
		return m.loadUsageCmd(usagePeriods[uv.periodIdx])
	case "r":
		uv.loading = true
		return m.loadUsageCmd(usagePeriods[uv.periodIdx])
	}
	return nil
}

func (m *Model) renderUsageLines(width, room int) []string {
	uv := m.agent.usage
	if uv == nil {
		return nil
	}
	period := usagePeriods[uv.periodIdx]
	lines := []string{
		truncate(fmt.Sprintf("Token Usage [%s]  (←/→ period · r refresh · esc close)", period), width),
	}
	if uv.loading {
		lines = append(lines, truncate("loading usage…", width))
		return lines
	}
	if uv.note != "" {
		lines = append(lines, truncate("error: "+uv.note, width))
		return lines
	}
	tot := uv.summary.Total
	lines = append(lines,
		truncate(fmt.Sprintf("Total: %d calls (%d ok, %d err) · in %d · out %d · $%.4f",
			tot.Calls, tot.OKCalls, tot.ErrorCalls, tot.InTokens, tot.OutTokens, float64(tot.CostMicroUSD)/1_000_000.0), width),
		"",
		truncate("By provider:", width),
	)
	if len(uv.summary.ByProvider) == 0 {
		lines = append(lines, truncate("  (no calls recorded in this window)", width))
	} else {
		for _, p := range uv.summary.ByProvider {
			lines = append(lines, truncate(fmt.Sprintf("  %-14s calls=%-4d in=%-7d out=%-7d $%.4f",
				oneLine(p.Provider), p.Calls, p.InTokens, p.OutTokens, float64(p.CostMicroUSD)/1_000_000.0), width))
		}
	}
	if len(uv.summary.ByModel) > 0 {
		lines = append(lines, "", truncate("By model:", width))
		for _, md := range uv.summary.ByModel {
			if room > 0 && len(lines) >= room {
				break
			}
			lines = append(lines, truncate(fmt.Sprintf("  %-26s in=%-6d out=%-6d $%.4f",
				oneLine(md.ModelID), md.InTokens, md.OutTokens, float64(md.CostMicroUSD)/1_000_000.0), width))
		}
	}
	return lines
}
