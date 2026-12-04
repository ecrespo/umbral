package ports

import (
	"context"
	"errors"

	llmdomain "github.com/ecrespo/umbral/internal/llmgw/domain"
	"github.com/ecrespo/umbral/internal/security/domain"
)

// Sentinel errors for OAuth authentication flows (REQ-SEC-020).
var (
	// ErrOAuthOffline is returned when an OAuth login or token refresh is attempted while
	// router.offline is enabled (Constitution Art. 4).
	ErrOAuthOffline = errors.New("oauth: blocked in offline mode")
	// ErrOAuthReauthRequired is returned when a stored OAuth token is expired and has no
	// refresh token or the refresh grant was rejected by the identity provider.
	ErrOAuthReauthRequired = errors.New("oauth: re-authentication required")
	// ErrOAuthFlowNotFound is returned when querying or cancelling an unknown flow_id.
	ErrOAuthFlowNotFound = errors.New("oauth: flow not found")
)

// EgressRecorder records non-loopback outbound OAuth token requests in egress_log before
// they leave the machine (Constitution Art. 4).
type EgressRecorder interface {
	Record(ctx context.Context, r llmdomain.EgressRecord) error
}

// OAuthConfig describes one provider's OAuth 2.0 parameters without importing internal/config.
type OAuthConfig struct {
	ProviderID   string
	Preset       string
	Flow         string
	ClientID     string
	ClientSecret domain.Secret
	AuthURL      string
	TokenURL     string
	DeviceURL    string
	Scopes       []string
	KeyringPath  string
}

// OAuthFlowState is the lifecycle state of an active or completed OAuth login flow.
type OAuthFlowState string

// OAuth flow lifecycle states.
const (
	OAuthFlowPending   OAuthFlowState = "pending"
	OAuthFlowCompleted OAuthFlowState = "completed"
	OAuthFlowFailed    OAuthFlowState = "failed"
	OAuthFlowCancelled OAuthFlowState = "cancelled"
)

// OAuthFlowStatus is the safe, client-visible view of an OAuth login attempt. It never
// contains raw access tokens, refresh tokens, or client secrets.
type OAuthFlowStatus struct {
	FlowID          string
	ProviderID      string
	Flow            string
	State           OAuthFlowState
	AuthURL         string
	VerificationURI string
	UserCode        string
	ExpiresAtMs     int64
	Error           string
}

// ProviderAuthStatus describes one provider's authentication state without revealing secrets.
type ProviderAuthStatus struct {
	ProviderID    string
	Kind          string // "none" | "keyring" | "env" | "oauth"
	KeyringPath   string
	Authenticated bool
	ExpiresAtMs   int64
	HasRefresh    bool
	Reason        string
}

// OAuthClient executes OAuth 2.0 protocol exchanges (PKCE loopback, RFC 8628 Device Code,
// and refresh-token exchange).
type OAuthClient interface {
	StartPKCE(ctx context.Context, cfg OAuthConfig, pkce domain.PKCE, state string) (
		authURL string,
		wait func(ctx context.Context) (domain.OAuthTokenBundle, error),
		cancel func(),
		err error,
	)
	StartDevice(ctx context.Context, cfg OAuthConfig) (
		userCode string,
		verificationURI string,
		expiresAtMs int64,
		wait func(ctx context.Context) (domain.OAuthTokenBundle, error),
		err error,
	)
	Refresh(ctx context.Context, cfg OAuthConfig, refreshToken domain.Secret) (domain.OAuthTokenBundle, error)
}
