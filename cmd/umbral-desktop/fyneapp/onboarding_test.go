package fyneapp_test

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	"github.com/ecrespo/umbral/internal/desktop"
)

func TestDesktopOnboardingWizardCompletionAndSkip_REQ_ONB_001(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	b := newFakeBridge()
	b.fullConfig = desktop.FullConfigView{
		Settings: desktop.FullSettingsView{
			DesktopTheme:        "Umbral Dark",
			DesktopLanguage:     "en",
			DefaultBudgetTokens: 200000,
			MaxConcurrentTurns:  4,
		},
		Onboarding: desktop.OnboardingStatusView{
			Completed:       false,
			NeedsOnboarding: true,
			OllamaDetected:  true,
			OllamaModels:    []string{"qwen2.5-coder:7b", "nomic-embed-text"},
		},
	}

	th := fyneapp.NewUmbralTheme()
	tr := fyneapp.NewTranslator("en")
	sb := fyneapp.NewStatusBar("test")
	sv := fyneapp.NewSettingsView(th, tr, sb, desktop.Prefs{Theme: "Umbral Dark", Language: "en"}, func(desktop.Prefs) error { return nil }, nil, nil)
	sv.SetBridge(b)

	doneCalls := 0
	wiz := fyneapp.NewOnboardingWizard(b, sv, tr, sb, func(_ desktop.OnboardingCompleteView) {
		doneCalls++
	})

	// Load seeds Ollama detection and flags needs_onboarding.
	cfg, err := wiz.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.Onboarding.OllamaDetected || !wiz.NeedsOnboarding() {
		t.Fatalf("expected OllamaDetected and NeedsOnboarding, got %+v", cfg.Onboarding)
	}

	// Walk all 5 steps forward and back.
	if wiz.Step() != 0 {
		t.Fatalf("expected initial step 0, got %d", wiz.Step())
	}
	wiz.SetLanguage("es")
	wiz.SetTheme("Umbral Light")
	wiz.SetOffline(false)
	wiz.Next()
	if wiz.Step() != 1 {
		t.Fatalf("expected step 1, got %d", wiz.Step())
	}
	wiz.Back()
	if wiz.Step() != 0 {
		t.Fatalf("expected step 0 after Back, got %d", wiz.Step())
	}
	for i := 1; i <= 4; i++ {
		wiz.Next()
		if wiz.Step() != i {
			t.Fatalf("expected step %d, got %d", i, wiz.Step())
		}
	}
	// Clamped at final step.
	wiz.Next()
	if wiz.Step() != 4 {
		t.Fatalf("expected clamped step 4, got %d", wiz.Step())
	}

	// `/onboarding` slash command triggers callback cleanly.
	b.handlers["thread.get"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"thread":{"id":"thr_onb_1","workspace_id":"w1","mode":"normal","state":"idle","cwd":"."},"messages":[],"approvals":[]}`), nil
	}
	opened := false
	tv := fyneapp.NewThreadsView(b, sb)
	tv.SetOnOpenOnboarding(func() { opened = true })
	if err := tv.OpenThread("thr_onb_1"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}
	if err := tv.SendPrompt("/onboarding"); err != nil {
		t.Fatalf("SendPrompt /onboarding: %v", err)
	}
	if !opened {
		t.Fatalf("expected /onboarding slash command to invoke callback")
	}

	// Complete wizard and verify callback & state.
	wiz.SetAgentDefaults(300000, 6, 150000)
	wiz.SetIndexDefaults(true, "ollama/nomic-embed-text", true)
	res, err := wiz.Finish()
	if err != nil {
		t.Fatalf("Finish: %v", err)
	}
	if !res.Onboarding.Completed || res.Onboarding.NeedsOnboarding {
		t.Fatalf("expected completed onboarding, got %+v", res.Onboarding)
	}
	if doneCalls != 1 {
		t.Fatalf("expected 1 onDone callback, got %d", doneCalls)
	}
}

func TestOnboardingCompletionPersistsAndNeverWritesSecrets_REQ_ONB_002(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	b := newFakeBridge()
	tr := fyneapp.NewTranslator("en")
	sb := fyneapp.NewStatusBar("test")
	wiz := fyneapp.NewOnboardingWizard(b, nil, tr, sb, nil)

	const secret = "sk-ant-test-never-render-in-summary-99999"
	wiz.SetLanguage("en")
	wiz.SetTheme("Umbral Dark")
	wiz.SetProvider("anthropic", "anthropic", "", "anthropic/claude-sonnet-4-5")
	wiz.SetAPIKey(secret)

	// Secret must NEVER appear in the review summary (Art. 4).
	summary := wiz.ReviewSummary()
	if strings.Contains(summary, secret) {
		t.Fatalf("ReviewSummary leaked raw API key secret!")
	}
	if !strings.Contains(summary, "OS keyring") {
		t.Fatalf("expected keyring disclosure in summary, got:\n%s", summary)
	}

	// Invalid agent budget fails before calling bridge.
	wiz.SetAgentDefaults(0, 4, 0)
	if _, err := wiz.Finish(); err == nil {
		t.Fatalf("expected validation error for non-positive budget")
	}

	// Valid settings finish cleanly and send key via OnboardingComplete for Keyring storage.
	wiz.SetAgentDefaults(250000, 4, 120000)
	if _, err := wiz.Finish(); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	if len(b.onboardingCommits) != 1 {
		t.Fatalf("expected 1 onboarding commit, got %d", len(b.onboardingCommits))
	}
	got := b.onboardingCommits[0]
	if got.APIKey != secret {
		t.Fatalf("expected daemon OnboardingComplete to receive API key for Keyring storage")
	}
	if got.Provider == nil || got.Provider.APIKeyRef != "" {
		t.Fatalf("client must not pack plaintext secret into Provider.APIKeyRef: %+v", got.Provider)
	}
	// After Finish, ReviewSummary reflects cleared in-memory key.
	if strings.Contains(wiz.ReviewSummary(), secret) {
		t.Fatalf("API key remained in wizard memory after Finish")
	}
}

func TestOnboardingSkipAndHeadlessDismissal_REQ_ONB_003(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	// Suppression checks for --no-onboarding, UMBRAL_NO_ONBOARDING, and UMBRAL_DESKTOP_SMOKE.
	if !fyneapp.ShouldSuppressOnboarding([]string{"--no-onboarding"}, func(string) string { return "" }) {
		t.Fatalf("expected --no-onboarding flag to suppress onboarding")
	}
	if !fyneapp.ShouldSuppressOnboarding(nil, func(k string) string {
		if k == "UMBRAL_NO_ONBOARDING" {
			return "1"
		}
		return ""
	}) {
		t.Fatalf("expected UMBRAL_NO_ONBOARDING=1 to suppress onboarding")
	}
	if !fyneapp.ShouldSuppressOnboarding(nil, func(k string) string {
		if k == "UMBRAL_DESKTOP_SMOKE" {
			return "marker"
		}
		return ""
	}) {
		t.Fatalf("expected UMBRAL_DESKTOP_SMOKE to suppress onboarding")
	}
	if fyneapp.ShouldSuppressOnboarding(nil, func(string) string { return "" }) {
		t.Fatalf("expected clean normal launch not to suppress onboarding")
	}

	// Skip persists Skip=true without requiring any provider or key.
	b := newFakeBridge()
	b.fullConfig.Onboarding.NeedsOnboarding = true
	wiz := fyneapp.NewOnboardingWizard(b, nil, fyneapp.NewTranslator("en"), fyneapp.NewStatusBar("test"), nil)
	res, err := wiz.Skip()
	if err != nil {
		t.Fatalf("Skip: %v", err)
	}
	if !res.Onboarding.Completed || res.Onboarding.NeedsOnboarding {
		t.Fatalf("expected completed after Skip, got %+v", res.Onboarding)
	}
	if len(b.onboardingCommits) != 1 || !b.onboardingCommits[0].Skip {
		t.Fatalf("expected Skip=true commit, got %+v", b.onboardingCommits)
	}
}

func TestOnboardingModelsSchemaCompatibilityAndCloudPresets_REQ_ONB_002(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	b := newFakeBridge()
	_, _ = b.SettingsGet() // seed defaults before customizing OllamaModels
	b.fullConfig.Models.Providers = nil
	b.fullConfig.Models.Classes = map[string][]string{}
	b.fullConfig.Onboarding.NeedsOnboarding = true
	b.fullConfig.Onboarding.OllamaDetected = true
	// Put an embedding model first to verify chat default skips embed-only models.
	b.fullConfig.Onboarding.OllamaModels = []string{"nomic-embed-text:latest", "qwen2.5-coder:7b", "llama3.2:latest"}

	tr := fyneapp.NewTranslator("en")
	sb := fyneapp.NewStatusBar("test")
	wiz := fyneapp.NewOnboardingWizard(b, nil, tr, sb, nil)
	if _, err := wiz.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}

	// Offline mode must keep router_policy within models.schema.json enum (never "local-only").
	wiz.SetOffline(true)
	if _, err := wiz.Finish(); err != nil {
		t.Fatalf("Finish (offline ollama): %v", err)
	}
	if len(b.onboardingCommits) != 1 {
		t.Fatalf("expected 1 commit, got %d", len(b.onboardingCommits))
	}
	c1 := b.onboardingCommits[0]
	if _, bad := c1.Classes["default"]; bad {
		t.Fatalf("onboarding emitted forbidden [classes] key 'default' rejected by models.schema.json: %+v", c1.Classes)
	}
	if got := c1.Classes["code"]; len(got) == 0 || got[0] != "ollama/qwen2.5-coder:7b" {
		t.Fatalf("expected [classes].code = [ollama/qwen2.5-coder:7b] (skipping embed model), got %+v", c1.Classes)
	}
	if got := c1.Classes["embed"]; len(got) == 0 || got[0] != "ollama/nomic-embed-text:latest" {
		t.Fatalf("expected [classes].embed = [ollama/nomic-embed-text:latest], got %+v", c1.Classes)
	}
	if c1.RouterPolicy != "local-first" && c1.RouterPolicy != "cost" && c1.RouterPolicy != "quality" {
		t.Fatalf("invalid router_policy %q rejected by models.schema.json", c1.RouterPolicy)
	}

	// Selecting a cloud preset (Anthropic, OpenAI, Google Gemini, Grok/xAI) clears Ollama's
	// local BaseURL, disables offline mode, sets a valid default model, and stages API key.
	for _, tc := range []struct {
		preset   string
		wantID   string
		wantType string
		wantURL  string
		wantPfx  string
	}{
		{"anthropic", "anthropic", "anthropic", "https://api.anthropic.com", "anthropic/"},
		{"openai", "openai", "openai", "https://api.openai.com/v1", "openai/"},
		{"google", "google", "google", "https://generativelanguage.googleapis.com", "google/"},
		{"xai", "xai", "xai", "https://api.x.ai/v1", "xai/"},
		{"openrouter", "openrouter", "openrouter", "https://openrouter.ai/api/v1", "openrouter/"},
	} {
		wiz.SelectCloudPreset(tc.preset)
		wiz.SetAuthMethod("api_key")
		wiz.SetAPIKey("sk-test-" + tc.preset)
		if _, err := wiz.Finish(); err != nil {
			t.Fatalf("Finish(%s): %v", tc.preset, err)
		}
		got := b.onboardingCommits[len(b.onboardingCommits)-1]
		if got.Provider == nil || got.Provider.ID != tc.wantID || got.Provider.Type != tc.wantType {
			t.Fatalf("%s: provider = %+v", tc.preset, got.Provider)
		}
		if got.Provider.BaseURL != tc.wantURL {
			t.Fatalf("%s: base_url = %q, want %q (official default URL)", tc.preset, got.Provider.BaseURL, tc.wantURL)
		}
		if got.Offline != nil && *got.Offline {
			t.Fatalf("%s: cloud preset should disable offline mode", tc.preset)
		}
		if code := got.Classes["code"]; len(code) == 0 || !strings.HasPrefix(code[0], tc.wantPfx) {
			t.Fatalf("%s: classes.code = %v, want prefix %q", tc.preset, code, tc.wantPfx)
		}
		if got.APIKey != "sk-test-"+tc.preset {
			t.Fatalf("%s: expected API key passed to daemon keyring flow", tc.preset)
		}
	}

	// OpenRouter OAuth 2.0 PKCE launches immediately in browser via StartOAuthNow without
	// requiring any Client ID or waiting for Finish, and does not open a duplicate tab on Finish.
	var opened []string
	wiz.SetOpenURL(func(u *url.URL) error {
		opened = append(opened, u.String())
		return nil
	})
	b.authStartFn = func(id string) (desktop.OAuthFlowView, error) {
		return desktop.OAuthFlowView{
			FlowID:     "oaf_onb_" + id,
			ProviderID: id,
			Flow:       "pkce",
			State:      "completed",
			AuthURL:    "https://openrouter.ai/auth?callback_url=http://127.0.0.1:9999/cb",
		}, nil
	}
	wiz.SelectCloudPreset("openrouter")
	wiz.SetAuthMethod("oauth")
	if !strings.Contains(wiz.ReviewSummary(), "OAuth 2.0 PKCE") {
		t.Fatalf("ReviewSummary missing OAuth disclosure:\n%s", wiz.ReviewSummary())
	}
	flow, err := wiz.StartOAuthNow()
	if err != nil || flow.FlowID != "oaf_onb_openrouter" {
		t.Fatalf("StartOAuthNow(openrouter) = %+v, err=%v", flow, err)
	}
	if b.lastModelsPatch == nil || b.lastModelsPatch.UpsertProvider == nil || b.lastModelsPatch.UpsertProvider.OAuth == nil || b.lastModelsPatch.UpsertProvider.OAuth.Preset != "openrouter" {
		t.Fatalf("StartOAuthNow did not persist openrouter oauth patch: %+v", b.lastModelsPatch)
	}
	if len(opened) != 1 || !strings.HasPrefix(opened[0], "https://openrouter.ai/auth") {
		t.Fatalf("expected OAuth browser URL to open immediately on Step 2, got %v", opened)
	}
	if _, err := wiz.Finish(); err != nil {
		t.Fatalf("Finish(openrouter oauth): %v", err)
	}
	if len(opened) != 1 {
		t.Fatalf("Finish should not open duplicate browser tab after Step 2 OAuth, got %v", opened)
	}
	gotOR := b.onboardingCommits[len(b.onboardingCommits)-1]
	if gotOR.Provider == nil || gotOR.Provider.OAuth == nil || gotOR.Provider.OAuth.Preset != "openrouter" {
		t.Fatalf("openrouter oauth provider patch = %+v", gotOR.Provider)
	}
	if gotOR.APIKey != "" {
		t.Fatalf("openrouter oauth must not send api_key, got %q", gotOR.APIKey)
	}

	// Google OAuth requires Client ID; fails cleanly when empty and succeeds when supplied
	// directly or via UMBRAL_GOOGLE_OAUTH_CLIENT_ID.
	wiz.SelectCloudPreset("google")
	wiz.SetAuthMethod("oauth")
	wiz.SetOAuthClientID("")
	if _, err := wiz.Finish(); err == nil {
		t.Fatal("expected Google OAuth without Client ID to fail validation")
	}
	t.Setenv("UMBRAL_GOOGLE_OAUTH_CLIENT_ID", "env-google-client.apps.googleusercontent.com")
	if _, err := wiz.StartOAuthNow(); err != nil {
		t.Fatalf("StartOAuthNow(google via env): %v", err)
	}
	if _, err := wiz.Finish(); err != nil {
		t.Fatalf("Finish(google oauth): %v", err)
	}
	gotG := b.onboardingCommits[len(b.onboardingCommits)-1]
	if gotG.Provider == nil || gotG.Provider.OAuth == nil || gotG.Provider.OAuth.Preset != "google" || gotG.Provider.OAuth.ClientID != "env-google-client.apps.googleusercontent.com" {
		t.Fatalf("google oauth provider patch = %+v", gotG.Provider)
	}
}
