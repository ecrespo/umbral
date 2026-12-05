package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"
)

type fakeAuthDaemon struct {
	mu    sync.Mutex
	calls []string
	lastP map[string]any
}

func (f *fakeAuthDaemon) Call(_ context.Context, method string, params, out any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, method)
	if m, ok := params.(map[string]any); ok {
		f.lastP = m
	} else {
		f.lastP = nil
	}
	switch method {
	case "auth.status":
		return json.Unmarshal([]byte(`{"providers":[{"provider_id":"anthropic","type":"anthropic","kind":"keyring","authenticated":true,"reason":"ok\u001b[31m\u202e"},{"provider_id":"gemini","type":"google","kind":"oauth","authenticated":false,"reason":"secret_not_found"}]}`), out)
	case "auth.set_key", "auth.delete_key", "auth.oauth.cancel", "auth.logout", "config.reload":
		return nil
	case "auth.oauth.start":
		return json.Unmarshal([]byte(`{"flow_id":"oauth_1","provider_id":"gemini","flow":"pkce","state":"pending","auth_url":"https://accounts.google.com/o/oauth2/v2/auth\u202e"}`), out)
	case "auth.oauth.status":
		return json.Unmarshal([]byte(`{"flow_id":"oauth_1","provider_id":"gemini","flow":"pkce","state":"completed","expires_at_ms":1790000000000}`), out)
	case "provider.test":
		return json.Unmarshal([]byte(`{"provider_id":"anthropic","ok":true,"models_count":3,"latency_ms":42}`), out)
	default:
		return errors.New("unexpected method: " + method)
	}
}

func TestDesktopBridgeAuthAndProviderMethods_REQ_DSK_005(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	d := &fakeAuthDaemon{}

	// Generic Call allowlist must NOT expose auth.set_key directly.
	if slices.Contains(Methods, "auth.set_key") {
		t.Fatal("Methods must not expose auth.set_key to generic Call")
	}

	// auth.status sanitizes control & bidi format characters.
	list, err := authStatus(ctx, d)
	if err != nil || len(list) != 2 {
		t.Fatalf("authStatus = %+v, %v", list, err)
	}
	if list[0].Reason != "ok[31m" {
		t.Fatalf("reason not sanitized: %q", list[0].Reason)
	}

	// auth.set_key validates empty inputs and forwards secret cleanly.
	if err := authSetKey(ctx, d, "", "sk-ant-test"); err == nil {
		t.Fatal("expected error for empty provider_id")
	}
	if err := authSetKey(ctx, d, "anthropic", ""); err == nil {
		t.Fatal("expected error for empty secret")
	}
	if err := authSetKey(ctx, d, "anthropic", "sk-ant-0000000000000000000000"); err != nil {
		t.Fatalf("authSetKey: %v", err)
	}
	if d.lastP["provider_id"] != "anthropic" {
		t.Fatalf("last params = %+v", d.lastP)
	}

	// OAuth start -> status -> cancel -> logout.
	flow, err := authStartOAuth(ctx, d, "gemini")
	if err != nil || flow.FlowID != "oauth_1" || flow.AuthURL != "https://accounts.google.com/o/oauth2/v2/auth" {
		t.Fatalf("authStartOAuth = %+v, %v", flow, err)
	}
	st, err := authOAuthStatus(ctx, d, "oauth_1")
	if err != nil || st.State != "completed" || st.ExpiresAtMs != 1790000000000 {
		t.Fatalf("authOAuthStatus = %+v, %v", st, err)
	}
	if err := authCancelOAuth(ctx, d, "oauth_1"); err != nil {
		t.Fatalf("authCancelOAuth: %v", err)
	}
	if err := authLogout(ctx, d, "gemini"); err != nil {
		t.Fatalf("authLogout: %v", err)
	}
	if err := authDeleteKey(ctx, d, "anthropic"); err != nil {
		t.Fatalf("authDeleteKey: %v", err)
	}

	// provider.test and config.reload.
	res, err := providerTest(ctx, d, "anthropic")
	if err != nil || !res.OK || res.ModelsCount != 3 || res.LatencyMs != 42 {
		t.Fatalf("providerTest = %+v, %v", res, err)
	}
	if err := configReload(ctx, d); err != nil {
		t.Fatalf("configReload: %v", err)
	}
}
