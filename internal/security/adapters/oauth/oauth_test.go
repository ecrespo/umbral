package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	llmdomain "github.com/ecrespo/umbral/internal/llmgw/domain"
	"github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/security/ports"
)

type memEgress struct {
	mu      sync.Mutex
	entries []llmdomain.EgressRecord
}

func (e *memEgress) Record(_ context.Context, r llmdomain.EgressRecord) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.entries = append(e.entries, r)
	return nil
}

func (e *memEgress) count() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.entries)
}

func httpGet(t *testing.T, rawURL string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, rawURL, nil)
	if err != nil {
		t.Fatalf("new request %s: %v", rawURL, err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", rawURL, err)
	}
	return resp
}

func TestOAuthPKCELoginStoresBundleInKeyringAndLogsEgress_REQ_SEC_020(t *testing.T) {
	t.Parallel()

	var gotVerifier string
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if r.FormValue("grant_type") != "authorization_code" || r.FormValue("code") != "auth-code-42" {
			http.Error(w, "bad grant", http.StatusBadRequest)
			return
		}
		gotVerifier = r.FormValue("code_verifier")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  "ya29.pkce-access-token-secret-9876543210",
			"refresh_token": "1//0g-pkce-refresh-token-secret-123456",
			"token_type":    "Bearer",
			"expires_in":    3600,
			"scope":         "openid",
		})
	}))
	defer tokenSrv.Close()

	egress := &memEgress{}
	client := NewClient(Config{
		HTTPClient:  tokenSrv.Client(),
		Egress:      egress,
		RecordLocal: true,
		IsOffline:   func() bool { return false },
	})

	pkce, err := domain.NewPKCE()
	if err != nil {
		t.Fatalf("NewPKCE: %v", err)
	}
	state, err := domain.NewOAuthState()
	if err != nil {
		t.Fatalf("NewOAuthState: %v", err)
	}

	cfg := ports.OAuthConfig{
		ProviderID:  "gemini",
		Preset:      "google",
		Flow:        "pkce",
		ClientID:    "test-client-id",
		AuthURL:     "https://accounts.example/authorize",
		TokenURL:    tokenSrv.URL + "/token",
		Scopes:      []string{"openid"},
		KeyringPath: "umbral/oauth/gemini",
	}

	authURL, wait, cancel, err := client.StartPKCE(t.Context(), cfg, pkce, state)
	if err != nil {
		t.Fatalf("StartPKCE: %v", err)
	}
	defer cancel()

	u, err := url.Parse(authURL)
	if err != nil {
		t.Fatalf("parse authURL: %v", err)
	}
	redirectURI := u.Query().Get("redirect_uri")
	if redirectURI == "" || u.Query().Get("code_challenge") != pkce.Challenge {
		t.Fatalf("unexpected authURL: %s", authURL)
	}

	// Wrong CSRF state must return 400.
	badResp := httpGet(t, redirectURI+"?code=auth-code-42&state=wrong-state")
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("wrong state status = %d, want 400", badResp.StatusCode)
	}

	// Valid callback triggers token exchange.
	goodResp := httpGet(t, redirectURI+"?code=auth-code-42&state="+url.QueryEscape(state))
	_ = goodResp.Body.Close()
	if goodResp.StatusCode != http.StatusOK {
		t.Fatalf("good callback status = %d, want 200", goodResp.StatusCode)
	}

	bundle, err := wait(t.Context())
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if bundle.AccessToken.Reveal() != "ya29.pkce-access-token-secret-9876543210" {
		t.Fatalf("unexpected access token")
	}
	if bundle.RefreshToken.Reveal() != "1//0g-pkce-refresh-token-secret-123456" {
		t.Fatalf("unexpected refresh token")
	}
	if gotVerifier != pkce.Verifier {
		t.Fatalf("verifier mismatch")
	}
	if egress.count() != 1 {
		t.Fatalf("egress records = %d, want 1", egress.count())
	}
}

func TestOAuthOpenRouterPKCEAndDeviceFlow_REQ_SEC_020(t *testing.T) {
	t.Parallel()

	var devicePolls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/openrouter/keys":
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["code"] != "or-code-1" || req["code_verifier"] == "" {
				http.Error(w, "bad openrouter exchange", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"key": "sk-or-v1-pkce-exchanged-key-1234567890"})
		case "/device":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"device_code":      "dev-1",
				"user_code":        "WXYZ-9999",
				"verification_uri": "https://idp.example/device",
				"expires_in":       60,
				"interval":         1,
			})
		case "/token":
			_ = r.ParseForm()
			switch r.FormValue("grant_type") {
			case "urn:ietf:params:oauth:grant-type:device_code":
				if devicePolls.Add(1) == 1 {
					w.WriteHeader(http.StatusBadRequest)
					_ = json.NewEncoder(w).Encode(map[string]string{"error": "authorization_pending"})
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  "dev-access-tok",
					"refresh_token": "dev-refresh-tok",
					"expires_in":    120,
				})
			case "refresh_token":
				if r.FormValue("refresh_token") == "revoked" {
					w.WriteHeader(http.StatusBadRequest)
					_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant"})
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token": "refreshed-tok",
					"expires_in":   600,
				})
			}
		}
	}))
	defer srv.Close()

	client := NewClient(Config{
		HTTPClient:        srv.Client(),
		MinDeviceInterval: 10 * time.Millisecond,
	})

	// 1. OpenRouter PKCE exchange.
	pkce, _ := domain.NewPKCE()
	orCfg := ports.OAuthConfig{
		ProviderID: "openrouter",
		Preset:     "openrouter",
		Flow:       "pkce",
		AuthURL:    "https://openrouter.ai/auth",
		TokenURL:   srv.URL + "/openrouter/keys",
	}
	orURL, orWait, orCancel, err := client.StartPKCE(t.Context(), orCfg, pkce, "unused")
	if err != nil {
		t.Fatalf("OpenRouter StartPKCE: %v", err)
	}
	defer orCancel()
	u, _ := url.Parse(orURL)
	cb := u.Query().Get("callback_url")
	resp := httpGet(t, cb+"?code=or-code-1")
	_ = resp.Body.Close()
	orBundle, err := orWait(t.Context())
	if err != nil || orBundle.AccessToken.Reveal() != "sk-or-v1-pkce-exchanged-key-1234567890" {
		t.Fatalf("openrouter exchange = %+v, err=%v", orBundle, err)
	}

	// 2. Device Code flow with authorization_pending retry.
	devCfg := ports.OAuthConfig{
		ProviderID: "corp",
		Preset:     "custom",
		Flow:       "device",
		ClientID:   "umbral-cli",
		DeviceURL:  srv.URL + "/device",
		TokenURL:   srv.URL + "/token",
	}
	code, uri, _, devWait, err := client.StartDevice(t.Context(), devCfg)
	if err != nil || code != "WXYZ-9999" || uri != "https://idp.example/device" {
		t.Fatalf("StartDevice = %q %q %v", code, uri, err)
	}
	devBundle, err := devWait(t.Context())
	if err != nil || devBundle.AccessToken.Reveal() != "dev-access-tok" {
		t.Fatalf("device wait = %+v, err=%v", devBundle, err)
	}

	// 3. Refresh preserves existing refresh token when IdP omits a new one, and maps invalid_grant.
	ref, err := client.Refresh(t.Context(), devCfg, devBundle.RefreshToken)
	if err != nil || ref.AccessToken.Reveal() != "refreshed-tok" || ref.RefreshToken.Reveal() != "dev-refresh-tok" {
		t.Fatalf("Refresh = %+v, err=%v", ref, err)
	}
	if _, err := client.Refresh(t.Context(), devCfg, domain.NewSecret("revoked")); !errors.Is(err, ports.ErrOAuthReauthRequired) {
		t.Fatalf("invalid_grant Refresh = %v, want ErrOAuthReauthRequired", err)
	}
}
