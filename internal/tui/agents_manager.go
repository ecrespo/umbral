package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

const (
	keyAltG       = "alt+g"
	keyShiftTab   = "shift+tab"
	keyCtrlS      = "ctrl+s"
	stateEnabled  = "enabled"
	stateDisabled = "disabled"
	scopeBuiltin  = "builtin"
	scopeUser     = "user"
	scopeProject  = "project"
	modeSubagent  = "subagent"
	modePrimary   = "primary"
	isoInherit    = "inherit"
	isoWorktree   = "worktree"
	runtimeACP    = "acp"
	runtimeNative = "native"
)

type agentFormField int

const (
	afName agentFormField = iota
	afDescription
	afMode
	afModel
	afFallbacks
	afIsolation
	afPrompt
	afFieldCount
)

type agentsManagerView struct {
	loading  bool
	err      error
	notice   string
	profiles []ports.AgentProfile
	selected int

	// Creating / importing sub-modes
	creating    bool
	formFocus   agentFormField
	formFields  [afFieldCount][]rune
	formScope   string
	formLocal   bool
	importing   bool
	importInput []rune
}

type (
	agentProfilesLoadedMsg struct {
		profiles []ports.AgentProfile
		err      error
	}
	agentProfileActionMsg struct {
		notice string
		err    error
		reload bool
	}
)

// AgentsManagerOpen reports whether the `/agents` (`Alt+G`) overlay is open (REQ-TUI-013).
func (m *Model) AgentsManagerOpen() bool { return m.agent.agentsMgr != nil }

func (m *Model) closeAllAgentOverlays() {
	m.agent.trust = nil
	m.agent.providers = nil
	m.agent.traces = nil
	m.agent.models = nil
	m.agent.extensions = nil
	m.agent.usage = nil
	m.agent.contextPicker = nil
	m.agent.about = nil
	m.agent.palette = nil
	m.agent.activity = nil
	m.agent.contextUsage = nil
	m.agent.sshTarget = nil
	m.agent.agentsMgr = nil
	m.agent.hooksMgr = nil
	m.agent.indexView = nil
	m.agent.onboarding = nil
	m.agent.settingsView = nil
}

func (m *Model) openAgentsManagerView() tea.Cmd {
	m.closeAllAgentOverlays()
	m.agent.agentsMgr = &agentsManagerView{loading: true}
	return m.loadAgentProfilesCmd()
}

func (m *Model) activeRepoRoot() string {
	if p := m.focusedPane(); p != nil && p.cwd != "" {
		return p.cwd
	}
	return ""
}

func (m *Model) loadAgentProfilesCmd() tea.Cmd {
	cli, ok := m.daemon.(ports.AgentProfileClient)
	if !ok {
		return func() tea.Msg {
			return agentProfilesLoadedMsg{err: errors.New("daemon client does not support agent.profile.*")}
		}
	}
	repo := m.activeRepoRoot()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		list, err := cli.ListAgentProfiles(ctx, repo, true)
		return agentProfilesLoadedMsg{profiles: list, err: err}
	}
}

func (m *Model) agentProfilesLoaded(msg agentProfilesLoadedMsg) {
	if msg.err == nil {
		m.agent.profilesCache = msg.profiles
	}
	v := m.agent.agentsMgr
	if v == nil {
		return
	}
	v.loading = false
	v.err = msg.err
	v.profiles = msg.profiles
	if v.selected >= len(v.profiles) && len(v.profiles) > 0 {
		v.selected = len(v.profiles) - 1
	}
}

func (m *Model) agentProfileActionDone(msg agentProfileActionMsg) tea.Cmd {
	v := m.agent.agentsMgr
	if v != nil {
		v.loading = false
		if msg.err != nil {
			v.err = msg.err
			v.notice = ""
		} else {
			v.err = nil
			v.notice = msg.notice
			v.creating = false
			v.importing = false
		}
	}
	if msg.err != nil {
		m.status = msg.err.Error()
		return nil
	}
	if msg.notice != "" {
		m.status = msg.notice
	}
	if msg.reload {
		return m.loadAgentProfilesCmd()
	}
	return nil
}

func (m *Model) handleAgentsManagerKey(msg tea.KeyPressMsg) tea.Cmd {
	v := m.agent.agentsMgr
	if v == nil {
		return nil
	}
	if v.creating {
		return m.handleAgentCreateFormKey(msg)
	}
	if v.importing {
		return m.handleAgentImportKey(msg)
	}
	switch msg.String() {
	case keyEsc, "q", keyAltG:
		m.agent.agentsMgr = nil
		return nil
	case keyUp, "k":
		if v.selected > 0 {
			v.selected--
		}
		return nil
	case keyDown, "j":
		if v.selected+1 < len(v.profiles) {
			v.selected++
		}
		return nil
	case "r":
		v.loading = true
		v.err = nil
		return m.loadAgentProfilesCmd()
	case keyEnter:
		if v.selected >= 0 && v.selected < len(v.profiles) {
			prof := v.profiles[v.selected]
			m.agent.agentsMgr = nil
			return m.switchActiveAgentProfile(prof.Name)
		}
		return nil
	case "n":
		v.creating = true
		v.formFocus = afName
		v.formScope = scopeUser
		v.formLocal = false
		v.formFields = [afFieldCount][]rune{}
		v.formFields[afMode] = []rune(modeSubagent)
		v.formFields[afIsolation] = []rune(isoInherit)
		v.err = nil
		return nil
	case "i":
		v.importing = true
		v.importInput = []rune(".claude/agents")
		v.err = nil
		return nil
	case "e":
		if v.selected >= 0 && v.selected < len(v.profiles) {
			prof := v.profiles[v.selected]
			cli, ok := m.daemon.(ports.AgentProfileClient)
			if !ok {
				return nil
			}
			next := !prof.Enabled
			return func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				_, err := cli.SetAgentProfileEnabled(ctx, prof.ID, next)
				state := stateEnabled
				if !next {
					state = stateDisabled
				}
				return agentProfileActionMsg{notice: fmt.Sprintf("agent %s %s", prof.Name, state), err: err, reload: err == nil}
			}
		}
		return nil
	case "c":
		if v.selected >= 0 && v.selected < len(v.profiles) {
			return m.materializeAgentProfileCmd(v.profiles[v.selected], scopeUser)
		}
		return nil
	case "p":
		if v.selected >= 0 && v.selected < len(v.profiles) {
			return m.materializeAgentProfileCmd(v.profiles[v.selected], scopeProject)
		}
		return nil
	case "s":
		if v.selected >= 0 && v.selected < len(v.profiles) {
			return m.setDefaultAgentProfileCmd(v.profiles[v.selected])
		}
		return nil
	case "d":
		if v.selected >= 0 && v.selected < len(v.profiles) {
			prof := v.profiles[v.selected]
			if prof.Scope == scopeBuiltin {
				v.err = errors.New("built-in profiles cannot be deleted; press [e] to disable or override in user/project scope")
				return nil
			}
			cli, ok := m.daemon.(ports.AgentProfileClient)
			if !ok {
				return nil
			}
			return func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				_, err := cli.DeleteAgentProfile(ctx, prof.ID)
				return agentProfileActionMsg{notice: fmt.Sprintf("deleted agent %s", prof.Name), err: err, reload: err == nil}
			}
		}
		return nil
	}
	return nil
}

func (m *Model) handleAgentCreateFormKey(msg tea.KeyPressMsg) tea.Cmd {
	v := m.agent.agentsMgr
	switch msg.String() {
	case keyEsc:
		v.creating = false
		return nil
	case keyTab, keyDown:
		v.formFocus = (v.formFocus + 1) % afFieldCount
		return nil
	case keyShiftTab, keyUp:
		v.formFocus = (v.formFocus + afFieldCount - 1) % afFieldCount
		return nil
	case keyCtrlS:
		if v.formScope == scopeUser {
			v.formScope = scopeProject
		} else {
			v.formScope = scopeUser
		}
		return nil
	case "ctrl+l":
		v.formLocal = !v.formLocal
		return nil
	case keyEnter:
		if v.formFocus < afFieldCount-1 {
			v.formFocus++
			return nil
		}
		return m.submitCreateAgentProfile()
	case keyBackspace:
		cur := v.formFields[v.formFocus]
		if len(cur) > 0 {
			v.formFields[v.formFocus] = cur[:len(cur)-1]
		}
		return nil
	default:
		if msg.Text != "" {
			v.formFields[v.formFocus] = append(v.formFields[v.formFocus], []rune(msg.Text)...)
		}
		return nil
	}
}

func (m *Model) submitCreateAgentProfile() tea.Cmd {
	v := m.agent.agentsMgr
	cli, ok := m.daemon.(ports.AgentProfileClient)
	if !ok {
		return nil
	}
	name := strings.TrimSpace(string(v.formFields[afName]))
	desc := strings.TrimSpace(string(v.formFields[afDescription]))
	if name == "" || desc == "" {
		v.err = errors.New("name and description are required")
		return nil
	}
	mode := strings.TrimSpace(string(v.formFields[afMode]))
	if mode == "" {
		mode = modeSubagent
	}
	iso := strings.TrimSpace(string(v.formFields[afIsolation]))
	if iso == "" {
		iso = isoInherit
	}
	var fallbacks []string
	for _, s := range strings.Split(string(v.formFields[afFallbacks]), ",") {
		if t := strings.TrimSpace(s); t != "" {
			fallbacks = append(fallbacks, t)
		}
	}
	req := ports.AgentProfileCreate{
		Scope:          v.formScope,
		RepoRoot:       m.activeRepoRoot(),
		Name:           name,
		Mode:           mode,
		Runtime:        runtimeNative,
		Description:    desc,
		Model:          strings.TrimSpace(string(v.formFields[afModel])),
		FallbackModels: fallbacks,
		LocalOnly:      v.formLocal,
		Isolation:      iso,
		SystemPrompt:   strings.TrimSpace(string(v.formFields[afPrompt])),
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		created, err := cli.CreateAgentProfile(ctx, req)
		return agentProfileActionMsg{notice: fmt.Sprintf("created agent %s", created.Name), err: err, reload: err == nil}
	}
}

func (m *Model) handleAgentImportKey(msg tea.KeyPressMsg) tea.Cmd {
	v := m.agent.agentsMgr
	switch msg.String() {
	case keyEsc:
		v.importing = false
		return nil
	case keyBackspace:
		if len(v.importInput) > 0 {
			v.importInput = v.importInput[:len(v.importInput)-1]
		}
		return nil
	case keyEnter:
		src := strings.TrimSpace(string(v.importInput))
		if src == "" {
			v.err = errors.New("source path is required")
			return nil
		}
		cli, ok := m.daemon.(ports.AgentProfileClient)
		if !ok {
			return nil
		}
		repo := m.activeRepoRoot()
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			res, err := cli.ImportAgentProfiles(ctx, src, scopeUser, repo)
			return agentProfileActionMsg{
				notice: fmt.Sprintf("imported %d profile(s)", len(res.Imported)),
				err:    err,
				reload: err == nil,
			}
		}
	default:
		if msg.Text != "" {
			v.importInput = append(v.importInput, []rune(msg.Text)...)
		}
		return nil
	}
}

// switchActiveAgentProfile switches the active primary agent profile (`/agent <name>` or `Tab` cycle).
func (m *Model) switchActiveAgentProfile(name string) tea.Cmd {
	name = strings.TrimSpace(name)
	m.agent.activeProfile = name
	if name == "" {
		m.status = "active agent profile reset to default"
	} else {
		m.status = "active agent profile: @" + name
	}
	if m.agent.threadID != "" {
		if cli, ok := m.daemon.(ports.AgentProfileClient); ok {
			thrID := m.agent.threadID
			return func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				if err := cli.SetThreadAgentProfile(ctx, thrID, name); err != nil {
					return errorMsg{err: err}
				}
				return nil
			}
		}
	}
	return nil
}

// cyclePrimaryAgentProfile cycles primary/orchestrator/all profiles when Tab is pressed on an empty prompt (REQ-TUI-013).
func (m *Model) cyclePrimaryAgentProfile() tea.Cmd {
	var candidates []string
	for _, p := range m.agent.profilesCache {
		if !p.Enabled {
			continue
		}
		if p.Mode == modePrimary || p.Mode == "orchestrator" || p.Mode == "all" {
			candidates = append(candidates, p.Name)
		}
	}
	if len(candidates) == 0 {
		candidates = []string{"orchestrator", "coder"}
	}
	next := candidates[0]
	for i, c := range candidates {
		if c == m.agent.activeProfile {
			if i+1 < len(candidates) {
				next = candidates[i+1]
			} else {
				next = ""
			}
			break
		}
	}
	return m.switchActiveAgentProfile(next)
}

// expandAgentMention rewrites `@agent:<name> <task>` into an explicit delegation directive (REQ-TUI-013, REQ-AGP-004).
func expandAgentMention(text string) string {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "@agent:") {
		return text
	}
	rest := strings.TrimPrefix(trimmed, "@agent:")
	parts := strings.SplitN(rest, " ", 2)
	name := strings.TrimSpace(parts[0])
	if name == "" {
		return text
	}
	task := ""
	if len(parts) == 2 {
		task = strings.TrimSpace(parts[1])
	}
	if task == "" {
		return fmt.Sprintf("Delegate to named subagent profile `%s` via `delegate_subagent(agent=%q)`.", name, name)
	}
	return fmt.Sprintf("Delegate to named subagent profile `%s` via `delegate_subagent(agent=%q)`: %s", name, name, task)
}

func (m *Model) renderAgentsManagerLines(width, height int) []string {
	v := m.agent.agentsMgr
	if v == nil {
		return nil
	}
	lines := []string{
		fmt.Sprintf("└ Agent & Subagent Profiles  (active: %s)", nonEmptyOr(m.agent.activeProfile, "default")),
		"",
	}
	if v.loading {
		lines = append(lines, "  Loading agent profiles…", "", "  [Esc] Close")
		return fitLines(lines, height)
	}
	if v.err != nil {
		lines = append(lines, "  Error: "+oneLine(v.err.Error()))
	}
	if v.notice != "" {
		lines = append(lines, "  "+oneLine(v.notice))
	}
	if v.creating {
		labels := [afFieldCount]string{"Name", "Description", "Mode (primary|subagent|orchestrator|all)", "Model (provider/model)", "Fallbacks (csv)", "Isolation (inherit|worktree)", "System prompt"}
		lines = append(lines, fmt.Sprintf("  Create Agent Profile  [scope=%s Ctrl+S]  [local_only=%t Ctrl+L]", v.formScope, v.formLocal), "")
		for i := range afFieldCount {
			prefix := "  "
			if i == v.formFocus {
				prefix = "> "
			}
			lines = append(lines, fmt.Sprintf("%s%-40s %s", prefix, labels[i]+":", oneLine(string(v.formFields[i]))))
		}
		lines = append(lines, "", "  [Tab/↑/↓] Next field   [Enter] Advance/Submit   [Esc] Cancel")
		return fitLines(lines, height)
	}
	if v.importing {
		lines = append(lines, "  Import foreign agents (.claude/agents, .gemini/agents, .opencode/agents)", "")
		lines = append(lines, "  > Path: "+oneLine(string(v.importInput)))
		lines = append(lines, "", "  [Enter] Import read-only   [Esc] Cancel")
		return fitLines(lines, height)
	}
	if len(v.profiles) == 0 {
		lines = append(lines, "  No agent profiles found.")
	} else {
		for i, p := range v.profiles {
			cursor := "  "
			if i == v.selected {
				cursor = "▸ "
			}
			model := p.Model
			if p.Runtime == runtimeACP && p.ACPAgent != "" {
				model = "acp:" + p.ACPAgent
			} else if model == "" {
				model = "class:" + p.ModelClass
			}
			flags := ""
			if p.LocalOnly {
				flags += " [local]"
			}
			if p.Isolation == isoWorktree {
				flags += " [worktree]"
			}
			if !p.Enabled {
				flags += " [off]"
			}
			lines = append(lines, truncateRunes(fmt.Sprintf("%s%-18s %-8s %-12s %s%s",
				cursor, oneLine(p.Name), oneLine(p.Scope), oneLine(p.Mode), oneLine(model), flags), width))
		}
		if v.selected >= 0 && v.selected < len(v.profiles) {
			p := v.profiles[v.selected]
			lines = append(lines, "", "  ── Selected: "+oneLine(p.Name)+" ──")
			lines = append(lines, "  Description: "+oneLine(p.Description))
			if p.FilePath != "" {
				lines = append(lines, "  File:        "+oneLine(p.FilePath))
			}
			if len(p.FallbackModels) > 0 {
				lines = append(lines, "  Fallbacks:   "+oneLine(strings.Join(p.FallbackModels, " → ")))
			}
			if len(p.Tools) > 0 {
				lines = append(lines, "  Tools:       "+oneLine(strings.Join(p.Tools, ", ")))
			}
		}
	}
	lines = append(lines, "", "  [Enter] Activate  [s] Set default  [c] Copy user .md  [p] Copy project .md  [n] New  [e] Toggle  [d] Delete  [i] Import  [Esc] Close")
	return fitLines(lines, height)
}

func (m *Model) materializeAgentProfileCmd(prof ports.AgentProfile, scope string) tea.Cmd {
	cli, ok := m.daemon.(ports.AgentProfileClient)
	if !ok {
		return nil
	}
	repo := m.activeRepoRoot()
	req := ports.AgentProfileCreate{
		Scope:          scope,
		RepoRoot:       repo,
		Name:           prof.Name,
		Mode:           prof.Mode,
		Runtime:        prof.Runtime,
		ACPAgent:       prof.ACPAgent,
		Description:    prof.Description,
		Model:          prof.Model,
		ModelClass:     prof.ModelClass,
		FallbackModels: append([]string(nil), prof.FallbackModels...),
		LocalOnly:      prof.LocalOnly,
		PermissionMode: prof.PermissionMode,
		Isolation:      prof.Isolation,
		Tools:          append([]string(nil), prof.Tools...),
		SystemPrompt:   prof.SystemPrompt,
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		created, err := cli.CreateAgentProfile(ctx, req)
		if err != nil {
			return agentProfileActionMsg{err: err}
		}
		target := created.FilePath
		if target == "" {
			target = scope + "/" + created.Name + ".md"
		}
		return agentProfileActionMsg{notice: fmt.Sprintf("saved editable .md: %s", target), reload: true}
	}
}

func (m *Model) setDefaultAgentProfileCmd(prof ports.AgentProfile) tea.Cmd {
	cli, ok := m.daemon.(ports.SettingsClient)
	if !ok {
		return func() tea.Msg {
			return agentProfileActionMsg{err: errors.New("daemon client does not support config.settings.update")}
		}
	}
	name := prof.Name
	patch := &ports.SettingsPatch{}
	roleLabel := "default_profile"
	if prof.Mode == modeSubagent {
		patch.DefaultSubagentProfile = &name
		roleLabel = "default_subagent_profile"
	} else {
		patch.DefaultAgentProfile = &name
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := cli.SettingsUpdate(ctx, patch, nil, "tui: set "+roleLabel+"="+name); err != nil {
			return agentProfileActionMsg{err: err}
		}
		return agentProfileActionMsg{notice: fmt.Sprintf("set [agents] %s = %q (live)", roleLabel, name), reload: false}
	}
}

func (m *Model) handleAgentsInitSlash(arg string) tea.Cmd {
	cli, ok := m.daemon.(ports.AgentProfileClient)
	if !ok {
		m.status = "daemon client does not support agent.profile.*"
		return nil
	}
	scope := scopeUser
	if strings.EqualFold(strings.TrimSpace(arg), scopeProject) {
		scope = scopeProject
	}
	repo := m.activeRepoRoot()
	m.status = fmt.Sprintf("materializing built-in agent .md files to %s scope…", scope)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		list, err := cli.ListAgentProfiles(ctx, repo, true)
		if err != nil {
			return agentProfileActionMsg{err: err}
		}
		created := 0
		for _, prof := range list {
			if prof.Scope != scopeBuiltin {
				continue
			}
			_, cerr := cli.CreateAgentProfile(ctx, ports.AgentProfileCreate{
				Scope:          scope,
				RepoRoot:       repo,
				Name:           prof.Name,
				Mode:           prof.Mode,
				Runtime:        prof.Runtime,
				ACPAgent:       prof.ACPAgent,
				Description:    prof.Description,
				Model:          prof.Model,
				ModelClass:     prof.ModelClass,
				FallbackModels: append([]string(nil), prof.FallbackModels...),
				LocalOnly:      prof.LocalOnly,
				PermissionMode: prof.PermissionMode,
				Isolation:      prof.Isolation,
				Tools:          append([]string(nil), prof.Tools...),
				SystemPrompt:   prof.SystemPrompt,
			})
			if cerr == nil {
				created++
			}
		}
		dest := "~/.config/umbral/agents/"
		if scope == scopeProject {
			dest = ".umbral/agents/"
		}
		return agentProfileActionMsg{
			notice: fmt.Sprintf("materialized %d built-in agent .md file(s) in %s", created, dest),
			reload: true,
		}
	}
}

func nonEmptyOr(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}

func truncateRunes(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return s
	}
	r := []rune(s)
	if len(r) <= maxWidth {
		return s
	}
	return string(r[:maxWidth])
}
