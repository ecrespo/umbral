// Package google is the native Google Gemini / Vertex AI adapter (REQ-LLM-001, REQ-LLM-010).
// Supports both Gemini API keys (x-goog-api-key) and Google OAuth 2.0 Bearer tokens via
// TokenSource, plus /v1beta/models discovery.
package google

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"iter"
	"net/http"
	"slices"
	"strings"
	"time"

	"charm.land/fantasy"
	fgoogle "charm.land/fantasy/providers/google"

	"github.com/ecrespo/umbral/internal/llmgw/adapters/fantasyconv"
	"github.com/ecrespo/umbral/internal/llmgw/domain"
	"github.com/ecrespo/umbral/internal/llmgw/ports"
)

// DefaultBaseURL is the Gemini Developer API base URL.
const DefaultBaseURL = "https://generativelanguage.googleapis.com"

const (
	discoveryTimeout = 30 * time.Second
	defaultContext   = 1_000_000
)

// Config configures one native Google Gemini / Vertex AI provider entry.
type Config struct {
	ID          string
	BaseURL     string
	APIKey      domain.APIKey
	TokenSource fantasyconv.TokenFunc
	Options     map[string]any
	Egress      ports.EgressLog
	HTTPClient  *http.Client
}

// Provider is a native Google Gemini / Vertex AI provider.
type Provider struct {
	cfg    Config
	client *http.Client
	fp     fantasy.Provider
}

// Format never prints credentials held inside the provider.
func (p *Provider) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "google provider %q", p.cfg.ID)
}

// New builds a native Google Gemini / Vertex AI adapter.
func New(cfg Config) (*Provider, error) {
	if cfg.ID == "" {
		return nil, errors.New("google: a provider id is required")
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	if err := fantasyconv.CheckBaseURL(cfg.BaseURL); err != nil {
		return nil, err
	}

	var client *http.Client
	opts := []fgoogle.Option{
		fgoogle.WithName(cfg.ID),
		fgoogle.WithBaseURL(strings.TrimSuffix(cfg.BaseURL, "/")),
	}
	if proj, _ := cfg.Options["vertex_project"].(string); proj != "" {
		loc, _ := cfg.Options["vertex_location"].(string)
		if loc == "" {
			loc = "us-central1"
		}
		opts = append(opts, fgoogle.WithVertex(proj, loc))
	}

	if cfg.TokenSource != nil {
		client = fantasyconv.AuthClient(cfg.HTTPClient, cfg.ID, cfg.Egress, fantasyconv.AuthBearer, cfg.TokenSource)
		// The Google GenAI SDK checks for a non-empty APIKey on BackendGeminiAPI;
		// AuthTransport strips x-goog-api-key and sets Authorization: Bearer per request.
		opts = append(opts, fgoogle.WithGeminiAPIKey("oauth-managed"), fgoogle.WithHTTPClient(client))
	} else {
		client = fantasyconv.Client(cfg.HTTPClient, cfg.ID, cfg.Egress)
		opts = append(opts, fgoogle.WithHTTPClient(client))
		if !cfg.APIKey.IsZero() {
			opts = append(opts, fgoogle.WithGeminiAPIKey(cfg.APIKey.Reveal()))
		}
	}

	fp, err := fgoogle.New(opts...)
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
	Models []struct {
		Name                       string   `json:"name"`
		InputTokenLimit            int64    `json:"inputTokenLimit"`
		SupportedGenerationMethods []string `json:"supportedGenerationMethods"`
	} `json:"models"`
}

// Models implements ports.Provider by querying <base_url>/v1beta/models.
func (p *Provider) Models(ctx context.Context) ([]domain.Model, error) {
	ctx, cancel := context.WithTimeout(ctx, discoveryTimeout)
	defer cancel()

	endpoint := strings.TrimSuffix(p.cfg.BaseURL, "/") + "/v1beta/models"
	var headers map[string]string
	if p.cfg.TokenSource == nil && !p.cfg.APIKey.IsZero() {
		headers = map[string]string{"x-goog-api-key": p.cfg.APIKey.Reveal()}
	}

	var list modelList
	if err := fantasyconv.GetJSONWithHeaders(ctx, p.client, p.cfg.ID, endpoint, headers, &list); err != nil {
		return nil, err
	}
	out := make([]domain.Model, 0, len(list.Models))
	for _, m := range list.Models {
		if len(m.SupportedGenerationMethods) > 0 && !slices.Contains(m.SupportedGenerationMethods, "generateContent") {
			continue
		}
		name := strings.TrimPrefix(m.Name, "models/")
		if name == "" {
			continue
		}
		ctxWin := m.InputTokenLimit
		if ctxWin <= 0 {
			ctxWin = defaultContext
		}
		out = append(out, domain.Model{
			ID:       domain.QualifiedID(p.cfg.ID, name),
			Provider: p.cfg.ID,
			Local:    p.Local(),
			Caps: domain.Capabilities{
				Tools:         true,
				Vision:        true,
				Reasoning:     isGeminiReasoningModel(name),
				JSONSchema:    true,
				ContextWindow: ctxWin,
			},
			Health: domain.HealthOK,
		})
	}
	return out, nil
}

// skipThoughtSignatureValidatorB64 is Google's documented sentinel for replayed historical
// function calls that do not carry a Gemini thought_signature (e.g. from an earlier turn or
// another provider in the same thread), standard-base64 encoded as required by fantasy's
// ReasoningMetadata.Signature (v0.48.6+).
var skipThoughtSignatureValidatorB64 = base64.StdEncoding.EncodeToString([]byte("skip_thought_signature_validator"))

// Stream implements ports.Provider.
func (p *Provider) Stream(ctx context.Context, req domain.Request) (iter.Seq2[domain.Event, error], error) {
	lm, err := p.fp.LanguageModel(ctx, req.Model)
	if err != nil {
		return nil, fantasyconv.Error(p.cfg.ID, err)
	}
	var opts fantasy.ProviderOptions
	if isGeminiReasoningModel(req.Model) && !strings.Contains(strings.ToLower(p.cfg.BaseURL), "aiplatform.googleapis.com") {
		includeThoughts := true
		opts = fantasy.ProviderOptions{
			fgoogle.Name: &fgoogle.ProviderOptions{
				ThinkingConfig: &fgoogle.ThinkingConfig{
					IncludeThoughts: &includeThoughts,
				},
			},
		}
	}
	return fantasyconv.StreamWithOptions(ctx, p.cfg.ID, lm, withFallbackThoughtSignatures(req), opts)
}

func isGeminiReasoningModel(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" || strings.HasPrefix(lower, "gemma") {
		return false
	}
	return strings.Contains(lower, "2.5") ||
		strings.Contains(lower, "thinking") ||
		strings.Contains(lower, "gemini-3") ||
		strings.Contains(lower, "gemini-4")
}

func withFallbackThoughtSignatures(req domain.Request) domain.Request {
	cloned := false
	ensureCloned := func() {
		if !cloned {
			msgs := make([]domain.Message, len(req.Messages))
			copy(msgs, req.Messages)
			req.Messages = msgs
			cloned = true
		}
	}
	for i, m := range req.Messages {
		if m.Role != domain.RoleAssistant || len(m.ToolCalls) == 0 {
			continue
		}
		hasSig := false
		needsNormalize := false
		for _, tc := range m.ToolCalls {
			if tc.ThoughtSignature != "" {
				hasSig = true
				if _, err := base64.StdEncoding.DecodeString(tc.ThoughtSignature); err != nil {
					needsNormalize = true
				}
			}
		}
		if hasSig && !needsNormalize {
			continue
		}
		ensureCloned()
		tcs := make([]domain.ToolCall, len(m.ToolCalls))
		copy(tcs, m.ToolCalls)
		if !hasSig {
			tcs[0].ThoughtSignature = skipThoughtSignatureValidatorB64
		} else {
			for j := range tcs {
				if tcs[j].ThoughtSignature != "" {
					if _, err := base64.StdEncoding.DecodeString(tcs[j].ThoughtSignature); err != nil {
						tcs[j].ThoughtSignature = base64.StdEncoding.EncodeToString([]byte(tcs[j].ThoughtSignature))
					}
				}
			}
		}
		req.Messages[i].ToolCalls = tcs
	}
	return req
}
