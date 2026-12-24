package tui

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

const (
	onbStepWelcome  = 0
	onbStepProvider = 1
	onbStepAgents   = 2
	onbStepIndex    = 3
	onbStepReview   = 4
	onbTotalSteps   = 5

	onbProviderOllama     = "ollama"
	onbDefaultOllamaURL   = "http://127.0.0.1:11434"
	onbDefaultEmbedModel  = "ollama/nomic-embed-text"
	onbPolicyLocalFirst   = "local-first"
	onbDefaultBudget      = int64(200000)
	onbDefaultMaxTurns    = 4
	onbDefaultDesktopDark = "Umbral Dark"
)

var (
	onbLanguages = []string{"en", "es"}
	onbThemes    = []string{onbDefaultDesktopDark, "Umbral Light", "Catppuccin Mocha", "Nord", "Solarized Dark"}
	onbProviders = []string{onbProviderOllama, "anthropic", "openai", "google", "xai", "openrouter", "openai-compat"}
)

type onboardingOverlayView struct {
	loading bool
	saving  bool
	err     error
	notice  string

	step        int
	fieldIdx    int
	editing     bool
	editBuf     string
	editMasked  bool
	editFieldID string

	cfg                    ports.FullConfigView
	language               string
	theme                  string
	offline                bool
	routerPolicy           string
	providerType           string
	providerID             string
	baseURL                string
	apiKey                 string
	defaultModel           string
	defaultBudgetTokens    int64
	maxConcurrentTurns     int
	compactThresholdTokens int64
	indexEnabled           bool
	embedModel             string
	activeAIEnabled        bool
}

type (
	onboardingCheckMsg struct {
		cfg ports.FullConfigView
		err error
	}
	onboardingLoadedMsg struct {
		cfg ports.FullConfigView
		err error
	}
	onboardingCompletedMsg struct {
		res  ports.OnboardingCompleteResult
		skip bool
		err  error
	}
)

// ShouldSuppressOnboarding reports whether automatic first-run onboarding must be skipped
// for explicit `--no-onboarding` or `UMBRAL_NO_ONBOARDING` headless runs (REQ-ONB-003).
func ShouldSuppressOnboarding(noFlag bool, getenv func(string) string) bool {
	if noFlag {
		return true
	}
	if getenv != nil {
		if v := strings.TrimSpace(getenv("UMBRAL_NO_ONBOARDING")); v != "" && v != "0" && !strings.EqualFold(v, "false") {
			return true
		}
	}
	return false
}

// SetNoOnboarding suppresses automatic first-run onboarding display (REQ-ONB-003).
func (m *Model) SetNoOnboarding(skip bool) {
	m.noOnboarding = skip
}

// OnboardingOverlayOpen reports whether the `/onboarding` wizard overlay is open (REQ-ONB-001).
func (m *Model) OnboardingOverlayOpen() bool { return m.agent.onboarding != nil }

func newDefaultOnboardingOverlay() *onboardingOverlayView {
	return &onboardingOverlayView{
		language:            "en",
		theme:               onbDefaultDesktopDark,
		routerPolicy:        onbPolicyLocalFirst,
		providerType:        onbProviderOllama,
		providerID:          onbProviderOllama,
		baseURL:             onbDefaultOllamaURL,
		defaultBudgetTokens: onbDefaultBudget,
		maxConcurrentTurns:  onbDefaultMaxTurns,
		embedModel:          onbDefaultEmbedModel,
	}
}

func (v *onboardingOverlayView) seedFromConfig(cfg ports.FullConfigView) {
	v.cfg = cfg
	if cfg.Settings.DesktopLanguage != "" {
		v.language = cfg.Settings.DesktopLanguage
	}
	if cfg.Settings.DesktopTheme != "" {
		v.theme = cfg.Settings.DesktopTheme
	}
	v.offline = cfg.Models.Offline
	if cfg.Models.Policy != "" {
		v.routerPolicy = cfg.Models.Policy
	}
	if cfg.Settings.DefaultBudgetTokens > 0 {
		v.defaultBudgetTokens = cfg.Settings.DefaultBudgetTokens
	}
	if cfg.Settings.MaxConcurrentTurns > 0 {
		v.maxConcurrentTurns = cfg.Settings.MaxConcurrentTurns
	}
	v.compactThresholdTokens = cfg.Settings.CompactThresholdTokens
	v.indexEnabled = cfg.Settings.IndexEnabled
	v.activeAIEnabled = cfg.Settings.ActiveAIEnabled
	if embeds := cfg.Models.Classes["embed"]; len(embeds) > 0 {
		v.embedModel = embeds[0]
	}
	if code := cfg.Models.Classes["code"]; len(code) > 0 {
		v.defaultModel = code[0]
	}
	if len(cfg.Models.Providers) > 0 {
		p := cfg.Models.Providers[0]
		v.providerID = p.ID
		v.providerType = p.Type
		v.baseURL = p.BaseURL
	} else if cfg.Onboarding.OllamaDetected && len(cfg.Onboarding.OllamaModels) > 0 {
		v.providerID = onbProviderOllama
		v.providerType = onbProviderOllama
		v.baseURL = onbDefaultOllamaURL
		if v.defaultModel == "" {
			chatModel := cfg.Onboarding.OllamaModels[0]
			for _, m := range cfg.Onboarding.OllamaModels {
				if !strings.Contains(strings.ToLower(m), "embed") {
					chatModel = m
					break
				}
			}
			v.defaultModel = onbProviderOllama + "/" + chatModel
		}
		for _, m := range cfg.Onboarding.OllamaModels {
			if strings.Contains(strings.ToLower(m), "embed") {
				v.embedModel = onbProviderOllama + "/" + m
				break
			}
		}
	}
}

func (m *Model) checkOnboardingCmd() tea.Cmd {
	if m.noOnboarding {
		return nil
	}
	cli, ok := m.daemon.(ports.SettingsClient)
	if !ok {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cfg, err := cli.SettingsGet(ctx)
		return onboardingCheckMsg{cfg: cfg, err: err}
	}
}

func (m *Model) openOnboardingView() tea.Cmd {
	m.closeAllAgentOverlays()
	m.agent.open = true
	m.agent.mode = true
	v := newDefaultOnboardingOverlay()
	v.loading = true
	m.agent.onboarding = v
	return m.loadOnboardingConfigCmd()
}

func (m *Model) loadOnboardingConfigCmd() tea.Cmd {
	cli, ok := m.daemon.(ports.SettingsClient)
	if !ok {
		return func() tea.Msg {
			return onboardingLoadedMsg{err: errors.New("daemon client does not support config.settings.*")}
		}
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cfg, err := cli.SettingsGet(ctx)
		return onboardingLoadedMsg{cfg: cfg, err: err}
	}
}

func (m *Model) onboardingChecked(msg onboardingCheckMsg) {
	if msg.err != nil || m.noOnboarding || !msg.cfg.Onboarding.NeedsOnboarding {
		return
	}
	if m.agent.onboarding != nil {
		return
	}
	m.closeAllAgentOverlays()
	m.agent.open = true
	m.agent.mode = true
	v := newDefaultOnboardingOverlay()
	v.seedFromConfig(msg.cfg)
	m.agent.onboarding = v
}

func (m *Model) onboardingLoaded(msg onboardingLoadedMsg) {
	v := m.agent.onboarding
	if v == nil {
		return
	}
	v.loading = false
	if msg.err != nil {
		v.err = msg.err
		return
	}
	v.err = nil
	v.seedFromConfig(msg.cfg)
}

func (m *Model) completeOnboardingCmd(req ports.OnboardingCompleteRequest) tea.Cmd {
	cli, ok := m.daemon.(ports.SettingsClient)
	if !ok {
		return func() tea.Msg {
			return onboardingCompletedMsg{skip: req.Skip, err: errors.New("daemon client does not support config.onboarding.complete")}
		}
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		res, err := cli.OnboardingComplete(ctx, req)
		return onboardingCompletedMsg{res: res, skip: req.Skip, err: err}
	}
}

func (m *Model) onboardingCompleted(msg onboardingCompletedMsg) tea.Cmd {
	v := m.agent.onboarding
	if v != nil {
		v.saving = false
		v.apiKey = "" // Clear secret from memory immediately (Art. 4).
	}
	if msg.err != nil {
		if v != nil {
			v.err = msg.err
		}
		m.status = "onboarding: " + msg.err.Error()
		return nil
	}
	m.agent.onboarding = nil
	if msg.skip {
		m.status = "onboarding skipped — run /onboarding anytime to configure"
		return nil
	}
	if len(msg.res.RestartRequired) > 0 {
		m.status = fmt.Sprintf("onboarding saved (restart umbrald for: %s)", strings.Join(msg.res.RestartRequired, ", "))
	} else {
		m.status = "onboarding complete — configuration saved"
	}
	return m.loadDefaultModelCmd()
}

func (v *onboardingOverlayView) fieldCount() int {
	switch v.step {
	case onbStepWelcome:
		return 3
	case onbStepProvider:
		return 5
	case onbStepAgents:
		return 3
	case onbStepIndex:
		return 3
	default:
		return 0
	}
}

func (v *onboardingOverlayView) buildRequest() (ports.OnboardingCompleteRequest, error) {
	if v.defaultBudgetTokens <= 0 {
		return ports.OnboardingCompleteRequest{}, errors.New("default_budget_tokens must be positive")
	}
	if v.maxConcurrentTurns <= 0 {
		return ports.OnboardingCompleteRequest{}, errors.New("max_concurrent_turns must be positive")
	}
	offline := v.offline
	budget := v.defaultBudgetTokens
	turns := v.maxConcurrentTurns
	compact := v.compactThresholdTokens
	idxEnabled := v.indexEnabled
	activeAI := v.activeAIEnabled
	req := ports.OnboardingCompleteRequest{
		Skip:         false,
		Language:     v.language,
		Theme:        v.theme,
		Offline:      &offline,
		RouterPolicy: v.routerPolicy,
		APIKey:       v.apiKey,
		Settings: &ports.SettingsPatch{
			DefaultBudgetTokens:    &budget,
			MaxConcurrentTurns:     &turns,
			CompactThresholdTokens: &compact,
			IndexEnabled:           &idxEnabled,
			ActiveAIEnabled:        &activeAI,
		},
	}
	if v.providerType != "" {
		pid := v.providerID
		if pid == "" {
			pid = v.providerType
		}
		req.Provider = &ports.ProviderPatch{
			ID:      pid,
			Type:    v.providerType,
			BaseURL: v.baseURL,
		}
	}
	classes := map[string][]string{}
	if v.defaultModel != "" {
		classes["code"] = []string{v.defaultModel}
		if len(v.cfg.Models.Classes["fast"]) == 0 {
			classes["fast"] = []string{v.defaultModel}
		}
		if len(v.cfg.Models.Classes["plan"]) == 0 {
			classes["plan"] = []string{v.defaultModel}
		}
	}
	if v.embedModel != "" {
		classes["embed"] = []string{v.embedModel}
	}
	if len(classes) > 0 {
		req.Classes = classes
	}
	return req, nil
}

func (v *onboardingOverlayView) reviewLines() []string {
	privacy := "Local + Cloud (" + v.routerPolicy + ")"
	if v.offline {
		privacy = "Local-only / Offline"
	}
	keySummary := "none (local / configure later)"
	if v.apiKey != "" {
		keySummary = "stored in OS keyring (never written to TOML)"
	}
	providerLine := "(not configured)"
	if v.providerType != "" {
		providerLine = fmt.Sprintf("%s (%s)", v.providerID, v.providerType)
		if v.baseURL != "" {
			providerLine += " @ " + v.baseURL
		}
	}
	return []string{
		"  Language: " + oneLine(v.language),
		"  Theme: " + oneLine(v.theme),
		"  Privacy: " + oneLine(privacy),
		"  Provider: " + oneLine(providerLine),
		"  Credential: " + keySummary,
		"  Default model: " + oneLine(v.defaultModel),
		fmt.Sprintf("  Agent budget: %d tokens · Max turns: %d · Auto-compact: %d",
			v.defaultBudgetTokens, v.maxConcurrentTurns, v.compactThresholdTokens),
		fmt.Sprintf("  Local Semantic Index: %t (embed: %s)", v.indexEnabled, oneLine(v.embedModel)),
		fmt.Sprintf("  Active AI suggestions: %t", v.activeAIEnabled),
	}
}

func (m *Model) handleOnboardingKey(msg tea.KeyPressMsg) tea.Cmd {
	v := m.agent.onboarding
	if v == nil || v.saving {
		return nil
	}
	key := msg.String()
	if v.editing {
		return m.handleOnboardingEditKey(v, key, msg.Text)
	}
	switch key {
	case keyEsc, "s":
		v.saving = true
		v.apiKey = ""
		v.err = nil
		return m.completeOnboardingCmd(ports.OnboardingCompleteRequest{Skip: true})
	case "b":
		if v.step > 0 {
			v.step--
			v.fieldIdx = 0
			v.err = nil
		}
		return nil
	case keyEnter:
		if v.step < onbTotalSteps-1 {
			v.step++
			v.fieldIdx = 0
			v.err = nil
			return nil
		}
		req, err := v.buildRequest()
		if err != nil {
			v.err = err
			return nil
		}
		v.saving = true
		v.err = nil
		return m.completeOnboardingCmd(req)
	case keyDown, "j", keyTab:
		if n := v.fieldCount(); n > 0 {
			v.fieldIdx = (v.fieldIdx + 1) % n
		}
		return nil
	case keyUp, "k":
		if n := v.fieldCount(); n > 0 {
			v.fieldIdx = (v.fieldIdx - 1 + n) % n
		}
		return nil
	case keySpace, keyRight, "l":
		v.cycleOrToggleField(+1)
		return nil
	case keyLeft, "h":
		v.cycleOrToggleField(-1)
		return nil
	case "e":
		v.startEditField()
		return nil
	case "1", "2", "3", "4":
		if v.step == onbStepProvider {
			idx := int(key[0] - '1')
			if idx >= 0 && idx < len(v.cfg.Onboarding.OllamaModels) {
				modelName := v.cfg.Onboarding.OllamaModels[idx]
				v.providerType = onbProviderOllama
				v.providerID = onbProviderOllama
				v.baseURL = onbDefaultOllamaURL
				v.defaultModel = onbProviderOllama + "/" + modelName
				v.notice = "selected local Ollama model: " + v.defaultModel
			}
		}
		return nil
	}
	return nil
}

func (m *Model) handleOnboardingEditKey(v *onboardingOverlayView, key, text string) tea.Cmd {
	switch key {
	case keyEsc:
		v.editing = false
		v.editBuf = ""
		v.editMasked = false
		return nil
	case keyEnter:
		v.commitEditField()
		v.editing = false
		v.editBuf = ""
		v.editMasked = false
		return nil
	case keyBackspace:
		if len(v.editBuf) > 0 {
			r := []rune(v.editBuf)
			v.editBuf = string(r[:len(r)-1])
		}
		return nil
	default:
		if text != "" {
			v.editBuf += text
		}
		return nil
	}
}

func cycleSlice(list []string, cur string, delta int) string {
	if len(list) == 0 {
		return cur
	}
	idx := 0
	for i, s := range list {
		if s == cur {
			idx = i
			break
		}
	}
	idx = (idx + delta + len(list)) % len(list)
	return list[idx]
}

func (v *onboardingOverlayView) cycleOrToggleField(delta int) {
	switch v.step {
	case onbStepWelcome:
		switch v.fieldIdx {
		case 0:
			v.language = cycleSlice(onbLanguages, v.language, delta)
		case 1:
			v.theme = cycleSlice(onbThemes, v.theme, delta)
		case 2:
			v.offline = !v.offline
			if v.routerPolicy == "" {
				v.routerPolicy = onbPolicyLocalFirst
			}
		}
	case onbStepProvider:
		if v.fieldIdx == 0 {
			prev := v.providerType
			v.providerType = cycleSlice(onbProviders, v.providerType, delta)
			if v.providerID == "" || v.providerID == prev {
				v.providerID = v.providerType
			}
			if v.providerType == onbProviderOllama {
				if v.baseURL == "" {
					v.baseURL = onbDefaultOllamaURL
				}
			} else if v.baseURL == onbDefaultOllamaURL {
				v.baseURL = ""
			}
		}
	case onbStepIndex:
		switch v.fieldIdx {
		case 0:
			v.indexEnabled = !v.indexEnabled
		case 2:
			v.activeAIEnabled = !v.activeAIEnabled
		}
	}
}

func (v *onboardingOverlayView) startEditField() {
	switch v.step {
	case onbStepProvider:
		switch v.fieldIdx {
		case 1:
			v.beginEdit("provider_id", v.providerID, false)
		case 2:
			v.beginEdit("base_url", v.baseURL, false)
		case 3:
			v.beginEdit("api_key", "", true)
		case 4:
			v.beginEdit("default_model", v.defaultModel, false)
		}
	case onbStepAgents:
		switch v.fieldIdx {
		case 0:
			v.beginEdit("budget", strconv.FormatInt(v.defaultBudgetTokens, 10), false)
		case 1:
			v.beginEdit("max_turns", strconv.Itoa(v.maxConcurrentTurns), false)
		case 2:
			v.beginEdit("compact", strconv.FormatInt(v.compactThresholdTokens, 10), false)
		}
	case onbStepIndex:
		if v.fieldIdx == 1 {
			v.beginEdit("embed_model", v.embedModel, false)
		}
	}
}

func (v *onboardingOverlayView) beginEdit(fieldID, initial string, masked bool) {
	v.editing = true
	v.editFieldID = fieldID
	v.editBuf = initial
	v.editMasked = masked
	v.err = nil
}

func (v *onboardingOverlayView) commitEditField() {
	val := strings.TrimSpace(v.editBuf)
	switch v.editFieldID {
	case "provider_id":
		v.providerID = val
	case "base_url":
		v.baseURL = val
	case "api_key":
		v.apiKey = val
	case "default_model":
		v.defaultModel = val
	case "budget":
		if n, err := strconv.ParseInt(val, 10, 64); err == nil && n > 0 {
			v.defaultBudgetTokens = n
		} else {
			v.err = errors.New("budget must be a positive integer")
		}
	case "max_turns":
		if n, err := strconv.Atoi(val); err == nil && n > 0 {
			v.maxConcurrentTurns = n
		} else {
			v.err = errors.New("max_concurrent_turns must be a positive integer")
		}
	case "compact":
		if n, err := strconv.ParseInt(val, 10, 64); err == nil && n >= 0 {
			v.compactThresholdTokens = n
		} else {
			v.err = errors.New("compact_threshold_tokens must be >= 0")
		}
	case "embed_model":
		v.embedModel = val
	}
}

func (m *Model) renderOnboardingLines(width, height int) []string {
	v := m.agent.onboarding
	if v == nil {
		return nil
	}
	rich := m.richChrome
	paint := func(code, s string) string {
		if !rich {
			return s
		}
		return code + s + sgrReset
	}

	stepTitles := []string{
		"Welcome, Appearance & Privacy",
		"AI Provider Setup (OS Keyring)",
		"Agent & Safety Defaults",
		"Local Semantic Index & Active AI",
		"Review & Start",
	}
	lines := []string{
		paint(sgrBold+fgWhite, fmt.Sprintf("└ Umbral Setup Wizard (/onboarding) — Step %d/%d: %s",
			v.step+1, onbTotalSteps, stepTitles[v.step])),
		"",
	}
	if v.loading {
		lines = append(lines, paint(fgMuted, "  Loading configuration & probing local Ollama…"))
	} else if v.saving {
		lines = append(lines, paint(fgMuted, "  Saving preferences & updating OS keyring…"))
	}
	if v.err != nil {
		lines = append(lines, "  Error: "+oneLine(v.err.Error()))
	}
	if v.notice != "" {
		lines = append(lines, "  "+oneLine(v.notice))
	}

	row := func(idx int, label, val string) string {
		prefix := "   "
		if idx == v.fieldIdx {
			prefix = " ▸ "
		}
		return prefix + label + ": " + val
	}

	switch v.step {
	case onbStepWelcome:
		lines = append(lines,
			row(0, "Language (Space/←/→)", v.language),
			row(1, "Theme preset (Space/←/→)", v.theme),
			row(2, "Local-only / Offline mode (Space)", strconv.FormatBool(v.offline)),
		)
	case onbStepProvider:
		if v.cfg.Onboarding.OllamaDetected && len(v.cfg.Onboarding.OllamaModels) > 0 {
			lines = append(lines, paint(sgrBold+fgWhite, fmt.Sprintf("  Ollama detected (%d local models) — press [1-4] to quick-select:", len(v.cfg.Onboarding.OllamaModels))))
			for i, mdl := range v.cfg.Onboarding.OllamaModels {
				if i >= 4 {
					break
				}
				lines = append(lines, fmt.Sprintf("    [%d] %s", i+1, oneLine(mdl)))
			}
			lines = append(lines, "")
		} else {
			lines = append(lines, paint(fgMuted, "  No local Ollama detected on 127.0.0.1:11434 (you can configure any provider or Skip)."))
		}
		keyDisplay := "(not set)"
		if v.apiKey != "" {
			keyDisplay = "******** (staged for OS keyring — never written to TOML)"
		}
		lines = append(lines,
			row(0, "Provider type (Space/←/→)", v.providerType),
			row(1, "Provider ID ([e] edit)", oneLine(v.providerID)),
			row(2, "Base URL ([e] edit)", oneLine(v.baseURL)),
			row(3, "API Key ([e] masked input)", keyDisplay),
			row(4, "Default chat model ([e] edit)", oneLine(v.defaultModel)),
		)
	case onbStepAgents:
		lines = append(lines,
			row(0, "Default budget tokens ([e] edit)", strconv.FormatInt(v.defaultBudgetTokens, 10)),
			row(1, "Max concurrent turns ([e] edit)", strconv.Itoa(v.maxConcurrentTurns)),
			row(2, "Auto-compact threshold ([e] edit, 0=auto)", strconv.FormatInt(v.compactThresholdTokens, 10)),
		)
	case onbStepIndex:
		lines = append(lines,
			row(0, "Enable Local Semantic Code Index (Space)", strconv.FormatBool(v.indexEnabled)),
			row(1, "Embedding model ([e] edit)", oneLine(v.embedModel)),
			row(2, "Enable Active AI suggestions (Space)", strconv.FormatBool(v.activeAIEnabled)),
		)
	case onbStepReview:
		lines = append(lines, v.reviewLines()...)
		lines = append(lines, "", paint(fgMuted, "  Press [Enter] to Save & Start, [b] Back, or [s]/[Esc] Skip."))
	}

	if v.editing {
		shown := v.editBuf
		if v.editMasked {
			shown = strings.Repeat("*", len([]rune(v.editBuf)))
		}
		lines = append(lines, "", paint(sgrBold+fgWhite, "  Edit "+v.editFieldID+": "+shown+"_ (Enter confirm · Esc cancel)"))
	}

	footer := paint(fgMuted, "[↑/↓/Tab] Field  [Space/←/→] Toggle  [e] Edit  [Enter] Next/Save  [b] Back  [s/Esc] Skip")
	room := max(height-2, 1)
	if len(lines) > room {
		lines = lines[:room]
	}
	lines = append(lines, "", footer)
	_ = width
	return fitLines(lines, height)
}
