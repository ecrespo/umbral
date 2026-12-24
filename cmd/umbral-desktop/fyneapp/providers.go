package fyneapp

import (
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/internal/desktop"
)

const (
	providerKindKeyring = "keyring"
	providerKindOAuth   = "oauth"

	oauthStateCompleted = "completed"
	oauthStateFailed    = "failed"
	oauthStateCancelled = "cancelled"
)

// ProvidersView renders the Providers & Auth side-panel tab in Fyne Desktop (REQ-DSK-005).
// API keys are entered strictly through masked PasswordEntry fields and never rendered or
// logged in clear text; OAuth 2.0 flows poll in the background and marshal UI updates via
// fyne.Do.
type ProvidersView struct {
	bridge       BridgeClient
	status       *StatusBar
	pollInterval time.Duration
	openURL      func(*url.URL) error

	root    *fyne.Container
	listBox *fyne.Container

	// uiMu serializes state and widget mutations across both the real Fyne event loop and
	// Fyne's headless test driver where fyne.Do runs on the caller's goroutine.
	uiMu          sync.Mutex
	providers     []desktop.ProviderAuthView
	keyFormFor    string
	keyEntry      *widget.Entry
	addFormOpen   bool
	addType       string
	addID         string
	addURL        string
	addModel      string
	addAuthMethod string
	addClientID   string
	addKeyEntry   *widget.Entry
	activeFlows   map[string]desktop.OAuthFlowView
	testResults   map[string]desktop.ProviderTestResult

	pollMu     sync.Mutex
	pollCancel map[string]chan struct{}
	pollWG     sync.WaitGroup
}

// NewProvidersView builds a ProvidersView backed by bridge.
func NewProvidersView(bridge BridgeClient, status *StatusBar) *ProvidersView {
	v := &ProvidersView{
		bridge:       bridge,
		status:       status,
		pollInterval: 300 * time.Millisecond,
		activeFlows:  make(map[string]desktop.OAuthFlowView),
		testResults:  make(map[string]desktop.ProviderTestResult),
		pollCancel:   make(map[string]chan struct{}),
		listBox:      container.NewVBox(),
	}
	v.openURL = func(u *url.URL) error {
		if app := fyne.CurrentApp(); app != nil {
			return app.OpenURL(u)
		}
		return nil
	}

	actions := container.NewHBox(
		widget.NewButton("+ Add Provider", func() { v.OpenAddProviderForm() }),
		widget.NewButton("Reload Config", func() { _ = v.ReloadConfig() }),
		widget.NewButton("Refresh", func() { _ = v.Refresh() }),
	)
	header := container.NewBorder(
		nil, nil,
		widget.NewLabelWithStyle("Providers & Auth", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		actions,
	)
	v.root = container.NewBorder(header, nil, nil, nil, container.NewVScroll(v.listBox))
	return v
}

// SetPollInterval overrides the OAuth polling interval (used in tests).
func (v *ProvidersView) SetPollInterval(d time.Duration) {
	v.pollInterval = d
}

// SetOpenURL overrides the browser URL opener (used in tests).
func (v *ProvidersView) SetOpenURL(fn func(*url.URL) error) {
	v.openURL = fn
}

// KeyEntryMasked reports whether the active API key form uses a masked password input.
func (v *ProvidersView) KeyEntryMasked() bool {
	v.uiMu.Lock()
	defer v.uiMu.Unlock()
	return v.keyEntry != nil && v.keyEntry.Password
}

// Object returns the root canvas object for the Providers tab.
func (v *ProvidersView) Object() fyne.CanvasObject { return v.root }

// Close stops all background OAuth polling goroutines and waits for them to exit cleanly.
func (v *ProvidersView) Close() {
	v.pollMu.Lock()
	for id, ch := range v.pollCancel {
		close(ch)
		delete(v.pollCancel, id)
	}
	v.pollMu.Unlock()
	v.pollWG.Wait()
}

// Providers returns the most recently loaded provider auth views.
func (v *ProvidersView) Providers() []desktop.ProviderAuthView {
	v.uiMu.Lock()
	defer v.uiMu.Unlock()
	out := make([]desktop.ProviderAuthView, len(v.providers))
	copy(out, v.providers)
	return out
}

// ActiveFlow returns the in-flight OAuth flow for providerID, if any.
func (v *ProvidersView) ActiveFlow(providerID string) (desktop.OAuthFlowView, bool) {
	v.uiMu.Lock()
	defer v.uiMu.Unlock()
	f, ok := v.activeFlows[providerID]
	return f, ok
}

// LastTestResult returns the most recent connectivity test result for providerID, if any.
func (v *ProvidersView) LastTestResult(providerID string) (desktop.ProviderTestResult, bool) {
	v.uiMu.Lock()
	defer v.uiMu.Unlock()
	r, ok := v.testResults[providerID]
	return r, ok
}

// Refresh loads `auth.status` and redraws the provider list.
func (v *ProvidersView) Refresh() error {
	list, err := v.bridge.AuthStatus()
	if err != nil {
		v.setStatus("auth status failed: " + SanitizeLine(err.Error(), 120))
		return err
	}
	v.uiMu.Lock()
	v.providers = list
	v.rebuildListLocked()
	v.uiMu.Unlock()
	return nil
}

// ReloadConfig validates and live-reloads `config.toml` and `models.toml`, then refreshes.
func (v *ProvidersView) ReloadConfig() error {
	if err := v.bridge.ConfigReload(); err != nil {
		v.setStatus("config reload failed: " + SanitizeLine(err.Error(), 120))
		return err
	}
	v.setStatus("configuration reloaded")
	return v.Refresh()
}

// OpenKeyForm opens the masked PasswordEntry form for providerID.
func (v *ProvidersView) OpenKeyForm(providerID string) {
	v.uiMu.Lock()
	v.keyFormFor = providerID
	entry := widget.NewPasswordEntry()
	entry.SetPlaceHolder("Paste API key (stored in OS keyring)")
	v.keyEntry = entry
	v.rebuildListLocked()
	v.uiMu.Unlock()
}

// OpenAddProviderForm toggles the inline Add Provider form for local or cloud providers
// (Anthropic, OpenAI, Google Gemini, Grok/xAI, OpenRouter, Ollama).
func (v *ProvidersView) OpenAddProviderForm() {
	v.uiMu.Lock()
	v.addFormOpen = !v.addFormOpen
	if v.addFormOpen && v.addType == "" {
		p := cloudProviderPresets[0]
		v.addType = p.Type
		v.addID = p.ID
		v.addURL = p.BaseURL
		v.addModel = p.DefaultModel
		v.addAuthMethod = authMethodAPIKey
	}
	if v.addFormOpen {
		entry := widget.NewPasswordEntry()
		entry.SetPlaceHolder("Paste API key (stored strictly in OS keyring, never in TOML)")
		v.addKeyEntry = entry
	} else {
		if v.addKeyEntry != nil {
			v.addKeyEntry.SetText("")
		}
		v.addKeyEntry = nil
	}
	v.rebuildListLocked()
	v.uiMu.Unlock()
}

// AddProvider persists a local or cloud provider in models.toml (using a keyring:<path>
// reference, never plaintext credentials) and stores apiKey in the OS keyring when provided
// (Art. 4, REQ-DSK-005).
func (v *ProvidersView) AddProvider(id, ptype, baseURL, apiKey, defaultModel string) error {
	id = strings.TrimSpace(id)
	ptype = strings.TrimSpace(ptype)
	baseURL = strings.TrimSpace(baseURL)
	secret := strings.TrimSpace(apiKey)
	defaultModel = strings.TrimSpace(defaultModel)

	v.uiMu.Lock()
	if v.addKeyEntry != nil {
		v.addKeyEntry.SetText("")
	}
	v.uiMu.Unlock()

	if ptype == "" {
		v.setStatus("provider type is required")
		return fmt.Errorf("provider type is required")
	}
	if id == "" {
		id = ptype
	}
	if ptype == providerOllama && baseURL == "" {
		baseURL = defaultOllamaURL
	}

	up := &desktop.ProviderPatchParams{
		ID:      id,
		Type:    ptype,
		BaseURL: baseURL,
	}
	isLocal := ptype == providerOllama || ptype == "lmstudio" || ptype == "llamacpp" || ptype == "yzma"
	if !isLocal || secret != "" {
		up.APIKeyRef = "keyring:umbral/" + id
	}

	mp := &desktop.ModelsPatchParams{
		UpsertProvider: up,
	}
	if !isLocal {
		offline := false
		mp.Offline = &offline
	}
	if defaultModel != "" {
		mp.Classes = map[string][]string{
			modelClassCode: {defaultModel},
		}
	}
	if _, err := v.bridge.SettingsUpdate(nil, mp, "providers: add "+id); err != nil {
		v.setStatus("add provider failed: " + SanitizeLine(err.Error(), 120))
		return err
	}
	if secret != "" {
		if err := v.bridge.AuthSetKey(id, secret); err != nil {
			v.setStatus("provider saved, but keyring store failed: " + SanitizeLine(err.Error(), 120))
			return err
		}
	}
	v.uiMu.Lock()
	v.addFormOpen = false
	v.addKeyEntry = nil
	v.rebuildListLocked()
	v.uiMu.Unlock()
	v.setStatus("added provider " + SanitizeLine(id, 40) + " (" + SanitizeLine(ptype, 24) + ")")
	return v.Refresh()
}

// AddProviderOAuth persists a provider configured for OAuth 2.0 PKCE (OpenRouter or Google
// Gemini, delta `2026-12-provider-patch-oauth`), refreshes the list, and launches browser
// OAuth login via `auth.oauth.start`.
func (v *ProvidersView) AddProviderOAuth(id, ptype, baseURL, preset, clientID, defaultModel string) (desktop.OAuthFlowView, error) {
	id = strings.TrimSpace(id)
	ptype = strings.TrimSpace(ptype)
	baseURL = strings.TrimSpace(baseURL)
	preset = strings.TrimSpace(preset)
	clientID = strings.TrimSpace(clientID)
	defaultModel = strings.TrimSpace(defaultModel)

	if ptype == "" {
		v.setStatus("provider type is required")
		return desktop.OAuthFlowView{}, fmt.Errorf("provider type is required")
	}
	if id == "" {
		id = ptype
	}
	if preset == "" {
		var ok bool
		preset, ok = oauthPresetForProvider(ptype)
		if !ok {
			v.setStatus("OAuth is supported for OpenRouter and Google Gemini")
			return desktop.OAuthFlowView{}, fmt.Errorf("provider %q does not have a built-in OAuth preset", ptype)
		}
	}
	if preset == providerGoogle && clientID == "" {
		v.setStatus("Google OAuth requires an OAuth Client ID")
		return desktop.OAuthFlowView{}, fmt.Errorf("google OAuth requires an OAuth Client ID")
	}
	if baseURL == "" {
		if cp, ok := lookupCloudPreset(ptype); ok {
			baseURL = cp.BaseURL
		}
	}

	offline := false
	mp := &desktop.ModelsPatchParams{
		Offline: &offline,
		UpsertProvider: &desktop.ProviderPatchParams{
			ID:      id,
			Type:    ptype,
			BaseURL: baseURL,
			OAuth: &desktop.OAuthPatchParams{
				Preset:   preset,
				Flow:     oauthFlowPKCE,
				ClientID: clientID,
			},
		},
	}
	if defaultModel != "" {
		mp.Classes = map[string][]string{
			modelClassCode: {defaultModel},
		}
	}
	if _, err := v.bridge.SettingsUpdate(nil, mp, "providers: add oauth "+id); err != nil {
		v.setStatus("add OAuth provider failed: " + SanitizeLine(err.Error(), 120))
		return desktop.OAuthFlowView{}, err
	}
	v.uiMu.Lock()
	v.addFormOpen = false
	v.addKeyEntry = nil
	v.rebuildListLocked()
	v.uiMu.Unlock()
	_ = v.Refresh()
	return v.StartOAuth(id)
}

// SaveKey stores secret in the OS keyring for providerID, clears the form, and refreshes.
func (v *ProvidersView) SaveKey(providerID, secret string) error {
	trimmed := strings.TrimSpace(secret)
	v.uiMu.Lock()
	if v.keyEntry != nil {
		v.keyEntry.SetText("")
	}
	v.uiMu.Unlock()
	if trimmed == "" {
		v.setStatus("API key must not be empty")
		return fmt.Errorf("empty API key")
	}
	if err := v.bridge.AuthSetKey(providerID, trimmed); err != nil {
		v.setStatus("set key failed: " + SanitizeLine(err.Error(), 120))
		return err
	}
	v.uiMu.Lock()
	v.keyFormFor = ""
	v.keyEntry = nil
	v.uiMu.Unlock()
	v.setStatus("stored API key for " + SanitizeLine(providerID, 40) + " in OS keyring")
	return v.Refresh()
}

// DeleteKey removes the stored API key for providerID and refreshes.
func (v *ProvidersView) DeleteKey(providerID string) error {
	if err := v.bridge.AuthDeleteKey(providerID); err != nil {
		v.setStatus("delete key failed: " + SanitizeLine(err.Error(), 120))
		return err
	}
	v.setStatus("removed API key for " + SanitizeLine(providerID, 40))
	return v.Refresh()
}

// Logout revokes/deletes the OAuth or keyring credential for providerID and refreshes.
func (v *ProvidersView) Logout(providerID string) error {
	if err := v.bridge.AuthLogout(providerID); err != nil {
		v.setStatus("logout failed: " + SanitizeLine(err.Error(), 120))
		return err
	}
	v.stopPolling(providerID)
	v.uiMu.Lock()
	delete(v.activeFlows, providerID)
	v.uiMu.Unlock()
	v.setStatus("logged out " + SanitizeLine(providerID, 40))
	return v.Refresh()
}

// TestProvider probes providerID via `provider.test` and displays latency and model count.
func (v *ProvidersView) TestProvider(providerID string) (desktop.ProviderTestResult, error) {
	res, err := v.bridge.ProviderTest(providerID)
	if err != nil {
		v.setStatus("provider test failed: " + SanitizeLine(err.Error(), 120))
		return desktop.ProviderTestResult{}, err
	}
	v.uiMu.Lock()
	v.testResults[providerID] = res
	v.rebuildListLocked()
	v.uiMu.Unlock()
	if res.OK {
		v.setStatus(fmt.Sprintf("%s OK (%d models, %d ms)", SanitizeLine(providerID, 40), res.ModelsCount, res.LatencyMs))
	} else {
		v.setStatus(fmt.Sprintf("%s failed: %s", SanitizeLine(providerID, 40), SanitizeLine(res.Error, 100)))
	}
	return res, nil
}

// StartOAuth initiates a daemon-owned OAuth 2.0 flow for providerID, opens the auth URL if
// present, and starts background status polling marshaled via fyne.Do.
func (v *ProvidersView) StartOAuth(providerID string) (desktop.OAuthFlowView, error) {
	flow, err := v.bridge.AuthStartOAuth(providerID)
	if err != nil {
		v.setStatus("OAuth start failed: " + SanitizeLine(err.Error(), 120))
		return desktop.OAuthFlowView{}, err
	}
	v.uiMu.Lock()
	v.activeFlows[providerID] = flow
	v.rebuildListLocked()
	v.uiMu.Unlock()
	if flow.AuthURL != "" && v.openURL != nil {
		if u, parseErr := url.Parse(flow.AuthURL); parseErr == nil && (u.Scheme == schemeHTTPS || u.Scheme == schemeHTTP) {
			_ = v.openURL(u)
		}
	}
	v.setStatus("started OAuth login for " + SanitizeLine(providerID, 40))
	if !isTerminalOAuthState(flow.State) {
		v.startPolling(providerID, flow.FlowID)
	}
	return flow, nil
}

// CancelOAuth cancels an active OAuth flow for providerID.
func (v *ProvidersView) CancelOAuth(providerID string) error {
	v.uiMu.Lock()
	flow, ok := v.activeFlows[providerID]
	v.uiMu.Unlock()
	if !ok {
		return nil
	}
	v.stopPolling(providerID)
	err := v.bridge.AuthCancelOAuth(flow.FlowID)
	v.uiMu.Lock()
	delete(v.activeFlows, providerID)
	v.rebuildListLocked()
	v.uiMu.Unlock()
	if err != nil {
		v.setStatus("cancel OAuth failed: " + SanitizeLine(err.Error(), 120))
		return err
	}
	v.setStatus("cancelled OAuth login for " + SanitizeLine(providerID, 40))
	return nil
}

func (v *ProvidersView) startPolling(providerID, flowID string) {
	v.stopPolling(providerID)
	stop := make(chan struct{})
	v.pollMu.Lock()
	v.pollCancel[providerID] = stop
	v.pollMu.Unlock()

	interval := v.pollInterval
	if interval <= 0 {
		interval = 300 * time.Millisecond
	}
	v.pollWG.Add(1)
	go func() {
		defer v.pollWG.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				st, err := v.bridge.AuthOAuthStatus(flowID)
				if err != nil {
					v.stopPolling(providerID)
					fyne.Do(func() {
						v.uiMu.Lock()
						delete(v.activeFlows, providerID)
						v.rebuildListLocked()
						v.uiMu.Unlock()
						v.setStatus("OAuth poll failed: " + SanitizeLine(err.Error(), 120))
					})
					return
				}
				if isTerminalOAuthState(st.State) {
					v.stopPolling(providerID)
					var refreshed []desktop.ProviderAuthView
					var refreshErr error
					if st.State == oauthStateCompleted {
						refreshed, refreshErr = v.bridge.AuthStatus()
					}
					fyne.Do(func() {
						v.uiMu.Lock()
						delete(v.activeFlows, providerID)
						if st.State == oauthStateCompleted && refreshErr == nil {
							v.providers = refreshed
						}
						v.rebuildListLocked()
						v.uiMu.Unlock()
						switch st.State {
						case oauthStateCompleted:
							v.setStatus("signed in to " + SanitizeLine(providerID, 40))
						case oauthStateFailed:
							v.setStatus("OAuth login failed: " + SanitizeLine(st.Error, 100))
						default:
							v.setStatus("OAuth login cancelled")
						}
					})
					return
				}
				fyne.Do(func() {
					v.uiMu.Lock()
					v.activeFlows[providerID] = st
					v.rebuildListLocked()
					v.uiMu.Unlock()
				})
			}
		}
	}()
}

func (v *ProvidersView) stopPolling(providerID string) {
	v.pollMu.Lock()
	defer v.pollMu.Unlock()
	if ch, ok := v.pollCancel[providerID]; ok {
		close(ch)
		delete(v.pollCancel, providerID)
	}
}

func isTerminalOAuthState(state string) bool {
	return state == oauthStateCompleted || state == oauthStateFailed || state == oauthStateCancelled
}

func (v *ProvidersView) setStatus(msg string) {
	if v.status != nil {
		v.uiMu.Lock()
		v.status.SetStatus(msg)
		v.uiMu.Unlock()
	}
}

func (v *ProvidersView) rebuildListLocked() {
	v.listBox.Objects = nil
	if v.addFormOpen {
		v.listBox.Add(v.buildAddProviderFormLocked())
		v.listBox.Add(widget.NewSeparator())
	}
	if len(v.providers) == 0 {
		v.listBox.Add(widget.NewLabel("No model providers configured in models.toml. Click '+ Add Provider' to add Anthropic, OpenAI, Google Gemini, Grok (xAI), OpenRouter, or Ollama."))
		v.listBox.Refresh()
		return
	}
	for _, p := range v.providers {
		v.listBox.Add(v.buildProviderRowLocked(p))
		v.listBox.Add(widget.NewSeparator())
	}
	v.listBox.Refresh()
}

func (v *ProvidersView) buildAddProviderFormLocked() fyne.CanvasObject {
	title := widget.NewLabelWithStyle("Add Provider (API Key in OS Keyring or OAuth 2.0 PKCE)", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	if v.addAuthMethod == "" {
		v.addAuthMethod = authMethodAPIKey
	}

	idEntry := widget.NewEntry()
	idEntry.SetText(v.addID)
	idEntry.OnChanged = func(s string) {
		v.uiMu.Lock()
		v.addID = strings.TrimSpace(s)
		v.uiMu.Unlock()
	}

	urlEntry := widget.NewEntry()
	urlEntry.SetPlaceHolder("Provider API Base URL (e.g. https://api.anthropic.com)")
	urlEntry.SetText(v.addURL)
	urlEntry.OnChanged = func(s string) {
		v.uiMu.Lock()
		v.addURL = strings.TrimSpace(s)
		v.uiMu.Unlock()
	}

	modelEntry := widget.NewEntry()
	modelEntry.SetPlaceHolder("Optional default chat model (e.g. anthropic/claude-sonnet-4-5)")
	modelEntry.SetText(v.addModel)
	modelEntry.OnChanged = func(s string) {
		v.uiMu.Lock()
		v.addModel = strings.TrimSpace(s)
		v.uiMu.Unlock()
	}

	clientIDEntry := widget.NewEntry()
	clientIDEntry.SetPlaceHolder("Google OAuth Client ID (e.g. 123456.apps.googleusercontent.com)")
	clientIDEntry.SetText(v.addClientID)
	clientIDEntry.OnChanged = func(s string) {
		v.uiMu.Lock()
		v.addClientID = strings.TrimSpace(s)
		v.uiMu.Unlock()
	}

	typeSel := widget.NewSelect(onboardingProviderTypes, nil)
	typeSel.SetSelected(v.addType)
	typeSel.OnChanged = func(s string) {
		v.uiMu.Lock()
		prev := v.addType
		v.addType = s
		if v.addID == "" || v.addID == prev {
			v.addID = s
		}
		if s == providerOllama {
			if v.addURL == "" {
				v.addURL = defaultOllamaURL
			}
			v.addAuthMethod = authMethodAPIKey
		} else if cp, ok := lookupCloudPreset(s); ok {
			v.addURL = cp.BaseURL
			if v.addModel == "" || strings.HasPrefix(v.addModel, prev+"/") {
				v.addModel = cp.DefaultModel
			}
			if cp.OAuthPreset == "" {
				v.addAuthMethod = authMethodAPIKey
			}
		} else {
			if v.addURL == defaultOllamaURL {
				v.addURL = ""
			}
			v.addAuthMethod = authMethodAPIKey
		}
		v.rebuildListLocked()
		v.uiMu.Unlock()
	}

	presetRow := container.NewHBox()
	for _, cp := range cloudProviderPresets {
		preset := cp
		presetRow.Add(widget.NewButton(preset.Label, func() {
			v.uiMu.Lock()
			v.addType = preset.Type
			v.addID = preset.ID
			v.addURL = preset.BaseURL
			v.addModel = preset.DefaultModel
			if preset.OAuthPreset == "" {
				v.addAuthMethod = authMethodAPIKey
			}
			v.rebuildListLocked()
			v.uiMu.Unlock()
		}))
	}
	presetRow.Add(widget.NewButton("Ollama", func() {
		v.uiMu.Lock()
		v.addType = providerOllama
		v.addID = providerOllama
		v.addURL = defaultOllamaURL
		v.addModel = ""
		v.addAuthMethod = authMethodAPIKey
		v.rebuildListLocked()
		v.uiMu.Unlock()
	}))

	keyEntry := v.addKeyEntry
	if keyEntry == nil {
		keyEntry = widget.NewPasswordEntry()
		keyEntry.SetPlaceHolder("Paste API key (stored strictly in OS keyring, never in TOML)")
		v.addKeyEntry = keyEntry
	}

	formItems := []*widget.FormItem{
		widget.NewFormItem("Provider Type", typeSel),
		widget.NewFormItem("Provider ID", idEntry),
		widget.NewFormItem("Base URL", urlEntry),
	}

	oauthPreset, hasOAuth := oauthPresetForProvider(v.addType)
	if hasOAuth {
		authSel := widget.NewSelect([]string{authOptionKeyringLabel, authOptionOAuthLabel}, nil)
		if v.addAuthMethod == authMethodOAuth {
			authSel.SetSelected(authOptionOAuthLabel)
		} else {
			authSel.SetSelected(authOptionKeyringLabel)
		}
		authSel.OnChanged = func(choice string) {
			v.uiMu.Lock()
			if choice == authOptionOAuthLabel {
				v.addAuthMethod = authMethodOAuth
			} else {
				v.addAuthMethod = authMethodAPIKey
			}
			v.rebuildListLocked()
			v.uiMu.Unlock()
		}
		formItems = append(formItems, widget.NewFormItem("Auth Method", authSel))
	}

	useOAuth := hasOAuth && v.addAuthMethod == authMethodOAuth
	if useOAuth {
		if oauthPreset == providerGoogle {
			formItems = append(formItems, widget.NewFormItem("OAuth Client ID", clientIDEntry))
		} else {
			orNote := widget.NewLabel("OpenRouter PKCE requires no Client ID — clicking Save opens your browser and stores the key in OS Keyring.")
			orNote.Wrapping = fyne.TextWrapWord
			formItems = append(formItems, widget.NewFormItem("OAuth Login", orNote))
		}
	} else {
		formItems = append(formItems, widget.NewFormItem("API Key (OS Keyring)", keyEntry))
	}
	formItems = append(formItems, widget.NewFormItem("Default Chat Model", modelEntry))

	saveLabel := "Save Provider"
	if useOAuth {
		saveLabel = "Save & Sign in (OAuth)"
	}
	saveBtn := widget.NewButton(saveLabel, func() {
		v.uiMu.Lock()
		id, ptype, baseURL, defModel := v.addID, v.addType, v.addURL, v.addModel
		authMode, clientID := v.addAuthMethod, v.addClientID
		secret := keyEntry.Text
		v.uiMu.Unlock()
		if preset, ok := oauthPresetForProvider(ptype); ok && authMode == authMethodOAuth {
			_, _ = v.AddProviderOAuth(id, ptype, baseURL, preset, clientID, defModel)
			return
		}
		_ = v.AddProvider(id, ptype, baseURL, secret, defModel)
	})
	cancelBtn := widget.NewButton("Cancel", func() {
		v.OpenAddProviderForm()
	})

	return container.NewVBox(
		title,
		presetRow,
		widget.NewForm(formItems...),
		container.NewHBox(saveBtn, cancelBtn),
	)
}

func (v *ProvidersView) buildProviderRowLocked(p desktop.ProviderAuthView) fyne.CanvasObject {
	id := p.ProviderID
	authState := "unauthenticated"
	if p.Authenticated {
		authState = "authenticated"
	}
	headerText := fmt.Sprintf("%s · %s · %s · %s",
		SanitizeLine(p.ProviderID, 0), SanitizeLine(p.Type, 0), SanitizeLine(p.Kind, 0), authState)
	titleLbl := widget.NewLabelWithStyle(headerText, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	titleLbl.Wrapping = fyne.TextWrapWord

	items := []fyne.CanvasObject{titleLbl}

	if p.Reason != "" {
		reasonLbl := widget.NewLabel("Status: " + SanitizeLine(p.Reason, 120))
		reasonLbl.Wrapping = fyne.TextWrapWord
		items = append(items, reasonLbl)
	} else if p.ExpiresAtMs > 0 {
		exp := time.UnixMilli(p.ExpiresAtMs).UTC().Format(time.RFC3339)
		items = append(items, widget.NewLabel("Token expires: "+exp))
	}

	var btns []fyne.CanvasObject
	switch p.Kind {
	case providerKindKeyring:
		btns = append(btns, widget.NewButton("Set API Key", func() { v.OpenKeyForm(id) }))
		if p.Authenticated {
			btns = append(btns, widget.NewButton("Delete Key", func() { _ = v.DeleteKey(id) }))
		}
	case providerKindOAuth:
		btns = append(btns, widget.NewButton("Sign in (OAuth)", func() { _, _ = v.StartOAuth(id) }))
		if p.Authenticated {
			btns = append(btns, widget.NewButton("Logout", func() { _ = v.Logout(id) }))
		}
	}
	btns = append(btns, widget.NewButton("Test", func() { _, _ = v.TestProvider(id) }))
	items = append(items, container.NewHBox(btns...))

	if v.keyFormFor == id && v.keyEntry != nil {
		entry := v.keyEntry
		saveBtn := widget.NewButton("Save Key", func() {
			_ = v.SaveKey(id, entry.Text)
		})
		cancelBtn := widget.NewButton("Cancel", func() {
			v.uiMu.Lock()
			entry.SetText("")
			v.keyFormFor = ""
			v.keyEntry = nil
			v.rebuildListLocked()
			v.uiMu.Unlock()
		})
		items = append(items, entry, container.NewHBox(saveBtn, cancelBtn))
	}

	if flow, ok := v.activeFlows[id]; ok {
		flowLbl := widget.NewLabel(fmt.Sprintf("OAuth (%s): %s", SanitizeLine(flow.Flow, 20), SanitizeLine(flow.State, 20)))
		items = append(items, flowLbl)
		if flow.UserCode != "" {
			codeLbl := widget.NewLabelWithStyle("Code: "+SanitizeLine(flow.UserCode, 40), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
			items = append(items, codeLbl)
		}
		if flow.VerificationURI != "" {
			uriLbl := widget.NewLabel("Verify at: " + SanitizeLine(flow.VerificationURI, 120))
			uriLbl.Wrapping = fyne.TextWrapWord
			items = append(items, uriLbl)
		} else if flow.AuthURL != "" {
			urlLbl := widget.NewLabel("Browser URL: " + SanitizeLine(flow.AuthURL, 140))
			urlLbl.Wrapping = fyne.TextWrapWord
			items = append(items, urlLbl)
		}
		items = append(items, widget.NewButton("Cancel Login", func() { _ = v.CancelOAuth(id) }))
	}

	if res, ok := v.testResults[id]; ok {
		var msg string
		if res.OK {
			msg = fmt.Sprintf("Test OK · %d models · %d ms", res.ModelsCount, res.LatencyMs)
		} else {
			msg = fmt.Sprintf("Test failed: %s", SanitizeLine(res.Error, 120))
		}
		resLbl := widget.NewLabel(msg)
		resLbl.Wrapping = fyne.TextWrapWord
		items = append(items, resLbl)
	}

	return container.NewVBox(items...)
}
