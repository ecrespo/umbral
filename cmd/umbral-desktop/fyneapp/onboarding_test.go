package fyneapp_test

import (
	"encoding/json"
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
