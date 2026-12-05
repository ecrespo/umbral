package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ecrespo/umbral/internal/config"
	"github.com/ecrespo/umbral/internal/llmgw"
	"github.com/ecrespo/umbral/internal/llmgw/adapters/egresslog"
	"github.com/ecrespo/umbral/internal/llmgw/adapters/fantasyconv"
	"github.com/ecrespo/umbral/internal/llmgw/adapters/modelstore"
	"github.com/ecrespo/umbral/internal/llmgw/adapters/usagelog"
	llmdomain "github.com/ecrespo/umbral/internal/llmgw/domain"
	"github.com/ecrespo/umbral/internal/obs"
	"github.com/ecrespo/umbral/internal/security"
	oauthadapter "github.com/ecrespo/umbral/internal/security/adapters/oauth"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	secports "github.com/ecrespo/umbral/internal/security/ports"
	"github.com/ecrespo/umbral/internal/store"
)

type memKeyringE2E struct {
	mu   sync.Mutex
	data map[string]string
}

func newMemKeyringE2E() *memKeyringE2E {
	return &memKeyringE2E{data: map[string]string{}}
}

func (k *memKeyringE2E) Probe(context.Context) error { return nil }

func (k *memKeyringE2E) Get(_ context.Context, path string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	v, ok := k.data[path]
	if !ok {
		return "", secdomain.ErrSecretNotFound
	}
	return v, nil
}

func (k *memKeyringE2E) Set(_ context.Context, path, secret string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.data[path] = secret
	return nil
}

func (k *memKeyringE2E) Delete(_ context.Context, path string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, ok := k.data[path]; !ok {
		return secdomain.ErrSecretNotFound
	}
	delete(k.data, path)
	return nil
}

func TestEndToEndNativeProvidersAndOAuthFlow_REQ_LLM_010(t *testing.T) {
	t.Parallel()

	const (
		anthropicKey = "sk-ant-api03-e2e-secret-value-1234567890"
		openaiKey    = "sk-proj-e2e-openai-secret-1234567890123456"
		xaiKey       = "xai-test000000000000000000000000"
		initTok      = "ya29.e2e-initial-google-access-token"
		refreshedTok = "ya29.e2e-refreshed-google-access-token"
		refreshV1    = "1//e2e-refresh-v1"
		refreshV2    = "1//e2e-refresh-v2"
	)

	// 1. Mock Anthropic server.
	anthropicSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != anthropicKey {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": "claude-sonnet-4-5"}},
			})
		case "/v1/messages":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w,
				"event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_e2e\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"model\":\"claude-sonnet-4-5\",\"usage\":{\"input_tokens\":5,\"output_tokens\":0}}}\n\n"+
					"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n"+
					"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"e2e-anthropic\"}}\n\n"+
					"event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n"+
					"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":2}}\n\n"+
					"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n",
			)
		default:
			http.NotFound(w, r)
		}
	}))
	defer anthropicSrv.Close()

	// 2. Mock OpenAI server.
	openaiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+openaiKey {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": "gpt-5.2"}},
			})
		case "/v1/chat/completions":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w,
				"data: {\"id\":\"chatcmpl-e2e\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"gpt-5.2\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"e2e-openai\"},\"finish_reason\":null}]}\n\n"+
					"data: {\"id\":\"chatcmpl-e2e\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"gpt-5.2\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":2,\"total_tokens\":5}}\n\n"+
					"data: [DONE]\n\n",
			)
		default:
			http.NotFound(w, r)
		}
	}))
	defer openaiSrv.Close()

	// 3. Mock xAI (Grok) server.
	xaiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+xaiKey {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": "grok-3"}},
			})
		case "/v1/chat/completions":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w,
				"data: {\"id\":\"chatcmpl-xai\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"grok-3\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"e2e-grok\"},\"finish_reason\":null}]}\n\n"+
					"data: {\"id\":\"chatcmpl-xai\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"grok-3\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n"+
					"data: [DONE]\n\n",
			)
		default:
			http.NotFound(w, r)
		}
	}))
	defer xaiSrv.Close()

	// 4. Mock Google Gemini + OAuth 2.0 PKCE IdP server.
	var refreshCalls atomic.Int32
	var lastGeminiAuthMu sync.Mutex
	var lastGeminiAuth, lastGeminiKeyHeader string
	googleSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/oauth/authorize":
			q := r.URL.Query()
			redirectURI := q.Get("redirect_uri")
			state := q.Get("state")
			cb, _ := url.Parse(redirectURI)
			cq := cb.Query()
			cq.Set("code", "e2e-auth-code")
			cq.Set("state", state)
			cb.RawQuery = cq.Encode()
			http.Redirect(w, r, cb.String(), http.StatusFound)
		case r.URL.Path == "/oauth/token":
			_ = r.ParseForm()
			w.Header().Set("Content-Type", "application/json")
			switch r.Form.Get("grant_type") {
			case "authorization_code":
				if r.Form.Get("code") != "e2e-auth-code" || r.Form.Get("code_verifier") == "" {
					http.Error(w, "invalid_grant", http.StatusBadRequest)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  initTok,
					"refresh_token": refreshV1,
					"token_type":    "Bearer",
					"expires_in":    3600,
				})
			case "refresh_token":
				if r.Form.Get("refresh_token") != refreshV1 {
					http.Error(w, "invalid_grant", http.StatusBadRequest)
					return
				}
				refreshCalls.Add(1)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  refreshedTok,
					"refresh_token": refreshV2,
					"token_type":    "Bearer",
					"expires_in":    3600,
				})
			default:
				http.Error(w, "unsupported_grant_type", http.StatusBadRequest)
			}
		case r.URL.Path == "/v1beta/models":
			if r.Header.Get("Authorization") != "Bearer "+initTok && r.Header.Get("Authorization") != "Bearer "+refreshedTok {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"models": []map[string]any{{
					"name":                       "models/gemini-2.5-pro",
					"inputTokenLimit":            1048576,
					"supportedGenerationMethods": []string{"generateContent"},
				}},
			})
		case strings.Contains(r.URL.Path, ":streamGenerateContent"):
			lastGeminiAuthMu.Lock()
			lastGeminiAuth = r.Header.Get("Authorization")
			lastGeminiKeyHeader = r.Header.Get("x-goog-api-key")
			lastGeminiAuthMu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w,
				"data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"e2e-gemini\"}]},\"finishReason\":\"STOP\"}],\"usageMetadata\":{\"promptTokenCount\":3,\"candidatesTokenCount\":2,\"totalTokenCount\":5}}\n\n",
			)
		default:
			http.NotFound(w, r)
		}
	}))
	defer googleSrv.Close()

	// Build full daemon stack over temp SQLite + in-memory keyring.
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "umbral.db")
	db, err := store.Open(t.Context(), store.Options{Path: dbPath})
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = db.Close() }()

	modelStore, err := modelstore.New(db)
	if err != nil {
		t.Fatalf("modelstore.New: %v", err)
	}
	egress, err := egresslog.New(db)
	if err != nil {
		t.Fatalf("egresslog.New: %v", err)
	}
	usage, err := usagelog.New(db)
	if err != nil {
		t.Fatalf("usagelog.New: %v", err)
	}

	modelsTOML := func(offline bool) string {
		return fmt.Sprintf(`
[router]
policy = "quality"
offline = %v

[classes]
code = ["anthropic/claude-sonnet-4-5", "openai/gpt-5.2", "gemini/gemini-2.5-pro", "grok/grok-3"]

[[providers]]
id = "anthropic"
type = "anthropic"
base_url = %q
api_key = "keyring:umbral/anthropic"

[[providers]]
id = "openai"
type = "openai"
base_url = %q
api_key = "keyring:umbral/openai"

[[providers]]
id = "grok"
type = "xai"
base_url = %q
api_key = "keyring:umbral/xai"

[[providers]]
id = "gemini"
type = "google"
base_url = %q
[providers.oauth]
preset = "custom"
flow = "pkce"
client_id = "e2e-google-client"
auth_url = %q
token_url = %q
scopes = ["https://www.googleapis.com/auth/generative-language.retriever"]
`, offline, anthropicSrv.URL, openaiSrv.URL+"/v1", xaiSrv.URL+"/v1", googleSrv.URL, googleSrv.URL+"/oauth/authorize", googleSrv.URL+"/oauth/token")
	}

	settingsPath := writeConfigFile(t, dir, config.SettingsFileName, "")
	modelsPath := writeConfigFile(t, dir, config.ModelsFileName, modelsTOML(false))
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	kr := newMemKeyringE2E()

	providers, err := loadProviders(t.Context(), logger, settingsPath, modelsPath, config.Settings{}, kr)
	if err != nil {
		t.Fatalf("loadProviders: %v", err)
	}

	var nowMu sync.Mutex
	curNow := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	nowFn := func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return curNow
	}

	authSvc := security.NewAuthService(security.AuthConfig{
		Keyring:   kr,
		OAuth:     oauthadapter.NewClient(oauthadapter.Config{Egress: egress, IsOffline: providers.Offline, Now: nowFn}),
		IsOffline: providers.Offline,
		Now:       nowFn,
		OnChange: func(reloadCtx context.Context, _ string) {
			_, _ = providers.Reload(reloadCtx)
		},
	})
	defer authSvc.Close()

	telemetry, err := obs.NewTelemetry(t.Context(), obs.TelemetryConfig{
		Version: "test", Logger: logger, Metrics: obs.NewMetrics(),
	})
	if err != nil {
		t.Fatalf("obs.NewTelemetry: %v", err)
	}
	defer func() { _ = telemetry.Shutdown(context.WithoutCancel(t.Context())) }()

	gw, err := newGateway(t.Context(), logger, modelStore, egress, usage, modelTracer{t: telemetry}, func(s string) string {
		return secdomain.Redact(s).Text
	})
	if err != nil {
		t.Fatalf("newGateway: %v", err)
	}
	gw.tokenFor = func(prov config.Provider) fantasyconv.TokenFunc {
		return func(reqCtx context.Context) (string, error) {
			oauthCfg, cfgErr := providers.oauthConfigFor(reqCtx, prov)
			if cfgErr != nil {
				return "", cfgErr
			}
			sec, tokErr := authSvc.Token(reqCtx, oauthCfg)
			if tokErr != nil {
				return "", tokErr
			}
			return sec.Reveal(), nil
		}
	}
	providers.observe(gw.configure)
	bridge := newAuthBridge(providers, authSvc, gw)

	// Step 1: Initially no credentials exist -> all 4 providers unauthenticated.
	stBefore, err := bridge.Status(t.Context())
	if err != nil || len(stBefore) != 4 {
		t.Fatalf("Status(before) = %+v, err=%v", stBefore, err)
	}
	for _, s := range stBefore {
		if s.Authenticated {
			t.Fatalf("expected %s unauthenticated initially", s.ProviderID)
		}
	}

	// Step 2: Store API keys via authBridge.SetKey (triggers automatic reload via OnChange).
	for id, key := range map[string]string{"anthropic": anthropicKey, "openai": openaiKey, "grok": xaiKey} {
		if err := bridge.SetKey(t.Context(), id, key); err != nil {
			t.Fatalf("SetKey(%s): %v", id, err)
		}
	}

	// Step 3: Drive full OAuth 2.0 PKCE login for gemini via authBridge.StartOAuth + loopback callback.
	flow, err := bridge.StartOAuth(t.Context(), "gemini")
	if err != nil {
		t.Fatalf("StartOAuth(gemini): %v", err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, flow.AuthURL, nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET AuthURL: %v", err)
	}
	_ = resp.Body.Close()

	deadline := time.Now().Add(5 * time.Second)
	for {
		cur, err := bridge.OAuthStatus(t.Context(), flow.FlowID)
		if err != nil {
			t.Fatalf("OAuthStatus: %v", err)
		}
		if cur.State == string(secports.OAuthFlowCompleted) {
			break
		}
		if cur.State == string(secports.OAuthFlowFailed) {
			t.Fatalf("OAuth flow failed: %s", cur.Error)
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for OAuth completion; last state=%s", cur.State)
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Step 4: Verify auth.status reports all 4 providers authenticated and provider.test passes for all 4.
	stAfter, err := bridge.Status(t.Context())
	if err != nil {
		t.Fatalf("Status(after): %v", err)
	}
	for _, s := range stAfter {
		if !s.Authenticated {
			t.Fatalf("provider %s still unauthenticated after setup: %+v", s.ProviderID, s)
		}
		if s.ProviderID == "gemini" && !s.HasRefresh {
			t.Fatalf("gemini expected HasRefresh=true, got %+v", s)
		}
	}
	for _, id := range []string{"anthropic", "openai", "grok", "gemini"} {
		res, err := bridge.TestProvider(t.Context(), id)
		if err != nil || !res.OK || res.ModelsCount < 1 {
			t.Fatalf("TestProvider(%s) = %+v, err=%v", id, res, err)
		}
	}

	// Step 5: Stream completions across all 4 native providers through the router.
	streamOne := func(explicitModel string) string {
		t.Helper()
		seq, err := gw.router.Stream(t.Context(), llmgw.Call{
			Model: explicitModel,
			Request: llmdomain.Request{
				Messages: []llmdomain.Message{{Role: llmdomain.RoleUser, Text: "say hi"}},
			},
		})
		if err != nil {
			t.Fatalf("router.Stream(%s): %v", explicitModel, err)
		}
		var sb strings.Builder
		for ev, err := range seq {
			if err != nil {
				t.Fatalf("router.Stream(%s) event err: %v", explicitModel, err)
			}
			if ev.Kind == llmdomain.EventTextDelta {
				sb.WriteString(ev.Text)
			}
		}
		return sb.String()
	}

	wantStream := map[string]string{
		"anthropic/claude-sonnet-4-5": "e2e-anthropic",
		"openai/gpt-5.2":              "e2e-openai",
		"grok/grok-3":                 "e2e-grok",
		"gemini/gemini-2.5-pro":       "e2e-gemini",
	}
	for modelID, want := range wantStream {
		if got := streamOne(modelID); got != want {
			t.Fatalf("stream(%s) = %q, want %q", modelID, got, want)
		}
	}
	lastGeminiAuthMu.Lock()
	if lastGeminiAuth != "Bearer "+initTok || lastGeminiKeyHeader != "" {
		t.Fatalf("initial gemini headers: auth=%q x-goog-api-key=%q", lastGeminiAuth, lastGeminiKeyHeader)
	}
	lastGeminiAuthMu.Unlock()

	// Step 6: Advance fake clock into refresh skew window -> next Gemini call transparently refreshes & rotates token!
	nowMu.Lock()
	curNow = curNow.Add(59 * time.Minute)
	nowMu.Unlock()

	if got := streamOne("gemini/gemini-2.5-pro"); got != "e2e-gemini" {
		t.Fatalf("stream(gemini after refresh) = %q, want e2e-gemini", got)
	}
	if refreshCalls.Load() != 1 {
		t.Fatalf("refreshCalls = %d, want 1", refreshCalls.Load())
	}
	lastGeminiAuthMu.Lock()
	if lastGeminiAuth != "Bearer "+refreshedTok || lastGeminiKeyHeader != "" {
		t.Fatalf("refreshed gemini headers: auth=%q x-goog-api-key=%q", lastGeminiAuth, lastGeminiKeyHeader)
	}
	lastGeminiAuthMu.Unlock()

	rawBundle, err := kr.Get(t.Context(), "umbral/oauth/gemini")
	if err != nil || !strings.Contains(rawBundle, refreshedTok) || !strings.Contains(rawBundle, refreshV2) {
		t.Fatalf("keyring oauth bundle not rotated: err=%v", err)
	}

	// Step 7: router.offline = true blocks OAuth login and token refresh with zero IdP hits.
	writeConfigFile(t, dir, config.ModelsFileName, modelsTOML(true))
	if _, err := providers.Reload(t.Context()); err != nil {
		t.Fatalf("Reload(offline=true): %v", err)
	}
	if _, err := bridge.StartOAuth(t.Context(), "gemini"); !errors.Is(err, secports.ErrOAuthOffline) {
		t.Fatalf("StartOAuth while offline = %v, want ErrOAuthOffline", err)
	}
	nowMu.Lock()
	curNow = curNow.Add(2 * time.Hour)
	nowMu.Unlock()
	provGemini, _ := providers.ProviderByID("gemini")
	oauthCfg, err := providers.oauthConfigFor(t.Context(), provGemini)
	if err != nil {
		t.Fatalf("oauthConfigFor: %v", err)
	}
	if _, err := authSvc.Token(t.Context(), oauthCfg); !errors.Is(err, secports.ErrOAuthOffline) {
		t.Fatalf("Token refresh while offline = %v, want ErrOAuthOffline", err)
	}
	if refreshCalls.Load() != 1 {
		t.Fatalf("offline refresh still hit IdP: refreshCalls = %d", refreshCalls.Load())
	}

	// Step 8: Logout and delete-key remove credentials from keyring.
	if err := bridge.Logout(t.Context(), "gemini"); err != nil {
		t.Fatalf("Logout(gemini): %v", err)
	}
	if err := bridge.DeleteKey(t.Context(), "grok"); err != nil {
		t.Fatalf("DeleteKey(grok): %v", err)
	}
	if _, err := kr.Get(t.Context(), "umbral/oauth/gemini"); !errors.Is(err, secdomain.ErrSecretNotFound) {
		t.Fatalf("gemini oauth bundle still in keyring after logout: %v", err)
	}
	if _, err := kr.Get(t.Context(), "umbral/xai"); !errors.Is(err, secdomain.ErrSecretNotFound) {
		t.Fatalf("grok key still in keyring after delete-key: %v", err)
	}

	// Step 9: Zero raw secrets or OAuth tokens were ever written to the SQLite database file (REQ-SEC-019).
	dbBytes, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("ReadFile(db): %v", err)
	}
	dbStr := string(dbBytes)
	for _, secret := range []string{anthropicKey, openaiKey, xaiKey, initTok, refreshedTok, refreshV1, refreshV2} {
		if strings.Contains(dbStr, secret) {
			t.Fatalf("raw secret %q leaked into SQLite database", secret[:8]+"...")
		}
	}
}
