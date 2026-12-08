// Package openrouter is the adapter for OpenRouter (REQ-LLM-001). Calls go through Fantasy's
// OpenRouter provider, which knows its reasoning and usage extensions; discovery reads
// `<base_url>/models`, which carries each model's prices and parameters (REQ-LLM-002).
package openrouter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"charm.land/fantasy"
	fopenrouter "charm.land/fantasy/providers/openrouter"

	"github.com/ecrespo/umbral/internal/llmgw/adapters/fantasyconv"
	"github.com/ecrespo/umbral/internal/llmgw/domain"
	"github.com/ecrespo/umbral/internal/llmgw/ports"
)

// DefaultBaseURL is OpenRouter's API.
const DefaultBaseURL = fopenrouter.DefaultURL

// Config is one provider entry of models.toml, its credential resolved.
type Config struct {
	ID          string
	BaseURL     string
	APIKey      domain.APIKey
	TokenSource fantasyconv.TokenFunc
	// Egress records every request to a host that is not loopback; without one, such a
	// request is refused (Art. 4).
	Egress ports.EgressLog
	// HTTPClient is used for discovery and calls; nil means a default one.
	HTTPClient *http.Client
}

// Provider is OpenRouter, or a server that speaks its API.
type Provider struct {
	cfg Config
	// client reads the model list at base_url itself; calls go through fp.
	client *http.Client
	fp     fantasy.Provider
}

// Format keeps every verb from printing the provider's insides, where Fantasy holds the key
// as a plain string.
func (p *Provider) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "openrouter provider %q", p.cfg.ID)
}

const discoveryTimeout = 30 * time.Second

// New builds the adapter. Fantasy's provider has OpenRouter's URL built in, so when
// models.toml names another base URL, the HTTP client rewrites requests to it.
func New(cfg Config) (*Provider, error) {
	if cfg.ID == "" {
		return nil, errors.New("openrouter: a provider id is required")
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	if err := fantasyconv.CheckBaseURL(cfg.BaseURL); err != nil {
		return nil, err
	}
	if err := checkHTTPSOrLoopback(cfg.BaseURL); err != nil {
		return nil, err
	}
	// Egress is recorded innermost, after the rewrite, so the log names the host the request
	// really goes to.
	var discovery *http.Client
	if cfg.TokenSource != nil {
		discovery = fantasyconv.AuthClient(cfg.HTTPClient, cfg.ID, cfg.Egress, fantasyconv.AuthBearer, cfg.TokenSource)
	} else {
		discovery = fantasyconv.Client(cfg.HTTPClient, cfg.ID, cfg.Egress)
	}
	discovery.CheckRedirect = safeRedirectPolicy
	client := discovery
	base := strings.TrimSuffix(cfg.BaseURL, "/")
	if base != DefaultBaseURL {
		c := *discovery
		c.Transport = rewrite{from: DefaultBaseURL, to: base, next: discovery.Transport}
		c.CheckRedirect = safeRedirectPolicy
		client = &c
	}
	opts := []fopenrouter.Option{fopenrouter.WithName(cfg.ID), fopenrouter.WithHTTPClient(client)}
	if cfg.TokenSource != nil {
		opts = append(opts, fopenrouter.WithAPIKey("oauth-managed"))
	} else if !cfg.APIKey.IsZero() {
		opts = append(opts, fopenrouter.WithAPIKey(cfg.APIKey.Reveal()))
	}
	fp, err := fopenrouter.New(opts...)
	if err != nil {
		return nil, err
	}
	return &Provider{cfg: cfg, client: discovery, fp: fp}, nil
}

// ID implements ports.Provider.
func (p *Provider) ID() string { return p.cfg.ID }

// Local implements ports.Provider: OpenRouter is a remote service.
func (p *Provider) Local() bool { return false }

type modelList struct {
	Data []struct {
		ID            string `json:"id"`
		ContextLength int64  `json:"context_length"`
		Pricing       struct {
			Prompt     string `json:"prompt"`
			Completion string `json:"completion"`
		} `json:"pricing"`
		Architecture struct {
			InputModalities []string `json:"input_modalities"`
		} `json:"architecture"`
		SupportedParameters []string `json:"supported_parameters"`
	} `json:"data"`
}

// Models implements ports.Provider.
func (p *Provider) Models(ctx context.Context) ([]domain.Model, error) {
	ctx, cancel := context.WithTimeout(ctx, discoveryTimeout)
	defer cancel()
	var list modelList
	url := strings.TrimSuffix(p.cfg.BaseURL, "/") + "/models"
	apiKey := ""
	if p.cfg.TokenSource == nil {
		apiKey = p.cfg.APIKey.Reveal()
	}
	if err := fantasyconv.GetJSON(ctx, p.client, p.cfg.ID, url, apiKey, &list); err != nil {
		return nil, err
	}
	out := make([]domain.Model, 0, len(list.Data))
	for _, m := range list.Data {
		cleanID := sanitizeModelID(m.ID)
		if cleanID == "" {
			continue
		}
		ctxLen := max(m.ContextLength, 0)
		params := m.SupportedParameters
		out = append(out, domain.Model{
			ID: domain.QualifiedID(p.cfg.ID, cleanID), Provider: p.cfg.ID,
			Caps: domain.Capabilities{
				Tools:         slices.Contains(params, "tools"),
				Reasoning:     slices.Contains(params, "reasoning"),
				JSONSchema:    slices.Contains(params, "structured_outputs"),
				Vision:        slices.Contains(m.Architecture.InputModalities, "image"),
				ContextWindow: ctxLen,
			},
			PriceInMicroUSDPerMTok:  price(m.Pricing.Prompt),
			PriceOutMicroUSDPerMTok: price(m.Pricing.Completion),
		})
	}
	return out, nil
}

// price reads OpenRouter's USD-per-token string; anything unreadable or negative is 0.
func price(s string) int64 {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return domain.MicroUSDPerMTok(v)
}

// Stream implements ports.Provider.
func (p *Provider) Stream(ctx context.Context, req domain.Request) (iter.Seq2[domain.Event, error], error) {
	lm, err := p.fp.LanguageModel(ctx, req.Model)
	if err != nil {
		return nil, fantasyconv.Error(p.cfg.ID, err)
	}
	return fantasyconv.Stream(ctx, p.cfg.ID, lm, req)
}

// rewrite sends requests for one base URL to another. Anything else is refused rather than
// passed through: the request carries the key, and a URL Fantasy builds that this adapter
// does not know must not take it to a host models.toml never named.
type rewrite struct {
	from, to string
	next     http.RoundTripper
}

func (r rewrite) RoundTrip(req *http.Request) (*http.Response, error) {
	u := req.URL.String()
	rest, ok := strings.CutPrefix(u, r.from)
	if !ok || (rest != "" && !strings.HasPrefix(rest, "/") && !strings.HasPrefix(rest, "?")) {
		return nil, fmt.Errorf("openrouter: refusing a request outside %s", r.from)
	}
	out := req.Clone(req.Context())
	target, err := out.URL.Parse(r.to + rest)
	if err != nil {
		return nil, err
	}
	out.URL = target
	out.Host = target.Host
	return r.next.RoundTrip(out)
}

const (
	maxRedirects         = 5
	maxModelIDRunes      = 256
	maxCatalogCacheBytes = 8 << 20 // 8 MiB
)

// checkHTTPSOrLoopback enforces HTTPS for every non-loopback endpoint (REQ-SEC-038).
func checkHTTPSOrLoopback(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return fmt.Errorf("openrouter: invalid URL %q", rawURL)
	}
	if strings.EqualFold(u.Scheme, "https") {
		return nil
	}
	if strings.EqualFold(u.Scheme, "http") && isLoopback(u.Hostname()) {
		return nil
	}
	return fmt.Errorf("openrouter: refusing non-HTTPS remote endpoint %q", rawURL)
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// safeRedirectPolicy bounds redirect hops, enforces HTTPS on remote targets, and strips
// Authorization/Cookie headers on any cross-origin redirect (REQ-SEC-038).
func safeRedirectPolicy(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return fmt.Errorf("openrouter: stopped after %d redirects", maxRedirects)
	}
	if err := checkHTTPSOrLoopback(req.URL.String()); err != nil {
		return err
	}
	if len(via) > 0 {
		prev := via[len(via)-1].URL
		if !sameOrigin(prev, req.URL) {
			req.Header.Del("Authorization")
			req.Header.Del("Proxy-Authorization")
			req.Header.Del("Cookie")
		}
	}
	return nil
}

func sameOrigin(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}

func sanitizeModelID(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	for i < len(s) {
		if s[i] == 0x1b {
			i = skipESC(s, i)
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) ||
			r == 0x061c || r == 0x200e || r == 0x200f ||
			(r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			continue
		}
		b.WriteRune(r)
	}
	clean := strings.TrimSpace(b.String())
	if utf8.RuneCountInString(clean) > maxModelIDRunes {
		clean = string([]rune(clean)[:maxModelIDRunes])
	}
	return clean
}

func skipESC(s string, i int) int {
	n := len(s)
	if i+1 >= n {
		return n
	}
	switch s[i+1] {
	case '[':
		j := i + 2
		for j < n {
			c := s[j]
			j++
			if c >= 0x40 && c <= 0x7e {
				break
			}
		}
		return j
	case ']':
		j := i + 2
		for j < n {
			if s[j] == 0x07 {
				return j + 1
			}
			if s[j] == 0x1b && j+1 < n && s[j+1] == '\\' {
				return j + 2
			}
			j++
		}
		return n
	default:
		return i + 2
	}
}

// SaveCatalogCache persists discovered OpenRouter models atomically with 0o600 permissions
// so concurrent readers never observe partial JSON and other users cannot read or tamper
// with cached catalog data (REQ-SEC-038).
func SaveCatalogCache(path string, models []domain.Model) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("openrouter: create catalog cache dir: %w", err)
	}
	payload, err := json.Marshal(models)
	if err != nil {
		return fmt.Errorf("openrouter: encode catalog cache: %w", err)
	}
	if int64(len(payload)) > maxCatalogCacheBytes {
		return fmt.Errorf("openrouter: catalog cache payload exceeds %d bytes", maxCatalogCacheBytes)
	}
	tmp, err := os.CreateTemp(dir, ".openrouter-catalog-*.tmp")
	if err != nil {
		return fmt.Errorf("openrouter: create temp catalog cache: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}
	if runtime.GOOS != "windows" {
		if err := tmp.Chmod(0o600); err != nil {
			cleanup()
			return fmt.Errorf("openrouter: chmod catalog cache: %w", err)
		}
	}
	if _, err := tmp.Write(payload); err != nil {
		cleanup()
		return fmt.Errorf("openrouter: write catalog cache: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("openrouter: sync catalog cache: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("openrouter: close catalog cache: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("openrouter: rename catalog cache: %w", err)
	}
	return nil
}

// LoadCatalogCache reads a persisted OpenRouter catalog cache with strict permission,
// symlink, and size checks (REQ-SEC-038).
func LoadCatalogCache(path string) ([]domain.Model, error) {
	linfo, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("openrouter: catalog cache %s must not be a symlink", path)
	}
	// #nosec G304 -- path is the daemon's own catalog cache path validated above
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("openrouter: catalog cache %s is not a regular file", path)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o022 != 0 {
		return nil, fmt.Errorf("openrouter: catalog cache %s has unsafe mode %04o", path, info.Mode().Perm())
	}
	if info.Size() > maxCatalogCacheBytes {
		return nil, fmt.Errorf("openrouter: catalog cache %s exceeds %d bytes", path, maxCatalogCacheBytes)
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxCatalogCacheBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > maxCatalogCacheBytes {
		return nil, fmt.Errorf("openrouter: catalog cache %s exceeds %d bytes", path, maxCatalogCacheBytes)
	}
	var loaded []domain.Model
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return nil, fmt.Errorf("openrouter: parse catalog cache: %w", err)
	}
	out := make([]domain.Model, 0, len(loaded))
	for _, m := range loaded {
		m.ID = sanitizeModelID(m.ID)
		if m.ID == "" {
			continue
		}
		m.Caps.ContextWindow = max(m.Caps.ContextWindow, 0)
		out = append(out, m)
	}
	return out, nil
}
