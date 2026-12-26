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
	hookTrustTrusted = "trusted"
	hookTrustHeld    = "held"
	hookTrustStale   = "stale"
)

// HooksView is the Umbral Desktop Declarative Lifecycle Hooks panel (REQ-DSK-017).
// It renders project/user hooks with `[TRUSTED]` / `[HELD]` / `[STALE]` SHA-256 trust
// approval cards, dry-run hook testing, and full CRUD management.
type HooksView struct {
	bridge BridgeClient
	status *StatusBar

	mu          sync.RWMutex
	repoRoot    string
	hooks       []desktop.HookView
	lastTest    map[string]desktop.HookTestResultView
	onHeldBadge func(count int)

	listBox    *fyne.Container
	formToggle *widget.Button
	formBox    *fyne.Container
	formOpen   bool

	nameEntry    *widget.Entry
	scopeSelect  *widget.Select
	eventSelect  *widget.Select
	matcherEntry *widget.Entry
	typeSelect   *widget.Select
	cmdEntry     *widget.Entry
	modelEntry   *widget.Entry
	localCheck   *widget.Check
	failSelect   *widget.Select
	root         fyne.CanvasObject
}

// NewHooksView constructs the Declarative Lifecycle Hooks panel over bridge.
func NewHooksView(bridge BridgeClient, status *StatusBar) *HooksView {
	v := &HooksView{
		bridge:   bridge,
		status:   status,
		lastTest: map[string]desktop.HookTestResultView{},
		listBox:  container.NewVBox(widget.NewLabel("No hooks loaded yet.")),
	}

	v.nameEntry = widget.NewEntry()
	v.nameEntry.SetPlaceHolder("e.g. go-fmt-check")
	v.scopeSelect = widget.NewSelect([]string{agentScopeUser, agentScopeProject}, nil)
	v.scopeSelect.SetSelected(agentScopeUser)
	v.eventSelect = widget.NewSelect([]string{
		"PreToolUse", "PostToolUse", "PostToolUseFailure", "UserPromptSubmit",
		"SubagentStart", "SubagentStop", "WorktreeCreate", "WorktreeRemove", "SessionStart", "Stop",
	}, nil)
	v.eventSelect.SetSelected("PreToolUse")
	v.matcherEntry = widget.NewEntry()
	v.matcherEntry.SetText("*")
	v.typeSelect = widget.NewSelect([]string{"command", "prompt", "wasm"}, nil)
	v.typeSelect.SetSelected("command")
	v.cmdEntry = widget.NewEntry()
	v.cmdEntry.SetPlaceHolder("Shell command, prompt template, or WASM plugin ID")
	v.modelEntry = widget.NewEntry()
	v.modelEntry.SetPlaceHolder("Optional provider/model for prompt hooks")
	v.localCheck = widget.NewCheck("Local-only (for prompt hooks)", nil)
	v.failSelect = widget.NewSelect([]string{"open", "closed"}, nil)
	v.failSelect.SetSelected("open")

	createBtn := widget.NewButton("Create Hook", func() {
		_, _ = v.SubmitCreateForm()
	})
	createBtn.Importance = widget.HighImportance

	v.formBox = container.NewVBox(
		widget.NewLabelWithStyle("New Declarative Lifecycle Hook", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		widget.NewForm(
			widget.NewFormItem("Name", v.nameEntry),
			widget.NewFormItem("Scope", v.scopeSelect),
			widget.NewFormItem("Event", v.eventSelect),
			widget.NewFormItem("Matcher", v.matcherEntry),
			widget.NewFormItem("Handler Type", v.typeSelect),
			widget.NewFormItem("Command / Prompt", v.cmdEntry),
			widget.NewFormItem("Prompt Model", v.modelEntry),
			widget.NewFormItem("Privacy", v.localCheck),
			widget.NewFormItem("Fail Mode", v.failSelect),
		),
		createBtn,
		widget.NewSeparator(),
	)
	v.formBox.Hide()

	v.formToggle = widget.NewButton("+ New Hook", func() {
		v.formOpen = !v.formOpen
		if v.formOpen {
			v.formBox.Show()
			v.formToggle.SetText("Close Form")
		} else {
			v.formBox.Hide()
			v.formToggle.SetText("+ New Hook")
		}
	})
	refreshBtn := widget.NewButton("Refresh", func() {
		v.mu.RLock()
		rr := v.repoRoot
		v.mu.RUnlock()
		_ = v.Refresh(rr)
	})

	topBar := container.NewVBox(
		container.NewHBox(
			widget.NewLabelWithStyle("Lifecycle Hooks (SHA-256 Trust)", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			v.formToggle,
			refreshBtn,
		),
		widget.NewSeparator(),
	)
	body := container.NewVBox(v.formBox, v.listBox)
	v.root = container.NewBorder(topBar, nil, nil, nil, container.NewVScroll(body))
	return v
}

// Object returns the root Fyne widget for the Hooks tab.
func (v *HooksView) Object() fyne.CanvasObject { return v.root }

// SetOnHeldBadge registers a callback updated with the count of held/stale project hooks.
func (v *HooksView) SetOnHeldBadge(fn func(count int)) {
	v.mu.Lock()
	v.onHeldBadge = fn
	v.mu.Unlock()
}

// Hooks returns a snapshot of the last loaded hooks.
func (v *HooksView) Hooks() []desktop.HookView {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make([]desktop.HookView, len(v.hooks))
	copy(out, v.hooks)
	return out
}

// HeldCount returns how many hooks are currently held or stale awaiting SHA-256 trust pinning.
func (v *HooksView) HeldCount() int {
	v.mu.RLock()
	defer v.mu.RUnlock()
	n := 0
	for _, h := range v.hooks {
		if h.TrustState == hookTrustHeld || h.TrustState == hookTrustStale {
			n++
		}
	}
	return n
}

// LastTestResult returns the most recent dry-run test output for hookID, if any.
func (v *HooksView) LastTestResult(hookID string) (desktop.HookTestResultView, bool) {
	v.mu.RLock()
	defer v.mu.RUnlock()
	res, ok := v.lastTest[hookID]
	return res, ok
}

// Refresh reloads hooks from the daemon for repoRoot.
func (v *HooksView) Refresh(repoRoot string) error {
	if v.bridge == nil {
		return nil
	}
	v.mu.Lock()
	v.repoRoot = repoRoot
	v.mu.Unlock()

	list, err := v.bridge.HookList(repoRoot, true)
	if err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	held := 0
	for _, h := range list {
		if h.TrustState == hookTrustHeld || h.TrustState == hookTrustStale {
			held++
		}
	}
	v.mu.Lock()
	v.hooks = list
	badgeCb := v.onHeldBadge
	v.mu.Unlock()
	if badgeCb != nil {
		badgeCb(held)
	}
	fyne.Do(v.rebuildList)
	return nil
}

// SubmitCreateForm submits the hook creation form to `hook.create`.
func (v *HooksView) SubmitCreateForm() (desktop.HookView, error) {
	ht := v.typeSelect.Selected
	raw := strings.TrimSpace(v.cmdEntry.Text)
	req := desktop.HookCreateParams{
		Scope:       v.scopeSelect.Selected,
		Name:        strings.TrimSpace(v.nameEntry.Text),
		Event:       v.eventSelect.Selected,
		Matcher:     strings.TrimSpace(v.matcherEntry.Text),
		HandlerType: ht,
		Model:       strings.TrimSpace(v.modelEntry.Text),
		LocalOnly:   v.localCheck.Checked,
		FailMode:    v.failSelect.Selected,
	}
	switch ht {
	case "prompt":
		req.PromptTemplate = raw
	case "wasm":
		req.WasmPlugin = raw
	default:
		req.Command = raw
	}
	created, err := v.CreateHook(req)
	if err == nil {
		v.formOpen = false
		v.formBox.Hide()
		v.formToggle.SetText("+ New Hook")
		v.nameEntry.SetText("")
		v.cmdEntry.SetText("")
		v.modelEntry.SetText("")
		v.matcherEntry.SetText("*")
	}
	return created, err
}

// CreateHook calls `hook.create` and refreshes the list.
func (v *HooksView) CreateHook(req desktop.HookCreateParams) (desktop.HookView, error) {
	if v.bridge == nil {
		return desktop.HookView{}, errors.New("bridge not connected")
	}
	if req.Name == "" || req.Event == "" {
		err := errors.New("hook name and event are required")
		if v.status != nil {
			v.status.ShowError(err)
		}
		return desktop.HookView{}, err
	}
	v.mu.RLock()
	rr := v.repoRoot
	v.mu.RUnlock()
	if req.Scope == agentScopeProject && req.RepoRoot == "" {
		req.RepoRoot = rr
	}
	created, err := v.bridge.HookCreate(req)
	if err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return desktop.HookView{}, err
	}
	if v.status != nil {
		v.status.SetStatus(fmt.Sprintf("Created hook %s (%s)", created.Name, created.Scope))
	}
	_ = v.Refresh(rr)
	return created, nil
}

// TrustHook pins exact SHA-256 trust via `hook.trust` and refreshes.
func (v *HooksView) TrustHook(id, expectedSHA256 string) (desktop.HookView, error) {
	if v.bridge == nil {
		return desktop.HookView{}, errors.New("bridge not connected")
	}
	trusted, err := v.bridge.HookTrust(id, expectedSHA256)
	if err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return desktop.HookView{}, err
	}
	if v.status != nil {
		v.status.SetStatus(fmt.Sprintf("Trusted hook %s (%s)", trusted.Name, expectedSHA256))
	}
	v.mu.RLock()
	rr := v.repoRoot
	v.mu.RUnlock()
	_ = v.Refresh(rr)
	return trusted, nil
}

// TestHook invokes `hook.test` dry-run and stores the redacted output on the card.
func (v *HooksView) TestHook(id, tool string) (desktop.HookTestResultView, error) {
	if v.bridge == nil {
		return desktop.HookTestResultView{}, errors.New("bridge not connected")
	}
	v.mu.RLock()
	rr := v.repoRoot
	v.mu.RUnlock()
	res, err := v.bridge.HookTest(id, tool, "thr_dryrun", rr)
	if err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return desktop.HookTestResultView{}, err
	}
	v.mu.Lock()
	v.lastTest[id] = res
	v.mu.Unlock()
	fyne.Do(v.rebuildList)
	return res, nil
}

// SetEnabled toggles a hook via `hook.set_enabled`.
func (v *HooksView) SetEnabled(id string, enabled bool) (desktop.HookView, error) {
	if v.bridge == nil {
		return desktop.HookView{}, errors.New("bridge not connected")
	}
	updated, err := v.bridge.HookSetEnabled(id, enabled)
	if err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return desktop.HookView{}, err
	}
	v.mu.RLock()
	rr := v.repoRoot
	v.mu.RUnlock()
	_ = v.Refresh(rr)
	return updated, nil
}

// DeleteHook removes a hook via `hook.delete`.
func (v *HooksView) DeleteHook(id string) error {
	if v.bridge == nil {
		return errors.New("bridge not connected")
	}
	if _, err := v.bridge.HookDelete(id); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	v.mu.RLock()
	rr := v.repoRoot
	v.mu.RUnlock()
	_ = v.Refresh(rr)
	return nil
}

func (v *HooksView) rebuildList() {
	v.mu.RLock()
	list := make([]desktop.HookView, len(v.hooks))
	copy(list, v.hooks)
	tests := make(map[string]desktop.HookTestResultView, len(v.lastTest))
	for k, val := range v.lastTest {
		tests[k] = val
	}
	v.mu.RUnlock()

	if len(list) == 0 {
		v.listBox.Objects = []fyne.CanvasObject{widget.NewLabel("No hooks configured.")}
		v.listBox.Refresh()
		return
	}
	objs := make([]fyne.CanvasObject, 0, len(list))
	for _, h := range list {
		hk := h
		badge := strings.ToUpper(hk.TrustState)
		if badge == "" {
			badge = "TRUSTED"
		}
		stateBadge := "[ON]"
		if !hk.Enabled {
			stateBadge = "[OFF · DISABLED]"
		}
		header := widget.NewLabelWithStyle(
			fmt.Sprintf("%s  %s  [%s]  %s · %s · %s",
				stateBadge, SanitizeLine(hk.Name, 40), badge, SanitizeLine(hk.Event, 24), SanitizeLine(hk.Scope, 12), SanitizeLine(hk.HandlerType, 12)),
			fyne.TextAlignLeading,
			fyne.TextStyle{Bold: true},
		)
		if !hk.Enabled {
			header.Importance = widget.LowImportance
		}
		detail := fmt.Sprintf("Matcher: %s   FailMode: %s", SanitizeLine(hk.Matcher, 40), SanitizeLine(hk.FailMode, 12))
		if hk.Command != "" {
			detail += "\nCommand: " + SanitizeLine(hk.Command, 140)
		}
		if hk.Model != "" {
			detail += "\nModel: " + SanitizeLine(hk.Model, 80)
		}
		detail += "\nSHA-256: " + SanitizeLine(hk.SHA256, 80)
		detailLbl := widget.NewLabel(detail)
		detailLbl.Wrapping = fyne.TextWrapWord

		actions := container.NewHBox()
		if hk.TrustState == hookTrustHeld || hk.TrustState == hookTrustStale {
			trustBtn := widget.NewButton("Trust SHA-256", func() {
				_, _ = v.TrustHook(hk.ID, hk.SHA256)
			})
			trustBtn.Importance = widget.HighImportance
			actions.Add(trustBtn)
		}
		testBtn := widget.NewButton("Dry-Run Test", func() {
			_, _ = v.TestHook(hk.ID, "edit_file")
		})
		toggleLbl := btnDisable
		if !hk.Enabled {
			toggleLbl = btnEnable
		}
		toggleBtn := widget.NewButton(toggleLbl, func() {
			_, _ = v.SetEnabled(hk.ID, !hk.Enabled)
		})
		delBtn := widget.NewButton("Delete", func() {
			_ = v.DeleteHook(hk.ID)
		})
		delBtn.Importance = widget.DangerImportance
		actions.Add(testBtn)
		actions.Add(toggleBtn)
		actions.Add(delBtn)

		cardItems := []fyne.CanvasObject{header, detailLbl}
		if tr, ok := tests[hk.ID]; ok {
			resLbl := widget.NewLabel(fmt.Sprintf("Dry-run: decision=%s blocked=%v exit=%d (%dms) %s",
				tr.Decision, tr.Blocked, tr.ExitCode, tr.DurationMs, SanitizeLine(tr.Reason+" "+tr.StdoutRedacted, 120)))
			resLbl.Wrapping = fyne.TextWrapWord
			cardItems = append(cardItems, resLbl)
		}
		cardItems = append(cardItems, actions, widget.NewSeparator())
		objs = append(objs, container.NewVBox(cardItems...))
	}
	v.listBox.Objects = objs
	v.listBox.Refresh()
}
