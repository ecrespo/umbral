package fyneapp

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/internal/desktop"
)

const (
	agentScopeBuiltin  = "builtin"
	agentScopeUser     = "user"
	agentScopeProject  = "project"
	agentModeSubagent  = "subagent"
	agentModePrimary   = "primary"
	agentIsoInherit    = "inherit"
	agentIsoWorktree   = "worktree"
	agentRuntimeNative = "native"
	agentRuntimeACP    = "acp"
	btnEnable          = "Enable"
	btnDisable         = "Disable"
	catAgent           = "Agent"
	cmdAgents          = "/agents"
	cmdHooks           = "/hooks"
)

// AgentsView is the Umbral Desktop Agents & Subagents management panel (REQ-DSK-017).
// It exposes full CRUD over `agent.profile.*`, heterogeneous Provider/Model/Fallback routing,
// `local_only` (Art. 4), `isolation: inherit|worktree`, foreign import, and active thread binding.
type AgentsView struct {
	bridge BridgeClient
	status *StatusBar

	mu               sync.RWMutex
	repoRoot         string
	profiles         []desktop.AgentProfileView
	activeThreadFn   func() string
	onProfileApplied func(profileName string)

	listBox    *fyne.Container
	formToggle *widget.Button
	formBox    *fyne.Container
	formOpen   bool

	// Create form widgets.
	nameEntry   *widget.Entry
	descEntry   *widget.Entry
	scopeSelect *widget.Select
	modeSelect  *widget.Select
	runtimeSel  *widget.Select
	acpEntry    *widget.Entry
	modelEntry  *widget.Entry
	fallbackEnt *widget.Entry
	localCheck  *widget.Check
	isoSelect   *widget.Select
	toolsEntry  *widget.Entry
	promptEntry *widget.Entry
	importEntry *widget.Entry
	root        fyne.CanvasObject
}

// NewAgentsView constructs the Agents & Subagents management panel over bridge.
func NewAgentsView(bridge BridgeClient, status *StatusBar) *AgentsView {
	v := &AgentsView{
		bridge:  bridge,
		status:  status,
		listBox: container.NewVBox(widget.NewLabel("No agent profiles loaded yet.")),
	}

	v.nameEntry = widget.NewEntry()
	v.nameEntry.SetPlaceHolder("e.g. go-tdd-worker")
	v.descEntry = widget.NewEntry()
	v.descEntry.SetPlaceHolder("When the orchestrator should invoke this agent")
	v.scopeSelect = widget.NewSelect([]string{agentScopeUser, agentScopeProject}, nil)
	v.scopeSelect.SetSelected(agentScopeUser)
	v.modeSelect = widget.NewSelect([]string{agentModeSubagent, agentModePrimary, "all"}, nil)
	v.modeSelect.SetSelected(agentModeSubagent)
	v.runtimeSel = widget.NewSelect([]string{agentRuntimeNative, agentRuntimeACP}, nil)
	v.runtimeSel.SetSelected(agentRuntimeNative)
	v.acpEntry = widget.NewEntry()
	v.acpEntry.SetPlaceHolder("ACP agent ID (when runtime=acp, e.g. claude-code)")
	v.modelEntry = widget.NewEntry()
	v.modelEntry.SetPlaceHolder("provider/model (e.g. openai/o3 or ollama/qwen2.5-coder:32b)")
	v.fallbackEnt = widget.NewEntry()
	v.fallbackEnt.SetPlaceHolder("Comma-separated cross-provider fallbacks")
	v.localCheck = widget.NewCheck("Local-only (Art. 4 — never escalate to cloud)", nil)
	v.isoSelect = widget.NewSelect([]string{agentIsoInherit, agentIsoWorktree}, nil)
	v.isoSelect.SetSelected(agentIsoInherit)
	v.toolsEntry = widget.NewEntry()
	v.toolsEntry.SetPlaceHolder("Comma-separated allowed tools (optional)")
	v.promptEntry = widget.NewMultiLineEntry()
	v.promptEntry.SetPlaceHolder("System prompt instructions for this agent profile…")
	v.promptEntry.SetMinRowsVisible(3)

	createBtn := widget.NewButton("Create Agent Profile", func() {
		_, _ = v.SubmitCreateForm()
	})
	createBtn.Importance = widget.HighImportance

	v.formBox = container.NewVBox(
		widget.NewLabelWithStyle("New Agent / Subagent Profile", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		widget.NewForm(
			widget.NewFormItem("Name", v.nameEntry),
			widget.NewFormItem("Description", v.descEntry),
			widget.NewFormItem("Scope", v.scopeSelect),
			widget.NewFormItem("Mode", v.modeSelect),
			widget.NewFormItem("Runtime", v.runtimeSel),
			widget.NewFormItem("ACP Agent", v.acpEntry),
			widget.NewFormItem("Provider / Model", v.modelEntry),
			widget.NewFormItem("Fallback Chain", v.fallbackEnt),
			widget.NewFormItem("Privacy", v.localCheck),
			widget.NewFormItem("Isolation", v.isoSelect),
			widget.NewFormItem("Allowed Tools", v.toolsEntry),
			widget.NewFormItem("System Prompt", v.promptEntry),
		),
		createBtn,
		widget.NewSeparator(),
	)
	v.formBox.Hide()

	v.formToggle = widget.NewButton("+ New Agent", func() {
		v.formOpen = !v.formOpen
		if v.formOpen {
			v.formBox.Show()
			v.formToggle.SetText("Close Form")
		} else {
			v.formBox.Hide()
			v.formToggle.SetText("+ New Agent")
		}
	})
	refreshBtn := widget.NewButton("Refresh", func() {
		v.mu.RLock()
		rr := v.repoRoot
		v.mu.RUnlock()
		_ = v.Refresh(rr)
	})

	v.importEntry = widget.NewEntry()
	v.importEntry.SetText(".claude/agents")
	importBtn := widget.NewButton("Import", func() {
		_, _ = v.ImportProfiles(strings.TrimSpace(v.importEntry.Text), agentScopeProject)
	})
	importBar := container.NewBorder(nil, nil, widget.NewLabel("Import:"), importBtn, v.importEntry)

	topBar := container.NewVBox(
		container.NewHBox(
			widget.NewLabelWithStyle("Agents & Subagents", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			v.formToggle,
			refreshBtn,
		),
		importBar,
		widget.NewSeparator(),
	)

	body := container.NewVBox(v.formBox, v.listBox)
	v.root = container.NewBorder(topBar, nil, nil, nil, container.NewVScroll(body))
	return v
}

// Object returns the root Fyne widget for the Agents tab.
func (v *AgentsView) Object() fyne.CanvasObject { return v.root }

// SetActiveThreadProvider supplies the currently focused thread ID so "Activate" buttons can bind profiles.
func (v *AgentsView) SetActiveThreadProvider(fn func() string) {
	v.mu.Lock()
	v.activeThreadFn = fn
	v.mu.Unlock()
}

// SetOnProfileApplied registers a callback invoked after activating a profile on a thread.
func (v *AgentsView) SetOnProfileApplied(fn func(profileName string)) {
	v.mu.Lock()
	v.onProfileApplied = fn
	v.mu.Unlock()
}

// Profiles returns a snapshot of the last loaded profiles.
func (v *AgentsView) Profiles() []desktop.AgentProfileView {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make([]desktop.AgentProfileView, len(v.profiles))
	copy(out, v.profiles)
	return out
}

// Refresh reloads profiles from the daemon for repoRoot.
func (v *AgentsView) Refresh(repoRoot string) error {
	if v.bridge == nil {
		return nil
	}
	v.mu.Lock()
	v.repoRoot = repoRoot
	v.mu.Unlock()

	list, err := v.bridge.AgentProfileList(repoRoot, true)
	if err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	v.mu.Lock()
	v.profiles = list
	v.mu.Unlock()
	fyne.Do(v.rebuildList)
	return nil
}

// SubmitCreateForm validates and submits the create form to `agent.profile.create`.
func (v *AgentsView) SubmitCreateForm() (desktop.AgentProfileView, error) {
	req := desktop.AgentProfileCreateParams{
		Scope:          v.scopeSelect.Selected,
		Name:           strings.TrimSpace(v.nameEntry.Text),
		Description:    strings.TrimSpace(v.descEntry.Text),
		Mode:           v.modeSelect.Selected,
		Runtime:        v.runtimeSel.Selected,
		ACPAgent:       strings.TrimSpace(v.acpEntry.Text),
		Model:          strings.TrimSpace(v.modelEntry.Text),
		FallbackModels: splitCSV(v.fallbackEnt.Text),
		LocalOnly:      v.localCheck.Checked,
		Isolation:      v.isoSelect.Selected,
		Tools:          splitCSV(v.toolsEntry.Text),
		SystemPrompt:   strings.TrimSpace(v.promptEntry.Text),
	}
	created, err := v.CreateProfile(req)
	if err == nil {
		v.formOpen = false
		v.formBox.Hide()
		v.formToggle.SetText("+ New Agent")
		v.nameEntry.SetText("")
		v.descEntry.SetText("")
		v.acpEntry.SetText("")
		v.modelEntry.SetText("")
		v.fallbackEnt.SetText("")
		v.toolsEntry.SetText("")
		v.promptEntry.SetText("")
	}
	return created, err
}

// CreateProfile calls `agent.profile.create` and refreshes the list.
func (v *AgentsView) CreateProfile(req desktop.AgentProfileCreateParams) (desktop.AgentProfileView, error) {
	if v.bridge == nil {
		return desktop.AgentProfileView{}, errors.New("bridge not connected")
	}
	if req.Name == "" || req.Description == "" {
		err := errors.New("agent profile name and description are required")
		if v.status != nil {
			v.status.ShowError(err)
		}
		return desktop.AgentProfileView{}, err
	}
	v.mu.RLock()
	rr := v.repoRoot
	v.mu.RUnlock()
	if req.Scope == agentScopeProject && req.RepoRoot == "" {
		req.RepoRoot = rr
	}
	created, err := v.bridge.AgentProfileCreate(req)
	if err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return desktop.AgentProfileView{}, err
	}
	if v.status != nil {
		v.status.SetStatus(fmt.Sprintf("Created agent profile %s (%s)", created.Name, created.Scope))
	}
	_ = v.Refresh(rr)
	return created, nil
}

// SetEnabled calls `agent.profile.set_enabled` and refreshes.
func (v *AgentsView) SetEnabled(id string, enabled bool) (desktop.AgentProfileView, error) {
	if v.bridge == nil {
		return desktop.AgentProfileView{}, errors.New("bridge not connected")
	}
	updated, err := v.bridge.AgentProfileSetEnabled(id, enabled)
	if err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return desktop.AgentProfileView{}, err
	}
	v.mu.RLock()
	rr := v.repoRoot
	v.mu.RUnlock()
	_ = v.Refresh(rr)
	return updated, nil
}

// DeleteProfile calls `agent.profile.delete` (refusing built-ins) and refreshes.
func (v *AgentsView) DeleteProfile(id string) error {
	if v.bridge == nil {
		return errors.New("bridge not connected")
	}
	v.mu.RLock()
	for _, p := range v.profiles {
		if p.ID == id && p.Scope == agentScopeBuiltin {
			v.mu.RUnlock()
			err := errors.New("built-in agent profiles cannot be deleted; disable or override instead")
			if v.status != nil {
				v.status.ShowError(err)
			}
			return err
		}
	}
	rr := v.repoRoot
	v.mu.RUnlock()
	if _, err := v.bridge.AgentProfileDelete(id); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	_ = v.Refresh(rr)
	return nil
}

// ImportProfiles calls `agent.profile.import` and refreshes.
func (v *AgentsView) ImportProfiles(sourcePath, scope string) (desktop.AgentProfileImportResult, error) {
	if v.bridge == nil {
		return desktop.AgentProfileImportResult{}, errors.New("bridge not connected")
	}
	v.mu.RLock()
	rr := v.repoRoot
	v.mu.RUnlock()
	res, err := v.bridge.AgentProfileImport(sourcePath, scope, rr)
	if err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return desktop.AgentProfileImportResult{}, err
	}
	if v.status != nil {
		v.status.SetStatus(fmt.Sprintf("Imported %d agent profile(s)", len(res.Imported)))
	}
	_ = v.Refresh(rr)
	return res, nil
}

// ActivateOnThread binds profileName to the active thread via `thread.update`.
func (v *AgentsView) ActivateOnThread(profileName string) error {
	if v.bridge == nil {
		return errors.New("bridge not connected")
	}
	v.mu.RLock()
	fn := v.activeThreadFn
	cb := v.onProfileApplied
	v.mu.RUnlock()
	if fn == nil || fn() == "" {
		return errors.New("no active thread to apply agent profile")
	}
	if err := v.bridge.SetThreadAgentProfile(fn(), profileName); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	if v.status != nil {
		v.status.SetStatus("Active thread agent profile: " + profileName)
	}
	if cb != nil {
		cb(profileName)
	}
	return nil
}

func (v *AgentsView) rebuildList() {
	v.mu.RLock()
	list := make([]desktop.AgentProfileView, len(v.profiles))
	copy(list, v.profiles)
	v.mu.RUnlock()

	if len(list) == 0 {
		v.listBox.Objects = []fyne.CanvasObject{widget.NewLabel("No agent profiles found.")}
		v.listBox.Refresh()
		return
	}
	objs := make([]fyne.CanvasObject, 0, len(list)*2)
	for _, p := range list {
		prof := p
		badges := []string{prof.Scope, prof.Mode}
		if prof.Runtime == agentRuntimeACP {
			badges = append(badges, "ACP:"+prof.ACPAgent)
		}
		if prof.LocalOnly {
			badges = append(badges, "local_only")
		}
		if prof.Isolation == agentIsoWorktree {
			badges = append(badges, "worktree")
		}
		if !prof.Enabled {
			badges = append(badges, "disabled")
		}
		title := widget.NewLabelWithStyle(
			fmt.Sprintf("%s  [%s]", SanitizeLine(prof.Name, 40), strings.Join(badges, " · ")),
			fyne.TextAlignLeading,
			fyne.TextStyle{Bold: true},
		)
		modelStr := SanitizeLine(prof.Model, 80)
		if modelStr == "" {
			modelStr = SanitizeLine(prof.ModelClass, 40)
		}
		if modelStr == "" {
			modelStr = "inherit workspace model"
		}
		meta := fmt.Sprintf("Model: %s", modelStr)
		if len(prof.FallbackModels) > 0 {
			meta += "  |  Fallbacks: " + SanitizeLine(strings.Join(prof.FallbackModels, " → "), 100)
		}
		if prof.FilePath != "" {
			meta += "  |  File: " + SanitizeLine(prof.FilePath, 100)
		}
		metaLbl := widget.NewLabel(meta)
		metaLbl.Wrapping = fyne.TextWrapWord

		descLbl := widget.NewLabel(SanitizeLine(prof.Description, 140))
		descLbl.Wrapping = fyne.TextWrapWord

		activateBtn := widget.NewButton("Activate", func() {
			_ = v.ActivateOnThread(prof.Name)
		})
		toggleLabel := btnDisable
		if !prof.Enabled {
			toggleLabel = btnEnable
		}
		toggleBtn := widget.NewButton(toggleLabel, func() {
			_, _ = v.SetEnabled(prof.ID, !prof.Enabled)
		})
		actions := container.NewHBox(activateBtn, toggleBtn)
		if prof.Scope == agentScopeBuiltin {
			copyUserBtn := widget.NewButton("Copy to ~/.config/umbral/agents/", func() {
				_, _ = v.CreateProfile(desktop.AgentProfileCreateParams{
					Scope:           agentScopeUser,
					Name:            prof.Name,
					Mode:            prof.Mode,
					Runtime:         prof.Runtime,
					ACPAgent:        prof.ACPAgent,
					Description:     prof.Description,
					Model:           prof.Model,
					ModelClass:      prof.ModelClass,
					FallbackModels:  append([]string(nil), prof.FallbackModels...),
					LocalOnly:       prof.LocalOnly,
					ReasoningEffort: prof.ReasoningEffort,
					PermissionMode:  prof.PermissionMode,
					Isolation:       prof.Isolation,
					Tools:           append([]string(nil), prof.Tools...),
					DisallowedTools: append([]string(nil), prof.DisallowedTools...),
					Skills:          append([]string(nil), prof.Skills...),
					MCPServers:      append([]string(nil), prof.MCPServers...),
					MaxSteps:        prof.MaxSteps,
					BudgetTokens:    prof.BudgetTokens,
					SystemPrompt:    prof.SystemPrompt,
				})
			})
			actions.Add(copyUserBtn)
		} else {
			delBtn := widget.NewButton("Delete", func() {
				_ = v.DeleteProfile(prof.ID)
			})
			delBtn.Importance = widget.DangerImportance
			actions.Add(delBtn)
		}

		card := container.NewVBox(title, metaLbl, descLbl, actions, widget.NewSeparator())
		objs = append(objs, card)
	}
	v.listBox.Objects = objs
	v.listBox.Refresh()
}

func splitCSV(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if t := strings.TrimSpace(part); t != "" {
			out = append(out, t)
		}
	}
	return out
}
