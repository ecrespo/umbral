package api

import (
	"context"
	"sync"
	"testing"

	secports "github.com/ecrespo/umbral/internal/security/ports"
)

type fakeAuthManager struct {
	mu      sync.Mutex
	keys    map[string]string
	flows   map[string]OAuthFlowView
	offline bool
}

func newFakeAuthManager() *fakeAuthManager {
	return &fakeAuthManager{
		keys:  map[string]string{},
		flows: map[string]OAuthFlowView{},
	}
}

func (f *fakeAuthManager) SetKey(_ context.Context, providerID, secret string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keys[providerID] = secret
	return nil
}

func (f *fakeAuthManager) DeleteKey(_ context.Context, providerID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.keys, providerID)
	return nil
}

func (f *fakeAuthManager) StartOAuth(_ context.Context, providerID string) (OAuthFlowView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.offline {
		return OAuthFlowView{}, secports.ErrOAuthOffline
	}
	v := OAuthFlowView{
		FlowID:     "oaf_test1",
		ProviderID: providerID,
		Flow:       "pkce",
		State:      "pending",
		AuthURL:    "https://accounts.google.com/o/oauth2/v2/auth?state=abc",
	}
	f.flows[v.FlowID] = v
	return v, nil
}

func (f *fakeAuthManager) OAuthStatus(_ context.Context, flowID string) (OAuthFlowView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.flows[flowID]
	if !ok {
		return OAuthFlowView{}, secports.ErrOAuthFlowNotFound
	}
	return v, nil
}

func (f *fakeAuthManager) CancelOAuth(_ context.Context, flowID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.flows[flowID]
	if !ok {
		return secports.ErrOAuthFlowNotFound
	}
	v.State = "cancelled"
	f.flows[flowID] = v
	return nil
}

func (f *fakeAuthManager) Logout(_ context.Context, providerID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.keys, providerID)
	return nil
}

func (f *fakeAuthManager) Status(_ context.Context) ([]ProviderAuthView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]ProviderAuthView, 0, len(f.keys))
	for id := range f.keys {
		out = append(out, ProviderAuthView{
			ProviderID:    id,
			Type:          "anthropic",
			Kind:          "keyring",
			KeyringPath:   "umbral/" + id,
			Authenticated: true,
		})
	}
	return out, nil
}

func (f *fakeAuthManager) TestProvider(_ context.Context, providerID string) (ProviderTestResult, error) {
	return ProviderTestResult{ProviderID: providerID, OK: true, ModelsCount: 3, LatencyMs: 42}, nil
}

func TestAuthRPCsStoreInKeyringAndRefuseHostedAgents_REQ_SEC_019(t *testing.T) {
	t.Parallel()

	mgr := newFakeAuthManager()
	s := testServerWithConfig(t, Config{
		Auth: mgr,
	})

	cli := dial(t, s)
	if resp := cli.hello(s.Token(), ClientCLI); resp.Error != nil {
		t.Fatalf("hello: %+v", resp.Error)
	}

	// Set key, check status, delete key.
	if resp := cli.call(2, "auth.set_key", map[string]any{"provider_id": "anthropic", "secret": "sk-ant-test-123"}); resp.Error != nil {
		t.Fatalf("auth.set_key: %+v", resp.Error)
	}
	var st authStatusResult
	decodeResult(t, cli.call(3, "auth.status", nil), &st)
	if len(st.Providers) != 1 || !st.Providers[0].Authenticated || st.Providers[0].ProviderID != "anthropic" {
		t.Fatalf("auth.status = %+v", st)
	}
	if resp := cli.call(4, "auth.delete_key", map[string]any{"provider_id": "anthropic"}); resp.Error != nil {
		t.Fatalf("auth.delete_key: %+v", resp.Error)
	}

	// Hosted agent peer must receive PERMISSION_DENIED on all auth.* methods.
	sAgent := testServerWithConfig(t, Config{
		Auth:      mgr,
		AgentPeer: func(int) bool { return true },
	})
	ac := dial(t, sAgent)
	ac.hello(sAgent.Token(), ClientCLI)
	for i, m := range []string{"auth.set_key", "auth.delete_key", "auth.oauth.start", "auth.oauth.status", "auth.oauth.cancel", "auth.logout", "auth.status", "provider.test"} {
		resp := ac.call(10+i, m, map[string]any{})
		if resp.Error == nil || resp.Error.Code != codePermissionDenied {
			t.Errorf("%s from hosted agent = %+v, want PERMISSION_DENIED", m, resp.Error)
		}
	}
}

func TestAuthOAuthRPCsDriveLoginLifecycle_REQ_SEC_020(t *testing.T) {
	t.Parallel()

	mgr := newFakeAuthManager()
	s := testServerWithConfig(t, Config{Auth: mgr})
	cli := dial(t, s)
	cli.hello(s.Token(), ClientCLI)

	var flow OAuthFlowView
	decodeResult(t, cli.call(2, "auth.oauth.start", map[string]any{"provider_id": "gemini"}), &flow)
	if flow.FlowID != "oaf_test1" || flow.State != "pending" || flow.AuthURL == "" {
		t.Fatalf("auth.oauth.start = %+v", flow)
	}

	var cur OAuthFlowView
	decodeResult(t, cli.call(3, "auth.oauth.status", map[string]any{"flow_id": flow.FlowID}), &cur)
	if cur.State != "pending" {
		t.Fatalf("auth.oauth.status = %+v", cur)
	}

	if resp := cli.call(4, "auth.oauth.cancel", map[string]any{"flow_id": flow.FlowID}); resp.Error != nil {
		t.Fatalf("auth.oauth.cancel: %+v", resp.Error)
	}
	decodeResult(t, cli.call(5, "auth.oauth.status", map[string]any{"flow_id": flow.FlowID}), &cur)
	if cur.State != "cancelled" {
		t.Fatalf("status after cancel = %+v, want cancelled", cur)
	}

	// Offline error maps to PROVIDER_UNAVAILABLE.
	mgr.mu.Lock()
	mgr.offline = true
	mgr.mu.Unlock()
	resp := cli.call(6, "auth.oauth.start", map[string]any{"provider_id": "gemini"})
	if resp.Error == nil || resp.Error.Code != codeProviderUnavailable {
		t.Fatalf("offline auth.oauth.start = %+v, want PROVIDER_UNAVAILABLE", resp.Error)
	}
}

func TestProviderTestAndConfigReloadAllowedForCLI_REQ_CLI_010(t *testing.T) {
	t.Parallel()

	cfg := &fakeConfig{view: ConfigView{}}
	mgr := newFakeAuthManager()
	s := testServerWithConfig(t, Config{Configuration: cfg, Auth: mgr})

	cli := dial(t, s)
	cli.hello(s.Token(), ClientCLI)

	var res ProviderTestResult
	decodeResult(t, cli.call(2, "provider.test", map[string]any{"provider_id": "openai"}), &res)
	if !res.OK || res.ModelsCount != 3 {
		t.Fatalf("provider.test = %+v", res)
	}

	var reloaded ConfigView
	decodeResult(t, cli.call(3, "config.reload", nil), &reloaded)
	if cfg.reloads != 1 {
		t.Fatalf("config.reload count = %d, want 1", cfg.reloads)
	}
}
