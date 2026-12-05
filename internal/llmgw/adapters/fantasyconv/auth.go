package fantasyconv

import (
	"context"
	"net/http"

	"github.com/ecrespo/umbral/internal/llmgw/ports"
)

// TokenFunc resolves a fresh credential for one outbound provider request (static API key
// or single-flight refreshed OAuth access token, REQ-LLM-010, REQ-SEC-020).
type TokenFunc func(ctx context.Context) (string, error)

// AuthScheme selects the HTTP header carrying a provider's credential.
type AuthScheme int

// Supported provider authentication header schemes.
const (
	AuthBearer AuthScheme = iota
	AuthAnthropicKey
	AuthGoogleKey
)

// AuthTransport injects a per-request credential from Token using Scheme. It sits inside
// EgressTransport so failed egress recording never triggers an OAuth refresh, and so
// credentials are never written to egress_log.
type AuthTransport struct {
	Token  TokenFunc
	Scheme AuthScheme
	Next   http.RoundTripper
}

// RoundTrip implements http.RoundTripper.
func (t AuthTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	next := t.Next
	if next == nil {
		next = http.DefaultTransport
	}
	if t.Token == nil {
		return next.RoundTrip(req)
	}
	tok, err := t.Token(req.Context())
	if err != nil {
		return nil, err
	}
	if tok == "" {
		return next.RoundTrip(req)
	}
	clone := req.Clone(req.Context())
	switch t.Scheme {
	case AuthAnthropicKey:
		clone.Header.Del("Authorization")
		clone.Header.Set("x-api-key", tok)
	case AuthGoogleKey:
		clone.Header.Del("Authorization")
		clone.Header.Set("x-goog-api-key", tok)
	default:
		clone.Header.Del("x-api-key")
		clone.Header.Del("x-goog-api-key")
		clone.Header.Set("Authorization", "Bearer "+tok)
	}
	return next.RoundTrip(clone)
}

// AuthClient builds an HTTP client that records non-loopback requests in egress_log
// (EgressTransport) and injects per-request credentials (AuthTransport) when token is set.
func AuthClient(base *http.Client, provider string, log ports.EgressLog, scheme AuthScheme, token TokenFunc) *http.Client {
	c := &http.Client{}
	if base != nil {
		*c = *base
	}
	rt := c.Transport
	if token != nil {
		rt = AuthTransport{Token: token, Scheme: scheme, Next: rt}
	}
	c.Transport = EgressTransport{Provider: provider, Log: log, Next: rt}
	return c
}
