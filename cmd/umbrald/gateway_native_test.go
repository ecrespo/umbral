package main

import (
	"context"
	"testing"

	"github.com/ecrespo/umbral/internal/config"
	llmdomain "github.com/ecrespo/umbral/internal/llmgw/domain"
)

func TestNativeProvidersWiredInGateway_REQ_LLM_001(t *testing.T) {
	t.Parallel()

	cases := []config.Provider{
		{ID: "anthropic", Type: "anthropic", BaseURL: "https://api.anthropic.com"},
		{ID: "openai", Type: "openai", BaseURL: "https://api.openai.com/v1"},
		{ID: "gemini", Type: "google", BaseURL: "https://generativelanguage.googleapis.com"},
		{ID: "grok", Type: "xai", BaseURL: "https://api.x.ai/v1"},
		{ID: "openrouter", Type: "openrouter", BaseURL: "https://openrouter.ai/api/v1"},
	}
	tokFn := func(context.Context) (string, error) { return "oauth-tok", nil }

	for _, tc := range cases {
		pKey, err := adapterFor(tc, llmdomain.NewAPIKey("test-key"), nil, nil)
		if err != nil || pKey == nil {
			t.Fatalf("adapterFor(%s, APIKey) = %v, %v; want non-nil adapter", tc.Type, pKey, err)
		}
		if pKey.ID() != tc.ID {
			t.Errorf("ID() = %q, want %q", pKey.ID(), tc.ID)
		}
		pOAuth, err := adapterFor(tc, llmdomain.APIKey{}, tokFn, nil)
		if err != nil || pOAuth == nil {
			t.Fatalf("adapterFor(%s, OAuth) = %v, %v; want non-nil adapter", tc.Type, pOAuth, err)
		}
	}
}
