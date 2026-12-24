package fyneapp

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/internal/desktop"
)

const (
	cmdOnboarding = "/onboarding"

	onbStepWelcome  = 0
	onbStepProvider = 1
	onbStepAgents   = 2
	onbStepIndex    = 3
	onbStepReview   = 4
	onbTotalSteps   = 5

	defaultOllamaURL   = "http://127.0.0.1:11434"
	defaultEmbedModel  = "ollama/nomic-embed-text"
	defaultAgentBudget = int64(200000)
	defaultAgentTurns  = 4
	providerOllama     = "ollama"
	providerAnthropic  = "anthropic"
	providerOpenAI     = "openai"
	providerGoogle     = "google"
	providerXAI        = "xai"
	providerOpenRouter = "openrouter"
	policyLocalFirst   = "local-first"

	authMethodAPIKey = "api_key"
	authMethodOAuth  = "oauth"

	authOptionKeyringLabel = "API Key (OS Keyring)"
	authOptionOAuthLabel   = "OAuth 2.0 (Browser PKCE)"

	modelClassCode = "code"
	oauthFlowPKCE  = "pkce"
	schemeHTTP     = "http"
	schemeHTTPS    = "https"
)

var onboardingProviderTypes = []string{
	providerOllama,
	providerAnthropic,
	providerOpenAI,
	providerGoogle,
	providerXAI,
	providerOpenRouter,
	"openai-compat",
}

type providerPreset struct {
	Label        string
	ID           string
	Type         string
	BaseURL      string
	DefaultModel string
	NeedsKey     bool
	OAuthPreset  string
}

var cloudProviderPresets = []providerPreset{
	{Label: "Anthropic", ID: providerAnthropic, Type: providerAnthropic, BaseURL: "https://api.anthropic.com", DefaultModel: "anthropic/claude-sonnet-4-5", NeedsKey: true},
	{Label: "OpenAI", ID: providerOpenAI, Type: providerOpenAI, BaseURL: "https://api.openai.com/v1", DefaultModel: "openai/gpt-5.2", NeedsKey: true},
	{Label: "Google Gemini", ID: providerGoogle, Type: providerGoogle, BaseURL: "https://generativelanguage.googleapis.com", DefaultModel: "google/gemini-2.5-pro", NeedsKey: true, OAuthPreset: providerGoogle},
	{Label: "Grok (xAI)", ID: providerXAI, Type: providerXAI, BaseURL: "https://api.x.ai/v1", DefaultModel: "xai/grok-4", NeedsKey: true},
	{Label: "OpenRouter", ID: providerOpenRouter, Type: providerOpenRouter, BaseURL: "https://openrouter.ai/api/v1", DefaultModel: "openrouter/anthropic/claude-sonnet-4.5", NeedsKey: true, OAuthPreset: providerOpenRouter},
}

func oauthPresetForProvider(ptype string) (string, bool) {
	if cp, ok := lookupCloudPreset(ptype); ok && cp.OAuthPreset != "" {
		return cp.OAuthPreset, true
	}
	return "", false
}

func lookupCloudPreset(ptype string) (providerPreset, bool) {
	key := strings.ToLower(strings.TrimSpace(ptype))
	for _, p := range cloudProviderPresets {
		if p.Type == key || p.ID == key {
			return p, true
		}
	}
	return providerPreset{}, false
}

func isEmbeddingModelName(name string) bool {
	return strings.Contains(strings.ToLower(name), "embed")
}

// ShouldSuppressOnboarding reports whether automatic first-run Onboarding modal display
// must be suppressed for headless, CI, smoke, or explicit opt-out runs (REQ-ONB-003).
func ShouldSuppressOnboarding(args []string, getenv func(string) string) bool {
	if getenv != nil {
		if strings.TrimSpace(getenv("UMBRAL_DESKTOP_SMOKE")) != "" {
			return true
		}
		if v := strings.TrimSpace(getenv("UMBRAL_NO_ONBOARDING")); v != "" && v != "0" && !strings.EqualFold(v, "false") {
			return true
		}
	}
	for _, arg := range args {
		switch strings.TrimSpace(arg) {
		case "--no-onboarding", "-no-onboarding":
			return true
		}
	}
	return false
}

// OnboardingWizard drives the 5-step guided setup modal for Umbral Desktop (DD-041,
// REQ-ONB-001, REQ-ONB-002, REQ-ONB-003).
type OnboardingWizard struct {
	bridge   BridgeClient
	settings *SettingsView
	i18n     *Translator
	status   *StatusBar
	onDone   func(desktop.OnboardingCompleteView)

	mu                     sync.RWMutex
	step                   int
	loaded                 bool
	cfg                    desktop.FullConfigView
	language               string
	theme                  string
	offline                bool
	routerPolicy           string
	providerID             string
	providerType           string
	baseURL                string
	authMethod             string
	apiKey                 string
	oauthClientID          string
	oauthStartedFor        string
	oauthCompletedFor      string
	defaultModel           string
	openURL                func(*url.URL) error
	defaultBudgetTokens    int64
	maxConcurrentTurns     int
	compactThresholdTokens int64
	indexEnabled           bool
	embedModel             string
	activeAIEnabled        bool
	completed              bool
	skipped                bool
	lastResult             desktop.OnboardingCompleteView
	feedback               string
	open                   bool
	dlg                    dialog.Dialog

	stepHeader  *widget.Label
	body        *fyne.Container
	feedbackLbl *widget.Label
	skipBtn     *widget.Button
	backBtn     *widget.Button
	nextBtn     *widget.Button
	finishBtn   *widget.Button
	content     fyne.CanvasObject
}

// NewOnboardingWizard creates the Desktop Onboarding Wizard controller.
func NewOnboardingWizard(
	bridge BridgeClient,
	settings *SettingsView,
	i18n *Translator,
	status *StatusBar,
	onDone func(desktop.OnboardingCompleteView),
) *OnboardingWizard {
	lang := langEN
	if i18n != nil && i18n.Language() != "" {
		lang = i18n.Language()
	}
	w := &OnboardingWizard{
		bridge:              bridge,
		settings:            settings,
		i18n:                i18n,
		status:              status,
		onDone:              onDone,
		language:            lang,
		theme:               desktop.DefaultPrefs().Theme,
		routerPolicy:        policyLocalFirst,
		providerType:        providerOllama,
		providerID:          providerOllama,
		baseURL:             defaultOllamaURL,
		defaultBudgetTokens: defaultAgentBudget,
		maxConcurrentTurns:  defaultAgentTurns,
		embedModel:          defaultEmbedModel,
	}
	w.stepHeader = widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	w.body = container.NewVBox()
	w.feedbackLbl = widget.NewLabel("")
	w.feedbackLbl.Wrapping = fyne.TextWrapWord

	w.skipBtn = widget.NewButton(w.tr("onb.skip", "Skip"), func() {
		go func() { _, _ = w.Skip() }()
	})
	w.backBtn = widget.NewButton(w.tr("onb.back", "Back"), func() {
		w.Back()
	})
	w.nextBtn = widget.NewButton(w.tr("onb.next", "Next"), func() {
		w.Next()
	})
	w.nextBtn.Importance = widget.HighImportance
	w.finishBtn = widget.NewButton(w.tr("onb.finish", "Save & Start"), func() {
		go func() { _, _ = w.Finish() }()
	})
	w.finishBtn.Importance = widget.HighImportance

	footer := container.NewVBox(
		widget.NewSeparator(),
		w.feedbackLbl,
		container.NewBorder(nil, nil, w.skipBtn, container.NewHBox(w.backBtn, w.nextBtn, w.finishBtn)),
	)
	w.content = container.NewBorder(
		container.NewVBox(w.stepHeader, widget.NewSeparator()),
		footer,
		nil, nil,
		container.NewVScroll(w.body),
	)
	w.renderStep()
	return w
}

func (w *OnboardingWizard) tr(key, fallback string) string {
	if w.i18n == nil {
		return fallback
	}
	s := w.i18n.T(key)
	if s == "" || s == key {
		return fallback
	}
	return s
}

// Load fetches `config.settings.get` and seeds wizard defaults, including local Ollama discovery.
func (w *OnboardingWizard) Load() (desktop.FullConfigView, error) {
	if w.bridge == nil {
		return desktop.FullConfigView{}, nil
	}
	cfg, err := w.bridge.SettingsGet()
	if err != nil {
		return desktop.FullConfigView{}, err
	}
	w.mu.Lock()
	w.cfg = cfg
	w.loaded = true
	if cfg.Settings.DesktopLanguage != "" {
		w.language = cfg.Settings.DesktopLanguage
	}
	if cfg.Settings.DesktopTheme != "" {
		w.theme = cfg.Settings.DesktopTheme
	}
	w.offline = cfg.Models.Offline
	if cfg.Models.Policy != "" {
		w.routerPolicy = cfg.Models.Policy
	}
	if cfg.Settings.DefaultBudgetTokens > 0 {
		w.defaultBudgetTokens = cfg.Settings.DefaultBudgetTokens
	}
	if cfg.Settings.MaxConcurrentTurns > 0 {
		w.maxConcurrentTurns = cfg.Settings.MaxConcurrentTurns
	}
	w.compactThresholdTokens = cfg.Settings.CompactThresholdTokens
	w.indexEnabled = cfg.Settings.IndexEnabled
	w.activeAIEnabled = cfg.Settings.ActiveAIEnabled
	if embeds := cfg.Models.Classes["embed"]; len(embeds) > 0 {
		w.embedModel = embeds[0]
	}
	if code := cfg.Models.Classes[modelClassCode]; len(code) > 0 {
		w.defaultModel = code[0]
	}
	if len(cfg.Models.Providers) > 0 {
		p := cfg.Models.Providers[0]
		w.providerID = p.ID
		w.providerType = p.Type
		w.baseURL = p.BaseURL
	} else if cfg.Onboarding.OllamaDetected && len(cfg.Onboarding.OllamaModels) > 0 {
		w.providerID = providerOllama
		w.providerType = providerOllama
		w.baseURL = defaultOllamaURL
		if w.defaultModel == "" {
			chatModel := cfg.Onboarding.OllamaModels[0]
			for _, m := range cfg.Onboarding.OllamaModels {
				if !isEmbeddingModelName(m) {
					chatModel = m
					break
				}
			}
			w.defaultModel = providerOllama + "/" + chatModel
		}
		for _, m := range cfg.Onboarding.OllamaModels {
			if isEmbeddingModelName(m) {
				w.embedModel = providerOllama + "/" + m
				break
			}
		}
	}
	w.mu.Unlock()
	w.renderStep()
	return cfg, nil
}

// NeedsOnboarding reports whether the loaded daemon state requests first-run onboarding.
func (w *OnboardingWizard) NeedsOnboarding() bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.loaded && w.cfg.Onboarding.NeedsOnboarding
}

// IsOpen reports whether the onboarding modal is currently displayed.
func (w *OnboardingWizard) IsOpen() bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.open
}

// Step returns the 0-based active wizard step (0..4).
func (w *OnboardingWizard) Step() int {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.step
}

// Next advances the wizard by one step (clamped to the final Review step).
func (w *OnboardingWizard) Next() {
	w.mu.Lock()
	if w.step < onbTotalSteps-1 {
		w.step++
	}
	w.mu.Unlock()
	w.renderStep()
}

// Back moves the wizard back one step (clamped to Step 0).
func (w *OnboardingWizard) Back() {
	w.mu.Lock()
	if w.step > 0 {
		w.step--
	}
	w.mu.Unlock()
	w.renderStep()
}

// SetLanguage updates the chosen UI language and previews it live when SettingsView is wired.
func (w *OnboardingWizard) SetLanguage(lang string) {
	lang = strings.ToLower(strings.TrimSpace(lang))
	if lang == "" {
		return
	}
	w.mu.Lock()
	if w.language == lang {
		w.mu.Unlock()
		return
	}
	w.language = lang
	w.mu.Unlock()
	if w.settings != nil {
		_ = w.settings.SetLanguage(lang)
	} else if w.i18n != nil {
		_ = w.i18n.SetLanguage(lang)
	}
	w.renderStep()
}

// SetTheme updates the chosen theme preset and previews it live when SettingsView is wired.
func (w *OnboardingWizard) SetTheme(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	w.mu.Lock()
	if w.theme == name {
		w.mu.Unlock()
		return
	}
	w.theme = name
	w.mu.Unlock()
	if w.settings != nil {
		_ = w.settings.SetTheme(name)
	}
}

// SetOffline toggles Local-only / Offline privacy mode.
func (w *OnboardingWizard) SetOffline(offline bool) {
	w.mu.Lock()
	w.offline = offline
	if w.routerPolicy == "" {
		w.routerPolicy = policyLocalFirst
	}
	w.mu.Unlock()
}

// SelectCloudPreset applies a cloud provider preset (anthropic, openai, google, xai, openrouter),
// clearing any local Ollama URL and disabling offline mode so the provider can be saved cleanly.
func (w *OnboardingWizard) SelectCloudPreset(preset string) {
	p, ok := lookupCloudPreset(preset)
	if !ok {
		return
	}
	w.mu.Lock()
	w.providerID = p.ID
	w.providerType = p.Type
	w.baseURL = p.BaseURL
	w.defaultModel = p.DefaultModel
	w.offline = false
	if _, ok := oauthPresetForProvider(p.Type); !ok {
		w.authMethod = authMethodAPIKey
	} else if w.authMethod == "" {
		w.authMethod = authMethodAPIKey
	}
	if w.routerPolicy == "" {
		w.routerPolicy = policyLocalFirst
	}
	w.mu.Unlock()
	w.renderStep()
}

// SetAuthMethod switches Step 2 authentication between "api_key" and "oauth" (supported for
// OpenRouter and Google Gemini, delta `2026-12-provider-patch-oauth`).
func (w *OnboardingWizard) SetAuthMethod(method string) {
	m := strings.ToLower(strings.TrimSpace(method))
	if m != authMethodOAuth {
		m = authMethodAPIKey
	}
	w.mu.Lock()
	w.authMethod = m
	if m == authMethodOAuth {
		w.apiKey = ""
	}
	w.mu.Unlock()
}

// SetOAuthClientID sets the OAuth 2.0 Client ID (required for Google OAuth PKCE; optional for OpenRouter).
func (w *OnboardingWizard) SetOAuthClientID(clientID string) {
	w.mu.Lock()
	w.oauthClientID = strings.TrimSpace(clientID)
	w.mu.Unlock()
}

// SetOpenURL overrides the browser URL opener used when OAuth login launches (for tests).
func (w *OnboardingWizard) SetOpenURL(fn func(*url.URL) error) {
	w.mu.Lock()
	w.openURL = fn
	w.mu.Unlock()
}

// StartOAuthNow saves the provider's `[providers.oauth]` entry via `config.settings.update`,
// starts `auth.oauth.start`, opens the browser authorization URL immediately, and polls
// until sign-in completes (delta `2026-12-provider-patch-oauth`).
func (w *OnboardingWizard) StartOAuthNow() (desktop.OAuthFlowView, error) {
	if w.bridge == nil {
		return desktop.OAuthFlowView{}, nil
	}
	w.mu.Lock()
	ptype := w.providerType
	pid := w.providerID
	if pid == "" {
		pid = ptype
		w.providerID = pid
	}
	baseURL := w.baseURL
	clientID := strings.TrimSpace(w.oauthClientID)
	openURL := w.openURL
	preset, ok := oauthPresetForProvider(ptype)
	if !ok {
		w.mu.Unlock()
		err := fmt.Errorf("provider %q does not support built-in OAuth", ptype)
		w.setFeedback(err.Error())
		return desktop.OAuthFlowView{}, err
	}
	if preset == providerGoogle && clientID == "" {
		if envID := strings.TrimSpace(os.Getenv("UMBRAL_GOOGLE_OAUTH_CLIENT_ID")); envID != "" {
			clientID = envID
			w.oauthClientID = envID
		} else {
			w.mu.Unlock()
			err := fmt.Errorf("google OAuth requires an OAuth Client ID (set UMBRAL_GOOGLE_OAUTH_CLIENT_ID or enter one below; OpenRouter OAuth needs no Client ID)")
			w.setFeedback(err.Error())
			return desktop.OAuthFlowView{}, err
		}
	}
	if baseURL == "" {
		if cp, found := lookupCloudPreset(ptype); found {
			baseURL = cp.BaseURL
			w.baseURL = baseURL
		}
	}
	w.authMethod = authMethodOAuth
	w.apiKey = ""
	w.mu.Unlock()

	offline := false
	mp := &desktop.ModelsPatchParams{
		Offline: &offline,
		UpsertProvider: &desktop.ProviderPatchParams{
			ID:      pid,
			Type:    ptype,
			BaseURL: baseURL,
			OAuth: &desktop.OAuthPatchParams{
				Preset:   preset,
				Flow:     oauthFlowPKCE,
				ClientID: clientID,
			},
		},
	}
	if _, err := w.bridge.SettingsUpdate(nil, mp, "onboarding: enable oauth "+pid); err != nil {
		w.setFeedback("OAuth setup failed: " + err.Error())
		return desktop.OAuthFlowView{}, err
	}
	flow, err := w.bridge.AuthStartOAuth(pid)
	if err != nil {
		w.setFeedback("OAuth start failed: " + err.Error())
		return desktop.OAuthFlowView{}, err
	}

	w.mu.Lock()
	w.oauthStartedFor = pid
	if flow.State == oauthStateCompleted {
		w.oauthCompletedFor = pid
	}
	w.mu.Unlock()

	if flow.AuthURL != "" {
		if u, parseErr := url.Parse(flow.AuthURL); parseErr == nil && (u.Scheme == schemeHTTPS || u.Scheme == schemeHTTP) {
			if openURL != nil {
				_ = openURL(u)
			} else if app := fyne.CurrentApp(); app != nil {
				_ = app.OpenURL(u)
			}
		}
	}
	if flow.State == oauthStateCompleted {
		w.setFeedback("OAuth sign-in complete for " + SanitizeLine(pid, 32) + " (stored in OS keyring).")
		return flow, nil
	}
	w.setFeedback("Browser opened for " + SanitizeLine(pid, 32) + " OAuth sign-in — waiting for callback...")
	go w.pollOnboardingOAuth(pid, flow.FlowID)
	return flow, nil
}

func (w *OnboardingWizard) pollOnboardingOAuth(providerID, flowID string) {
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.Now().Add(5 * time.Minute)
	for time.Now().Before(deadline) {
		<-ticker.C
		st, err := w.bridge.AuthOAuthStatus(flowID)
		if err != nil {
			w.setFeedback("OAuth check failed: " + SanitizeLine(err.Error(), 120))
			return
		}
		switch st.State {
		case oauthStateCompleted:
			w.mu.Lock()
			w.oauthCompletedFor = providerID
			w.mu.Unlock()
			w.setFeedback("OAuth sign-in complete for " + SanitizeLine(providerID, 32) + " (stored in OS keyring).")
			return
		case oauthStateFailed:
			w.setFeedback("OAuth sign-in failed: " + SanitizeLine(st.Error, 120))
			return
		case oauthStateCancelled:
			w.setFeedback("OAuth sign-in cancelled.")
			return
		}
	}
}

// SetProvider configures the Step 2 provider selection.
func (w *OnboardingWizard) SetProvider(id, ptype, baseURL, defaultModel string) {
	w.mu.Lock()
	w.providerID = strings.TrimSpace(id)
	w.providerType = strings.TrimSpace(ptype)
	if w.providerID == "" {
		w.providerID = w.providerType
	}
	w.baseURL = strings.TrimSpace(baseURL)
	w.defaultModel = strings.TrimSpace(defaultModel)
	w.mu.Unlock()
}

// SetAPIKey stages an API key in memory only for OS Keyring storage on Finish (Art. 4).
func (w *OnboardingWizard) SetAPIKey(secret string) {
	w.mu.Lock()
	w.apiKey = strings.TrimSpace(secret)
	w.mu.Unlock()
}

// SetAgentDefaults updates Step 3 agent defaults.
func (w *OnboardingWizard) SetAgentDefaults(budget int64, maxTurns int, compact int64) {
	w.mu.Lock()
	w.defaultBudgetTokens = budget
	w.maxConcurrentTurns = maxTurns
	w.compactThresholdTokens = compact
	w.mu.Unlock()
}

// SetIndexDefaults updates Step 4 Semantic Index & Active AI defaults.
func (w *OnboardingWizard) SetIndexDefaults(indexEnabled bool, embedModel string, activeAI bool) {
	w.mu.Lock()
	w.indexEnabled = indexEnabled
	w.embedModel = strings.TrimSpace(embedModel)
	w.activeAIEnabled = activeAI
	w.mu.Unlock()
}

// TestConnection verifies the selected provider via `provider.test` or reports Ollama discovery status.
func (w *OnboardingWizard) TestConnection() (string, error) {
	w.mu.RLock()
	pid := w.providerID
	ptype := w.providerType
	ollamaOK := w.cfg.Onboarding.OllamaDetected
	ollamaCount := len(w.cfg.Onboarding.OllamaModels)
	w.mu.RUnlock()

	if pid == "" {
		pid = ptype
	}
	if w.bridge == nil {
		return "", nil
	}
	res, err := w.bridge.ProviderTest(pid)
	if err != nil {
		if ptype == providerOllama && ollamaOK {
			msg := fmt.Sprintf("Local Ollama reachable (%d models detected).", ollamaCount)
			w.setFeedback(msg)
			return msg, nil
		}
		w.setFeedback("Connection check failed: " + err.Error())
		return "", err
	}
	if res.OK {
		msg := fmt.Sprintf("Provider %s OK (%d ms)", SanitizeLine(res.ProviderID, 32), res.LatencyMs)
		w.setFeedback(msg)
		return msg, nil
	}
	msg := fmt.Sprintf("Provider %s failed: %s", SanitizeLine(res.ProviderID, 32), SanitizeLine(res.Error, 120))
	w.setFeedback(msg)
	return msg, fmt.Errorf("%s", msg)
}

// ReviewSummary builds the Step 5 secret-free configuration summary (Art. 4).
func (w *OnboardingWizard) ReviewSummary() string {
	w.mu.RLock()
	defer w.mu.RUnlock()

	privacy := "Local + Cloud (" + w.routerPolicy + ")"
	if w.offline {
		privacy = "Local-only / Offline"
	}
	keySummary := "none (local / configure later)"
	if w.authMethod == authMethodOAuth {
		if preset, ok := oauthPresetForProvider(w.providerType); ok {
			keySummary = fmt.Sprintf("OAuth 2.0 PKCE (%s — browser login, tokens in OS keyring)", preset)
		}
	} else if w.apiKey != "" {
		keySummary = "stored in OS keyring (never written to TOML)"
	}
	providerLine := "(not configured)"
	if w.providerType != "" {
		providerLine = fmt.Sprintf("%s (%s)", w.providerID, w.providerType)
		if w.baseURL != "" {
			providerLine += " @ " + w.baseURL
		}
	}
	return fmt.Sprintf(
		"Language: %s\nTheme: %s\nPrivacy: %s\nProvider: %s\nCredential: %s\nDefault model: %s\nAgent budget: %d tokens · Max concurrent turns: %d · Auto-compact: %d\nLocal Semantic Index: %t (embed: %s)\nActive AI suggestions: %t",
		w.language,
		w.theme,
		privacy,
		providerLine,
		keySummary,
		w.defaultModel,
		w.defaultBudgetTokens,
		w.maxConcurrentTurns,
		w.compactThresholdTokens,
		w.indexEnabled,
		w.embedModel,
		w.activeAIEnabled,
	)
}

// Finish persists all wizard selections via `config.onboarding.complete` (REQ-ONB-002).
func (w *OnboardingWizard) Finish() (desktop.OnboardingCompleteView, error) {
	if w.bridge == nil {
		return desktop.OnboardingCompleteView{}, nil
	}
	w.mu.RLock()
	if w.defaultBudgetTokens <= 0 {
		w.mu.RUnlock()
		err := fmt.Errorf("default_budget_tokens must be positive")
		w.setFeedback(err.Error())
		return desktop.OnboardingCompleteView{}, err
	}
	if w.maxConcurrentTurns <= 0 {
		w.mu.RUnlock()
		err := fmt.Errorf("max_concurrent_turns must be positive")
		w.setFeedback(err.Error())
		return desktop.OnboardingCompleteView{}, err
	}
	offline := w.offline
	budget := w.defaultBudgetTokens
	turns := w.maxConcurrentTurns
	compact := w.compactThresholdTokens
	idxEnabled := w.indexEnabled
	activeAI := w.activeAIEnabled
	req := desktop.OnboardingCompleteParams{
		Skip:         false,
		Language:     w.language,
		Theme:        w.theme,
		Offline:      &offline,
		RouterPolicy: w.routerPolicy,
		APIKey:       w.apiKey,
		Settings: &desktop.SettingsPatchParams{
			DefaultBudgetTokens:    &budget,
			MaxConcurrentTurns:     &turns,
			CompactThresholdTokens: &compact,
			IndexEnabled:           &idxEnabled,
			ActiveAIEnabled:        &activeAI,
		},
	}
	var oauthProviderID string
	if w.providerType != "" {
		pid := w.providerID
		if pid == "" {
			pid = w.providerType
		}
		pp := &desktop.ProviderPatchParams{
			ID:      pid,
			Type:    w.providerType,
			BaseURL: w.baseURL,
		}
		if w.authMethod == authMethodOAuth {
			if preset, ok := oauthPresetForProvider(w.providerType); ok {
				cid := strings.TrimSpace(w.oauthClientID)
				if preset == providerGoogle && cid == "" {
					cid = strings.TrimSpace(os.Getenv("UMBRAL_GOOGLE_OAUTH_CLIENT_ID"))
				}
				if preset == providerGoogle && cid == "" {
					w.mu.RUnlock()
					err := fmt.Errorf("google OAuth requires an OAuth Client ID (or switch Auth Method to API Key)")
					w.setFeedback(err.Error())
					return desktop.OnboardingCompleteView{}, err
				}
				pp.OAuth = &desktop.OAuthPatchParams{
					Preset:   preset,
					Flow:     oauthFlowPKCE,
					ClientID: cid,
				}
				req.APIKey = ""
				if w.oauthStartedFor != pid && w.oauthCompletedFor != pid {
					oauthProviderID = pid
				}
			}
		}
		req.Provider = pp
	}
	classes := map[string][]string{}
	if w.defaultModel != "" {
		classes[modelClassCode] = []string{w.defaultModel}
		if len(w.cfg.Models.Classes["fast"]) == 0 {
			classes["fast"] = []string{w.defaultModel}
		}
		if len(w.cfg.Models.Classes["plan"]) == 0 {
			classes["plan"] = []string{w.defaultModel}
		}
	}
	if w.embedModel != "" {
		classes["embed"] = []string{w.embedModel}
	}
	if len(classes) > 0 {
		req.Classes = classes
	}
	w.mu.RUnlock()

	res, err := w.bridge.OnboardingComplete(req)
	if err != nil {
		w.setFeedback("Save failed: " + err.Error())
		if w.status != nil {
			w.status.ShowError(err)
		}
		return desktop.OnboardingCompleteView{}, err
	}
	w.mu.Lock()
	w.apiKey = "" // Clear secret from memory immediately (Art. 4).
	w.completed = true
	w.lastResult = res
	w.cfg.Onboarding = res.Onboarding
	w.cfg.Settings = res.Settings
	w.cfg.Models = res.Models
	dlg := w.dlg
	openURL := w.openURL
	w.open = false
	w.mu.Unlock()

	if oauthProviderID != "" {
		if flow, oerr := w.bridge.AuthStartOAuth(oauthProviderID); oerr == nil && flow.AuthURL != "" {
			if u, parseErr := url.Parse(flow.AuthURL); parseErr == nil && (u.Scheme == schemeHTTPS || u.Scheme == schemeHTTP) {
				if openURL != nil {
					_ = openURL(u)
				} else if app := fyne.CurrentApp(); app != nil {
					_ = app.OpenURL(u)
				}
			}
		}
	}

	if dlg != nil {
		fyne.Do(dlg.Hide)
	}
	if w.onDone != nil {
		w.onDone(res)
	}
	return res, nil
}

// Skip marks onboarding completed without requiring any provider or key (REQ-ONB-003).
func (w *OnboardingWizard) Skip() (desktop.OnboardingCompleteView, error) {
	if w.bridge == nil {
		w.mu.Lock()
		w.skipped = true
		w.open = false
		dlg := w.dlg
		w.mu.Unlock()
		if dlg != nil {
			fyne.Do(dlg.Hide)
		}
		return desktop.OnboardingCompleteView{}, nil
	}
	res, err := w.bridge.OnboardingComplete(desktop.OnboardingCompleteParams{Skip: true})
	if err != nil {
		w.setFeedback("Skip failed: " + err.Error())
		return desktop.OnboardingCompleteView{}, err
	}
	w.mu.Lock()
	w.apiKey = ""
	w.skipped = true
	w.lastResult = res
	w.cfg.Onboarding = res.Onboarding
	dlg := w.dlg
	w.open = false
	w.mu.Unlock()

	if dlg != nil {
		fyne.Do(dlg.Hide)
	}
	if w.onDone != nil {
		w.onDone(res)
	}
	return res, nil
}

// ShowModal opens the 5-step Onboarding Wizard dialog on win.
func (w *OnboardingWizard) ShowModal(win fyne.Window) {
	if win == nil {
		return
	}
	w.mu.Lock()
	if w.open {
		w.mu.Unlock()
		return
	}
	w.step = onbStepWelcome
	w.open = true
	loaded := w.loaded
	w.mu.Unlock()

	if !loaded && w.bridge != nil {
		go func() { _, _ = w.Load() }()
	}
	w.renderStep()

	fyne.Do(func() {
		d := dialog.NewCustomWithoutButtons(w.tr("onb.title", "Welcome to Umbral — Setup Wizard"), w.content, win)
		d.Resize(fyne.NewSize(720, 560))
		d.SetOnClosed(func() {
			w.mu.Lock()
			wasOpen := w.open
			needs := w.loaded && w.cfg.Onboarding.NeedsOnboarding
			w.open = false
			w.mu.Unlock()
			if wasOpen && needs {
				go func() { _, _ = w.Skip() }()
			}
		})
		w.mu.Lock()
		w.dlg = d
		w.mu.Unlock()
		d.Show()
	})
}

func (w *OnboardingWizard) setFeedback(msg string) {
	w.mu.Lock()
	w.feedback = msg
	w.mu.Unlock()
	fyne.Do(func() { w.feedbackLbl.SetText(msg) })
}

func (w *OnboardingWizard) renderStep() {
	w.mu.RLock()
	step := w.step
	w.mu.RUnlock()

	fyne.Do(func() {
		w.skipBtn.SetText(w.tr("onb.skip", "Skip"))
		w.backBtn.SetText(w.tr("onb.back", "Back"))
		w.nextBtn.SetText(w.tr("onb.next", "Next"))
		w.finishBtn.SetText(w.tr("onb.finish", "Save & Start"))

		var title string
		var content fyne.CanvasObject
		switch step {
		case onbStepWelcome:
			title = fmt.Sprintf("Step 1 / %d — Welcome, Appearance & Privacy", onbTotalSteps)
			content = w.buildStepWelcome()
		case onbStepProvider:
			title = fmt.Sprintf("Step 2 / %d — AI Provider Setup (Keyring-Backed)", onbTotalSteps)
			content = w.buildStepProvider()
		case onbStepAgents:
			title = fmt.Sprintf("Step 3 / %d — Agent & Safety Defaults", onbTotalSteps)
			content = w.buildStepAgents()
		case onbStepIndex:
			title = fmt.Sprintf("Step 4 / %d — Local Semantic Code Index & Active AI", onbTotalSteps)
			content = w.buildStepIndex()
		default:
			title = fmt.Sprintf("Step 5 / %d — Review & Start", onbTotalSteps)
			content = w.buildStepReview()
		}
		w.stepHeader.SetText(title)
		w.body.Objects = []fyne.CanvasObject{content}
		w.body.Refresh()

		if step == 0 {
			w.backBtn.Disable()
		} else {
			w.backBtn.Enable()
		}
		if step == onbTotalSteps-1 {
			w.nextBtn.Hide()
			w.finishBtn.Show()
		} else {
			w.nextBtn.Show()
			w.finishBtn.Hide()
		}
	})
}

func (w *OnboardingWizard) buildStepWelcome() fyne.CanvasObject {
	w.mu.RLock()
	lang := w.language
	themeName := w.theme
	offline := w.offline
	w.mu.RUnlock()

	intro := widget.NewLabel("Umbral is a local-first agentic terminal. Configure your language, theme, and privacy posture below — you can change any setting later via /settings.")
	intro.Wrapping = fyne.TextWrapWord

	langSel := widget.NewSelect([]string{"en", "es"}, nil)
	langSel.SetSelected(lang)
	langSel.OnChanged = func(s string) {
		w.SetLanguage(s)
	}

	themeSel := widget.NewSelect(ThemePresetNames(), nil)
	themeSel.SetSelected(themeName)
	themeSel.OnChanged = func(s string) {
		w.SetTheme(s)
	}

	offlineChk := widget.NewCheck("Local-only / Offline mode (never call remote cloud providers)", nil)
	offlineChk.SetChecked(offline)
	offlineChk.OnChanged = func(b bool) {
		w.SetOffline(b)
	}

	return container.NewVBox(
		intro,
		widget.NewForm(
			widget.NewFormItem(w.tr("settings.language", "Language"), langSel),
			widget.NewFormItem(w.tr("settings.theme", "Theme"), themeSel),
		),
		offlineChk,
	)
}

func (w *OnboardingWizard) buildStepProvider() fyne.CanvasObject {
	w.mu.RLock()
	ptype := w.providerType
	pid := w.providerID
	baseURL := w.baseURL
	authMethod := w.authMethod
	apiKey := w.apiKey
	oauthClientID := w.oauthClientID
	defModel := w.defaultModel
	ollamaOK := w.cfg.Onboarding.OllamaDetected
	ollamaModels := append([]string(nil), w.cfg.Onboarding.OllamaModels...)
	w.mu.RUnlock()
	if authMethod == "" {
		authMethod = authMethodAPIKey
	}

	objs := []fyne.CanvasObject{}
	if ollamaOK && len(ollamaModels) > 0 {
		ollamaNote := widget.NewLabel(fmt.Sprintf("Local Ollama detected (%d models). Click a local model:", len(ollamaModels)))
		ollamaNote.Wrapping = fyne.TextWrapWord
		objs = append(objs, ollamaNote)
		btnRow := container.NewHBox()
		shown := 0
		for _, m := range ollamaModels {
			if isEmbeddingModelName(m) {
				continue
			}
			if shown >= 4 {
				break
			}
			modelName := m
			btnRow.Add(widget.NewButton(modelName, func() {
				w.SetProvider(providerOllama, providerOllama, defaultOllamaURL, providerOllama+"/"+modelName)
				w.renderStep()
			}))
			shown++
		}
		if shown > 0 {
			objs = append(objs, btnRow)
		}
	} else {
		note := widget.NewLabel("No local Ollama models detected on 127.0.0.1:11434. Choose a local or cloud provider below (or click Next/Skip to configure later).")
		note.Wrapping = fyne.TextWrapWord
		objs = append(objs, note)
	}

	cloudNote := widget.NewLabel("Or pick a cloud provider (official API URL pre-filled; OpenRouter & Google Gemini also support OAuth 2.0 browser login):")
	cloudNote.Wrapping = fyne.TextWrapWord
	cloudRow := container.NewHBox()
	for _, cp := range cloudProviderPresets {
		presetType := cp.Type
		cloudRow.Add(widget.NewButton(cp.Label, func() {
			w.SelectCloudPreset(presetType)
		}))
	}
	objs = append(objs, cloudNote, cloudRow, widget.NewSeparator())

	idEntry := widget.NewEntry()
	idEntry.SetText(pid)
	idEntry.OnChanged = func(s string) {
		w.mu.Lock()
		w.providerID = strings.TrimSpace(s)
		w.mu.Unlock()
	}

	urlEntry := widget.NewEntry()
	urlEntry.SetPlaceHolder("Provider API Base URL (e.g. https://api.anthropic.com)")
	urlEntry.SetText(baseURL)
	urlEntry.OnChanged = func(s string) {
		w.mu.Lock()
		w.baseURL = strings.TrimSpace(s)
		w.mu.Unlock()
	}

	keyEntry := widget.NewPasswordEntry()
	keyEntry.SetPlaceHolder("Stored strictly in OS Keyring — never written to TOML (Art. 4)")
	keyEntry.SetText(apiKey)
	keyEntry.OnChanged = func(s string) {
		w.SetAPIKey(s)
	}

	clientIDEntry := widget.NewEntry()
	clientIDEntry.SetPlaceHolder("Google OAuth Client ID (e.g. 123456.apps.googleusercontent.com)")
	clientIDEntry.SetText(oauthClientID)
	clientIDEntry.OnChanged = func(s string) {
		w.SetOAuthClientID(s)
	}

	modelEntry := widget.NewEntry()
	modelEntry.SetPlaceHolder("provider/model (e.g. ollama/qwen2.5-coder:7b or anthropic/claude-sonnet-4-5)")
	modelEntry.SetText(defModel)
	modelEntry.OnChanged = func(s string) {
		w.mu.Lock()
		w.defaultModel = strings.TrimSpace(s)
		w.mu.Unlock()
	}

	typeSel := widget.NewSelect(onboardingProviderTypes, nil)
	typeSel.SetSelected(ptype)
	typeSel.OnChanged = func(s string) {
		w.mu.Lock()
		prevType := w.providerType
		w.providerType = s
		if w.providerID == "" || w.providerID == prevType {
			w.providerID = s
		}
		if s == providerOllama {
			if w.baseURL == "" {
				w.baseURL = defaultOllamaURL
			}
			w.authMethod = authMethodAPIKey
		} else if cp, ok := lookupCloudPreset(s); ok {
			w.offline = false
			if w.baseURL == defaultOllamaURL || w.baseURL == "" || prevType != s {
				w.baseURL = cp.BaseURL
			}
			if w.defaultModel == "" || strings.HasPrefix(w.defaultModel, prevType+"/") {
				w.defaultModel = cp.DefaultModel
			}
			if cp.OAuthPreset == "" {
				w.authMethod = authMethodAPIKey
			}
		} else {
			if w.baseURL == defaultOllamaURL {
				w.baseURL = ""
			}
			w.authMethod = authMethodAPIKey
		}
		w.mu.Unlock()
		w.renderStep()
	}

	formItems := []*widget.FormItem{
		widget.NewFormItem("Provider Type", typeSel),
		widget.NewFormItem("Provider ID", idEntry),
		widget.NewFormItem("Base URL", urlEntry),
	}

	oauthPreset, hasOAuth := oauthPresetForProvider(ptype)
	if hasOAuth {
		authSel := widget.NewSelect([]string{authOptionKeyringLabel, authOptionOAuthLabel}, nil)
		if authMethod == authMethodOAuth {
			authSel.SetSelected(authOptionOAuthLabel)
		} else {
			authSel.SetSelected(authOptionKeyringLabel)
		}
		authSel.OnChanged = func(choice string) {
			if choice == authOptionOAuthLabel {
				w.SetAuthMethod(authMethodOAuth)
				w.renderStep()
				// Auto-launch browser OAuth immediately when no extra Client ID is needed
				// (OpenRouter PKCE, or Google when Client ID / env var is already set).
				w.mu.RLock()
				cid := strings.TrimSpace(w.oauthClientID)
				w.mu.RUnlock()
				if oauthPreset == providerOpenRouter || cid != "" || strings.TrimSpace(os.Getenv("UMBRAL_GOOGLE_OAUTH_CLIENT_ID")) != "" {
					go func() { _, _ = w.StartOAuthNow() }()
				}
			} else {
				w.SetAuthMethod(authMethodAPIKey)
				w.renderStep()
			}
		}
		formItems = append(formItems, widget.NewFormItem("Auth Method", authSel))
	}

	var actionBtns []fyne.CanvasObject
	if hasOAuth && authMethod == authMethodOAuth {
		if oauthPreset == providerGoogle {
			gNote := widget.NewLabel("Google's OAuth server requires a registered Desktop OAuth Client ID (or set UMBRAL_GOOGLE_OAUTH_CLIENT_ID). For zero-config browser OAuth, choose OpenRouter, or switch Google to API Key.")
			gNote.Wrapping = fyne.TextWrapWord
			formItems = append(formItems,
				widget.NewFormItem("OAuth Client ID", clientIDEntry),
				widget.NewFormItem("Note", gNote),
			)
		} else {
			orNote := widget.NewLabel("OpenRouter PKCE launches automatically in your browser (no Client ID required) and stores the resulting key in OS Keyring.")
			orNote.Wrapping = fyne.TextWrapWord
			formItems = append(formItems, widget.NewFormItem("OAuth Login", orNote))
		}
		actionBtns = append(actionBtns, widget.NewButton("Sign in via Browser (OAuth)", func() {
			go func() { _, _ = w.StartOAuthNow() }()
		}))
	} else {
		formItems = append(formItems, widget.NewFormItem("API Key (OS Keyring)", keyEntry))
	}
	formItems = append(formItems, widget.NewFormItem("Default Chat Model", modelEntry))

	testBtn := widget.NewButton(w.tr("onb.test_conn", "Test Connection"), func() {
		go func() { _, _ = w.TestConnection() }()
	})
	actionBtns = append(actionBtns, testBtn)

	objs = append(objs,
		widget.NewForm(formItems...),
		container.NewHBox(actionBtns...),
	)
	return container.NewVBox(objs...)
}

func (w *OnboardingWizard) buildStepAgents() fyne.CanvasObject {
	w.mu.RLock()
	budget := w.defaultBudgetTokens
	turns := w.maxConcurrentTurns
	compact := w.compactThresholdTokens
	w.mu.RUnlock()

	note := widget.NewLabel("Set safe defaults for agent token budgets and parallel turns. Changes apply on daemon reload/restart.")
	note.Wrapping = fyne.TextWrapWord

	budgetEntry := widget.NewEntry()
	budgetEntry.SetText(strconv.FormatInt(budget, 10))
	budgetEntry.OnChanged = func(s string) {
		if n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
			w.mu.Lock()
			w.defaultBudgetTokens = n
			w.mu.Unlock()
		}
	}

	turnsEntry := widget.NewEntry()
	turnsEntry.SetText(strconv.Itoa(turns))
	turnsEntry.OnChanged = func(s string) {
		if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
			w.mu.Lock()
			w.maxConcurrentTurns = n
			w.mu.Unlock()
		}
	}

	compactEntry := widget.NewEntry()
	compactEntry.SetText(strconv.FormatInt(compact, 10))
	compactEntry.OnChanged = func(s string) {
		if n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
			w.mu.Lock()
			w.compactThresholdTokens = n
			w.mu.Unlock()
		}
	}

	return container.NewVBox(
		note,
		widget.NewForm(
			widget.NewFormItem("Default Budget (tokens)", budgetEntry),
			widget.NewFormItem("Max Concurrent Turns", turnsEntry),
			widget.NewFormItem("Auto-Compact Threshold (0 = auto)", compactEntry),
		),
	)
}

func (w *OnboardingWizard) buildStepIndex() fyne.CanvasObject {
	w.mu.RLock()
	idxEnabled := w.indexEnabled
	embedModel := w.embedModel
	activeAI := w.activeAIEnabled
	w.mu.RUnlock()

	note := widget.NewLabel("Local Semantic Code Index stays 100% on-device using SQLite FTS5 + local embeddings (Art. 4).")
	note.Wrapping = fyne.TextWrapWord

	idxChk := widget.NewCheck("Enable Local Semantic Code Index ([index] enabled)", nil)
	idxChk.SetChecked(idxEnabled)
	idxChk.OnChanged = func(b bool) {
		w.mu.Lock()
		w.indexEnabled = b
		w.mu.Unlock()
	}

	embedEntry := widget.NewEntry()
	embedEntry.SetPlaceHolder(defaultEmbedModel)
	embedEntry.SetText(embedModel)
	embedEntry.OnChanged = func(s string) {
		w.mu.Lock()
		w.embedModel = strings.TrimSpace(s)
		w.mu.Unlock()
	}

	activeChk := widget.NewCheck("Enable Active AI suggestions ([active_ai] enabled)", nil)
	activeChk.SetChecked(activeAI)
	activeChk.OnChanged = func(b bool) {
		w.mu.Lock()
		w.activeAIEnabled = b
		w.mu.Unlock()
	}

	return container.NewVBox(
		note,
		idxChk,
		widget.NewForm(widget.NewFormItem("Embedding Model ([classes] embed)", embedEntry)),
		activeChk,
	)
}

func (w *OnboardingWizard) buildStepReview() fyne.CanvasObject {
	summary := widget.NewLabel(w.ReviewSummary())
	summary.Wrapping = fyne.TextWrapWord
	note := widget.NewLabel("Clicking 'Save & Start' writes non-secret preferences to config.toml/models.toml, stores any API key strictly in your OS Keyring, and creates a local config snapshot.")
	note.Wrapping = fyne.TextWrapWord
	return container.NewVBox(summary, widget.NewSeparator(), note)
}
