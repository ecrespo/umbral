package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveModelsPatchSupportsOAuthOpenRouterAndGoogle_REQ_SEC_020(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "models.toml")

	// 1. OpenRouter OAuth PKCE (zero client_id required).
	m, err := SaveModelsPatch(path, ModelsPatch{
		UpsertProvider: &ProviderPatch{
			ID:      "openrouter",
			Type:    "openrouter",
			BaseURL: "https://openrouter.ai/api/v1",
			OAuth: &OAuthPatch{
				Preset: "openrouter",
				Flow:   "pkce",
			},
		},
		Classes: map[string][]string{
			"code": {"openrouter/anthropic/claude-sonnet-4.5"},
		},
	})
	if err != nil {
		t.Fatalf("SaveModelsPatch(openrouter oauth): %v", err)
	}
	if len(m.Providers) != 1 {
		t.Fatalf("providers = %d, want 1", len(m.Providers))
	}
	or := m.Providers[0]
	if or.Credential.Kind != CredentialOAuth || or.OAuth == nil || or.OAuth.Preset != OAuthPresetOpenRouter {
		t.Fatalf("openrouter oauth = %+v, cred = %+v", or.OAuth, or.Credential)
	}
	if or.OAuth.KeyringPath != "umbral/oauth/openrouter" {
		t.Fatalf("openrouter keyring_path = %q, want umbral/oauth/openrouter", or.OAuth.KeyringPath)
	}

	// 2. Google Gemini OAuth PKCE (with user-supplied client_id).
	m, err = SaveModelsPatch(path, ModelsPatch{
		UpsertProvider: &ProviderPatch{
			ID:      "google",
			Type:    "google",
			BaseURL: "https://generativelanguage.googleapis.com",
			OAuth: &OAuthPatch{
				Preset:   "google",
				Flow:     "pkce",
				ClientID: "123456.apps.googleusercontent.com",
			},
		},
	})
	if err != nil {
		t.Fatalf("SaveModelsPatch(google oauth): %v", err)
	}
	var foundGoogle *Provider
	for i := range m.Providers {
		if m.Providers[i].ID == "google" {
			foundGoogle = &m.Providers[i]
		}
	}
	if foundGoogle == nil || foundGoogle.Credential.Kind != CredentialOAuth || foundGoogle.OAuth == nil {
		t.Fatalf("google oauth missing: %+v", foundGoogle)
	}
	if foundGoogle.OAuth.ClientID != "123456.apps.googleusercontent.com" {
		t.Fatalf("google client_id = %q", foundGoogle.OAuth.ClientID)
	}

	// 3. Switching a provider from OAuth back to API key reference clears [providers.oauth].
	m, err = SaveModelsPatch(path, ModelsPatch{
		UpsertProvider: &ProviderPatch{
			ID:        "openrouter",
			Type:      "openrouter",
			BaseURL:   "https://openrouter.ai/api/v1",
			APIKeyRef: "keyring:umbral/openrouter",
		},
	})
	if err != nil {
		t.Fatalf("SaveModelsPatch(switch to api_key): %v", err)
	}
	for _, p := range m.Providers {
		if p.ID == "openrouter" && (p.Credential.Kind != CredentialKeyring || p.OAuth != nil) {
			t.Fatalf("expected openrouter switched to keyring, got cred=%+v oauth=%+v", p.Credential, p.OAuth)
		}
	}

	// 4. Plaintext oauth.client_secret_ref must be rejected (Art. 4).
	if _, err := SaveModelsPatch(path, ModelsPatch{
		UpsertProvider: &ProviderPatch{
			ID:   "google",
			Type: "google",
			OAuth: &OAuthPatch{
				Preset:          "google",
				ClientID:        "123456.apps.googleusercontent.com",
				ClientSecretRef: "GOCSPX-plaintext-secret-forbidden",
			},
		},
	}); err == nil {
		t.Fatal("expected plaintext client_secret_ref to be rejected")
	}

	// 5. Mutual exclusion: api_key_ref and oauth together must fail.
	if _, err := SaveModelsPatch(path, ModelsPatch{
		UpsertProvider: &ProviderPatch{
			ID:        "openrouter",
			Type:      "openrouter",
			BaseURL:   "https://openrouter.ai/api/v1",
			APIKeyRef: "keyring:umbral/openrouter",
			OAuth:     &OAuthPatch{Preset: "openrouter"},
		},
	}); err == nil {
		t.Fatal("expected mutual exclusion error when both api_key_ref and oauth are set")
	}

	// 6. Verify written models.toml never contains plaintext secrets.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read models.toml: %v", err)
	}
	if strings.Contains(string(raw), "GOCSPX-") {
		t.Fatal("plaintext secret leaked into models.toml")
	}
}

func TestSaveModelsPatchAndSettingsPersistProviderRolesAndDefaultProfiles_REQ_LLM_013(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	modelsPath := filepath.Join(dir, "models.toml")
	m, err := SaveModelsPatch(modelsPath, ModelsPatch{
		UpsertProvider: &ProviderPatch{
			ID:        "gemini",
			Type:      "google",
			APIKeyRef: "keyring:umbral/gemini",
			Roles: map[string]string{
				"plan": "gemini-4-neon",
				"code": "gemini-4-hydrogen",
				"fast": "gemini-3.1-flash-lite",
			},
		},
	})
	if err != nil {
		t.Fatalf("SaveModelsPatch(roles): %v", err)
	}
	if len(m.Providers) != 1 || m.Providers[0].Roles["plan"] != "gemini-4-neon" || m.Providers[0].Roles["code"] != "gemini-4-hydrogen" {
		t.Fatalf("parsed provider roles = %+v", m.Providers)
	}

	settingsPath := filepath.Join(dir, "config.toml")
	prim := "orchestrator"
	sub := "coder"
	s, changed, err := SaveSettingsPatch(settingsPath, SettingsPatch{
		DefaultAgentProfile:    &prim,
		DefaultSubagentProfile: &sub,
	})
	if err != nil {
		t.Fatalf("SaveSettingsPatch(default profiles): %v", err)
	}
	if s.DefaultAgentProfile != "orchestrator" || s.DefaultSubagentProfile != "coder" {
		t.Fatalf("settings default profiles = (%q, %q)", s.DefaultAgentProfile, s.DefaultSubagentProfile)
	}
	for _, k := range changed {
		if !IsLiveSettingKey(k) {
			t.Errorf("expected %q to be live-applicable without restart", k)
		}
	}
}
