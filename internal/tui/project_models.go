package tui

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

const (
	projActionInit = "init"
	projClassPlan  = "plan"
	projClassCode  = "code"
	projClassFast  = "fast"
	projClassEmbed = "embed"
)

type projectModelsLoadedMsg struct {
	view     ports.ProjectModelsView
	err      error
	announce bool
	action   string
}

func (m *Model) loadProjectModelsCmd(announce bool) tea.Cmd {
	cli, ok := m.daemon.(ports.ProjectModelsClient)
	if !ok {
		if announce {
			return func() tea.Msg {
				return projectModelsLoadedMsg{
					err:      fmt.Errorf("project model overrides are not supported by this daemon"),
					announce: true,
				}
			}
		}
		return nil
	}
	cwd := m.activeProjectDir()
	if cwd == "" {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		view, err := cli.ProjectModelsGet(ctx, cwd)
		return projectModelsLoadedMsg{view: view, err: err, announce: announce, action: "show"}
	}
}

func (m *Model) updateProjectModelsCmd(req ports.ProjectModelsUpdate, action string) tea.Cmd {
	cli, ok := m.daemon.(ports.ProjectModelsClient)
	if !ok {
		return func() tea.Msg {
			return projectModelsLoadedMsg{
				err:      fmt.Errorf("project model overrides are not supported by this daemon"),
				announce: true,
				action:   action,
			}
		}
	}
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		view, err := cli.ProjectModelsUpdate(ctx, req)
		return projectModelsLoadedMsg{view: view, err: err, announce: true, action: action}
	}
}

func (m *Model) projectModelsLoaded(msg projectModelsLoadedMsg) {
	if msg.err != nil {
		if msg.announce {
			m.agent.entries = append(m.agent.entries, entry{
				kind: entryNote,
				text: "project models: " + oneLine(msg.err.Error()),
			})
			m.agent.scrollOffset = 0
			m.status = "project models error: " + oneLine(msg.err.Error())
		}
		return
	}
	view := msg.view
	m.projectModels = &view
	if view.HasOverride && view.EffectiveModel != "" && (!m.modelUserSelected || msg.action == projActionInit) {
		m.selectedModel = view.EffectiveModel
	}
	if !msg.announce {
		return
	}
	m.agent.entries = append(m.agent.entries, entry{
		kind: entryNote,
		text: formatProjectModelsSummary(view, msg.action),
	})
	m.agent.scrollOffset = 0
	if view.HasOverride {
		m.status = "project models: " + filepath.Base(view.SourcePath) + " active"
	} else {
		m.status = "project models: inheriting global ~/.config/umbral/models.toml"
	}
}

// handleProjectSlash serves `/project [show|init|reset]` directly in AGENT chat (DD-047, REQ-CFG-008).
func (m *Model) handleProjectSlash(arg string) tea.Cmd {
	cwd := m.activeProjectDir()
	if cwd == "" {
		m.status = "project models: no active working directory"
		return nil
	}
	fields := strings.Fields(strings.TrimSpace(arg))
	if len(fields) == 0 || strings.EqualFold(fields[0], "show") {
		m.status = "loading project model overrides…"
		return m.loadProjectModelsCmd(true)
	}
	sub := strings.ToLower(fields[0])
	rest := fields[1:]
	scope := "local"
	var positional []string
	for _, tok := range rest {
		if tok == "--shared" || tok == "--project" {
			scope = scopeProject
			continue
		}
		positional = append(positional, tok)
	}
	switch sub {
	case projActionInit, "set":
		model := m.selectedModel
		if len(positional) > 0 {
			model = strings.TrimSpace(positional[0])
		}
		if model == "" {
			m.status = "usage: /project init [--shared] <provider/model>"
			return nil
		}
		req := ports.ProjectModelsUpdate{
			CWD:          cwd,
			Scope:        scope,
			DefaultModel: &model,
			Classes: map[string][]string{
				projClassPlan: {model},
				projClassCode: {model},
			},
		}
		m.status = "saving project model override…"
		return m.updateProjectModelsCmd(req, projActionInit)
	case "reset":
		req := ports.ProjectModelsUpdate{
			CWD:   cwd,
			Scope: scope,
			Reset: true,
		}
		m.status = "resetting project model override…"
		return m.updateProjectModelsCmd(req, "reset")
	default:
		m.status = "usage: /project [show | init [--shared] [provider/model] | reset [--shared]]"
		return nil
	}
}

func formatProjectModelsSummary(v ports.ProjectModelsView, action string) string {
	var lines []string
	header := "project model routing"
	switch action {
	case projActionInit:
		header = "saved project model routing"
	case "reset":
		header = "reset project model routing"
	}
	lines = append(lines, header+" ("+oneLine(v.Root)+"):")
	if !v.HasOverride {
		lines = append(lines, "  override: none (inheriting global ~/.config/umbral/models.toml)")
		lines = append(lines, "  tip: run /project init [provider/model] or edit .umbral/models.local.toml")
		return strings.Join(lines, "\n")
	}
	lines = append(lines, "  source: "+oneLine(v.SourcePath))
	if v.EffectiveModel != "" {
		lines = append(lines, "  effective_model: "+oneLine(v.EffectiveModel))
	}
	if v.Policy != "" {
		lines = append(lines, "  policy: "+oneLine(v.Policy))
	}
	if v.Offline != nil {
		lines = append(lines, fmt.Sprintf("  offline: %t", *v.Offline))
	}
	if v.DefaultProfile != "" || v.DefaultSubagentProfile != "" {
		var parts []string
		if v.DefaultProfile != "" {
			parts = append(parts, "primary="+oneLine(v.DefaultProfile))
		}
		if v.DefaultSubagentProfile != "" {
			parts = append(parts, "subagent="+oneLine(v.DefaultSubagentProfile))
		}
		lines = append(lines, "  profiles: "+strings.Join(parts, " "))
	}
	for _, cls := range []string{projClassPlan, projClassCode, projClassFast, projClassEmbed} {
		if items := v.Classes[cls]; len(items) > 0 {
			lines = append(lines, "  classes."+cls+": "+oneLine(strings.Join(items, ", ")))
		}
	}
	if len(v.Roles) > 0 {
		provs := make([]string, 0, len(v.Roles))
		for p := range v.Roles {
			provs = append(provs, p)
		}
		sort.Strings(provs)
		for _, p := range provs {
			rm := v.Roles[p]
			var parts []string
			for _, role := range []string{projClassPlan, projClassCode, projClassFast} {
				if m := strings.TrimSpace(rm[role]); m != "" {
					parts = append(parts, role+"="+m)
				}
			}
			if len(parts) > 0 {
				lines = append(lines, "  roles."+oneLine(p)+": "+oneLine(strings.Join(parts, " ")))
			}
		}
	}
	return strings.Join(lines, "\n")
}
