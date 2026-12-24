package fyneapp_test

import (
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	"github.com/ecrespo/umbral/internal/desktop"
)

func collectProviderLabelTexts(obj fyne.CanvasObject) []string {
	var out []string
	switch o := obj.(type) {
	case *widget.Label:
		out = append(out, o.Text)
	case *fyne.Container:
		for _, child := range o.Objects {
			out = append(out, collectProviderLabelTexts(child)...)
		}
	}
	return out
}

func TestFyneProvidersViewAPIKeyOAuthAndTest_REQ_DSK_005(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()

	var (
		mu             sync.Mutex
		savedKeys      = map[string]string{}
		deletedKeys    []string
		loggedOut      []string
		cancelledFlows []string
		reloaded       atomic.Int32
		pollCount      atomic.Int32
		openedURLs     []string
		geminiAuthed   atomic.Bool
	)

	b := &fakeBridge{}
	b.authStatusFn = func() ([]desktop.ProviderAuthView, error) {
		mu.Lock()
		_, antAuthed := savedKeys["anthropic"]
		mu.Unlock()
		return []desktop.ProviderAuthView{
			{ProviderID: "anthropic", Type: "anthropic", Kind: "keyring", Authenticated: antAuthed},
			{ProviderID: "gemini", Type: "google", Kind: "oauth", Authenticated: geminiAuthed.Load()},
		}, nil
	}
	b.authSetKeyFn = func(id, secret string) error {
		mu.Lock()
		savedKeys[id] = secret
		mu.Unlock()
		return nil
	}
	b.authDelKeyFn = func(id string) error {
		mu.Lock()
		delete(savedKeys, id)
		deletedKeys = append(deletedKeys, id)
		mu.Unlock()
		return nil
	}
	b.authStartFn = func(id string) (desktop.OAuthFlowView, error) {
		return desktop.OAuthFlowView{
			FlowID:     "oauth_fyne_1",
			ProviderID: id,
			Flow:       "pkce",
			State:      "pending",
			AuthURL:    "https://accounts.google.com/o/oauth2/v2/auth?client_id=test",
		}, nil
	}
	b.authPollFn = func(flowID string) (desktop.OAuthFlowView, error) {
		if pollCount.Add(1) >= 2 {
			geminiAuthed.Store(true)
			return desktop.OAuthFlowView{
				FlowID:      flowID,
				ProviderID:  "gemini",
				Flow:        "pkce",
				State:       "completed",
				ExpiresAtMs: time.Date(2026, 12, 4, 20, 0, 0, 0, time.UTC).UnixMilli(),
			}, nil
		}
		return desktop.OAuthFlowView{
			FlowID:     flowID,
			ProviderID: "gemini",
			Flow:       "pkce",
			State:      "pending",
		}, nil
	}
	b.authCancelFn = func(flowID string) error {
		mu.Lock()
		cancelledFlows = append(cancelledFlows, flowID)
		mu.Unlock()
		return nil
	}
	b.authLogoutFn = func(id string) error {
		geminiAuthed.Store(false)
		mu.Lock()
		loggedOut = append(loggedOut, id)
		mu.Unlock()
		return nil
	}
	b.providerTestFn = func(id string) (desktop.ProviderTestResult, error) {
		return desktop.ProviderTestResult{ProviderID: id, OK: true, ModelsCount: 4, LatencyMs: 31}, nil
	}
	b.configReloadFn = func() error {
		reloaded.Add(1)
		return nil
	}

	status := fyneapp.NewStatusBar("0.1.0")
	pv := fyneapp.NewProvidersView(b, status)
	pv.SetPollInterval(15 * time.Millisecond)
	pv.SetOpenURL(func(u *url.URL) error {
		mu.Lock()
		openedURLs = append(openedURLs, u.String())
		mu.Unlock()
		return nil
	})
	defer pv.Close()

	// 1. Refresh lists configured providers.
	if err := pv.Refresh(); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if len(pv.Providers()) != 2 {
		t.Fatalf("Providers len = %d, want 2", len(pv.Providers()))
	}

	// 2. Masked PasswordEntry API key flow stores key in keyring and NEVER renders it in labels or status.
	const rawSecret = "sk-ant-test000000000000000000000000"
	pv.OpenKeyForm("anthropic")
	if !pv.KeyEntryMasked() {
		t.Fatal("API key entry must be a masked PasswordEntry")
	}
	if err := pv.SaveKey("anthropic", rawSecret); err != nil {
		t.Fatalf("SaveKey: %v", err)
	}
	mu.Lock()
	gotSaved := savedKeys["anthropic"]
	mu.Unlock()
	if gotSaved != rawSecret {
		t.Fatalf("saved key mismatch")
	}
	for _, txt := range append(collectProviderLabelTexts(pv.Object()), status.StatusText()) {
		if strings.Contains(txt, rawSecret) {
			t.Fatalf("raw API key leaked into rendered UI text: %q", txt)
		}
	}

	// 3. Provider test renders latency and model count.
	res, err := pv.TestProvider("anthropic")
	if err != nil || !res.OK || res.ModelsCount != 4 {
		t.Fatalf("TestProvider = %+v, err=%v", res, err)
	}
	if got, ok := pv.LastTestResult("anthropic"); !ok || !got.OK {
		t.Fatalf("LastTestResult = %+v, %v", got, ok)
	}

	// 4. OAuth PKCE login opens browser URL, polls until completion via fyne.Do, and refreshes status.
	flow, err := pv.StartOAuth("gemini")
	if err != nil || flow.FlowID != "oauth_fyne_1" {
		t.Fatalf("StartOAuth = %+v, err=%v", flow, err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for !geminiAuthed.Load() && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}
	for time.Now().Before(deadline) {
		if _, active := pv.ActiveFlow("gemini"); !active {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !geminiAuthed.Load() {
		t.Fatal("OAuth polling did not complete")
	}
	mu.Lock()
	openedCount := len(openedURLs)
	mu.Unlock()
	if openedCount != 1 {
		t.Fatalf("openedURLs = %d, want 1", openedCount)
	}

	// 5. Logout, DeleteKey, and ConfigReload invoke bridge methods cleanly.
	if err := pv.Logout("gemini"); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if err := pv.DeleteKey("anthropic"); err != nil {
		t.Fatalf("DeleteKey: %v", err)
	}
	if err := pv.ReloadConfig(); err != nil {
		t.Fatalf("ReloadConfig: %v", err)
	}
	if reloaded.Load() != 1 {
		t.Fatalf("ConfigReload count = %d, want 1", reloaded.Load())
	}
	mu.Lock()
	if len(loggedOut) != 1 || len(deletedKeys) != 1 || len(cancelledFlows) != 0 {
		t.Fatalf("loggedOut=%v deletedKeys=%v cancelled=%v", loggedOut, deletedKeys, cancelledFlows)
	}
	mu.Unlock()
}

func TestFyneProvidersViewAddCloudProviderWithKeyring_REQ_DSK_005(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()

	var (
		mu        sync.Mutex
		savedKeys = map[string]string{}
	)
	b := newFakeBridge()
	b.authSetKeyFn = func(id, secret string) error {
		mu.Lock()
		savedKeys[id] = secret
		mu.Unlock()
		return nil
	}
	b.authStatusFn = func() ([]desktop.ProviderAuthView, error) {
		mu.Lock()
		_, hasGrok := savedKeys["xai"]
		mu.Unlock()
		return []desktop.ProviderAuthView{
			{ProviderID: "xai", Type: "xai", Kind: "keyring", Authenticated: hasGrok},
		}, nil
	}

	pv := fyneapp.NewProvidersView(b, fyneapp.NewStatusBar("test"))
	defer pv.Close()

	const grokFixture = "example-keyring-placeholder"
	if err := pv.AddProvider("xai", "xai", "", grokFixture, "xai/grok-4"); err != nil {
		t.Fatalf("AddProvider(xai): %v", err)
	}
	if b.lastModelsPatch == nil || b.lastModelsPatch.UpsertProvider == nil {
		t.Fatalf("expected SettingsUpdate with UpsertProvider, got %+v", b.lastModelsPatch)
	}
	up := b.lastModelsPatch.UpsertProvider
	if up.ID != "xai" || up.Type != "xai" || up.APIKeyRef != "keyring:umbral/xai" {
		t.Fatalf("UpsertProvider = %+v, want keyring:umbral/xai reference (never plaintext)", up)
	}
	if strings.Contains(up.APIKeyRef, grokFixture) {
		t.Fatal("plaintext credential leaked into UpsertProvider.APIKeyRef")
	}
	if got := b.lastModelsPatch.Classes["code"]; len(got) != 1 || got[0] != "xai/grok-4" {
		t.Fatalf("Classes[code] = %v, want [xai/grok-4]", got)
	}
	mu.Lock()
	gotKey := savedKeys["xai"]
	mu.Unlock()
	if gotKey != grokFixture {
		t.Fatalf("saved keyring value mismatch")
	}
	if list := pv.Providers(); len(list) != 1 || !list[0].Authenticated {
		t.Fatalf("refreshed providers = %+v, want authenticated xai", list)
	}

	// OpenRouter OAuth 2.0 PKCE via AddProviderOAuth configures [providers.oauth] and launches browser login.
	var opened []string
	pv.SetOpenURL(func(u *url.URL) error {
		opened = append(opened, u.String())
		return nil
	})
	b.authStartFn = func(id string) (desktop.OAuthFlowView, error) {
		return desktop.OAuthFlowView{
			FlowID:     "oaf_pv_" + id,
			ProviderID: id,
			Flow:       "pkce",
			State:      "completed",
			AuthURL:    "https://openrouter.ai/auth",
		}, nil
	}
	flow, err := pv.AddProviderOAuth("openrouter", "openrouter", "", "openrouter", "", "openrouter/anthropic/claude-sonnet-4.5")
	if err != nil || flow.FlowID != "oaf_pv_openrouter" {
		t.Fatalf("AddProviderOAuth(openrouter) = %+v, err=%v", flow, err)
	}
	if b.lastModelsPatch == nil || b.lastModelsPatch.UpsertProvider == nil || b.lastModelsPatch.UpsertProvider.OAuth == nil {
		t.Fatalf("expected OAuth patch in SettingsUpdate, got %+v", b.lastModelsPatch)
	}
	if b.lastModelsPatch.UpsertProvider.OAuth.Preset != "openrouter" || b.lastModelsPatch.UpsertProvider.APIKeyRef != "" {
		t.Fatalf("unexpected OAuth UpsertProvider: %+v", b.lastModelsPatch.UpsertProvider)
	}
	if len(opened) != 1 || opened[0] != "https://openrouter.ai/auth" {
		t.Fatalf("opened URLs = %v, want [https://openrouter.ai/auth]", opened)
	}
}
