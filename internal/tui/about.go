package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/appinfo"
	"github.com/ecrespo/umbral/internal/client"
)

const keyAltI = "alt+i"

type aboutView struct {
	info appinfo.Info
}

// AboutViewOpen reports whether the About overlay (alt+i / /about) is currently open (REQ-TUI-007).
func (m *Model) AboutViewOpen() bool { return m.agent.about != nil }

func (m *Model) openAboutView() tea.Cmd {
	m.agent.trust = nil
	m.agent.providers = nil
	m.agent.traces = nil
	m.agent.models = nil
	m.agent.extensions = nil
	m.agent.usage = nil
	m.agent.contextPicker = nil
	m.agent.about = &aboutView{info: appinfo.Current(client.Version)}
	return nil
}

func (m *Model) handleAboutKey(msg tea.KeyPressMsg) tea.Cmd {
	if m.agent.about == nil {
		return nil
	}
	switch msg.String() {
	case keyEsc, "q", keyAltI:
		m.agent.about = nil
	}
	return nil
}

func (m *Model) renderAboutLines(width, room int) []string {
	av := m.agent.about
	if av == nil {
		return nil
	}
	info := av.info
	lines := []string{
		truncate("About Umbral Code  (esc / q close)", width),
		"",
	}
	if m.richChrome {
		logo := umbralArchLogo()
		infoW := max(width-16, 8)
		lines = append(lines,
			" "+logo[0]+"   "+sgrBold+fgWhite+truncate(info.Name+" "+info.Version, infoW)+sgrReset,
			" "+logo[1]+"   "+fgMuted+truncate(info.Tagline, infoW)+sgrReset,
			" "+logo[2]+"   "+fgCyan+truncate(info.RepositoryURL, infoW)+sgrReset,
			" "+logo[3],
		)
	} else {
		lines = append(lines,
			truncate("   ╭───╮", width),
			truncate("   │ ▓ │   "+info.Name+" "+info.Version, width),
			truncate("  ═╧═══╧═  "+info.Tagline, width),
		)
	}
	lines = append(lines,
		"",
		truncate("Copyright:   "+info.Copyright, width),
		truncate(fmt.Sprintf("License:     %s (%s)", info.License, info.LicenseURL), width),
		truncate("Developer:   "+info.Developer, width),
		truncate("Contact:     "+info.ContactEmail, width),
		truncate("Repository:  "+info.RepositoryURL, width),
		truncate("Issues:      "+info.IssuesURL, width),
		truncate(fmt.Sprintf("Runtime:     %s (%s/%s)", info.GoVersion, info.OS, info.Arch), width),
	)
	if info.Commit != "" {
		lines = append(lines, truncate("Commit:      "+info.Commit, width))
	}
	if room > 0 && len(lines) > room {
		lines = lines[:room]
	}
	return lines
}
