package desktop

import (
	"context"
	"errors"
	"strings"
)

const (
	paramProviderID = "provider_id"
	paramFlowID     = "flow_id"
)

// ProviderAuthView is one configured provider's auth status as returned by `auth.status`,
// with all display strings sanitized of control and bidi format characters (REQ-DSK-005).
type ProviderAuthView struct {
	ProviderID    string `json:"provider_id"`
	Type          string `json:"type"`
	Kind          string `json:"kind"`
	KeyringPath   string `json:"keyring_path,omitempty"`
	Authenticated bool   `json:"authenticated"`
	ExpiresAtMs   int64  `json:"expires_at_ms,omitempty"`
	HasRefresh    bool   `json:"has_refresh,omitempty"`
	Reason        string `json:"reason,omitempty"`
}

// OAuthFlowView is the live state of a daemon-owned OAuth 2.0 login flow (REQ-DSK-005).
type OAuthFlowView struct {
	FlowID          string `json:"flow_id"`
	ProviderID      string `json:"provider_id"`
	Flow            string `json:"flow"`
	State           string `json:"state"`
	AuthURL         string `json:"auth_url,omitempty"`
	VerificationURI string `json:"verification_uri,omitempty"`
	UserCode        string `json:"user_code,omitempty"`
	ExpiresAtMs     int64  `json:"expires_at_ms,omitempty"`
	Error           string `json:"error,omitempty"`
}

// ProviderTestResult is the result of probing one provider via `provider.test` (REQ-DSK-005).
type ProviderTestResult struct {
	ProviderID  string `json:"provider_id"`
	OK          bool   `json:"ok"`
	ModelsCount int    `json:"models_count"`
	LatencyMs   int64  `json:"latency_ms"`
	Error       string `json:"error,omitempty"`
}

func authStatus(ctx context.Context, c caller) ([]ProviderAuthView, error) {
	var resp struct {
		Providers []ProviderAuthView `json:"providers"`
	}
	if err := c.Call(ctx, "auth.status", nil, &resp); err != nil {
		return nil, err
	}
	out := make([]ProviderAuthView, 0, len(resp.Providers))
	for _, p := range resp.Providers {
		out = append(out, ProviderAuthView{
			ProviderID:    printable(p.ProviderID),
			Type:          printable(p.Type),
			Kind:          printable(p.Kind),
			KeyringPath:   printable(p.KeyringPath),
			Authenticated: p.Authenticated,
			ExpiresAtMs:   p.ExpiresAtMs,
			HasRefresh:    p.HasRefresh,
			Reason:        printable(p.Reason),
		})
	}
	return out, nil
}

func authSetKey(ctx context.Context, c caller, providerID, secret string) error {
	if strings.TrimSpace(providerID) == "" {
		return errors.New("desktop: provider_id is required")
	}
	if secret == "" {
		return errors.New("desktop: secret must not be empty")
	}
	return c.Call(ctx, "auth.set_key", map[string]any{
		paramProviderID: providerID,
		"secret":        secret,
	}, nil)
}

func authDeleteKey(ctx context.Context, c caller, providerID string) error {
	if strings.TrimSpace(providerID) == "" {
		return errors.New("desktop: provider_id is required")
	}
	return c.Call(ctx, "auth.delete_key", map[string]any{paramProviderID: providerID}, nil)
}

func authStartOAuth(ctx context.Context, c caller, providerID string) (OAuthFlowView, error) {
	if strings.TrimSpace(providerID) == "" {
		return OAuthFlowView{}, errors.New("desktop: provider_id is required")
	}
	var resp OAuthFlowView
	if err := c.Call(ctx, "auth.oauth.start", map[string]any{paramProviderID: providerID}, &resp); err != nil {
		return OAuthFlowView{}, err
	}
	return sanitizeFlow(resp), nil
}

func authOAuthStatus(ctx context.Context, c caller, flowID string) (OAuthFlowView, error) {
	if strings.TrimSpace(flowID) == "" {
		return OAuthFlowView{}, errors.New("desktop: flow_id is required")
	}
	var resp OAuthFlowView
	if err := c.Call(ctx, "auth.oauth.status", map[string]any{paramFlowID: flowID}, &resp); err != nil {
		return OAuthFlowView{}, err
	}
	return sanitizeFlow(resp), nil
}

func authCancelOAuth(ctx context.Context, c caller, flowID string) error {
	if strings.TrimSpace(flowID) == "" {
		return errors.New("desktop: flow_id is required")
	}
	return c.Call(ctx, "auth.oauth.cancel", map[string]any{paramFlowID: flowID}, nil)
}

func authLogout(ctx context.Context, c caller, providerID string) error {
	if strings.TrimSpace(providerID) == "" {
		return errors.New("desktop: provider_id is required")
	}
	return c.Call(ctx, "auth.logout", map[string]any{paramProviderID: providerID}, nil)
}

func providerTest(ctx context.Context, c caller, providerID string) (ProviderTestResult, error) {
	if strings.TrimSpace(providerID) == "" {
		return ProviderTestResult{}, errors.New("desktop: provider_id is required")
	}
	var resp ProviderTestResult
	if err := c.Call(ctx, "provider.test", map[string]any{paramProviderID: providerID}, &resp); err != nil {
		return ProviderTestResult{}, err
	}
	resp.ProviderID = printable(resp.ProviderID)
	resp.Error = printable(resp.Error)
	return resp, nil
}

func configReload(ctx context.Context, c caller) error {
	return c.Call(ctx, "config.reload", nil, nil)
}

func sanitizeFlow(f OAuthFlowView) OAuthFlowView {
	return OAuthFlowView{
		FlowID:          printable(f.FlowID),
		ProviderID:      printable(f.ProviderID),
		Flow:            printable(f.Flow),
		State:           printable(f.State),
		AuthURL:         printable(f.AuthURL),
		VerificationURI: printable(f.VerificationURI),
		UserCode:        printable(f.UserCode),
		ExpiresAtMs:     f.ExpiresAtMs,
		Error:           printable(f.Error),
	}
}

// AuthStatus returns all configured providers and their live auth state (REQ-DSK-005).
func (b *Bridge) AuthStatus() ([]ProviderAuthView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return authStatus(ctx, b.current())
}

// AuthSetKey stores a provider API key in the OS keyring via `auth.set_key` (REQ-DSK-005).
func (b *Bridge) AuthSetKey(providerID, secret string) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return authSetKey(ctx, b.current(), providerID, secret)
}

// AuthDeleteKey removes a provider API key from the OS keyring via `auth.delete_key`.
func (b *Bridge) AuthDeleteKey(providerID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return authDeleteKey(ctx, b.current(), providerID)
}

// AuthStartOAuth starts a daemon-owned OAuth 2.0 login flow via `auth.oauth.start`.
func (b *Bridge) AuthStartOAuth(providerID string) (OAuthFlowView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return authStartOAuth(ctx, b.current(), providerID)
}

// AuthOAuthStatus polls an active OAuth 2.0 login flow via `auth.oauth.status`.
func (b *Bridge) AuthOAuthStatus(flowID string) (OAuthFlowView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return authOAuthStatus(ctx, b.current(), flowID)
}

// AuthCancelOAuth cancels an in-flight OAuth 2.0 login flow via `auth.oauth.cancel`.
func (b *Bridge) AuthCancelOAuth(flowID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return authCancelOAuth(ctx, b.current(), flowID)
}

// AuthLogout revokes/removes a provider's keyring or OAuth credential via `auth.logout`.
func (b *Bridge) AuthLogout(providerID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return authLogout(ctx, b.current(), providerID)
}

// ProviderTest probes connectivity and model discovery for one provider via `provider.test`.
func (b *Bridge) ProviderTest(providerID string) (ProviderTestResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return providerTest(ctx, b.current(), providerID)
}

// ConfigReload validates and live-reloads `config.toml` and `models.toml` via `config.reload`.
func (b *Bridge) ConfigReload() error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return configReload(ctx, b.current())
}
