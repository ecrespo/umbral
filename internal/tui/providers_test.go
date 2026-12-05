package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

func (f *fakeDaemon) AuthStatus(context.Context) ([]ports.ProviderAuth, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.authStatusFn != nil {
		return f.authStatusFn()
	}
	return nil, nil
}

func (f *fakeDaemon) SetProviderKey(_ context.Context, providerID, secret string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.setKeyFn != nil {
		return f.setKeyFn(providerID, secret)
	}
	return nil
}

func (f *fakeDaemon) DeleteProviderKey(_ context.Context, providerID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.delKeyFn != nil {
		return f.delKeyFn(providerID)
	}
	return nil
}

func (f *fakeDaemon) StartOAuth(_ context.Context, providerID string) (ports.OAuthFlow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.startOAuthFn != nil {
		return f.startOAuthFn(providerID)
	}
	return ports.OAuthFlow{}, nil
}

func (f *fakeDaemon) OAuthStatus(_ context.Context, flowID string) (ports.OAuthFlow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pollOAuthFn != nil {
		return f.pollOAuthFn(flowID)
	}
	return ports.OAuthFlow{}, nil
}

func (f *fakeDaemon) CancelOAuth(_ context.Context, flowID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cancelOAuthFn != nil {
		return f.cancelOAuthFn(flowID)
	}
	return nil
}

func (f *fakeDaemon) LogoutProvider(_ context.Context, providerID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.logoutFn != nil {
		return f.logoutFn(providerID)
	}
	return nil
}

func (f *fakeDaemon) TestProvider(_ context.Context, providerID string) (ports.ProviderTestResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.testProviderFn != nil {
		return f.testProviderFn(providerID)
	}
	return ports.ProviderTestResult{ProviderID: providerID, OK: true}, nil
}

func (f *fakeDaemon) ReloadConfig(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.reloadCfgFn != nil {
		return f.reloadCfgFn()
	}
	return nil
}

func TestTUIProvidersViewMaskedKeyOAuthAndTest_REQ_TUI_005(t *testing.T) {
	t.Parallel()

	var (
		savedKey     string
		reloaded     int
		loggedOut    string
		geminiAuthed bool
	)

	h := newHarness(t)
	d := h.daemon
	d.authStatusFn = func() ([]ports.ProviderAuth, error) {
		return []ports.ProviderAuth{
			{ProviderID: "anthropic", Type: "anthropic", Kind: "keyring", Authenticated: savedKey != ""},
			{ProviderID: "gemini", Type: "google", Kind: "oauth", Authenticated: geminiAuthed},
		}, nil
	}
	d.setKeyFn = func(id, secret string) error {
		if id == "anthropic" {
			savedKey = secret
		}
		return nil
	}
	d.startOAuthFn = func(id string) (ports.OAuthFlow, error) {
		return ports.OAuthFlow{
			FlowID:          "oauth_tui_1",
			ProviderID:      id,
			Flow:            "device",
			State:           "pending",
			VerificationURI: "https://auth.example.test/device",
			UserCode:        "ABCD-1234",
		}, nil
	}
	d.pollOAuthFn = func(flowID string) (ports.OAuthFlow, error) {
		geminiAuthed = true
		return ports.OAuthFlow{
			FlowID:      flowID,
			ProviderID:  "gemini",
			Flow:        "device",
			State:       "completed",
			ExpiresAtMs: time.Date(2026, 12, 4, 21, 0, 0, 0, time.UTC).UnixMilli(),
		}, nil
	}
	d.logoutFn = func(id string) error {
		loggedOut = id
		geminiAuthed = false
		return nil
	}
	d.testProviderFn = func(id string) (ports.ProviderTestResult, error) {
		return ports.ProviderTestResult{ProviderID: id, OK: true, ModelsCount: 3, LatencyMs: 25}, nil
	}
	d.reloadCfgFn = func() error {
		reloaded++
		return nil
	}

	h.openSession()
	h.drain(h.m.Init(), 0)
	h.step(tea.WindowSizeMsg{Width: 200, Height: 40})
	// Enter agent mode (ctrl+space), then open Providers view (alt+p).
	h.step(ctrlSpace())
	h.step(tea.KeyPressMsg{Code: 'p', Mod: tea.ModAlt})
	if !h.m.ProvidersViewOpen() {
		t.Fatal("alt+p did not open Providers view in agent mode")
	}

	view := h.m.View().Content
	if !strings.Contains(view, "anthropic") || !strings.Contains(view, "gemini") {
		t.Fatalf("Providers view missing configured providers:\n%s", view)
	}

	// Press 'k' to enter masked API key mode and type a synthetic key.
	const secretKey = "sk-ant-test00000000000000000000"
	h.step(tea.KeyPressMsg{Code: 'k', Text: "k"})
	for _, r := range secretKey {
		h.step(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	// Verify raw secret NEVER appears in View() — only asterisks!
	maskedView := h.m.View().Content
	if strings.Contains(maskedView, secretKey) || strings.Contains(maskedView, "sk-ant") {
		t.Fatalf("raw API key leaked into TUI View():\n%s", maskedView)
	}
	if !strings.Contains(maskedView, "****") {
		t.Fatalf("expected masked asterisks in TUI View():\n%s", maskedView)
	}
	h.step(tea.KeyPressMsg{Code: tea.KeyEnter})
	if savedKey != secretKey {
		t.Fatalf("savedKey mismatch")
	}

	// Press 't' to test anthropic.
	h.step(tea.KeyPressMsg{Code: 't', Text: "t"})
	if !strings.Contains(h.m.View().Content, "3 models") {
		t.Fatalf("test output missing from View():\n%s", h.m.View().Content)
	}

	// Move down to gemini, press 'l' to start Device Code OAuth login.
	h.step(tea.KeyPressMsg{Code: tea.KeyDown})
	_, cmd := h.m.Update(tea.KeyPressMsg{Code: 'l', Text: "l"})
	if cmd != nil {
		_, _ = h.m.Update(cmd())
	}
	oauthView := h.m.View().Content
	if !strings.Contains(oauthView, "ABCD-1234") {
		t.Fatalf("OAuth device user_code missing from View():\n%s", oauthView)
	}
	// Simulate poll tick -> completes login and refreshes auth status.
	h.step(providerOAuthTickMsg{flowID: "oauth_tui_1"})
	if !geminiAuthed {
		t.Fatal("OAuth poll did not complete")
	}

	// Press 'd' to logout gemini, then 'r' to reload config, then esc to close.
	h.step(tea.KeyPressMsg{Code: 'd', Text: "d"})
	if loggedOut != "gemini" {
		t.Fatalf("loggedOut = %q, want gemini", loggedOut)
	}
	h.step(tea.KeyPressMsg{Code: 'r', Text: "r"})
	if reloaded != 1 {
		t.Fatalf("reloaded = %d, want 1", reloaded)
	}
	h.step(tea.KeyPressMsg{Code: tea.KeyEscape})
	if h.m.ProvidersViewOpen() {
		t.Fatal("esc did not close Providers view")
	}
}
