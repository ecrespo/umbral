package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	secports "github.com/ecrespo/umbral/internal/security/ports"
)

// capabilityAuth is advertised in system.hello when Auth is wired in.
const capabilityAuth = "auth"

// AuthManager is the daemon's inbound port for provider API key management, OAuth 2.0
// login lifecycle, and live provider connectivity checks (REQ-SEC-019, REQ-SEC-020,
// REQ-CLI-010). Every method is userOnly and refused to hosted agent peers (REQ-ORC-004).
type AuthManager interface {
	SetKey(ctx context.Context, providerID, secret string) error
	DeleteKey(ctx context.Context, providerID string) error
	StartOAuth(ctx context.Context, providerID string) (OAuthFlowView, error)
	OAuthStatus(ctx context.Context, flowID string) (OAuthFlowView, error)
	CancelOAuth(ctx context.Context, flowID string) error
	Logout(ctx context.Context, providerID string) error
	Status(ctx context.Context) ([]ProviderAuthView, error)
	TestProvider(ctx context.Context, providerID string) (ProviderTestResult, error)
}

// OAuthFlowView is the safe client view of an OAuth login flow. It never contains raw
// access tokens, refresh tokens, or client secrets.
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

// ProviderAuthView reports one configured provider's authentication state without secrets.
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

// ProviderTestResult reports whether a provider answers model discovery.
type ProviderTestResult struct {
	ProviderID  string `json:"provider_id"`
	OK          bool   `json:"ok"`
	ModelsCount int    `json:"models_count"`
	LatencyMs   int64  `json:"latency_ms"`
	Error       string `json:"error,omitempty"`
}

type authSetKeyParams struct {
	ProviderID string `json:"provider_id"`
	Secret     string `json:"secret"`
}

type authProviderParams struct {
	ProviderID string `json:"provider_id"`
}

type authOAuthFlowParams struct {
	FlowID string `json:"flow_id"`
}

type authStatusResult struct {
	Providers []ProviderAuthView `json:"providers"`
}

func hasAuth(cfg Config) bool { return cfg.Auth != nil }

func authMethods() map[string]method {
	return map[string]method{
		"auth.set_key":      {handle: handleAuthSetKey, userOnly: true, kinds: treeClients, params: authSetKeyParams{}, result: emptyResult{}},
		"auth.delete_key":   {handle: handleAuthDeleteKey, userOnly: true, kinds: treeClients, params: authProviderParams{}, result: emptyResult{}},
		"auth.oauth.start":  {handle: handleAuthOAuthStart, userOnly: true, kinds: treeClients, params: authProviderParams{}, result: OAuthFlowView{}},
		"auth.oauth.status": {handle: handleAuthOAuthStatus, userOnly: true, kinds: treeClients, params: authOAuthFlowParams{}, result: OAuthFlowView{}},
		"auth.oauth.cancel": {handle: handleAuthOAuthCancel, userOnly: true, kinds: treeClients, params: authOAuthFlowParams{}, result: emptyResult{}},
		"auth.logout":       {handle: handleAuthLogout, userOnly: true, kinds: treeClients, params: authProviderParams{}, result: emptyResult{}},
		"auth.status":       {handle: handleAuthStatus, userOnly: true, kinds: treeClients, params: emptyResult{}, result: authStatusResult{}},
		"provider.test":     {handle: handleProviderTest, userOnly: true, kinds: treeClients, params: authProviderParams{}, result: ProviderTestResult{}},
	}
}

func mapAuthErr(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, secports.ErrOAuthOffline):
		return &apiError{err: ErrProviderUnavailable, message: err.Error()}
	case errors.Is(err, secports.ErrOAuthFlowNotFound), errors.Is(err, secdomain.ErrSecretNotFound):
		return &apiError{err: ErrNotFound, message: err.Error()}
	case errors.Is(err, secdomain.ErrKeyringUnavailable):
		return &apiError{err: ErrProviderUnavailable, message: err.Error()}
	default:
		return err
	}
}

const (
	fieldProviderID = "provider_id"
	fieldFlowID     = "flow_id"
	issueNonEmpty   = "must not be empty"
)

func requireField(field, value string) error {
	if strings.TrimSpace(value) == "" {
		return ValidationError(field+" is required", ErrorField{Field: field, Issue: issueNonEmpty})
	}
	return nil
}

func handleAuthSetKey(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Auth == nil {
		return nil, fmt.Errorf("%w: auth.set_key", ErrNotImplemented)
	}
	var p authSetKeyParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, ValidationError("auth.set_key parameters are not an object")
	}
	if err := requireField(fieldProviderID, p.ProviderID); err != nil {
		return nil, err
	}
	if p.Secret == "" {
		return nil, ValidationError("secret is required", ErrorField{Field: "secret", Issue: issueNonEmpty})
	}
	if err := c.server.cfg.Auth.SetKey(ctx, p.ProviderID, p.Secret); err != nil {
		return nil, mapAuthErr(err)
	}
	return emptyResult{}, nil
}

func handleAuthDeleteKey(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Auth == nil {
		return nil, fmt.Errorf("%w: auth.delete_key", ErrNotImplemented)
	}
	var p authProviderParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, ValidationError("auth.delete_key parameters are not an object")
	}
	if err := requireField(fieldProviderID, p.ProviderID); err != nil {
		return nil, err
	}
	if err := c.server.cfg.Auth.DeleteKey(ctx, p.ProviderID); err != nil {
		return nil, mapAuthErr(err)
	}
	return emptyResult{}, nil
}

func handleAuthOAuthStart(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Auth == nil {
		return nil, fmt.Errorf("%w: auth.oauth.start", ErrNotImplemented)
	}
	var p authProviderParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, ValidationError("auth.oauth.start parameters are not an object")
	}
	if err := requireField(fieldProviderID, p.ProviderID); err != nil {
		return nil, err
	}
	view, err := c.server.cfg.Auth.StartOAuth(ctx, p.ProviderID)
	if err != nil {
		return nil, mapAuthErr(err)
	}
	return view, nil
}

func handleAuthOAuthStatus(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Auth == nil {
		return nil, fmt.Errorf("%w: auth.oauth.status", ErrNotImplemented)
	}
	var p authOAuthFlowParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, ValidationError("auth.oauth.status parameters are not an object")
	}
	if err := requireField(fieldFlowID, p.FlowID); err != nil {
		return nil, err
	}
	view, err := c.server.cfg.Auth.OAuthStatus(ctx, p.FlowID)
	if err != nil {
		return nil, mapAuthErr(err)
	}
	return view, nil
}

func handleAuthOAuthCancel(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Auth == nil {
		return nil, fmt.Errorf("%w: auth.oauth.cancel", ErrNotImplemented)
	}
	var p authOAuthFlowParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, ValidationError("auth.oauth.cancel parameters are not an object")
	}
	if err := requireField(fieldFlowID, p.FlowID); err != nil {
		return nil, err
	}
	if err := c.server.cfg.Auth.CancelOAuth(ctx, p.FlowID); err != nil {
		return nil, mapAuthErr(err)
	}
	return emptyResult{}, nil
}

func handleAuthLogout(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Auth == nil {
		return nil, fmt.Errorf("%w: auth.logout", ErrNotImplemented)
	}
	var p authProviderParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, ValidationError("auth.logout parameters are not an object")
	}
	if err := requireField(fieldProviderID, p.ProviderID); err != nil {
		return nil, err
	}
	if err := c.server.cfg.Auth.Logout(ctx, p.ProviderID); err != nil {
		return nil, mapAuthErr(err)
	}
	return emptyResult{}, nil
}

func handleAuthStatus(ctx context.Context, c *conn, _ json.RawMessage) (any, error) {
	if c.server.cfg.Auth == nil {
		return nil, fmt.Errorf("%w: auth.status", ErrNotImplemented)
	}
	list, err := c.server.cfg.Auth.Status(ctx)
	if err != nil {
		return nil, mapAuthErr(err)
	}
	if list == nil {
		list = []ProviderAuthView{}
	}
	return authStatusResult{Providers: list}, nil
}

func handleProviderTest(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Auth == nil {
		return nil, fmt.Errorf("%w: provider.test", ErrNotImplemented)
	}
	var p authProviderParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, ValidationError("provider.test parameters are not an object")
	}
	if err := requireField(fieldProviderID, p.ProviderID); err != nil {
		return nil, err
	}
	res, err := c.server.cfg.Auth.TestProvider(ctx, p.ProviderID)
	if err != nil {
		return nil, mapAuthErr(err)
	}
	return res, nil
}
