package fyneapp

import (
	"fmt"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/internal/desktop"
)

const cmdSettings = "/settings"

type settingsCategoryForms struct {
	// General & Onboarding trigger
	runOnboardingBtn *widget.Button
	reloadAllBtn     *widget.Button
	configDirLbl     *widget.Label
	notifCheck       *widget.Check

	// Models & Routing (Applies live)
	policySel      *widget.Select
	offlineCheck   *widget.Check
	maxCostEntry   *widget.Entry
	classFastEntry *widget.Entry
	classCodeEntry *widget.Entry
	classPlanEntry *widget.Entry
	classEmbEntry  *widget.Entry
	saveModelsBtn  *widget.Button

	// Agents & Harness (budget/compact/auto-continue/profiles apply live)
	maxTurnsEntry         *widget.Entry
	budgetEntry           *widget.Entry
	compactEntry          *widget.Entry
	autoContinueCheck     *widget.Check
	autoContinueHopsEntry *widget.Entry
	defaultProfileEntry   *widget.Entry
	defaultSubagentEntry  *widget.Entry
	doomEntry             *widget.Entry
	parallelEntry         *widget.Entry
	verifyCmdEntry        *widget.Entry
	verifyTimeEntry       *widget.Entry
	verifyRetryEntry      *widget.Entry
	stallLocalEntry       *widget.Entry
	stallRemoteEntry      *widget.Entry
	wtTimeoutEntry        *widget.Entry
	saveAgentsBtn         *widget.Button

	// Semantic Index & Active AI (Requires daemon restart)
	idxEnabledCheck     *widget.Check
	idxRemoteEmbedCheck *widget.Check
	idxWarnLbl          *widget.Label
	idxMaxBytesEntry    *widget.Entry
	idxMaxChunksEntry   *widget.Entry
	idxChunkLinesEntry  *widget.Entry
	activeAICheck       *widget.Check
	activeAIPerMinEntry *widget.Entry
	saveIndexBtn        *widget.Button

	// Security, Storage & Advanced
	apiMaxMsgEntry  *widget.Entry
	retRawEntry     *widget.Entry
	retPlainEntry   *widget.Entry
	retClosedEntry  *widget.Entry
	retAuditEntry   *widget.Entry
	paneHistCheck   *widget.Check
	allowEnvCheck   *widget.Check
	secWarnLbl      *widget.Label
	rulesCheckBox   *widget.Check
	rulesURLEntry   *widget.Entry
	otelEntry       *widget.Entry
	remoteSSHEntry  *widget.Entry
	remoteUmbEntry  *widget.Entry
	saveSecurityBtn *widget.Button

	// Accordion items for i18n label refresh
	itemModels   *widget.AccordionItem
	itemAgents   *widget.AccordionItem
	itemIndex    *widget.AccordionItem
	itemSecurity *widget.AccordionItem
}

func (v *SettingsView) buildCategoryAccordion() *widget.Accordion {
	tr := v.tr
	c := &settingsCategoryForms{
		runOnboardingBtn: widget.NewButton(tr.T("settings.run_onboarding"), func() {
			v.mu.Lock()
			cb := v.onRunOnboarding
			v.mu.Unlock()
			if cb != nil {
				cb()
			}
		}),
		reloadAllBtn: widget.NewButton(tr.T("settings.reload_all"), func() {
			go func() { _ = v.LoadFullConfig() }()
		}),
		configDirLbl: widget.NewLabel(""),
		notifCheck:   widget.NewCheck("Desktop & daemon notifications enabled (Requires restart)", nil),

		policySel:      widget.NewSelect([]string{policyLocalFirst, "cost", "quality"}, nil),
		offlineCheck:   widget.NewCheck("Offline mode — local providers only (Applies live)", nil),
		maxCostEntry:   widget.NewEntry(),
		classFastEntry: widget.NewEntry(),
		classCodeEntry: widget.NewEntry(),
		classPlanEntry: widget.NewEntry(),
		classEmbEntry:  widget.NewEntry(),

		maxTurnsEntry:         widget.NewEntry(),
		budgetEntry:           widget.NewEntry(),
		compactEntry:          widget.NewEntry(),
		autoContinueCheck:     widget.NewCheck("Auto-continue (Auto-Fork on budget/max-steps — Applies live)", nil),
		autoContinueHopsEntry: widget.NewEntry(),
		defaultProfileEntry:   widget.NewEntry(),
		defaultSubagentEntry:  widget.NewEntry(),
		doomEntry:             widget.NewEntry(),
		parallelEntry:         widget.NewEntry(),
		verifyCmdEntry:        widget.NewEntry(),
		verifyTimeEntry:       widget.NewEntry(),
		verifyRetryEntry:      widget.NewEntry(),
		stallLocalEntry:       widget.NewEntry(),
		stallRemoteEntry:      widget.NewEntry(),
		wtTimeoutEntry:        widget.NewEntry(),

		idxEnabledCheck:     widget.NewCheck("Local semantic code index enabled", nil),
		idxRemoteEmbedCheck: widget.NewCheck("Allow remote embedding providers (off by default)", nil),
		idxWarnLbl:          widget.NewLabel(tr.T("settings.warn_remote_embed")),
		idxMaxBytesEntry:    widget.NewEntry(),
		idxMaxChunksEntry:   widget.NewEntry(),
		idxChunkLinesEntry:  widget.NewEntry(),
		activeAICheck:       widget.NewCheck("Active AI suggestions on failed blocks (local-only)", nil),
		activeAIPerMinEntry: widget.NewEntry(),

		apiMaxMsgEntry: widget.NewEntry(),
		retRawEntry:    widget.NewEntry(),
		retPlainEntry:  widget.NewEntry(),
		retClosedEntry: widget.NewEntry(),
		retAuditEntry:  widget.NewEntry(),
		paneHistCheck:  widget.NewCheck("Experimental pane history replay", nil),
		allowEnvCheck:  widget.NewCheck("Allow env:<VAR> secrets fallback", nil),
		secWarnLbl:     widget.NewLabel(tr.T("settings.warn_security_opt")),
		rulesCheckBox:  widget.NewCheck("Check for signed rule updates", nil),
		rulesURLEntry:  widget.NewEntry(),
		otelEntry:      widget.NewEntry(),
		remoteSSHEntry: widget.NewEntry(),
		remoteUmbEntry: widget.NewEntry(),
	}
	c.runOnboardingBtn.Importance = widget.HighImportance
	c.idxWarnLbl.Wrapping = fyne.TextWrapWord
	c.secWarnLbl.Wrapping = fyne.TextWrapWord
	c.configDirLbl.Wrapping = fyne.TextWrapWord
	c.policySel.SetSelected("local-first")
	c.maxCostEntry.SetPlaceHolder("0 (unlimited)")
	c.classFastEntry.SetPlaceHolder("ollama/qwen2.5-coder:7b")
	c.classCodeEntry.SetPlaceHolder("ollama/qwen2.5-coder:14b, anthropic/claude-sonnet-4-6")
	c.classPlanEntry.SetPlaceHolder("anthropic/claude-opus-4-6")
	c.classEmbEntry.SetPlaceHolder("ollama/nomic-embed-text")
	c.verifyCmdEntry.SetPlaceHolder("go test ./...")
	c.otelEntry.SetPlaceHolder("http://127.0.0.1:4318")

	c.saveModelsBtn = widget.NewButton(tr.T("settings.save_section"), func() {
		go func() { _, _ = v.SaveModelsRouting() }()
	})
	c.saveModelsBtn.Importance = widget.HighImportance

	c.saveAgentsBtn = widget.NewButton(tr.T("settings.save_section"), func() {
		go func() { _, _ = v.SaveAgentsHarness() }()
	})
	c.saveAgentsBtn.Importance = widget.HighImportance

	c.saveIndexBtn = widget.NewButton(tr.T("settings.save_section"), func() {
		go func() { _, _ = v.SaveIndexActiveAI() }()
	})
	c.saveIndexBtn.Importance = widget.HighImportance

	c.saveSecurityBtn = widget.NewButton(tr.T("settings.save_section"), func() {
		go func() { _, _ = v.SaveSecurityAdvanced() }()
	})
	c.saveSecurityBtn.Importance = widget.HighImportance

	modelsBox := container.NewVBox(
		widget.NewLabel("Routing Policy (local-first | cost | quality):"),
		c.policySel,
		c.offlineCheck,
		widget.NewLabel("Max Cost USD / Thread (0 = unlimited):"),
		c.maxCostEntry,
		widget.NewLabel("[classes] fast (comma-separated provider/model):"),
		c.classFastEntry,
		widget.NewLabel("[classes] code:"),
		c.classCodeEntry,
		widget.NewLabel("[classes] plan:"),
		c.classPlanEntry,
		widget.NewLabel("[classes] embed (for Local Semantic Index):"),
		c.classEmbEntry,
		c.saveModelsBtn,
	)

	agentsBox := container.NewVBox(
		widget.NewLabel("Max Concurrent Turns (1–64):"), c.maxTurnsEntry,
		widget.NewLabel("Default Budget Tokens (0 = 400,000 · Applies live):"), c.budgetEntry,
		widget.NewLabel("Compact Threshold Tokens (0 = auto · Applies live):"), c.compactEntry,
		c.autoContinueCheck,
		widget.NewLabel("Auto-Continue Max Hops (1–10 · Applies live):"), c.autoContinueHopsEntry,
		widget.NewLabel("Default Primary Agent (.md, e.g. orchestrator / coder):"), c.defaultProfileEntry,
		widget.NewLabel("Default Subagent (.md, e.g. coder):"), c.defaultSubagentEntry,
		widget.NewLabel("Harness Doom-Loop Threshold:"), c.doomEntry,
		widget.NewLabel("Harness ReadOnly Parallel Limit:"), c.parallelEntry,
		widget.NewLabel("Harness Verify Command:"), c.verifyCmdEntry,
		widget.NewLabel("Harness Verify Timeout (s):"), c.verifyTimeEntry,
		widget.NewLabel("Harness Max Verify Retries:"), c.verifyRetryEntry,
		widget.NewLabel("Stall Window Local / Remote (s):"),
		container.NewGridWithColumns(2, c.stallLocalEntry, c.stallRemoteEntry),
		widget.NewLabel("Worktree Commit Timeout (s):"), c.wtTimeoutEntry,
		c.saveAgentsBtn,
	)

	indexBox := container.NewVBox(
		c.idxEnabledCheck,
		c.idxRemoteEmbedCheck,
		c.idxWarnLbl,
		widget.NewLabel("Max File Bytes (4096–10485760):"), c.idxMaxBytesEntry,
		widget.NewLabel("Max Chunks Per Root (100–500000):"), c.idxMaxChunksEntry,
		widget.NewLabel("Chunk Lines (20–400):"), c.idxChunkLinesEntry,
		widget.NewSeparator(),
		c.activeAICheck,
		widget.NewLabel("Active AI Suggestions / Minute (1–60):"), c.activeAIPerMinEntry,
		c.saveIndexBtn,
	)

	secBox := container.NewVBox(
		c.notifCheck,
		widget.NewLabel("[api] Max Message Bytes (Applies live):"), c.apiMaxMsgEntry,
		widget.NewLabel("[retention] Raw / Plain / Closed / Audit (days):"),
		container.NewGridWithColumns(4, c.retRawEntry, c.retPlainEntry, c.retClosedEntry, c.retAuditEntry),
		c.paneHistCheck,
		c.allowEnvCheck,
		c.secWarnLbl,
		c.rulesCheckBox,
		widget.NewLabel("[update] Rules URL:"), c.rulesURLEntry,
		widget.NewLabel("[otel] Loopback Collector Endpoint:"), c.otelEntry,
		widget.NewLabel("[remote] SSH / umb binaries:"),
		container.NewGridWithColumns(2, c.remoteSSHEntry, c.remoteUmbEntry),
		c.saveSecurityBtn,
	)

	c.itemModels = widget.NewAccordionItem(tr.T("settings.cat_models"), modelsBox)
	c.itemAgents = widget.NewAccordionItem(tr.T("settings.cat_agents"), agentsBox)
	c.itemIndex = widget.NewAccordionItem(tr.T("settings.cat_index"), indexBox)
	c.itemSecurity = widget.NewAccordionItem(tr.T("settings.cat_security"), secBox)

	v.cats = c
	acc := widget.NewAccordion(c.itemModels, c.itemAgents, c.itemIndex, c.itemSecurity)
	acc.MultiOpen = true
	return acc
}

// SetOnRunOnboarding registers the callback invoked when the user clicks "Run Setup Wizard" in Settings.
func (v *SettingsView) SetOnRunOnboarding(fn func()) {
	v.mu.Lock()
	v.onRunOnboarding = fn
	v.mu.Unlock()
}

// SetOnAutoContinueChanged registers a callback notified whenever daemon-side auto_continue
// is loaded or updated so ThreadsView can avoid client-side double-forking (DD-046).
func (v *SettingsView) SetOnAutoContinueChanged(fn func(bool)) {
	v.mu.Lock()
	v.onAutoContinueChanged = fn
	v.mu.Unlock()
}

// LastRestartRequired returns the list of restart-only keys from the last SettingsUpdate call.
func (v *SettingsView) LastRestartRequired() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := make([]string, len(v.lastRestart))
	copy(out, v.lastRestart)
	return out
}

// LoadFullConfig fetches `config.settings.get` from the daemon and populates every settings category.
func (v *SettingsView) LoadFullConfig() error {
	v.mu.Lock()
	b := v.bridge
	c := v.cats
	v.mu.Unlock()
	if b == nil || c == nil {
		return nil
	}
	full, err := b.SettingsGet()
	if err != nil {
		v.setFeedback(fmt.Sprintf("settings load failed: %v", err))
		return err
	}
	v.mu.Lock()
	v.fullConfig = full
	cbAuto := v.onAutoContinueChanged
	v.mu.Unlock()
	if cbAuto != nil {
		cbAuto(full.Settings.AutoContinue)
	}

	s := full.Settings
	m := full.Models
	fyne.Do(func() {
		if full.ConfigDir != "" {
			c.configDirLbl.SetText("Config dir: " + SanitizeLine(full.ConfigDir, 120))
		}
		c.notifCheck.SetChecked(s.NotificationsEnabled)
		if m.Policy != "" {
			c.policySel.SetSelected(m.Policy)
		}
		c.offlineCheck.SetChecked(m.Offline)
		c.maxCostEntry.SetText(fmt.Sprintf("%.2f", m.MaxCostUSDPerThread))
		c.classFastEntry.SetText(strings.Join(m.Classes["fast"], ", "))
		c.classCodeEntry.SetText(strings.Join(m.Classes["code"], ", "))
		c.classPlanEntry.SetText(strings.Join(m.Classes["plan"], ", "))
		c.classEmbEntry.SetText(strings.Join(m.Classes["embed"], ", "))

		c.maxTurnsEntry.SetText(strconv.Itoa(s.MaxConcurrentTurns))
		c.budgetEntry.SetText(strconv.FormatInt(s.DefaultBudgetTokens, 10))
		c.compactEntry.SetText(strconv.FormatInt(s.CompactThresholdTokens, 10))
		c.autoContinueCheck.SetChecked(s.AutoContinue)
		hops := s.AutoContinueMaxHops
		if hops <= 0 {
			hops = 6
		}
		c.autoContinueHopsEntry.SetText(strconv.Itoa(hops))
		c.defaultProfileEntry.SetText(s.DefaultAgentProfile)
		c.defaultSubagentEntry.SetText(s.DefaultSubagentProfile)
		c.doomEntry.SetText(strconv.Itoa(s.HarnessDoomLoopThreshold))
		c.parallelEntry.SetText(strconv.Itoa(s.HarnessReadOnlyParallelLimit))
		c.verifyCmdEntry.SetText(s.HarnessVerifyCommand)
		c.verifyTimeEntry.SetText(strconv.Itoa(s.HarnessVerifyTimeoutS))
		c.verifyRetryEntry.SetText(strconv.Itoa(s.HarnessMaxVerifyRetries))
		c.stallLocalEntry.SetText(strconv.Itoa(s.StallLocalS))
		c.stallRemoteEntry.SetText(strconv.Itoa(s.StallRemoteS))
		c.wtTimeoutEntry.SetText(strconv.Itoa(s.WorktreeCommitTimeoutS))

		c.idxEnabledCheck.SetChecked(s.IndexEnabled)
		c.idxRemoteEmbedCheck.SetChecked(s.IndexAllowRemoteEmbeddings)
		c.idxMaxBytesEntry.SetText(strconv.Itoa(s.IndexMaxFileBytes))
		c.idxMaxChunksEntry.SetText(strconv.Itoa(s.IndexMaxChunksPerRoot))
		c.idxChunkLinesEntry.SetText(strconv.Itoa(s.IndexChunkLines))
		c.activeAICheck.SetChecked(s.ActiveAIEnabled)
		c.activeAIPerMinEntry.SetText(strconv.Itoa(s.ActiveAIPerMinute))

		c.apiMaxMsgEntry.SetText(strconv.Itoa(s.MaxMessageBytes))
		c.retRawEntry.SetText(strconv.Itoa(s.RetentionRawOutputDays))
		c.retPlainEntry.SetText(strconv.Itoa(s.RetentionPlainOutputDays))
		c.retClosedEntry.SetText(strconv.Itoa(s.RetentionClosedStructureDays))
		c.retAuditEntry.SetText(strconv.Itoa(s.RetentionAuditDays))
		c.paneHistCheck.SetChecked(s.PaneHistory)
		c.allowEnvCheck.SetChecked(s.AllowEnvSecrets)
		c.rulesCheckBox.SetChecked(s.RulesCheck)
		c.rulesURLEntry.SetText(s.RulesURL)
		c.otelEntry.SetText(s.OTelEndpoint)
		c.remoteSSHEntry.SetText(s.RemoteSSH)
		c.remoteUmbEntry.SetText(s.RemoteUmb)
	})
	return nil
}

// SaveModelsRouting validates and persists `[router]` and `[classes]` in `models.toml` live.
func (v *SettingsView) SaveModelsRouting() (desktop.SettingsUpdateView, error) {
	c := v.cats
	if c == nil {
		return desktop.SettingsUpdateView{}, nil
	}
	pol := strings.TrimSpace(c.policySel.Selected)
	offline := c.offlineCheck.Checked
	cost, err := parseFloatOrZero(c.maxCostEntry.Text)
	if err != nil {
		v.setFeedback("invalid max_cost_usd_per_thread: " + err.Error())
		return desktop.SettingsUpdateView{}, err
	}
	mp := &desktop.ModelsPatchParams{
		Policy:              &pol,
		Offline:             &offline,
		MaxCostUSDPerThread: &cost,
		Classes: map[string][]string{
			"fast":         splitCSV(c.classFastEntry.Text),
			modelClassCode: splitCSV(c.classCodeEntry.Text),
			"plan":         splitCSV(c.classPlanEntry.Text),
			"embed":        splitCSV(c.classEmbEntry.Text),
		},
	}
	return v.applySettingsUpdate(nil, mp, "desktop settings: update models & routing")
}

// SaveAgentsHarness validates and persists `[agents]`, `[harness]`, `[waits]`, and `[worktrees]`.
func (v *SettingsView) SaveAgentsHarness() (desktop.SettingsUpdateView, error) {
	c := v.cats
	if c == nil {
		return desktop.SettingsUpdateView{}, nil
	}
	turns, err := strconv.Atoi(strings.TrimSpace(c.maxTurnsEntry.Text))
	if err != nil {
		v.setFeedback("invalid max_concurrent_turns")
		return desktop.SettingsUpdateView{}, err
	}
	budget, err := parseInt64OrZero(c.budgetEntry.Text)
	if err != nil {
		v.setFeedback("invalid default_budget_tokens")
		return desktop.SettingsUpdateView{}, err
	}
	compact, err := parseInt64OrZero(c.compactEntry.Text)
	if err != nil {
		v.setFeedback("invalid compact_threshold_tokens")
		return desktop.SettingsUpdateView{}, err
	}
	autoCont := c.autoContinueCheck.Checked
	autoHops := 3
	if rawHops := strings.TrimSpace(c.autoContinueHopsEntry.Text); rawHops != "" {
		parsedHops, parseErr := strconv.Atoi(rawHops)
		if parseErr != nil || parsedHops < 1 || parsedHops > 10 {
			v.setFeedback("invalid auto_continue_max_hops (must be 1..10)")
			return desktop.SettingsUpdateView{}, fmt.Errorf("invalid auto_continue_max_hops: %q", rawHops)
		}
		autoHops = parsedHops
	}
	doom, err := strconv.Atoi(strings.TrimSpace(c.doomEntry.Text))
	if err != nil {
		v.setFeedback("invalid doom_loop_threshold")
		return desktop.SettingsUpdateView{}, err
	}
	par, err := strconv.Atoi(strings.TrimSpace(c.parallelEntry.Text))
	if err != nil {
		v.setFeedback("invalid readonly_parallel_limit")
		return desktop.SettingsUpdateView{}, err
	}
	vTime, err := strconv.Atoi(strings.TrimSpace(c.verifyTimeEntry.Text))
	if err != nil {
		v.setFeedback("invalid verify_timeout_s")
		return desktop.SettingsUpdateView{}, err
	}
	vRetry, err := strconv.Atoi(strings.TrimSpace(c.verifyRetryEntry.Text))
	if err != nil {
		v.setFeedback("invalid max_verify_retries")
		return desktop.SettingsUpdateView{}, err
	}
	stLoc, err := strconv.Atoi(strings.TrimSpace(c.stallLocalEntry.Text))
	if err != nil {
		v.setFeedback("invalid stall_local_s")
		return desktop.SettingsUpdateView{}, err
	}
	stRem, err := strconv.Atoi(strings.TrimSpace(c.stallRemoteEntry.Text))
	if err != nil {
		v.setFeedback("invalid stall_remote_s")
		return desktop.SettingsUpdateView{}, err
	}
	wtSec, err := strconv.Atoi(strings.TrimSpace(c.wtTimeoutEntry.Text))
	if err != nil {
		v.setFeedback("invalid worktrees.commit_timeout")
		return desktop.SettingsUpdateView{}, err
	}
	verifyCmd := strings.TrimSpace(c.verifyCmdEntry.Text)
	defProf := strings.TrimSpace(c.defaultProfileEntry.Text)
	defSub := strings.TrimSpace(c.defaultSubagentEntry.Text)
	sp := &desktop.SettingsPatchParams{
		MaxConcurrentTurns:           &turns,
		DefaultBudgetTokens:          &budget,
		CompactThresholdTokens:       &compact,
		AutoContinue:                 &autoCont,
		AutoContinueMaxHops:          &autoHops,
		DefaultAgentProfile:          &defProf,
		DefaultSubagentProfile:       &defSub,
		HarnessDoomLoopThreshold:     &doom,
		HarnessReadOnlyParallelLimit: &par,
		HarnessVerifyCommand:         &verifyCmd,
		HarnessVerifyTimeoutS:        &vTime,
		HarnessMaxVerifyRetries:      &vRetry,
		StallLocalS:                  &stLoc,
		StallRemoteS:                 &stRem,
		WorktreeCommitTimeoutS:       &wtSec,
	}
	res, err := v.applySettingsUpdate(sp, nil, "desktop settings: update agents & harness")
	if err == nil {
		v.mu.Lock()
		cbAuto := v.onAutoContinueChanged
		v.mu.Unlock()
		if cbAuto != nil {
			cbAuto(res.Settings.AutoContinue)
		}
	}
	return res, err
}

// SaveIndexActiveAI validates and persists `[index]` and `[active_ai]`.
func (v *SettingsView) SaveIndexActiveAI() (desktop.SettingsUpdateView, error) {
	c := v.cats
	if c == nil {
		return desktop.SettingsUpdateView{}, nil
	}
	idxEn := c.idxEnabledCheck.Checked
	idxRem := c.idxRemoteEmbedCheck.Checked
	maxBytes, err := strconv.Atoi(strings.TrimSpace(c.idxMaxBytesEntry.Text))
	if err != nil {
		v.setFeedback("invalid index.max_file_bytes")
		return desktop.SettingsUpdateView{}, err
	}
	maxChunks, err := strconv.Atoi(strings.TrimSpace(c.idxMaxChunksEntry.Text))
	if err != nil {
		v.setFeedback("invalid index.max_chunks_per_root")
		return desktop.SettingsUpdateView{}, err
	}
	chunkLines, err := strconv.Atoi(strings.TrimSpace(c.idxChunkLinesEntry.Text))
	if err != nil {
		v.setFeedback("invalid index.chunk_lines")
		return desktop.SettingsUpdateView{}, err
	}
	aaiEn := c.activeAICheck.Checked
	aaiPM, err := strconv.Atoi(strings.TrimSpace(c.activeAIPerMinEntry.Text))
	if err != nil {
		v.setFeedback("invalid active_ai.per_minute")
		return desktop.SettingsUpdateView{}, err
	}
	sp := &desktop.SettingsPatchParams{
		IndexEnabled:               &idxEn,
		IndexAllowRemoteEmbeddings: &idxRem,
		IndexMaxFileBytes:          &maxBytes,
		IndexMaxChunksPerRoot:      &maxChunks,
		IndexChunkLines:            &chunkLines,
		ActiveAIEnabled:            &aaiEn,
		ActiveAIPerMinute:          &aaiPM,
	}
	return v.applySettingsUpdate(sp, nil, "desktop settings: update index & active_ai")
}

// SaveSecurityAdvanced validates and persists `[notifications]`, `[api]`, `[retention]`, `[experimental]`, `[secrets]`, `[update]`, `[otel]`, and `[remote]`.
func (v *SettingsView) SaveSecurityAdvanced() (desktop.SettingsUpdateView, error) {
	c := v.cats
	if c == nil {
		return desktop.SettingsUpdateView{}, nil
	}
	notif := c.notifCheck.Checked
	apiBytes, err := strconv.Atoi(strings.TrimSpace(c.apiMaxMsgEntry.Text))
	if err != nil {
		v.setFeedback("invalid api.max_message_bytes")
		return desktop.SettingsUpdateView{}, err
	}
	retRaw, err := strconv.Atoi(strings.TrimSpace(c.retRawEntry.Text))
	if err != nil {
		v.setFeedback("invalid retention.raw_output_days")
		return desktop.SettingsUpdateView{}, err
	}
	retPlain, err := strconv.Atoi(strings.TrimSpace(c.retPlainEntry.Text))
	if err != nil {
		v.setFeedback("invalid retention.plain_output_days")
		return desktop.SettingsUpdateView{}, err
	}
	retClosed, err := strconv.Atoi(strings.TrimSpace(c.retClosedEntry.Text))
	if err != nil {
		v.setFeedback("invalid retention.closed_structure_days")
		return desktop.SettingsUpdateView{}, err
	}
	retAudit, err := strconv.Atoi(strings.TrimSpace(c.retAuditEntry.Text))
	if err != nil {
		v.setFeedback("invalid retention.audit_days")
		return desktop.SettingsUpdateView{}, err
	}
	paneHist := c.paneHistCheck.Checked
	allowEnv := c.allowEnvCheck.Checked
	rulesChk := c.rulesCheckBox.Checked
	rulesURL := strings.TrimSpace(c.rulesURLEntry.Text)
	otel := strings.TrimSpace(c.otelEntry.Text)
	rSSH := strings.TrimSpace(c.remoteSSHEntry.Text)
	rUmb := strings.TrimSpace(c.remoteUmbEntry.Text)
	sp := &desktop.SettingsPatchParams{
		NotificationsEnabled:         &notif,
		MaxMessageBytes:              &apiBytes,
		RetentionRawOutputDays:       &retRaw,
		RetentionPlainOutputDays:     &retPlain,
		RetentionClosedStructureDays: &retClosed,
		RetentionAuditDays:           &retAudit,
		PaneHistory:                  &paneHist,
		AllowEnvSecrets:              &allowEnv,
		RulesCheck:                   &rulesChk,
		RulesURL:                     &rulesURL,
		OTelEndpoint:                 &otel,
		RemoteSSH:                    &rSSH,
		RemoteUmb:                    &rUmb,
	}
	return v.applySettingsUpdate(sp, nil, "desktop settings: update security & advanced")
}

func (v *SettingsView) applySettingsUpdate(sp *desktop.SettingsPatchParams, mp *desktop.ModelsPatchParams, msg string) (desktop.SettingsUpdateView, error) {
	v.mu.Lock()
	b := v.bridge
	v.mu.Unlock()
	if b == nil {
		return desktop.SettingsUpdateView{}, nil
	}
	res, err := b.SettingsUpdate(sp, mp, msg)
	if err != nil {
		v.setFeedback("save failed: " + err.Error())
		return desktop.SettingsUpdateView{}, err
	}
	v.mu.Lock()
	v.lastRestart = append([]string(nil), res.RestartRequired...)
	v.mu.Unlock()

	note := "Saved"
	if res.SnapshotRev != "" {
		note += " (snapshot " + res.SnapshotRev + ")"
	}
	if len(res.AppliedLive) > 0 {
		note += " · applied live: " + strings.Join(res.AppliedLive, ", ")
	}
	if len(res.RestartRequired) > 0 {
		note += " · restart daemon for: " + strings.Join(res.RestartRequired, ", ")
	}
	v.setFeedback(note)
	_ = v.RefreshHistory()
	return res, nil
}

func (v *SettingsView) applyCategoryLabels(tr *Translator) {
	if v.cats == nil || tr == nil {
		return
	}
	v.cats.runOnboardingBtn.SetText(tr.T("settings.run_onboarding"))
	v.cats.reloadAllBtn.SetText(tr.T("settings.reload_all"))
	v.cats.idxWarnLbl.SetText(tr.T("settings.warn_remote_embed"))
	v.cats.secWarnLbl.SetText(tr.T("settings.warn_security_opt"))
	v.cats.saveModelsBtn.SetText(tr.T("settings.save_section"))
	v.cats.saveAgentsBtn.SetText(tr.T("settings.save_section"))
	v.cats.saveIndexBtn.SetText(tr.T("settings.save_section"))
	v.cats.saveSecurityBtn.SetText(tr.T("settings.save_section"))
	v.cats.itemModels.Title = tr.T("settings.cat_models")
	v.cats.itemAgents.Title = tr.T("settings.cat_agents")
	v.cats.itemIndex.Title = tr.T("settings.cat_index")
	v.cats.itemSecurity.Title = tr.T("settings.cat_security")
}

func parseFloatOrZero(s string) (float64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	return strconv.ParseFloat(s, 64)
}

func parseInt64OrZero(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	return strconv.ParseInt(s, 10, 64)
}
