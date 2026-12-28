package main

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/ecrespo/umbral/internal/api"
	"github.com/ecrespo/umbral/internal/config"
	"github.com/ecrespo/umbral/internal/llmgw"
	"github.com/ecrespo/umbral/internal/llmgw/adapters/anthropic"
	"github.com/ecrespo/umbral/internal/llmgw/adapters/fantasyconv"
	"github.com/ecrespo/umbral/internal/llmgw/adapters/google"
	"github.com/ecrespo/umbral/internal/llmgw/adapters/ollama"
	"github.com/ecrespo/umbral/internal/llmgw/adapters/openai"
	"github.com/ecrespo/umbral/internal/llmgw/adapters/openaicompat"
	"github.com/ecrespo/umbral/internal/llmgw/adapters/openrouter"
	"github.com/ecrespo/umbral/internal/llmgw/adapters/xai"
	"github.com/ecrespo/umbral/internal/llmgw/adapters/yzma"
	llmdomain "github.com/ecrespo/umbral/internal/llmgw/domain"
	llmports "github.com/ecrespo/umbral/internal/llmgw/ports"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

// gateway is the model catalog and its router as the daemon runs them: rebuilt from
// models.toml and the resolved credentials whenever they change, refreshed in the background,
// and served as model.list (API Spec §5.26). The router is what the agent runtime calls models
// through (T-F1-07): it redacts with the rules in force (REQ-SEC-001, REQ-SEC-010) and records every call
// in usage (REQ-LLM-005).
type gateway struct {
	ctx      context.Context
	logger   *slog.Logger
	catalog  *llmgw.Catalog
	router   *llmgw.Router
	egress   llmports.EgressLog
	tokenFor func(config.Provider) fantasyconv.TokenFunc
}

func newGateway(ctx context.Context, logger *slog.Logger, store llmports.ModelStore, egress llmports.EgressLog, usage llmports.UsageLog, tracer llmports.Tracer, redact func(string) string) (*gateway, error) {
	catalog := llmgw.NewCatalog(store, logger)
	router, err := llmgw.NewRouter(catalog, llmgw.RouterConfig{Redact: redact, Usage: usage, Tracer: tracer, Logger: logger})
	if err != nil {
		return nil, err
	}
	return &gateway{ctx: ctx, logger: logger, catalog: catalog, router: router, egress: egress}, nil
}

// configure rebuilds the providers and discovers their models in the background
// (REQ-LLM-002: at start, and again after a reload changed them). The daemon never waits on
// a provider to start or to answer config.reload. With `router.offline = true` no remote
// provider is contacted (REQ-LLM-004).
func (g *gateway) configure(models config.Models, resolved []secdomain.ResolvedCredential) {
	// Classes first: a call between the two steps then finds new classes over the old
	// providers, whose missing candidates it skips, rather than old classes naming providers
	// a reload removed.
	g.router.Configure(models.Classes)
	parallel := map[string]int{}
	roles := make(map[string]llmgw.ProviderRoleConfig, len(models.Providers))
	for _, p := range models.Providers {
		if p.MaxParallel > 0 {
			parallel[p.ID] = p.MaxParallel
		}
		roles[p.ID] = llmgw.ProviderRoleConfig{Type: p.Type, Roles: p.Roles}
	}
	g.router.SetParallel(parallel)
	g.router.SetProviderRoles(roles)
	g.router.SetPolicy(llmgw.Policy{
		Order:           models.Router.Policy,
		BreakerFailures: models.Router.BreakerFailures,
		BreakerCooldown: time.Duration(models.Router.BreakerCooldownS) * time.Second,
	})
	g.catalog.Configure(models.Router.Offline, buildEntries(g.logger, g.egress, g.tokenFor, models, resolved))
	go func() {
		if err := g.catalog.Refresh(g.ctx); err != nil && g.ctx.Err() == nil {
			g.logger.Warn("model discovery was incomplete", slog.Any("error", err))
		}
	}()
}

// buildEntries turns each configured provider into a catalog entry: an adapter with its
// credential, or no adapter and the reason it may not run. A provider whose credential could
// not be resolved gets no adapter at all, so nothing can call it (REQ-SEC-008).
func buildEntries(logger *slog.Logger, egress llmports.EgressLog, tokenFor func(config.Provider) fantasyconv.TokenFunc, models config.Models, resolved []secdomain.ResolvedCredential) []llmgw.Entry {
	byID := make(map[string]secdomain.ResolvedCredential, len(resolved))
	for _, r := range resolved {
		byID[r.ProviderID] = r
	}
	entries := make([]llmgw.Entry, 0, len(models.Providers))
	for _, p := range models.Providers {
		cred := byID[p.ID]
		e := llmgw.Entry{ID: p.ID, Health: llmdomain.Health(cred.Health), Reason: cred.Reason}
		if cred.Health == secdomain.HealthDown {
			entries = append(entries, e)
			continue
		}
		if e.Health == "" {
			e.Health = llmdomain.HealthUnknown
		}
		var tokFn fantasyconv.TokenFunc
		if p.Credential.Kind == config.CredentialOAuth && tokenFor != nil {
			tokFn = tokenFor(p)
		}
		provider, err := adapterFor(p, llmdomain.NewAPIKey(cred.Secret.Reveal()), tokFn, egress)
		switch {
		case err != nil:
			logger.Error("a provider could not be built", slog.String("provider", p.ID), slog.Any("error", err))
			e.Health, e.Reason = llmdomain.HealthDown, llmdomain.ReasonInvalidConfig
		case provider == nil:
			// Nothing can call it, whatever its credential says.
			e.Health, e.Reason = llmdomain.HealthUnknown, llmdomain.ReasonNoAdapter
		default:
			e.Provider = provider
		}
		entries = append(entries, e)
	}
	return entries
}

// adapterFor builds the adapter for a provider type, or nil for a type this build has none
// for. Every adapter records its requests to hosts that are not loopback (Art. 4); `yzma`
// makes none.
func adapterFor(p config.Provider, key llmdomain.APIKey, tokenFn fantasyconv.TokenFunc, egress llmports.EgressLog) (llmports.Provider, error) {
	switch p.Type {
	case "anthropic":
		return anthropic.New(anthropic.Config{ID: p.ID, BaseURL: p.BaseURL, APIKey: key, TokenSource: tokenFn, Egress: egress})
	case "openai":
		return openai.New(openai.Config{ID: p.ID, BaseURL: p.BaseURL, APIKey: key, TokenSource: tokenFn, Options: p.Options, Egress: egress})
	case "google":
		return google.New(google.Config{ID: p.ID, BaseURL: p.BaseURL, APIKey: key, TokenSource: tokenFn, Options: p.Options, Egress: egress})
	case "xai":
		return xai.New(xai.Config{ID: p.ID, BaseURL: p.BaseURL, APIKey: key, TokenSource: tokenFn, Egress: egress})
	case "openai-compat", "lmstudio", "llamacpp":
		return openaicompat.New(openaicompat.Config{ID: p.ID, BaseURL: p.BaseURL, APIKey: key, Egress: egress})
	case "openrouter":
		return openrouter.New(openrouter.Config{ID: p.ID, BaseURL: p.BaseURL, APIKey: key, TokenSource: tokenFn, Egress: egress})
	case "ollama":
		return ollama.New(ollama.Config{ID: p.ID, BaseURL: p.BaseURL, APIKey: key, Options: p.Options, Egress: egress})
	case "yzma":
		// In process: no key, no egress (REQ-LLM-009).
		return yzma.New(yzma.Config{ID: p.ID, LibPath: p.LibPath, ModelsDir: p.ModelsDir, Options: p.Options})
	default:
		return nil, nil
	}
}

// List implements api.ModelService.
func (g *gateway) List(ctx context.Context, refresh bool) ([]api.Model, error) {
	models, err := g.catalog.List(ctx, refresh)
	if err != nil {
		return nil, err
	}
	out := make([]api.Model, 0, len(models))
	for _, m := range models {
		out = append(out, api.Model{
			ID: m.ID, Provider: m.Provider, Local: m.Local,
			Caps: api.ModelCaps{
				Tools: m.Caps.Tools, Vision: m.Caps.Vision, Reasoning: m.Caps.Reasoning,
				JSONSchema: m.Caps.JSONSchema, ContextWindow: m.Caps.ContextWindow,
			},
			PriceInMicroUSDPerMTok: m.PriceInMicroUSDPerMTok, PriceOutMicroUSDPerMTok: m.PriceOutMicroUSDPerMTok,
			Health: string(m.Health), Reason: m.Reason,
		})
	}
	return out, nil
}

// Route implements api.ModelRouter: the router's own plan, so what model.route answers is what
// a call of that shape would walk (REQ-RTR-003). A class models.toml does not declare has no
// candidates.
func (g *gateway) Route(ctx context.Context, q api.ModelRouteParams) (api.ModelRoute, error) {
	route, err := g.router.Route(ctx, llmgw.RouteQuery{
		Class: q.Class, Model: q.Model,
		Needs: llmgw.Needs{
			Tools: q.Tools, Vision: q.Vision, JSONSchema: q.JSONSchema, Reasoning: q.Reasoning, Tokens: q.InputTokens,
		},
	})
	switch {
	case errors.Is(err, llmdomain.ErrUnknownClass):
		route = llmgw.Route{Policy: g.router.PolicyOrder()}
	case err != nil:
		return api.ModelRoute{}, err
	}
	out := api.ModelRoute{
		Class: q.Class, Model: q.Model, Policy: route.Policy,
		Candidates: make([]api.RouteCandidate, 0, len(route.Candidates)),
	}
	rank := 0
	for _, c := range route.Candidates {
		wire := api.RouteCandidate{
			ModelID: c.ModelID, Kept: c.Kept, Reason: c.Reason, Provider: c.Provider, Local: c.Local,
			Health: string(c.Health), PriceInMicroUSDPerMTok: c.PriceInMicroUSDPerMTok,
			PriceOutMicroUSDPerMTok: c.PriceOutMicroUSDPerMTok, ContextWindow: c.ContextWindow,
			DeclaredIndex: c.DeclaredIndex,
		}
		if c.Kept {
			rank++
			r := rank
			wire.Rank = &r
		}
		out.Candidates = append(out.Candidates, wire)
	}
	return out, nil
}
