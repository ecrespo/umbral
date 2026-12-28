package fyneapp

import (
	"fmt"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/internal/desktop"
)

// SettingsView renders desktop appearance (theme preset + custom hex accent) and language
// settings inside the Settings tab with live apply and `config.toml` persistence
// (REQ-DSK-006, REQ-DSK-007).
type SettingsView struct {
	mu                    sync.Mutex
	prefs                 desktop.Prefs
	bridge                BridgeClient
	tr                    *Translator
	th                    *UmbralTheme
	status                *StatusBar
	onApplyTheme          func()
	onLangChange          func()
	onRunOnboarding       func()
	onAutoContinueChanged func(bool)
	savePrefs             func(desktop.Prefs) error
	suppressCB            bool
	fullConfig            desktop.FullConfigView
	lastRestart           []string
	cats                  *settingsCategoryForms

	sectionHead  *widget.Label
	themeLabel   *widget.Label
	themeSel     *widget.Select
	accentLabel  *widget.Label
	accentEntry  *widget.Entry
	applyBtn     *widget.Button
	resetBtn     *widget.Button
	langLabel    *widget.Label
	langSel      *widget.Select
	historyHead  *widget.Label
	snapshotBtn  *widget.Button
	refreshBtn   *widget.Button
	historyBox   *fyne.Container
	feedbackText *widget.Label
	root         fyne.CanvasObject
}

// NewSettingsView creates the Settings tab bound to th, tr, and initial persisted prefs.
func NewSettingsView(
	th *UmbralTheme,
	tr *Translator,
	status *StatusBar,
	initial desktop.Prefs,
	savePrefs func(desktop.Prefs) error,
	onApplyTheme func(),
	onLangChange func(),
) *SettingsView {
	if tr == nil {
		tr = NewTranslator(langEN)
	}
	if initial.Theme == "" {
		initial.Theme = themeUmbralDark
	}
	if initial.Language == "" {
		initial.Language = langEN
	}
	if savePrefs == nil {
		savePrefs = desktop.SavePrefs
	}

	v := &SettingsView{
		prefs:        initial,
		tr:           tr,
		th:           th,
		status:       status,
		savePrefs:    savePrefs,
		onApplyTheme: onApplyTheme,
		onLangChange: onLangChange,
		sectionHead:  widget.NewLabelWithStyle(tr.T("settings.appearance"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		themeLabel:   widget.NewLabel(tr.T("settings.theme")),
		accentLabel:  widget.NewLabel(tr.T("settings.accent")),
		accentEntry:  widget.NewEntry(),
		langLabel:    widget.NewLabel(tr.T("settings.language")),
		historyHead:  widget.NewLabelWithStyle(tr.T("settings.history"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		historyBox:   container.NewVBox(widget.NewLabel(tr.T("settings.history_none"))),
		feedbackText: widget.NewLabel(""),
	}
	v.feedbackText.Wrapping = fyne.TextWrapWord
	v.accentEntry.SetPlaceHolder("#ffb443")
	v.accentEntry.SetText(initial.Accent)

	v.themeSel = widget.NewSelect(ThemePresetNames(), func(selected string) {
		v.mu.Lock()
		suppress := v.suppressCB
		v.mu.Unlock()
		if suppress || selected == "" {
			return
		}
		_ = v.SetTheme(selected)
	})

	langOptions := make([]string, 0, len(supportedLanguages))
	for _, opt := range supportedLanguages {
		langOptions = append(langOptions, opt.Label)
	}
	v.langSel = widget.NewSelect(langOptions, func(selected string) {
		v.mu.Lock()
		suppress := v.suppressCB
		v.mu.Unlock()
		if suppress || selected == "" {
			return
		}
		if code := languageCodeForLabel(selected); code != "" {
			_ = v.SetLanguage(code)
		}
	})

	v.applyBtn = widget.NewButton(tr.T("settings.apply"), func() {
		_ = v.SetAccent(v.accentEntry.Text)
	})
	v.resetBtn = widget.NewButton(tr.T("settings.reset"), func() {
		v.accentEntry.SetText("")
		_ = v.SetAccent("")
	})
	v.snapshotBtn = widget.NewButton(tr.T("settings.snapshot"), func() {
		_ = v.CreateSnapshot("desktop: manual snapshot")
	})
	v.refreshBtn = widget.NewButton(tr.T("usage.refresh"), func() {
		_ = v.RefreshHistory()
	})

	v.mu.Lock()
	v.suppressCB = true
	v.mu.Unlock()
	v.themeSel.SetSelected(initial.Theme)
	v.langSel.SetSelected(languageLabelForCode(initial.Language))
	v.mu.Lock()
	v.suppressCB = false
	v.mu.Unlock()

	accentRow := container.NewBorder(nil, nil, nil, container.NewHBox(v.applyBtn, v.resetBtn), v.accentEntry)
	historyActions := container.NewHBox(v.snapshotBtn, v.refreshBtn)
	catAcc := v.buildCategoryAccordion()
	topTools := container.NewHBox(v.cats.runOnboardingBtn, v.cats.reloadAllBtn)
	form := container.NewVBox(
		topTools,
		v.cats.configDirLbl,
		widget.NewSeparator(),
		v.sectionHead,
		widget.NewSeparator(),
		v.themeLabel,
		v.themeSel,
		v.accentLabel,
		accentRow,
		widget.NewSeparator(),
		v.langLabel,
		v.langSel,
		widget.NewSeparator(),
		catAcc,
		widget.NewSeparator(),
		v.historyHead,
		historyActions,
		v.historyBox,
		widget.NewSeparator(),
		v.feedbackText,
	)
	v.root = container.NewVScroll(form)
	return v
}

// SetBridge binds the daemon bridge so SettingsView can load local config history, take
// snapshots, and perform user-initiated rollbacks (`config.history|snapshot|rollback`, REQ-CFG-002).
func (v *SettingsView) SetBridge(b BridgeClient) {
	v.mu.Lock()
	v.bridge = b
	v.mu.Unlock()
}

// RefreshHistory loads the latest local Git config revisions from the daemon.
func (v *SettingsView) RefreshHistory() error {
	v.mu.Lock()
	b := v.bridge
	v.mu.Unlock()
	if b == nil {
		return nil
	}
	revs, err := b.ConfigHistory(15)
	if err != nil {
		v.setFeedback(fmt.Sprintf("history error: %v", err))
		return err
	}
	rows := make([]fyne.CanvasObject, 0, len(revs))
	if len(revs) == 0 {
		rows = append(rows, widget.NewLabel(v.tr.T("settings.history_none")))
	}
	for _, r := range revs {
		rev := r
		lbl := widget.NewLabel(fmt.Sprintf("%s · %s", SanitizeLine(rev.ShortHash, 12), SanitizeLine(rev.Message, 80)))
		lbl.Wrapping = fyne.TextWrapWord
		rbBtn := widget.NewButton(v.tr.T("settings.rollback"), func() {
			if rerr := b.ConfigRollback(rev.Hash); rerr != nil {
				v.setFeedback(fmt.Sprintf("rollback failed: %v", rerr))
				return
			}
			v.setFeedback(fmt.Sprintf("rolled back to %s", rev.ShortHash))
			_ = v.RefreshHistory()
		})
		rbBtn.Importance = widget.LowImportance
		rows = append(rows, container.NewBorder(nil, nil, nil, rbBtn, lbl))
	}
	v.historyBox.Objects = rows
	v.historyBox.Refresh()
	return nil
}

// CreateSnapshot triggers a manual local config snapshot via `config.snapshot`.
func (v *SettingsView) CreateSnapshot(message string) error {
	v.mu.Lock()
	b := v.bridge
	v.mu.Unlock()
	if b == nil {
		return nil
	}
	rev, created, err := b.ConfigSnapshot(message)
	if err != nil {
		v.setFeedback(fmt.Sprintf("snapshot failed: %v", err))
		return err
	}
	if !created {
		v.setFeedback("no local config changes to snapshot")
	} else {
		v.setFeedback(fmt.Sprintf("snapshot %s created", rev.ShortHash))
	}
	return v.RefreshHistory()
}

// Object returns the root canvas object for the Settings tab.
func (v *SettingsView) Object() fyne.CanvasObject { return v.root }

// SetSavePrefs replaces the persistence callback (used by tests to target a temporary config file).
func (v *SettingsView) SetSavePrefs(fn func(desktop.Prefs) error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if fn == nil {
		v.savePrefs = desktop.SavePrefs
		return
	}
	v.savePrefs = fn
}

// SyncPrefs updates the cached preferences snapshot (e.g. when SidebarCollapsed changes outside Settings).
func (v *SettingsView) SyncPrefs(p desktop.Prefs) {
	v.mu.Lock()
	v.prefs = p
	v.mu.Unlock()
}

// Prefs returns a copy of the current preferences held by SettingsView.
func (v *SettingsView) Prefs() desktop.Prefs {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.prefs
}

// SectionHeading returns the currently rendered localized appearance section heading.
func (v *SettingsView) SectionHeading() string { return v.sectionHead.Text }

// LanguageLabelText returns the currently rendered localized language label.
func (v *SettingsView) LanguageLabelText() string { return v.langLabel.Text }

// SetTheme selects a theme preset, applies it live, and persists `[desktop]` in `config.toml`.
func (v *SettingsView) SetTheme(name string) error {
	if v.th != nil {
		if err := v.th.SetPreset(name); err != nil {
			v.setFeedback(err.Error())
			return err
		}
	}
	v.mu.Lock()
	v.prefs.Theme = name
	p := v.prefs
	save := v.savePrefs
	v.suppressCB = true
	v.mu.Unlock()

	v.themeSel.SetSelected(name)

	v.mu.Lock()
	v.suppressCB = false
	v.mu.Unlock()

	if v.onApplyTheme != nil {
		v.onApplyTheme()
	}
	if err := save(p); err != nil {
		v.setFeedback(fmt.Sprintf("save failed: %v", err))
		return err
	}
	v.setFeedback(v.tr.T("settings.saved"))
	return nil
}

// SetAccent validates and applies a custom `#RRGGBB` accent color (or clears it if empty) and persists it.
func (v *SettingsView) SetAccent(hex string) error {
	norm, err := desktop.NormalizeHexAccent(hex)
	if err != nil {
		v.setFeedback(err.Error())
		return err
	}
	if v.th != nil {
		if err := v.th.SetAccentHex(norm); err != nil {
			v.setFeedback(err.Error())
			return err
		}
	}
	v.mu.Lock()
	v.prefs.Accent = norm
	p := v.prefs
	save := v.savePrefs
	v.mu.Unlock()

	v.accentEntry.SetText(norm)
	if v.onApplyTheme != nil {
		v.onApplyTheme()
	}
	if err := save(p); err != nil {
		v.setFeedback(fmt.Sprintf("save failed: %v", err))
		return err
	}
	v.setFeedback(v.tr.T("settings.saved"))
	return nil
}

// SetLanguage switches the desktop UI language live and persists `[desktop] language` in `config.toml`.
func (v *SettingsView) SetLanguage(code string) error {
	if err := v.tr.SetLanguage(code); err != nil {
		v.setFeedback(err.Error())
		return err
	}
	norm := v.tr.Language()
	v.mu.Lock()
	v.prefs.Language = norm
	p := v.prefs
	save := v.savePrefs
	v.suppressCB = true
	v.mu.Unlock()

	v.langSel.SetSelected(languageLabelForCode(norm))

	v.mu.Lock()
	v.suppressCB = false
	v.mu.Unlock()

	v.ApplyLabels(v.tr)
	if v.onLangChange != nil {
		v.onLangChange()
	}
	if err := save(p); err != nil {
		v.setFeedback(fmt.Sprintf("save failed: %v", err))
		return err
	}
	v.setFeedback(v.tr.T("settings.saved"))
	return nil
}

// ApplyLabels refreshes all visible labels in SettingsView for the active Translator locale.
func (v *SettingsView) ApplyLabels(tr *Translator) {
	if tr == nil {
		return
	}
	v.sectionHead.SetText(tr.T("settings.appearance"))
	v.themeLabel.SetText(tr.T("settings.theme"))
	v.accentLabel.SetText(tr.T("settings.accent"))
	v.applyBtn.SetText(tr.T("settings.apply"))
	v.resetBtn.SetText(tr.T("settings.reset"))
	v.langLabel.SetText(tr.T("settings.language"))
	v.historyHead.SetText(tr.T("settings.history"))
	v.snapshotBtn.SetText(tr.T("settings.snapshot"))
	v.refreshBtn.SetText(tr.T("usage.refresh"))
	v.applyCategoryLabels(tr)
}

func (v *SettingsView) setFeedback(msg string) {
	v.feedbackText.SetText(SanitizeLine(msg, 200))
	if v.status != nil && msg != "" {
		v.status.SetStatus(msg)
	}
}
