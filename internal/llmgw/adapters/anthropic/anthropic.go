// Package anthropic is the native Anthropic Messages API adapter (REQ-LLM-001, REQ-LLM-010).
// Calls go through Fantasy's Anthropic provider with x-api-key (API key) or Authorization:
// Bearer (OAuth TokenSource), and model discovery reads <base_url>/v1/models.
package anthropic

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"net/http"
	"strings"
	"time"

	"charm.land/fantasy"
	fanthropic "charm.land/fantasy/providers/anthropic"

	"github.com/ecrespo/umbral/internal/llmgw/adapters/fantasyconv"
	"github.com/ecrespo/umbral/internal/llmgw/domain"
	"github.com/ecrespo/umbral/internal/llmgw/ports"
)

// DefaultBaseURL is Anthropic's API base URL.
const DefaultBaseURL = "https://api.anthropic.com"

const (
	anthropicVersion = "2023-06-01"
	discoveryTimeout = 30 * time.Second
	defaultContext   = 200_000
)

// Config configures one native Anthropic provider entry.
type Config struct {
	ID      string
	BaseURL string
	APIKey  domain.APIKey
	// TokenSource supplies dynamic OAuth Bearer tokens per request when configured.
	TokenSource fantasyconv.TokenFunc
	Egress      ports.EgressLog
	HTTPClient  *http.Client
}

// Provider is a native Anthropic provider.
type Provider struct {
	cfg    Config
	client *http.Client
	fp     fantasy.Provider
}

// Format never prints credentials held inside the provider.
func (p *Provider) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "anthropic provider %q", p.cfg.ID)
}

// New builds a native Anthropic adapter.
func New(cfg Config) (*Provider, error) {
	if cfg.ID == "" {
		return nil, errors.New("anthropic: a provider id is required")
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	if err := fantasyconv.CheckBaseURL(cfg.BaseURL); err != nil {
		return nil, err
	}

	var client *http.Client
	opts := []fanthropic.Option{
		fanthropic.WithName(cfg.ID),
		fanthropic.WithBaseURL(strings.TrimSuffix(cfg.BaseURL, "/")),
	}
	if cfg.TokenSource != nil {
		client = fantasyconv.AuthClient(cfg.HTTPClient, cfg.ID, cfg.Egress, fantasyconv.AuthBearer, cfg.TokenSource)
		// The Anthropic SDK requires a placeholder key to bypass env-var discovery;
		// AuthTransport strips x-api-key and sets Authorization: Bearer per request.
		opts = append(opts, fanthropic.WithAPIKey("oauth-managed"), fanthropic.WithHTTPClient(client))
	} else {
		client = fantasyconv.Client(cfg.HTTPClient, cfg.ID, cfg.Egress)
		opts = append(opts, fanthropic.WithHTTPClient(client))
		if !cfg.APIKey.IsZero() {
			opts = append(opts, fanthropic.WithAPIKey(cfg.APIKey.Reveal()))
		}
	}

	fp, err := fanthropic.New(opts...)
	if err != nil {
		return nil, err
	}
	return &Provider{cfg: cfg, client: client, fp: fp}, nil
}

// ID implements ports.Provider.
func (p *Provider) ID() string { return p.cfg.ID }

// Local implements ports.Provider.
func (p *Provider) Local() bool { return fantasyconv.IsLocal(p.cfg.BaseURL) }

type modelList struct {
	Data []struct {
		ID string `json:"id"`
	} `json:"data"`
}

// Models implements ports.Provider by querying <base_url>/v1/models.
func (p *Provider) Models(ctx context.Context) ([]domain.Model, error) {
	ctx, cancel := context.WithTimeout(ctx, discoveryTimeout)
	defer cancel()

	base := strings.TrimSuffix(p.cfg.BaseURL, "/")
	endpoint := base + "/v1/models"
	if strings.HasSuffix(base, "/v1") {
		endpoint = base + "/models"
	}
	headers := map[string]string{"anthropic-version": anthropicVersion}
	if p.cfg.TokenSource == nil && !p.cfg.APIKey.IsZero() {
		headers["x-api-key"] = p.cfg.APIKey.Reveal()
	}

	var list modelList
	if err := fantasyconv.GetJSONWithHeaders(ctx, p.client, p.cfg.ID, endpoint, headers, &list); err != nil {
		return nil, err
	}
	out := make([]domain.Model, 0, len(list.Data))
	for _, m := range list.Data {
		if m.ID == "" {
			continue
		}
		out = append(out, domain.Model{
			ID:       domain.QualifiedID(p.cfg.ID, m.ID),
			Provider: p.cfg.ID,
			Local:    p.Local(),
			Caps: domain.Capabilities{
				Tools:         true,
				Vision:        true,
				Reasoning:     strings.Contains(m.ID, "claude-3-7") || strings.Contains(m.ID, "claude-4") || strings.Contains(m.ID, "sonnet-4") || strings.Contains(m.ID, "opus-4"),
				ContextWindow: defaultContext,
			},
			Health: domain.HealthOK,
		})
	}
	return out, nil
}

// Stream implements ports.Provider.
func (p *Provider) Stream(ctx context.Context, req domain.Request) (iter.Seq2[domain.Event, error], error) {
	lm, err := p.fp.LanguageModel(ctx, req.Model)
	if err != nil {
		return nil, fantasyconv.Error(p.cfg.ID, err)
	}
	return fantasyconv.Stream(ctx, p.cfg.ID, lm, req)
}
