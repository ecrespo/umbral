package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ecrespo/umbral/internal/api"
	"github.com/ecrespo/umbral/internal/config"
	"github.com/ecrespo/umbral/internal/security"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	secports "github.com/ecrespo/umbral/internal/security/ports"
)

// authBridge connects the api.AuthManager surface (auth.* and provider.test) to the
// daemon's providerConfig, security.AuthService, and model gateway.
type authBridge struct {
	providers *providerConfig
	auth      *security.AuthService
	gw        *gateway
}

var _ api.AuthManager = (*authBridge)(nil)

func newAuthBridge(providers *providerConfig, auth *security.AuthService, gw *gateway) *authBridge {
	return &authBridge{providers: providers, auth: auth, gw: gw}
}

func (b *authBridge) keyringPathForAPIKey(providerID string) (string, error) {
	if prov, ok := b.providers.ProviderByID(providerID); ok {
		switch prov.Credential.Kind {
		case config.CredentialKeyring:
			return prov.Credential.Ref, nil
		case config.CredentialOAuth:
			return "", fmt.Errorf("provider %q uses OAuth; run `umb auth login %s` instead", providerID, providerID)
		}
	}
	return "umbral/" + providerID, nil
}

func (b *authBridge) SetKey(ctx context.Context, providerID, secret string) error {
	path, err := b.keyringPathForAPIKey(providerID)
	if err != nil {
		return api.ValidationError(err.Error())
	}
	return b.auth.SetKey(ctx, path, secret)
}

func (b *authBridge) DeleteKey(ctx context.Context, providerID string) error {
	path, err := b.keyringPathForAPIKey(providerID)
	if err != nil {
		return api.ValidationError(err.Error())
	}
	return b.auth.DeleteKey(ctx, path)
}

func (b *authBridge) StartOAuth(ctx context.Context, providerID string) (api.OAuthFlowView, error) {
	prov, ok := b.providers.ProviderByID(providerID)
	if !ok {
		return api.OAuthFlowView{}, fmt.Errorf("%w: unknown provider %q", api.ErrNotFound, providerID)
	}
	oauthCfg, err := b.providers.oauthConfigFor(ctx, prov)
	if err != nil {
		return api.OAuthFlowView{}, api.ValidationError(err.Error())
	}
	st, err := b.auth.StartOAuth(ctx, oauthCfg)
	if err != nil {
		return api.OAuthFlowView{}, err
	}
	return toFlowView(st), nil
}

func (b *authBridge) OAuthStatus(_ context.Context, flowID string) (api.OAuthFlowView, error) {
	st, err := b.auth.OAuthStatus(flowID)
	if err != nil {
		return api.OAuthFlowView{}, err
	}
	return toFlowView(st), nil
}

func (b *authBridge) CancelOAuth(_ context.Context, flowID string) error {
	return b.auth.CancelOAuth(flowID)
}

func (b *authBridge) Logout(ctx context.Context, providerID string) error {
	prov, ok := b.providers.ProviderByID(providerID)
	if !ok {
		return fmt.Errorf("%w: unknown provider %q", api.ErrNotFound, providerID)
	}
	switch prov.Credential.Kind {
	case config.CredentialOAuth, config.CredentialKeyring:
		return b.auth.DeleteKey(ctx, prov.Credential.Ref)
	default:
		return api.ValidationError(fmt.Sprintf("provider %q has no keyring or oauth credential to remove", providerID))
	}
}

func (b *authBridge) Status(ctx context.Context) ([]api.ProviderAuthView, error) {
	provs := b.providers.Providers()
	out := make([]api.ProviderAuthView, 0, len(provs))
	for _, prov := range provs {
		st := b.auth.ProviderStatus(ctx, prov.ID, string(prov.Credential.Kind), prov.Credential.Ref)
		out = append(out, api.ProviderAuthView{
			ProviderID:    prov.ID,
			Type:          prov.Type,
			Kind:          st.Kind,
			KeyringPath:   st.KeyringPath,
			Authenticated: st.Authenticated,
			ExpiresAtMs:   st.ExpiresAtMs,
			HasRefresh:    st.HasRefresh,
			Reason:        st.Reason,
		})
	}
	return out, nil
}

func (b *authBridge) TestProvider(ctx context.Context, providerID string) (api.ProviderTestResult, error) {
	prov, ok := b.providers.ProviderByID(providerID)
	if !ok {
		return api.ProviderTestResult{}, fmt.Errorf("%w: unknown provider %q", api.ErrNotFound, providerID)
	}
	start := time.Now()
	models, err := b.gw.List(ctx, true)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return api.ProviderTestResult{
			ProviderID: prov.ID, OK: false, LatencyMs: latency, Error: secdomain.Redact(err.Error()).Text,
		}, nil
	}
	count := 0
	var lastReason string
	for _, m := range models {
		if m.Provider == prov.ID {
			if m.Health == "ok" {
				count++
			} else if m.Reason != "" {
				lastReason = m.Reason
			}
		}
	}
	if count == 0 {
		for _, st := range b.providers.Statuses() {
			if st.ID == prov.ID && st.Reason != "" {
				lastReason = st.Reason
			}
		}
		if lastReason == "" && b.providers.Offline() && !strings.Contains(prov.BaseURL, "127.0.0.1") && !strings.Contains(prov.BaseURL, "localhost") {
			lastReason = "offline"
		}
		if lastReason == "" {
			lastReason = "no models returned by provider"
		}
		return api.ProviderTestResult{
			ProviderID: prov.ID, OK: false, ModelsCount: 0, LatencyMs: latency, Error: lastReason,
		}, nil
	}
	return api.ProviderTestResult{
		ProviderID: prov.ID, OK: true, ModelsCount: count, LatencyMs: latency,
	}, nil
}

func toFlowView(st secports.OAuthFlowStatus) api.OAuthFlowView {
	return api.OAuthFlowView{
		FlowID:          st.FlowID,
		ProviderID:      st.ProviderID,
		Flow:            st.Flow,
		State:           string(st.State),
		AuthURL:         st.AuthURL,
		VerificationURI: st.VerificationURI,
		UserCode:        st.UserCode,
		ExpiresAtMs:     st.ExpiresAtMs,
		Error:           st.Error,
	}
}

// Compile-time check that ErrNotFound is imported from api.
var _ = errors.Is
