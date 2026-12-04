package security

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/security/ports"
)

type memKeyring struct {
	mu      sync.Mutex
	down    bool
	entries map[string]string
}

func newMemKeyring() *memKeyring {
	return &memKeyring{entries: map[string]string{}}
}

func (m *memKeyring) Probe(context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.down {
		return domain.ErrKeyringUnavailable
	}
	return nil
}

func (m *memKeyring) Get(_ context.Context, path string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.down {
		return "", domain.ErrKeyringUnavailable
	}
	v, ok := m.entries[path]
	if !ok {
		return "", domain.ErrSecretNotFound
	}
	return v, nil
}

func (m *memKeyring) Set(_ context.Context, path, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.down {
		return domain.ErrKeyringUnavailable
	}
	m.entries[path] = value
	return nil
}

func (m *memKeyring) Delete(_ context.Context, path string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.down {
		return domain.ErrKeyringUnavailable
	}
	if _, ok := m.entries[path]; !ok {
		return domain.ErrSecretNotFound
	}
	delete(m.entries, path)
	return nil
}

type fakeOAuthClient struct {
	pkceBundle   domain.OAuthTokenBundle
	deviceBundle domain.OAuthTokenBundle
	refreshFn    func(ctx context.Context, cfg ports.OAuthConfig, refresh domain.Secret) (domain.OAuthTokenBundle, error)
	hits         atomic.Int32
}

func (f *fakeOAuthClient) StartPKCE(_ context.Context, cfg ports.OAuthConfig, pkce domain.PKCE, state string) (
	string, func(context.Context) (domain.OAuthTokenBundle, error), func(), error,
) {
	f.hits.Add(1)
	url := fmt.Sprintf("%s?code_challenge=%s&state=%s", cfg.AuthURL, pkce.Challenge, state)
	return url, func(context.Context) (domain.OAuthTokenBundle, error) {
		return f.pkceBundle, nil
	}, func() {}, nil
}

func (f *fakeOAuthClient) StartDevice(_ context.Context, _ ports.OAuthConfig) (
	string, string, int64, func(context.Context) (domain.OAuthTokenBundle, error), error,
) {
	f.hits.Add(1)
	return "ABCD-1234", "https://idp.example/activate", time.Now().Add(time.Minute).UnixMilli(),
		func(context.Context) (domain.OAuthTokenBundle, error) {
			return f.deviceBundle, nil
		}, nil
}

func (f *fakeOAuthClient) Refresh(ctx context.Context, cfg ports.OAuthConfig, refresh domain.Secret) (domain.OAuthTokenBundle, error) {
	f.hits.Add(1)
	if f.refreshFn != nil {
		return f.refreshFn(ctx, cfg, refresh)
	}
	return domain.OAuthTokenBundle{}, errors.New("no refresh fn")
}

func TestOAuthDeviceCodeFlowAndSingleFlightRefresh_REQ_SEC_020(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 4, 18, 0, 0, 0, time.UTC)
	var muNow sync.Mutex
	clock := func() time.Time {
		muNow.Lock()
		defer muNow.Unlock()
		return now
	}

	var refreshCalls atomic.Int32
	fake := &fakeOAuthClient{
		deviceBundle: domain.OAuthTokenBundle{
			AccessToken:  domain.NewSecret("initial-access-tok"),
			RefreshToken: domain.NewSecret("initial-refresh-tok"),
			TokenType:    "Bearer",
			ExpiresAtMs:  now.Add(10 * time.Second).UnixMilli(),
		},
		refreshFn: func(_ context.Context, _ ports.OAuthConfig, _ domain.Secret) (domain.OAuthTokenBundle, error) {
			refreshCalls.Add(1)
			time.Sleep(35 * time.Millisecond)
			return domain.OAuthTokenBundle{
				AccessToken:  domain.NewSecret("rotated-access-tok"),
				RefreshToken: domain.NewSecret("rotated-refresh-tok"),
				TokenType:    "Bearer",
				ExpiresAtMs:  clock().Add(time.Hour).UnixMilli(),
			}, nil
		},
	}

	kr := newMemKeyring()
	svc := NewAuthService(AuthConfig{
		Keyring:   kr,
		OAuth:     fake,
		Now:       clock,
		IsOffline: func() bool { return false },
	})
	defer svc.Close()

	cfg := ports.OAuthConfig{
		ProviderID:  "corp",
		Preset:      "custom",
		Flow:        "device",
		ClientID:    "umbral-cli",
		DeviceURL:   "https://idp.example/device",
		TokenURL:    "https://idp.example/token",
		KeyringPath: "umbral/oauth/corp",
	}

	st, err := svc.StartOAuth(t.Context(), cfg)
	if err != nil {
		t.Fatalf("StartOAuth: %v", err)
	}
	if st.UserCode != "ABCD-1234" || st.VerificationURI != "https://idp.example/activate" {
		t.Fatalf("unexpected device status: %+v", st)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		cur, err := svc.OAuthStatus(st.FlowID)
		if err != nil {
			t.Fatalf("OAuthStatus: %v", err)
		}
		if cur.State == ports.OAuthFlowCompleted {
			st = cur
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st.State != ports.OAuthFlowCompleted {
		t.Fatalf("flow did not complete: %+v", st)
	}

	// Advance clock past expiry so 8 concurrent Token() callers trigger single-flight refresh.
	muNow.Lock()
	now = now.Add(5 * time.Minute)
	muNow.Unlock()

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tok, err := svc.Token(t.Context(), cfg)
			if err != nil {
				errs <- err
				return
			}
			if tok.Reveal() != "rotated-access-tok" {
				errs <- fmt.Errorf("got %q, want rotated-access-tok", tok.Reveal())
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if got := refreshCalls.Load(); got != 1 {
		t.Fatalf("refresh calls = %d, want exactly 1 (single-flight)", got)
	}

	raw, err := kr.Get(t.Context(), cfg.KeyringPath)
	if err != nil {
		t.Fatalf("keyring Get: %v", err)
	}
	bundle, err := domain.ParseOAuthTokenBundle(raw)
	if err != nil || bundle.RefreshToken.Reveal() != "rotated-refresh-tok" {
		t.Fatalf("persisted bundle = %+v, err=%v", bundle, err)
	}
}

func TestOAuthBlockedWhenOffline_REQ_SEC_020(t *testing.T) {
	t.Parallel()

	kr := newMemKeyring()
	expired, _ := (domain.OAuthTokenBundle{
		AccessToken:  domain.NewSecret("old-tok"),
		RefreshToken: domain.NewSecret("ref-tok"),
		ExpiresAtMs:  time.Now().Add(-time.Hour).UnixMilli(),
	}).MarshalKeyring()
	_ = kr.Set(t.Context(), "umbral/oauth/gemini", expired)

	fake := &fakeOAuthClient{}
	svc := NewAuthService(AuthConfig{
		Keyring:   kr,
		OAuth:     fake,
		IsOffline: func() bool { return true },
	})
	defer svc.Close()

	cfg := ports.OAuthConfig{
		ProviderID:  "gemini",
		Preset:      "google",
		Flow:        "pkce",
		ClientID:    "cid",
		AuthURL:     "https://accounts.google.com/o/oauth2/v2/auth",
		TokenURL:    "https://oauth2.googleapis.com/token",
		KeyringPath: "umbral/oauth/gemini",
	}

	if _, err := svc.StartOAuth(t.Context(), cfg); !errors.Is(err, ports.ErrOAuthOffline) {
		t.Fatalf("StartOAuth offline = %v, want ErrOAuthOffline", err)
	}
	if _, err := svc.Token(t.Context(), cfg); !errors.Is(err, ports.ErrOAuthOffline) {
		t.Fatalf("Token refresh offline = %v, want ErrOAuthOffline", err)
	}
	if fake.hits.Load() != 0 {
		t.Fatalf("offline mode called OAuth client %d times, want 0", fake.hits.Load())
	}
}

func TestAuthServiceNeverLeaksSecrets_REQ_SEC_019(t *testing.T) {
	t.Parallel()

	kr := newMemKeyring()
	svc := NewAuthService(AuthConfig{Keyring: kr})
	defer svc.Close()

	const rawKey = "sk-ant-api03-super-secret-never-print-99999"
	if err := svc.SetKey(t.Context(), "umbral/anthropic", rawKey); err != nil {
		t.Fatalf("SetKey: %v", err)
	}
	st := svc.ProviderStatus(t.Context(), "anthropic", "keyring", "umbral/anthropic")
	if !st.Authenticated || st.Kind != "keyring" {
		t.Fatalf("unexpected status: %+v", st)
	}
	if strings.Contains(fmt.Sprintf("%+v", st), "super-secret") {
		t.Fatalf("ProviderStatus leaked secret: %+v", st)
	}

	if err := svc.DeleteKey(t.Context(), "umbral/anthropic"); err != nil {
		t.Fatalf("DeleteKey: %v", err)
	}
	st = svc.ProviderStatus(t.Context(), "anthropic", "keyring", "umbral/anthropic")
	if st.Authenticated {
		t.Fatalf("expected unauthenticated after DeleteKey: %+v", st)
	}
}
