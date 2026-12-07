package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

// extensionsView is the interactive MCPs & Skills manager overlay inside the agent panel
// (`alt+e`, REQ-MCP-001, REQ-SEC-006, REQ-SKL-001, REQ-TUI-004).
const mcpTransportStdio = "stdio"

type extTab int

const (
	extTabMCP extTab = iota
	extTabSkills
)

type extSubMode int

const (
	extModeList extSubMode = iota
	extModeAddMcpName
	extModeAddMcpTarget
	extModeConfirmRemoveMcp
	extModeAddSkillPath
	extModeConfirmInstallSkill
	extModeConfirmRemoveSkill
)

type extensionsView struct {
	tab      extTab
	selected int
	subMode  extSubMode
	busy     bool
	note     string

	// Form state for adding MCPs or installing/removing Skills.
	mcpName        string
	input          []rune
	pendingTarget  string
	pendingSkill   string
	inspectedSkill *ports.SkillManifest
}

type (
	extOpDoneMsg struct {
		note          string
		reloadServers bool
		reloadSkills  bool
		err           error
	}
	skillInspectedMsg struct {
		path     string
		manifest ports.SkillManifest
		err      error
	}
)

// ExtensionsViewOpen reports whether the MCPs & Skills manager overlay is open.
func (m *Model) ExtensionsViewOpen() bool { return m.agent.extensions != nil }

func (m *Model) openExtensionsView() tea.Cmd {
	m.agent.trust = nil
	m.agent.providers = nil
	m.agent.traces = nil
	m.agent.models = nil
	m.agent.usage = nil
	m.agent.about = nil
	m.agent.extensions = &extensionsView{tab: extTabMCP}
	return m.loadExtensionsCmd()
}

func (m *Model) closeExtensionsView() {
	m.agent.extensions = nil
}

func (m *Model) extensionsManager() (ports.ExtensionsManager, bool) {
	mgr, ok := m.daemon.(ports.ExtensionsManager)
	return mgr, ok
}

func (m *Model) addMcpCmd(p ports.McpAddParams) tea.Cmd {
	mgr, ok := m.extensionsManager()
	if !ok {
		return func() tea.Msg {
			return extOpDoneMsg{err: fmt.Errorf("MCP management is not supported by this daemon")}
		}
	}
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		err := mgr.AddMcpServer(ctx, p)
		return extOpDoneMsg{
			note:          "added MCP " + oneLine(p.Name) + " (untrusted — press t or ctrl+w to review tools)",
			reloadServers: true,
			err:           err,
		}
	}
}

func (m *Model) removeMcpCmd(name string) tea.Cmd {
	mgr, ok := m.extensionsManager()
	if !ok {
		return func() tea.Msg {
			return extOpDoneMsg{err: fmt.Errorf("MCP management is not supported by this daemon")}
		}
	}
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		err := mgr.RemoveMcpServer(ctx, name)
		return extOpDoneMsg{
			note:          "removed MCP " + oneLine(name),
			reloadServers: true,
			err:           err,
		}
	}
}

func (m *Model) inspectSkillCmd(rawPath string) tea.Cmd {
	mgr, ok := m.extensionsManager()
	if !ok {
		return func() tea.Msg {
			return skillInspectedMsg{path: rawPath, err: fmt.Errorf("skill management is not supported by this daemon")}
		}
	}
	path := expandUserPath(rawPath)
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		man, err := mgr.InspectSkill(ctx, path)
		return skillInspectedMsg{path: path, manifest: man, err: err}
	}
}

func (m *Model) installSkillCmd(path, sha256 string, replace bool) tea.Cmd {
	mgr, ok := m.extensionsManager()
	if !ok {
		return func() tea.Msg {
			return extOpDoneMsg{err: fmt.Errorf("skill management is not supported by this daemon")}
		}
	}
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		err := mgr.InstallSkill(ctx, path, sha256, replace)
		return extOpDoneMsg{
			note:         "installed skill from " + oneLine(path),
			reloadSkills: true,
			err:          err,
		}
	}
}

func (m *Model) toggleSkillEnabledCmd(name string, enabled bool) tea.Cmd {
	mgr, ok := m.extensionsManager()
	if !ok {
		return func() tea.Msg {
			return extOpDoneMsg{err: fmt.Errorf("skill management is not supported by this daemon")}
		}
	}
	verb := "disabled"
	if enabled {
		verb = "enabled"
	}
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		err := mgr.SetSkillEnabled(ctx, name, enabled)
		return extOpDoneMsg{
			note:         verb + " skill " + oneLine(name),
			reloadSkills: true,
			err:          err,
		}
	}
}

func (m *Model) removeSkillCmd(name string) tea.Cmd {
	mgr, ok := m.extensionsManager()
	if !ok {
		return func() tea.Msg {
			return extOpDoneMsg{err: fmt.Errorf("skill management is not supported by this daemon")}
		}
	}
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		err := mgr.RemoveSkill(ctx, name)
		return extOpDoneMsg{
			note:         "removed skill " + oneLine(name),
			reloadSkills: true,
			err:          err,
		}
	}
}

func (m *Model) skillInspected(msg skillInspectedMsg) {
	ev := m.agent.extensions
	if ev == nil {
		return
	}
	ev.busy = false
	if msg.err != nil {
		ev.subMode = extModeList
		ev.note = "inspect failed: " + oneLine(msg.err.Error())
		return
	}
	man := msg.manifest
	ev.pendingSkill = msg.path
	ev.inspectedSkill = &man
	ev.subMode = extModeConfirmInstallSkill
	ev.note = ""
}

func (m *Model) extOpDone(msg extOpDoneMsg) tea.Cmd {
	ev := m.agent.extensions
	if ev != nil {
		ev.busy = false
		ev.subMode = extModeList
		ev.input = nil
		ev.mcpName = ""
		ev.pendingTarget = ""
		ev.pendingSkill = ""
		ev.inspectedSkill = nil
		if msg.err != nil {
			ev.note = "error: " + oneLine(msg.err.Error())
		} else {
			ev.note = msg.note
			m.status = msg.note
		}
	}
	var cmds []tea.Cmd
	if msg.reloadServers {
		cmds = append(cmds, m.loadServersCmd())
	}
	if msg.reloadSkills {
		cmds = append(cmds, m.loadSkillsCmd())
	}
	return tea.Batch(cmds...)
}

func (m *Model) pasteExtensions(text string) {
	ev := m.agent.extensions
	if ev == nil {
		return
	}
	switch ev.subMode {
	case extModeAddMcpName, extModeAddMcpTarget, extModeAddSkillPath:
		clean := strings.ReplaceAll(sanitize(text), "\n", " ")
		ev.input = append(ev.input, []rune(clean)...)
	}
}

func (m *Model) handleExtensionsKey(msg tea.KeyPressMsg) tea.Cmd {
	ev := m.agent.extensions
	if ev == nil {
		return nil
	}
	key := msg.String()

	switch ev.subMode {
	case extModeAddMcpName, extModeAddMcpTarget, extModeAddSkillPath:
		return m.handleExtensionsFormKey(msg)
	case extModeConfirmRemoveMcp:
		switch key {
		case "y", "Y":
			name := ev.pendingTarget
			ev.busy = true
			ev.subMode = extModeList
			return m.removeMcpCmd(name)
		default:
			ev.subMode = extModeList
			ev.pendingTarget = ""
			ev.note = "cancelled"
			return nil
		}
	case extModeConfirmRemoveSkill:
		switch key {
		case "y", "Y":
			name := ev.pendingTarget
			ev.busy = true
			ev.subMode = extModeList
			return m.removeSkillCmd(name)
		default:
			ev.subMode = extModeList
			ev.pendingTarget = ""
			ev.note = "cancelled"
			return nil
		}
	case extModeConfirmInstallSkill:
		switch key {
		case "y", "Y", keyEnter:
			if ev.inspectedSkill == nil {
				ev.subMode = extModeList
				return nil
			}
			ev.busy = true
			return m.installSkillCmd(ev.pendingSkill, ev.inspectedSkill.SHA256, false)
		case "R":
			if ev.inspectedSkill == nil {
				ev.subMode = extModeList
				return nil
			}
			ev.busy = true
			return m.installSkillCmd(ev.pendingSkill, ev.inspectedSkill.SHA256, true)
		case keyEsc, "n", "N":
			ev.subMode = extModeList
			ev.inspectedSkill = nil
			ev.pendingSkill = ""
			ev.note = "install cancelled"
			return nil
		}
		return nil
	}

	// List mode navigation and actions.
	switch key {
	case keyEsc, keyAltE:
		m.closeExtensionsView()
		return nil
	case keyLeft, "h", keyRight, "l", keyTab:
		if ev.tab == extTabMCP {
			ev.tab = extTabSkills
		} else {
			ev.tab = extTabMCP
		}
		ev.selected = 0
		ev.note = ""
		return nil
	case keyUp, "k":
		if ev.selected > 0 {
			ev.selected--
		}
		return nil
	case keyDown, "j":
		count := m.extensionsItemCount()
		if ev.selected+1 < count {
			ev.selected++
		}
		return nil
	case "r":
		ev.note = "refreshing…"
		return m.loadExtensionsCmd()
	case "a":
		ev.note = ""
		ev.input = nil
		if ev.tab == extTabMCP {
			ev.mcpName = ""
			ev.subMode = extModeAddMcpName
		} else {
			ev.subMode = extModeAddSkillPath
		}
		return nil
	case "d":
		if ev.tab == extTabMCP {
			if ev.selected >= 0 && ev.selected < len(m.agent.servers) {
				ev.pendingTarget = m.agent.servers[ev.selected].Name
				ev.subMode = extModeConfirmRemoveMcp
				ev.note = ""
			}
		} else {
			if ev.selected >= 0 && ev.selected < len(m.agent.skills) {
				sk := m.agent.skills[ev.selected]
				if sk.Origin == "builtin" {
					ev.note = oneLine(sk.Name) + " is built-in (press space to disable)"
					return nil
				}
				ev.pendingTarget = sk.Name
				ev.subMode = extModeConfirmRemoveSkill
				ev.note = ""
			}
		}
		return nil
	case "t":
		if ev.tab == extTabMCP && ev.selected >= 0 && ev.selected < len(m.agent.servers) {
			srv := m.agent.servers[ev.selected]
			if len(srv.Held) == 0 {
				ev.note = oneLine(srv.Name) + " has no held tools to review"
				return nil
			}
			m.closeExtensionsView()
			m.agent.trust = &trustView{server: srv.Name, armed: true}
			return m.loadMcpToolsCmd(srv.Name)
		}
		return nil
	case keySpace, keyEnter:
		if ev.tab == extTabSkills && ev.selected >= 0 && ev.selected < len(m.agent.skills) {
			sk := m.agent.skills[ev.selected]
			ev.busy = true
			return m.toggleSkillEnabledCmd(sk.Name, !sk.Enabled)
		}
		return nil
	}
	return nil
}

func (m *Model) handleExtensionsFormKey(msg tea.KeyPressMsg) tea.Cmd {
	ev := m.agent.extensions
	switch msg.String() {
	case keyEsc:
		ev.subMode = extModeList
		ev.input = nil
		ev.mcpName = ""
		ev.note = ""
		return nil
	case keyBackspace:
		if len(ev.input) > 0 {
			ev.input = ev.input[:len(ev.input)-1]
		}
		return nil
	case keySpace:
		ev.input = append(ev.input, ' ')
		return nil
	case keyEnter:
		val := strings.TrimSpace(string(ev.input))
		if val == "" {
			ev.note = "value cannot be empty"
			return nil
		}
		ev.input = nil
		ev.note = ""
		switch ev.subMode {
		case extModeAddMcpName:
			ev.mcpName = val
			ev.subMode = extModeAddMcpTarget
			return nil
		case extModeAddMcpTarget:
			params := parseMcpTarget(ev.mcpName, val)
			if params.Transport == mcpTransportStdio && params.Command == "" {
				ev.note = "command is required"
				return nil
			}
			ev.busy = true
			return m.addMcpCmd(params)
		case extModeAddSkillPath:
			ev.busy = true
			return m.inspectSkillCmd(val)
		}
	}
	if text := tea.Key(msg).Text; text != "" {
		ev.input = append(ev.input, []rune(text)...)
	}
	return nil
}

func (m *Model) extensionsItemCount() int {
	if m.agent.extensions != nil && m.agent.extensions.tab == extTabSkills {
		return len(m.agent.skills)
	}
	return len(m.agent.servers)
}

func (m *Model) renderExtensionsLines(width, room int) []string {
	ev := m.agent.extensions
	if ev == nil || room <= 0 {
		return nil
	}
	// Clamp selection when lists shrink after removal.
	if count := m.extensionsItemCount(); ev.selected >= count && count > 0 {
		ev.selected = count - 1
	} else if count == 0 {
		ev.selected = 0
	}

	var rows []string
	add := func(s string) { rows = append(rows, wrap(s, width)...) }

	rows = append(rows, strings.Repeat("─", width))
	mcpLabel := fmt.Sprintf("MCPs (%d)", len(m.agent.servers))
	skLabel := fmt.Sprintf("Skills (%d)", len(m.agent.skills))
	if ev.tab == extTabMCP {
		add("Extensions (alt+e)  [" + mcpLabel + "]  " + skLabel)
	} else {
		add("Extensions (alt+e)  " + mcpLabel + "  [" + skLabel + "]")
	}

	switch ev.subMode {
	case extModeAddMcpName:
		add("Add MCP server — Step 1/2: Server name (e.g. files)")
		add("name> " + string(ev.input) + "█")
		add("enter next · esc cancel")
	case extModeAddMcpTarget:
		add("Add MCP '" + oneLine(ev.mcpName) + "' — Step 2/2: Command+args OR https:// URL")
		add("e.g. npx -y @modelcontextprotocol/server-filesystem /tmp")
		add("cmd/url> " + string(ev.input) + "█")
		add("enter install · esc cancel")
	case extModeConfirmRemoveMcp:
		add("Delete MCP server '" + oneLine(ev.pendingTarget) + "'?")
		add("y confirm delete · any other key cancel")
	case extModeAddSkillPath:
		add("Install Skill — Enter local directory or SKILL.md path")
		add("path> " + string(ev.input) + "█")
		add("enter inspect manifest · esc cancel")
	case extModeConfirmInstallSkill:
		if man := ev.inspectedSkill; man != nil {
			ver := ""
			if man.Version != "" {
				ver = " v" + oneLine(man.Version)
			}
			add("Inspect Skill: " + oneLine(man.Name) + ver)
			if man.Description != "" {
				add("  " + oneLine(man.Description))
			}
			add(fmt.Sprintf("  files: %d (%d bytes)", len(man.Files), man.SizeBytes))
			add("  digest: " + oneLine(man.SHA256))
			add("y/enter install · R replace existing · esc cancel")
		}
	case extModeConfirmRemoveSkill:
		add("Delete skill '" + oneLine(ev.pendingTarget) + "'?")
		add("y confirm delete · any other key cancel")
	default:
		if ev.tab == extTabMCP {
			add("←/→ tab · ↑/↓ select · a add · t trust · d delete · r refresh · esc close")
		} else {
			add("←/→ tab · ↑/↓ select · a install · space on/off · d delete · r refresh · esc close")
		}
		if ev.busy {
			add("working…")
		}
		if ev.note != "" {
			add("note: " + oneLine(ev.note))
		}
		rows = append(rows, "")

		if ev.tab == extTabMCP {
			if len(m.agent.servers) == 0 {
				add("No MCP servers configured. Press 'a' to add one.")
			} else {
				for i, s := range m.agent.servers {
					cursor := "  "
					if i == ev.selected {
						cursor = "> "
					}
					meta := oneLine(s.State)
					if s.Transport != "" {
						meta = oneLine(s.Transport) + " · " + meta
					}
					if len(s.Tools) > 0 {
						meta += fmt.Sprintf(" · %d tools", len(s.Tools))
					}
					if len(s.Held) > 0 {
						meta += fmt.Sprintf(" · %d held (t)", len(s.Held))
					}
					add(cursor + oneLine(s.Name) + "  " + meta)
					if s.LastError != "" && i == ev.selected {
						add("    err: " + oneLine(s.LastError))
					}
				}
			}
		} else {
			if len(m.agent.skills) == 0 {
				add("No skills installed. Press 'a' to install from a local path.")
			} else {
				for i, sk := range m.agent.skills {
					cursor := "  "
					if i == ev.selected {
						cursor = "> "
					}
					badge := "[off]"
					if sk.Enabled {
						badge = "[on] "
					}
					line := cursor + badge + " " + oneLine(sk.Name)
					if sk.Origin == "builtin" {
						line += " [builtin]"
					}
					if sk.Version != "" {
						line += " v" + oneLine(sk.Version)
					}
					add(line)
					if sk.Description != "" && i == ev.selected {
						add("    " + oneLine(sk.Description))
					}
				}
			}
		}
	}

	if ev.note != "" && ev.subMode != extModeList {
		add("note: " + oneLine(ev.note))
	}
	if len(rows) > room {
		rows = rows[:room]
	}
	return rows
}

// parseMcpTarget turns the user's target line into stdio (command + args) or streamable-http.
func parseMcpTarget(name, target string) ports.McpAddParams {
	t := strings.TrimSpace(target)
	if strings.HasPrefix(t, "http://") || strings.HasPrefix(t, "https://") {
		return ports.McpAddParams{Name: name, Transport: "streamable-http", URL: t}
	}
	parts := splitShellArgs(t)
	if len(parts) == 0 {
		return ports.McpAddParams{Name: name, Transport: mcpTransportStdio}
	}
	return ports.McpAddParams{
		Name:      name,
		Transport: mcpTransportStdio,
		Command:   parts[0],
		Args:      parts[1:],
	}
}

// splitShellArgs splits a command line honoring single and double quotes.
func splitShellArgs(s string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	inToken := false
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
			inToken = true
		case r == ' ' || r == '\t':
			if inToken {
				out = append(out, cur.String())
				cur.Reset()
				inToken = false
			}
		default:
			cur.WriteRune(r)
			inToken = true
		}
	}
	if inToken {
		out = append(out, cur.String())
	}
	return out
}

func expandUserPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}
