// Package openai is the native OpenAI API adapter (REQ-LLM-001, REQ-LLM-010). Calls go
// through Fantasy's OpenAI provider supporting Chat Completions, optional Responses API,
// organization/project headers, static API keys, and OAuth TokenSource.
package openai

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"net/http"
	"strings"
	"time"

	"charm.land/fantasy"
	fopenai "charm.land/fantasy/providers/openai"

	"github.com/ecrespo/umbral/internal/llmgw/adapters/fantasyconv"
	"github.com/ecrespo/umbral/internal/llmgw/domain"
	"github.com/ecrespo/umbral/internal/llmgw/ports"
)

// DefaultBaseURL is OpenAI's API base URL.
const DefaultBaseURL = "https://api.openai.com/v1"

const (
	discoveryTimeout = 30 * time.Second
	defaultContext   = 128_000
)

// Config configures one native OpenAI provider entry.
type Config struct {
	ID          string
	BaseURL     string
	APIKey      domain.APIKey
	TokenSource fantasyconv.TokenFunc
	Options     map[string]any
	Egress      ports.EgressLog
	HTTPClient  *http.Client
}

// Provider is a native OpenAI provider.
type Provider struct {
	cfg    Config
	client *http.Client
	fp     fantasy.Provider
}

// Format never prints credentials held inside the provider.
func (p *Provider) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "openai provider %q", p.cfg.ID)
}

// New builds a native OpenAI adapter.
func New(cfg Config) (*Provider, error) {
	if cfg.ID == "" {
		return nil, errors.New("openai: a provider id is required")
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	if err := fantasyconv.CheckBaseURL(cfg.BaseURL); err != nil {
		return nil, err
	}

	var client *http.Client
	opts := []fopenai.Option{
		fopenai.WithName(cfg.ID),
		fopenai.WithBaseURL(strings.TrimSuffix(cfg.BaseURL, "/")),
	}
	if cfg.TokenSource != nil {
		client = fantasyconv.AuthClient(cfg.HTTPClient, cfg.ID, cfg.Egress, fantasyconv.AuthBearer, cfg.TokenSource)
		// OpenAI SDK validates non-empty API key unless provided; AuthTransport replaces Authorization per request.
		opts = append(opts, fopenai.WithAPIKey("oauth-managed"), fopenai.WithHTTPClient(client))
	} else {
		client = fantasyconv.Client(cfg.HTTPClient, cfg.ID, cfg.Egress)
		opts = append(opts, fopenai.WithHTTPClient(client))
		if !cfg.APIKey.IsZero() {
			opts = append(opts, fopenai.WithAPIKey(cfg.APIKey.Reveal()))
		}
	}

	if org, _ := cfg.Options["organization"].(string); org != "" {
		opts = append(opts, fopenai.WithOrganization(org))
	}
	if proj, _ := cfg.Options["project"].(string); proj != "" {
		opts = append(opts, fopenai.WithProject(proj))
	}
	if useResp, _ := cfg.Options["use_responses_api"].(bool); useResp {
		opts = append(opts, fopenai.WithUseResponsesAPI())
	}

	fp, err := fopenai.New(opts...)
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
				Vision:        strings.Contains(m.ID, "gpt-4") || strings.Contains(m.ID, "gpt-5") || strings.HasPrefix(m.ID, "o3") || strings.HasPrefix(m.ID, "o4"),
				Reasoning:     strings.HasPrefix(m.ID, "o1") || strings.HasPrefix(m.ID, "o3") || strings.HasPrefix(m.ID, "o4") || strings.HasPrefix(m.ID, "gpt-5"),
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

// Embed implements ports.EmbeddingProvider via `<base_url>/embeddings` (REQ-IDX-002).
func (p *Provider) Embed(ctx context.Context, req domain.EmbedRequest) (domain.EmbedResponse, error) {
	endpoint := strings.TrimSuffix(p.cfg.BaseURL, "/") + "/embeddings"
	apiKey := ""
	if p.cfg.TokenSource == nil {
		apiKey = p.cfg.APIKey.Reveal()
	}
	payload := map[string]any{
		"model": req.Model,
		"input": req.Inputs,
	}
	var res struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
		Usage struct {
			PromptTokens int64 `json:"prompt_tokens"`
		} `json:"usage"`
	}
	if err := fantasyconv.PostJSON(ctx, p.client, p.cfg.ID, endpoint, apiKey, payload, &res); err != nil {
		return domain.EmbedResponse{}, err
	}
	vecs := make([][]float32, len(req.Inputs))
	for i, item := range res.Data {
		idx := item.Index
		if idx < 0 || idx >= len(vecs) {
			idx = i
		}
		if idx < len(vecs) {
			vecs[idx] = item.Embedding
		}
	}
	return domain.EmbedResponse{
		Model:       req.Model,
		Provider:    p.cfg.ID,
		Vectors:     vecs,
		InputTokens: res.Usage.PromptTokens,
	}, nil
}
