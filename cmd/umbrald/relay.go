package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/ecrespo/umbral/internal/acp/adapters/relay"
	acpdomain "github.com/ecrespo/umbral/internal/acp/domain"
	acpports "github.com/ecrespo/umbral/internal/acp/ports"
	"github.com/ecrespo/umbral/internal/config"
	llmdomain "github.com/ecrespo/umbral/internal/llmgw/domain"
	llmports "github.com/ecrespo/umbral/internal/llmgw/ports"
	"github.com/ecrespo/umbral/internal/security"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

// relayKeys gives a hosted thread's relay its provider's key (or fresh OAuth bearer token via
// AuthService) at each request so a reload or OAuth token refresh is followed automatically
// (REQ-SBX-009). The agent is never given the real credential.
type relayKeys struct {
	providers *providerConfig
	auth      *security.AuthService
}

var _ acpports.Keys = relayKeys{}

func (k relayKeys) Key(ctx context.Context, provider string) (string, error) {
	if prov, ok := k.providers.ProviderByID(provider); ok && prov.Credential.Kind == config.CredentialOAuth && k.auth != nil {
		oauthCfg, err := k.providers.oauthConfigFor(ctx, prov)
		if err != nil {
			return "", err
		}
		sec, err := k.auth.Token(ctx, oauthCfg)
		if err != nil {
			return "", err
		}
		return sec.Reveal(), nil
	}
	k.providers.mu.RLock()
	defer k.providers.mu.RUnlock()
	for _, r := range k.providers.resolved {
		if r.ProviderID != provider {
			continue
		}
		if r.Health == secdomain.HealthDown {
			return "", fmt.Errorf("provider %s: its credential is unavailable: %s", provider, r.Reason)
		}
		return r.Secret.Reveal(), nil
	}
	return "", fmt.Errorf("provider %q is not configured", provider)
}

// relayEgress writes a relay's rows to the egress log Umbral's own model calls are recorded
// in (Art. 4, Tech Design §4).
type relayEgress struct{ log llmports.EgressLog }

var _ acpports.EgressLog = relayEgress{}

func (e relayEgress) Record(ctx context.Context, r acpdomain.Egress) error {
	return e.log.Record(ctx, llmdomain.EgressRecord{
		ThreadID: r.ThreadID, Provider: r.Provider, Host: r.Host,
		Bytes: r.Bytes, PayloadSHA256: r.PayloadSHA256, CreatedAt: r.CreatedAt,
	})
}

// acpRelays serves hosted threads' model relays (T-HRD-20c, T-AUI-02) over models.toml's
// providers, AuthService (for dynamic OAuth token refresh), and the gateway's egress log.
type acpRelays struct {
	providers *providerConfig
	auth      *security.AuthService
	egress    llmports.EgressLog
}

var _ acpports.Relays = acpRelays{}

func (r acpRelays) Upstream(provider string) (string, error) {
	cfg, err := relayConfigWithAuth(r.providers, r.auth, r.egress, "", provider)
	if err != nil {
		return "", err
	}
	return cfg.Upstream.BaseURL, nil
}

func (r acpRelays) Start(_ context.Context, threadID, provider string, port uint16) (acpports.Relay, error) {
	cfg, err := relayConfigWithAuth(r.providers, r.auth, r.egress, threadID, provider)
	if err != nil {
		return nil, err
	}
	cfg.Port = port
	// The relay serves the agent until its process ends, past the launch request that starts
	// it, and is closed with that process, not with ctx.
	rl, err := relay.Start(cfg) //nolint:contextcheck // outlives the launch; closed with the agent
	if err != nil {
		return nil, err
	}
	return startedRelay{rl}, nil
}

// startedRelay is a running relay as the acp host sees it.
type startedRelay struct{ *relay.Relay }

func (s startedRelay) Origin() string { return "http://" + s.Addr() }

// relayConfig is relayConfigWithAuth without an OAuth AuthService (kept for unit tests).
func relayConfig(providers *providerConfig, egress llmports.EgressLog, threadID, providerID string) (relay.Config, error) {
	return relayConfigWithAuth(providers, nil, egress, threadID, providerID)
}

// relayConfigWithAuth builds the relay config for providerID, picking the provider's native
// upstream auth header scheme and wiring dynamic OAuth token refresh when configured.
func relayConfigWithAuth(providers *providerConfig, auth *security.AuthService, egress llmports.EgressLog, threadID, providerID string) (relay.Config, error) {
	if egress == nil {
		return relay.Config{}, errors.New("relay: no egress log")
	}
	providers.mu.RLock()
	defer providers.mu.RUnlock()
	for _, prov := range providers.models.Providers {
		if prov.ID != providerID {
			continue
		}
		if prov.BaseURL == "" {
			return relay.Config{}, fmt.Errorf("relay: provider %s has no endpoint to forward to", providerID)
		}
		scheme := relayAuthScheme(prov)
		return relay.Config{
			ThreadID: threadID,
			Upstream: acpdomain.Upstream{Provider: prov.ID, BaseURL: prov.BaseURL, AuthScheme: scheme},
			Keys:     relayKeys{providers: providers, auth: auth},
			Egress:   relayEgress{log: egress},
		}, nil
	}
	return relay.Config{}, fmt.Errorf("relay: provider %q is not configured", providerID)
}

func relayAuthScheme(prov config.Provider) string {
	if prov.Credential.Kind == config.CredentialOAuth {
		return acpdomain.AuthSchemeBearer
	}
	switch prov.Type {
	case "anthropic":
		return acpdomain.AuthSchemeAnthropic
	case "google":
		return acpdomain.AuthSchemeGoogle
	default:
		return acpdomain.AuthSchemeBearer
	}
}
