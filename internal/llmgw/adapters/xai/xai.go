// Package xai is the first-class xAI (Grok) adapter (REQ-LLM-001, REQ-LLM-010). It speaks
// xAI's OpenAI-compatible wire API at https://api.x.ai/v1 by default with Bearer API key or
// OAuth TokenSource and egress_log recording.
package xai

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"net/http"
	"strings"
	"time"

	"charm.land/fantasy"
	fcompat "charm.land/fantasy/providers/openaicompat"

	"github.com/ecrespo/umbral/internal/llmgw/adapters/fantasyconv"
	"github.com/ecrespo/umbral/internal/llmgw/domain"
	"github.com/ecrespo/umbral/internal/llmgw/ports"
)

// DefaultBaseURL is xAI's Grok API base URL.
const DefaultBaseURL = "https://api.x.ai/v1"

const (
	discoveryTimeout = 30 * time.Second
	defaultContext   = 131_072
)

// Config configures one xAI (Grok) provider entry.
type Config struct {
	ID          string
	BaseURL     string
	APIKey      domain.APIKey
	TokenSource fantasyconv.TokenFunc
	Egress      ports.EgressLog
	HTTPClient  *http.Client
}

// Provider is an xAI (Grok) provider.
type Provider struct {
	cfg    Config
	client *http.Client
	fp     fantasy.Provider
}

// Format never prints credentials held inside the provider.
func (p *Provider) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "xai provider %q", p.cfg.ID)
}

// New builds a first-class xAI (Grok) adapter.
func New(cfg Config) (*Provider, error) {
	if cfg.ID == "" {
		return nil, errors.New("xai: a provider id is required")
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	if err := fantasyconv.CheckBaseURL(cfg.BaseURL); err != nil {
		return nil, err
	}

	var client *http.Client
	opts := []fcompat.Option{
		fcompat.WithName(cfg.ID),
		fcompat.WithBaseURL(strings.TrimSuffix(cfg.BaseURL, "/")),
	}
	if cfg.TokenSource != nil {
		client = fantasyconv.AuthClient(cfg.HTTPClient, cfg.ID, cfg.Egress, fantasyconv.AuthBearer, cfg.TokenSource)
		opts = append(opts, fcompat.WithAPIKey("oauth-managed"), fcompat.WithHTTPClient(client))
	} else {
		client = fantasyconv.Client(cfg.HTTPClient, cfg.ID, cfg.Egress)
		opts = append(opts, fcompat.WithHTTPClient(client))
		if !cfg.APIKey.IsZero() {
			opts = append(opts, fcompat.WithAPIKey(cfg.APIKey.Reveal()))
		}
	}

	fp, err := fcompat.New(opts...)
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

// Models implements ports.Provider by querying <base_url>/models.
func (p *Provider) Models(ctx context.Context) ([]domain.Model, error) {
	ctx, cancel := context.WithTimeout(ctx, discoveryTimeout)
	defer cancel()

	endpoint := strings.TrimSuffix(p.cfg.BaseURL, "/") + "/models"
	apiKey := ""
	if p.cfg.TokenSource == nil {
		apiKey = p.cfg.APIKey.Reveal()
	}

	var list modelList
	if err := fantasyconv.GetJSON(ctx, p.client, p.cfg.ID, endpoint, apiKey, &list); err != nil {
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
				Vision:        strings.Contains(m.ID, "vision") || strings.Contains(m.ID, "grok-4") || strings.Contains(m.ID, "grok-3"),
				Reasoning:     strings.Contains(m.ID, "mini") || strings.Contains(m.ID, "reasoning") || strings.Contains(m.ID, "grok-4"),
				JSONSchema:    true,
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
