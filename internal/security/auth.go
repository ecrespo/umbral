package security

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/security/ports"
)

const (
	defaultRefreshSkew  = 2 * time.Minute
	defaultLoginTimeout = 10 * time.Minute
)

// AuthConfig configures AuthService (REQ-SEC-019, REQ-SEC-020).
type AuthConfig struct {
	Keyring      ports.Keyring
	OAuth        ports.OAuthClient
	IsOffline    func() bool
	Now          func() time.Time
	RefreshSkew  time.Duration
	LoginTimeout time.Duration
	OnChange     func(ctx context.Context, providerID string)
}

type activeOAuthFlow struct {
	status ports.OAuthFlowStatus
	cancel context.CancelFunc
}

// AuthService manages provider API keys and OAuth 2.0 credentials stored exclusively in the
// OS keyring, active OAuth login flows, and single-flight per-provider token refresh.
type AuthService struct {
	keyring      ports.Keyring
	oauth        ports.OAuthClient
	isOffline    func() bool
	now          func() time.Time
	refreshSkew  time.Duration
	loginTimeout time.Duration
	onChange     func(ctx context.Context, providerID string)

	mu            sync.Mutex
	flows         map[string]*activeOAuthFlow
	cache         map[string]domain.OAuthTokenBundle // keyed by keyring path
	providerLocks map[string]*sync.Mutex
	wg            sync.WaitGroup
}

// NewAuthService creates a daemon-owned AuthService.
func NewAuthService(cfg AuthConfig) *AuthService {
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	offline := cfg.IsOffline
	if offline == nil {
		offline = func() bool { return false }
	}
	skew := cfg.RefreshSkew
	if skew <= 0 {
		skew = defaultRefreshSkew
	}
	timeout := cfg.LoginTimeout
	if timeout <= 0 {
		timeout = defaultLoginTimeout
	}
	return &AuthService{
		keyring:       cfg.Keyring,
		oauth:         cfg.OAuth,
		isOffline:     offline,
		now:           now,
		refreshSkew:   skew,
		loginTimeout:  timeout,
		onChange:      cfg.OnChange,
		flows:         map[string]*activeOAuthFlow{},
		cache:         map[string]domain.OAuthTokenBundle{},
		providerLocks: map[string]*sync.Mutex{},
	}
}

// Close cancels all in-flight OAuth flows and waits for their goroutines to exit cleanly.
func (s *AuthService) Close() {
	s.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(s.flows))
	for _, f := range s.flows {
		if f.cancel != nil {
			cancels = append(cancels, f.cancel)
		}
	}
	s.mu.Unlock()
	for _, c := range cancels {
		c()
	}
	s.wg.Wait()
}

// SetKey stores a provider API key in the OS keyring (REQ-SEC-019).
func (s *AuthService) SetKey(ctx context.Context, keyringPath, secret string) error {
	if s.keyring == nil {
		return domain.ErrKeyringUnavailable
	}
	if strings.TrimSpace(keyringPath) == "" {
		return errors.New("auth: empty keyring path")
	}
	if secret == "" {
		return errors.New("auth: empty secret")
	}
	if err := s.keyring.Set(ctx, keyringPath, secret); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.cache, keyringPath)
	s.mu.Unlock()
	if s.onChange != nil {
		s.onChange(ctx, keyringPath)
	}
	return nil
}

// DeleteKey removes a provider API key or OAuth bundle from the OS keyring (REQ-SEC-019).
func (s *AuthService) DeleteKey(ctx context.Context, keyringPath string) error {
	if s.keyring == nil {
		return domain.ErrKeyringUnavailable
	}
	if strings.TrimSpace(keyringPath) == "" {
		return errors.New("auth: empty keyring path")
	}
	err := s.keyring.Delete(ctx, keyringPath)
	s.mu.Lock()
	delete(s.cache, keyringPath)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if s.onChange != nil {
		s.onChange(ctx, keyringPath)
	}
	return nil
}

// ProviderStatus reports one provider's auth status without ever returning raw secrets.
func (s *AuthService) ProviderStatus(ctx context.Context, providerID, kind, keyringPath string) ports.ProviderAuthStatus {
	st := ports.ProviderAuthStatus{
		ProviderID:  providerID,
		Kind:        kind,
		KeyringPath: keyringPath,
	}
	if kind == "none" || kind == "" {
		st.Authenticated = true
		return st
	}
	if kind == "env" {
		return st
	}
	if s.keyring == nil {
		st.Reason = domain.ReasonKeyringUnavailable
		return st
	}
	raw, err := s.keyring.Get(ctx, keyringPath)
	if err != nil {
		if errors.Is(err, domain.ErrSecretNotFound) {
			st.Reason = domain.ReasonSecretNotFound
		} else {
			st.Reason = domain.ReasonKeyringUnavailable
		}
		return st
	}
	if kind == "oauth" {
		bundle, err := domain.ParseOAuthTokenBundle(raw)
		if err != nil {
			st.Reason = "invalid_oauth_bundle"
			return st
		}
		st.Authenticated = !bundle.AccessToken.IsZero()
		st.ExpiresAtMs = bundle.ExpiresAtMs
		st.HasRefresh = !bundle.RefreshToken.IsZero()
		if bundle.NeedsRefresh(s.now(), 0) && !st.HasRefresh {
			st.Authenticated = false
			st.Reason = "token_expired"
		}
		return st
	}
	st.Authenticated = raw != ""
	return st
}

// StartOAuth begins a PKCE loopback or RFC 8628 Device Code flow inside the daemon
// (REQ-SEC-020). Refuses immediately when router.offline is enabled.
func (s *AuthService) StartOAuth(ctx context.Context, cfg ports.OAuthConfig) (ports.OAuthFlowStatus, error) {
	if s.isOffline() {
		return ports.OAuthFlowStatus{}, ports.ErrOAuthOffline
	}
	if s.oauth == nil {
		return ports.OAuthFlowStatus{}, errors.New("auth: oauth client not configured")
	}
	if s.keyring == nil {
		return ports.OAuthFlowStatus{}, domain.ErrKeyringUnavailable
	}
	if err := s.keyring.Probe(ctx); err != nil {
		return ports.OAuthFlowStatus{}, err
	}

	flowID, err := newFlowID()
	if err != nil {
		return ports.OAuthFlowStatus{}, err
	}

	detached := context.WithoutCancel(ctx)
	flowCtx, cancel := context.WithTimeout(detached, s.loginTimeout)
	st := ports.OAuthFlowStatus{
		FlowID:      flowID,
		ProviderID:  cfg.ProviderID,
		Flow:        cfg.Flow,
		State:       ports.OAuthFlowPending,
		ExpiresAtMs: s.now().Add(s.loginTimeout).UnixMilli(),
	}

	var (
		waitFn   func(context.Context) (domain.OAuthTokenBundle, error)
		extraEnd func()
	)
	if cfg.Flow == "device" {
		userCode, verURI, expMs, wait, err := s.oauth.StartDevice(flowCtx, cfg)
		if err != nil {
			cancel()
			return ports.OAuthFlowStatus{}, err
		}
		st.UserCode = userCode
		st.VerificationURI = verURI
		st.ExpiresAtMs = expMs
		waitFn = wait
	} else {
		pkce, err := domain.NewPKCE()
		if err != nil {
			cancel()
			return ports.OAuthFlowStatus{}, err
		}
		state, err := domain.NewOAuthState()
		if err != nil {
			cancel()
			return ports.OAuthFlowStatus{}, err
		}
		authURL, wait, shutdown, err := s.oauth.StartPKCE(flowCtx, cfg, pkce, state)
		if err != nil {
			cancel()
			return ports.OAuthFlowStatus{}, err
		}
		st.AuthURL = authURL
		waitFn = wait
		extraEnd = shutdown
	}

	stopAll := func() {
		cancel()
		if extraEnd != nil {
			extraEnd()
		}
	}

	s.mu.Lock()
	s.flows[flowID] = &activeOAuthFlow{status: st, cancel: stopAll}
	s.mu.Unlock()

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer stopAll()

		bundle, err := waitFn(flowCtx)
		if err != nil {
			s.finishFlow(flowID, err, 0)
			return
		}
		raw, err := bundle.MarshalKeyring()
		if err != nil {
			s.finishFlow(flowID, err, 0)
			return
		}
		saveCtx, saveCancel := context.WithTimeout(detached, 5*time.Second)
		defer saveCancel()
		if err := s.keyring.Set(saveCtx, cfg.KeyringPath, raw); err != nil {
			s.finishFlow(flowID, err, 0)
			return
		}

		s.mu.Lock()
		s.cache[cfg.KeyringPath] = bundle
		if f, ok := s.flows[flowID]; ok && f.status.State == ports.OAuthFlowPending {
			f.status.State = ports.OAuthFlowCompleted
			f.status.ExpiresAtMs = bundle.ExpiresAtMs
		}
		s.mu.Unlock()

		if s.onChange != nil {
			s.onChange(saveCtx, cfg.ProviderID)
		}
	}()

	return st, nil
}

func (s *AuthService) finishFlow(flowID string, err error, expiresAtMs int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.flows[flowID]
	if !ok || f.status.State != ports.OAuthFlowPending {
		return
	}
	if errors.Is(err, context.Canceled) {
		f.status.State = ports.OAuthFlowCancelled
		return
	}
	f.status.State = ports.OAuthFlowFailed
	f.status.Error = domain.Redact(err.Error()).Text
	if expiresAtMs > 0 {
		f.status.ExpiresAtMs = expiresAtMs
	}
}

// OAuthStatus returns the safe state of one OAuth flow.
func (s *AuthService) OAuthStatus(flowID string) (ports.OAuthFlowStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.flows[flowID]
	if !ok {
		return ports.OAuthFlowStatus{}, ports.ErrOAuthFlowNotFound
	}
	return f.status, nil
}

// CancelOAuth aborts a pending OAuth flow and releases its loopback listener if any.
func (s *AuthService) CancelOAuth(flowID string) error {
	s.mu.Lock()
	f, ok := s.flows[flowID]
	if !ok {
		s.mu.Unlock()
		return ports.ErrOAuthFlowNotFound
	}
	if f.status.State == ports.OAuthFlowPending {
		f.status.State = ports.OAuthFlowCancelled
	}
	cancel := f.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

// Token returns a valid access token for cfg, refreshing it at most once across concurrent
// callers (single-flight) and writing rotated credentials back to the OS keyring (REQ-SEC-020).
func (s *AuthService) Token(ctx context.Context, cfg ports.OAuthConfig) (domain.Secret, error) {
	lock := s.providerLock(cfg.KeyringPath)
	lock.Lock()
	defer lock.Unlock()

	s.mu.Lock()
	bundle, cached := s.cache[cfg.KeyringPath]
	s.mu.Unlock()

	if !cached {
		if s.keyring == nil {
			return domain.Secret{}, domain.ErrKeyringUnavailable
		}
		raw, err := s.keyring.Get(ctx, cfg.KeyringPath)
		if err != nil {
			return domain.Secret{}, err
		}
		parsed, err := domain.ParseOAuthTokenBundle(raw)
		if err != nil {
			return domain.Secret{}, err
		}
		bundle = parsed
		s.mu.Lock()
		s.cache[cfg.KeyringPath] = bundle
		s.mu.Unlock()
	}

	if !bundle.NeedsRefresh(s.now(), s.refreshSkew) {
		return bundle.AccessToken, nil
	}
	if s.isOffline() {
		return domain.Secret{}, ports.ErrOAuthOffline
	}
	if bundle.RefreshToken.IsZero() {
		return domain.Secret{}, ports.ErrOAuthReauthRequired
	}
	if s.oauth == nil {
		return domain.Secret{}, errors.New("auth: oauth client not configured")
	}

	refreshed, err := s.oauth.Refresh(ctx, cfg, bundle.RefreshToken)
	if err != nil {
		return domain.Secret{}, err
	}
	raw, err := refreshed.MarshalKeyring()
	if err != nil {
		return domain.Secret{}, err
	}
	if err := s.keyring.Set(ctx, cfg.KeyringPath, raw); err != nil {
		return domain.Secret{}, err
	}
	s.mu.Lock()
	s.cache[cfg.KeyringPath] = refreshed
	s.mu.Unlock()

	return refreshed.AccessToken, nil
}

func (s *AuthService) providerLock(key string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m, ok := s.providerLocks[key]; ok {
		return m
	}
	m := &sync.Mutex{}
	s.providerLocks[key] = m
	return m
}

func newFlowID() (string, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("auth: flow id: %w", err)
	}
	return "oaf_" + hex.EncodeToString(b[:]), nil
}
