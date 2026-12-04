package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// OAuthTokenBundle holds one provider's OAuth 2.0 credentials stored as JSON inside the OS
// keyring (REQ-SEC-019, REQ-SEC-020). AccessToken and RefreshToken use Secret so formatting
// or logging a bundle never exposes raw token bytes.
type OAuthTokenBundle struct {
	AccessToken  Secret
	RefreshToken Secret
	TokenType    string
	// ExpiresAtMs is the access token's expiry in UTC epoch milliseconds (Constitution Art. 6),
	// or 0 when the token does not expire.
	ExpiresAtMs int64
	Scope       string
}

// String never reveals tokens.
func (b OAuthTokenBundle) String() string {
	return fmt.Sprintf("OAuthTokenBundle{token_type:%q expires_at_ms:%d has_refresh:%t}",
		b.TokenType, b.ExpiresAtMs, !b.RefreshToken.IsZero())
}

// GoString keeps %#v safe as well.
func (b OAuthTokenBundle) GoString() string { return b.String() }

// Format keeps %+v and %x safe from leaking raw token bytes.
func (b OAuthTokenBundle) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(b.String())) }

// NeedsRefresh reports whether the bundle's access token is missing, expired, or within skew
// of expiring at now. A non-expiring token (ExpiresAtMs == 0) does not need refresh unless
// its access token is empty.
func (b OAuthTokenBundle) NeedsRefresh(now time.Time, skew time.Duration) bool {
	if b.AccessToken.IsZero() {
		return true
	}
	if b.ExpiresAtMs <= 0 {
		return false
	}
	deadline := time.UnixMilli(b.ExpiresAtMs).Add(-skew)
	return !now.Before(deadline)
}

type keyringOAuthPayload struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token,omitempty"`
	TokenType    string `json:"token_type,omitempty"`
	ExpiresAtMs  int64  `json:"expires_at_ms,omitempty"`
	Scope        string `json:"scope,omitempty"`
}

// MarshalKeyring serializes the bundle for storage inside the OS keyring only (never to disk,
// SQLite, or logs).
func (b OAuthTokenBundle) MarshalKeyring() (string, error) {
	if b.AccessToken.IsZero() {
		return "", errors.New("oauth bundle: empty access_token")
	}
	raw, err := json.Marshal(keyringOAuthPayload{
		AccessToken:  b.AccessToken.Reveal(),
		RefreshToken: b.RefreshToken.Reveal(),
		TokenType:    b.TokenType,
		ExpiresAtMs:  b.ExpiresAtMs,
		Scope:        b.Scope,
	})
	if err != nil {
		return "", fmt.Errorf("oauth bundle: marshal: %w", err)
	}
	return string(raw), nil
}

// ParseOAuthTokenBundle decodes an OAuthTokenBundle previously saved via MarshalKeyring.
func ParseOAuthTokenBundle(raw string) (OAuthTokenBundle, error) {
	var p keyringOAuthPayload
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return OAuthTokenBundle{}, fmt.Errorf("oauth bundle: decode: %w", err)
	}
	if strings.TrimSpace(p.AccessToken) == "" {
		return OAuthTokenBundle{}, errors.New("oauth bundle: empty access_token")
	}
	return OAuthTokenBundle{
		AccessToken:  NewSecret(p.AccessToken),
		RefreshToken: NewSecret(p.RefreshToken),
		TokenType:    p.TokenType,
		ExpiresAtMs:  p.ExpiresAtMs,
		Scope:        p.Scope,
	}, nil
}

// PKCE holds one RFC 7636 S256 verifier/challenge pair.
type PKCE struct {
	Verifier  string
	Challenge string
	Method    string
}

// NewPKCE generates a fresh 32-byte cryptographically random RFC 7636 PKCE verifier (43
// raw base64url characters) and its S256 challenge.
func NewPKCE() (PKCE, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return PKCE{}, fmt.Errorf("pkce: random verifier: %w", err)
	}
	verifier := base64.RawURLEncoding.EncodeToString(buf)
	return PKCE{
		Verifier:  verifier,
		Challenge: PKCEChallengeS256(verifier),
		Method:    "S256",
	}, nil
}

// PKCEChallengeS256 computes BASE64URL-ENCODE(SHA256(ASCII(verifier))) without padding, per
// RFC 7636 §4.2.
func PKCEChallengeS256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// NewOAuthState generates a cryptographically random CSRF state parameter.
func NewOAuthState() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("oauth: random state: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
