// Package oauth implements ports.OAuthClient for OAuth 2.0 PKCE loopback (RFC 7636),
// OpenRouter PKCE API-key exchange, RFC 8628 Device Code flow, and refresh-token rotation
// (REQ-SEC-020). Every non-loopback token request is redacted and recorded in egress_log
// before it leaves the machine (Constitution Art. 4).
package oauth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	llmdomain "github.com/ecrespo/umbral/internal/llmgw/domain"
	"github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/security/ports"
)

const (
	defaultHTTPTimeout    = 30 * time.Second
	defaultDeviceInterval = 5 * time.Second
	maxResponseBytes      = 1 << 20 // 1 MiB cap on IdP responses
	presetOpenRouter      = "openrouter"
	callbackHTML          = `<!doctype html><meta charset="utf-8"><title>Umbral</title><p>Umbral sign-in received. You may close this tab.</p>`
)

// Config configures the OAuth 2.0 HTTP adapter.
type Config struct {
	HTTPClient        *http.Client
	Egress            ports.EgressRecorder
	IsOffline         func() bool
	Now               func() time.Time
	MinDeviceInterval time.Duration
	// RecordLocal records loopback token endpoints in egress_log as well (for unit tests).
	RecordLocal bool
}

// Client implements ports.OAuthClient.
type Client struct {
	httpClient        *http.Client
	egress            ports.EgressRecorder
	isOffline         func() bool
	now               func() time.Time
	minDeviceInterval time.Duration
	recordLocal       bool
}

var _ ports.OAuthClient = (*Client)(nil)

// NewClient creates an OAuth 2.0 adapter.
func NewClient(cfg Config) *Client {
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: defaultHTTPTimeout}
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	offline := cfg.IsOffline
	if offline == nil {
		offline = func() bool { return false }
	}
	return &Client{
		httpClient:        hc,
		egress:            cfg.Egress,
		isOffline:         offline,
		now:               now,
		minDeviceInterval: cfg.MinDeviceInterval,
		recordLocal:       cfg.RecordLocal,
	}
}

// StartPKCE binds a loopback callback listener on 127.0.0.1:0, builds the authorization URL,
// and returns a wait function that completes the code-to-token exchange once the browser
// redirects back (REQ-SEC-020).
func (c *Client) StartPKCE(
	ctx context.Context,
	cfg ports.OAuthConfig,
	pkce domain.PKCE,
	state string,
) (string, func(context.Context) (domain.OAuthTokenBundle, error), func(), error) {
	if c.isOffline() {
		return "", nil, nil, ports.ErrOAuthOffline
	}
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, nil, fmt.Errorf("oauth: bind loopback callback: %w", err)
	}
	redirectURI := fmt.Sprintf("http://%s/callback", ln.Addr().String())

	authURL, err := buildAuthURL(cfg, pkce, state, redirectURI)
	if err != nil {
		_ = ln.Close()
		return "", nil, nil, err
	}

	type cbResult struct {
		code string
		err  error
	}
	ch := make(chan cbResult, 1)
	var once sync.Once
	deliver := func(res cbResult) {
		once.Do(func() { ch <- res })
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if errCode := q.Get("error"); errCode != "" {
			desc := q.Get("error_description")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, callbackHTML)
			if desc != "" {
				deliver(cbResult{err: fmt.Errorf("oauth: provider refused authorization: %s (%s)", errCode, desc)})
			} else {
				deliver(cbResult{err: fmt.Errorf("oauth: provider refused authorization: %s", errCode)})
			}
			return
		}
		if cfg.Preset != presetOpenRouter {
			gotState := q.Get("state")
			if subtle.ConstantTimeCompare([]byte(gotState), []byte(state)) != 1 {
				http.Error(w, "invalid state parameter", http.StatusBadRequest)
				return
			}
		}
		code := q.Get("code")
		if code == "" {
			http.Error(w, "missing authorization code", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, callbackHTML)
		deliver(cbResult{code: code})
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		_ = srv.Serve(ln)
	}()

	var closeOnce sync.Once
	shutdown := func() {
		closeOnce.Do(func() {
			shutCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			defer cancel()
			_ = srv.Shutdown(shutCtx)
		})
	}

	wait := func(waitCtx context.Context) (domain.OAuthTokenBundle, error) {
		defer shutdown()
		select {
		case <-waitCtx.Done():
			return domain.OAuthTokenBundle{}, waitCtx.Err()
		case res := <-ch:
			if res.err != nil {
				return domain.OAuthTokenBundle{}, res.err
			}
			if cfg.Preset == presetOpenRouter {
				return c.exchangeOpenRouterCode(waitCtx, cfg, res.code, pkce.Verifier)
			}
			return c.exchangeAuthCode(waitCtx, cfg, res.code, redirectURI, pkce.Verifier)
		}
	}

	return authURL, wait, shutdown, nil
}

// StartDevice starts an RFC 8628 Device Authorization Grant flow and returns a wait function
// that polls token_url until the user completes authorization, denies it, or expires.
func (c *Client) StartDevice(
	ctx context.Context,
	cfg ports.OAuthConfig,
) (string, string, int64, func(context.Context) (domain.OAuthTokenBundle, error), error) {
	if c.isOffline() {
		return "", "", 0, nil, ports.ErrOAuthOffline
	}
	form := url.Values{}
	form.Set("client_id", cfg.ClientID)
	if len(cfg.Scopes) > 0 {
		form.Set("scope", strings.Join(cfg.Scopes, " "))
	}
	if !cfg.ClientSecret.IsZero() {
		form.Set("client_secret", cfg.ClientSecret.Reveal())
	}

	raw, status, err := c.postForm(ctx, cfg.ProviderID, cfg.DeviceURL, form)
	if err != nil {
		return "", "", 0, nil, err
	}
	if status < 200 || status >= 300 {
		return "", "", 0, nil, fmt.Errorf("oauth: device endpoint returned HTTP %d", status)
	}

	var dev struct {
		DeviceCode              string `json:"device_code"`
		UserCode                string `json:"user_code"`
		VerificationURI         string `json:"verification_uri"`
		VerificationURIComplete string `json:"verification_uri_complete"`
		ExpiresIn               int64  `json:"expires_in"`
		Interval                int64  `json:"interval"`
	}
	if err := json.Unmarshal(raw, &dev); err != nil {
		return "", "", 0, nil, fmt.Errorf("oauth: decode device response: %w", err)
	}
	if dev.DeviceCode == "" || dev.UserCode == "" || dev.VerificationURI == "" {
		return "", "", 0, nil, errors.New("oauth: device endpoint omitted required fields")
	}

	interval := defaultDeviceInterval
	if dev.Interval > 0 {
		interval = time.Duration(dev.Interval) * time.Second
	}
	if c.minDeviceInterval > 0 {
		interval = c.minDeviceInterval
	}
	expiresIn := dev.ExpiresIn
	if expiresIn <= 0 {
		expiresIn = 600
	}
	deadline := c.now().Add(time.Duration(expiresIn) * time.Second)
	verURI := dev.VerificationURI
	if dev.VerificationURIComplete != "" {
		verURI = dev.VerificationURIComplete
	}

	wait := func(waitCtx context.Context) (domain.OAuthTokenBundle, error) {
		curInterval := interval
		for {
			timer := time.NewTimer(curInterval)
			select {
			case <-waitCtx.Done():
				timer.Stop()
				return domain.OAuthTokenBundle{}, waitCtx.Err()
			case <-timer.C:
			}
			if !c.now().Before(deadline) {
				return domain.OAuthTokenBundle{}, errors.New("oauth: device authorization expired")
			}

			pollForm := url.Values{}
			pollForm.Set("grant_type", "urn:ietf:params:oauth:grant-type:device_code")
			pollForm.Set("device_code", dev.DeviceCode)
			pollForm.Set("client_id", cfg.ClientID)
			if !cfg.ClientSecret.IsZero() {
				pollForm.Set("client_secret", cfg.ClientSecret.Reveal())
			}

			body, code, err := c.postForm(waitCtx, cfg.ProviderID, cfg.TokenURL, pollForm)
			if err != nil {
				return domain.OAuthTokenBundle{}, err
			}
			if code >= 200 && code < 300 {
				return c.parseTokenResponse(body, domain.Secret{})
			}

			var errResp struct {
				Error string `json:"error"`
			}
			_ = json.Unmarshal(body, &errResp)
			switch errResp.Error {
			case "authorization_pending":
				continue
			case "slow_down":
				curInterval += 5 * time.Second
				continue
			case "access_denied":
				return domain.OAuthTokenBundle{}, errors.New("oauth: user denied device authorization")
			case "expired_token":
				return domain.OAuthTokenBundle{}, errors.New("oauth: device code expired")
			default:
				return domain.OAuthTokenBundle{}, fmt.Errorf("oauth: device poll failed (HTTP %d, %s)", code, errResp.Error)
			}
		}
	}

	return dev.UserCode, verURI, deadline.UnixMilli(), wait, nil
}

// Refresh exchanges a refresh token for a fresh OAuthTokenBundle (REQ-SEC-020).
func (c *Client) Refresh(
	ctx context.Context,
	cfg ports.OAuthConfig,
	refreshToken domain.Secret,
) (domain.OAuthTokenBundle, error) {
	if c.isOffline() {
		return domain.OAuthTokenBundle{}, ports.ErrOAuthOffline
	}
	if refreshToken.IsZero() {
		return domain.OAuthTokenBundle{}, ports.ErrOAuthReauthRequired
	}
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken.Reveal())
	form.Set("client_id", cfg.ClientID)
	if !cfg.ClientSecret.IsZero() {
		form.Set("client_secret", cfg.ClientSecret.Reveal())
	}

	raw, status, err := c.postForm(ctx, cfg.ProviderID, cfg.TokenURL, form)
	if err != nil {
		return domain.OAuthTokenBundle{}, err
	}
	if status == http.StatusBadRequest || status == http.StatusUnauthorized {
		var errResp struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &errResp)
		if errResp.Error == "invalid_grant" {
			return domain.OAuthTokenBundle{}, fmt.Errorf("%w: invalid_grant", ports.ErrOAuthReauthRequired)
		}
	}
	if status < 200 || status >= 300 {
		return domain.OAuthTokenBundle{}, fmt.Errorf("oauth: token refresh returned HTTP %d", status)
	}
	return c.parseTokenResponse(raw, refreshToken)
}

func (c *Client) exchangeAuthCode(
	ctx context.Context,
	cfg ports.OAuthConfig,
	code, redirectURI, verifier string,
) (domain.OAuthTokenBundle, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("code_verifier", verifier)
	form.Set("client_id", cfg.ClientID)
	if !cfg.ClientSecret.IsZero() {
		form.Set("client_secret", cfg.ClientSecret.Reveal())
	}

	raw, status, err := c.postForm(ctx, cfg.ProviderID, cfg.TokenURL, form)
	if err != nil {
		return domain.OAuthTokenBundle{}, err
	}
	if status < 200 || status >= 300 {
		return domain.OAuthTokenBundle{}, fmt.Errorf("oauth: token exchange returned HTTP %d", status)
	}
	return c.parseTokenResponse(raw, domain.Secret{})
}

func (c *Client) exchangeOpenRouterCode(
	ctx context.Context,
	cfg ports.OAuthConfig,
	code, verifier string,
) (domain.OAuthTokenBundle, error) {
	payload, err := json.Marshal(map[string]string{
		"code":                  code,
		"code_verifier":         verifier,
		"code_challenge_method": "S256",
	})
	if err != nil {
		return domain.OAuthTokenBundle{}, err
	}
	raw, status, err := c.postBody(ctx, cfg.ProviderID, cfg.TokenURL, "application/json", payload)
	if err != nil {
		return domain.OAuthTokenBundle{}, err
	}
	if status < 200 || status >= 300 {
		return domain.OAuthTokenBundle{}, fmt.Errorf("oauth: openrouter key exchange returned HTTP %d", status)
	}
	var resp struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return domain.OAuthTokenBundle{}, fmt.Errorf("oauth: decode openrouter key response: %w", err)
	}
	if strings.TrimSpace(resp.Key) == "" {
		return domain.OAuthTokenBundle{}, errors.New("oauth: openrouter returned empty key")
	}
	return domain.OAuthTokenBundle{
		AccessToken: domain.NewSecret(resp.Key),
		TokenType:   "Bearer",
	}, nil
}

func (c *Client) parseTokenResponse(raw []byte, fallbackRefresh domain.Secret) (domain.OAuthTokenBundle, error) {
	var resp struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		TokenType    string `json:"token_type"`
		ExpiresIn    int64  `json:"expires_in"`
		Scope        string `json:"scope"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return domain.OAuthTokenBundle{}, fmt.Errorf("oauth: decode token response: %w", err)
	}
	if strings.TrimSpace(resp.AccessToken) == "" {
		return domain.OAuthTokenBundle{}, errors.New("oauth: token response missing access_token")
	}
	refresh := fallbackRefresh
	if resp.RefreshToken != "" {
		refresh = domain.NewSecret(resp.RefreshToken)
	}
	tokType := resp.TokenType
	if tokType == "" {
		tokType = "Bearer"
	}
	var expiresAt int64
	if resp.ExpiresIn > 0 {
		expiresAt = c.now().Add(time.Duration(resp.ExpiresIn) * time.Second).UnixMilli()
	}
	return domain.OAuthTokenBundle{
		AccessToken:  domain.NewSecret(resp.AccessToken),
		RefreshToken: refresh,
		TokenType:    tokType,
		ExpiresAtMs:  expiresAt,
		Scope:        resp.Scope,
	}, nil
}

func (c *Client) postForm(ctx context.Context, providerID, endpoint string, form url.Values) ([]byte, int, error) {
	return c.postBody(ctx, providerID, endpoint, "application/x-www-form-urlencoded", []byte(form.Encode()))
}

func (c *Client) postBody(ctx context.Context, providerID, endpoint, contentType string, body []byte) ([]byte, int, error) {
	if c.isOffline() {
		return nil, 0, ports.ErrOAuthOffline
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Host == "" {
		return nil, 0, fmt.Errorf("oauth: invalid endpoint URL %q", endpoint)
	}
	// Constitution Art. 4: record every non-loopback OAuth request in egress_log BEFORE sending
	// (fail-closed), hashing the redacted body so raw secrets/codes never enter egress_log.
	if c.egress != nil && (c.recordLocal || !isLoopbackHost(parsed.Hostname())) {
		redacted := domain.Redact(string(body))
		sum := sha256.Sum256([]byte(redacted.Text))
		rec := llmdomain.EgressRecord{
			Provider:      "oauth:" + providerID,
			Host:          parsed.Hostname(),
			Bytes:         int64(len(body)),
			PayloadSHA256: hex.EncodeToString(sum[:]),
			CreatedAt:     c.now().UnixMilli(),
		}
		if err := c.egress.Record(ctx, rec); err != nil {
			return nil, 0, fmt.Errorf("oauth: egress_log record failed (fail-closed): %w", err)
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("oauth: request to %s failed: %w", parsed.Hostname(), err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("oauth: read response from %s: %w", parsed.Hostname(), err)
	}
	return raw, resp.StatusCode, nil
}

func buildAuthURL(cfg ports.OAuthConfig, pkce domain.PKCE, state, redirectURI string) (string, error) {
	u, err := url.Parse(cfg.AuthURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("oauth: invalid auth_url %q", cfg.AuthURL)
	}
	q := u.Query()
	if cfg.Preset == presetOpenRouter {
		q.Set("callback_url", redirectURI)
		q.Set("code_challenge", pkce.Challenge)
		q.Set("code_challenge_method", pkce.Method)
	} else {
		q.Set("response_type", "code")
		q.Set("client_id", cfg.ClientID)
		q.Set("redirect_uri", redirectURI)
		q.Set("code_challenge", pkce.Challenge)
		q.Set("code_challenge_method", pkce.Method)
		q.Set("state", state)
		if len(cfg.Scopes) > 0 {
			q.Set("scope", strings.Join(cfg.Scopes, " "))
		}
		if cfg.Preset == "google" {
			q.Set("access_type", "offline")
			q.Set("prompt", "consent")
		}
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
