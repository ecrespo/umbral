package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// OAuthPatch configures a `[providers.oauth]` block in `models.toml` (delta
// `2026-12-provider-patch-oauth`, REQ-SEC-020). ClientSecretRef MUST be empty or a
// `keyring:<path>` / `env:<VAR>` reference; plaintext secrets are refused (Art. 4).
type OAuthPatch struct {
	Preset          string   `json:"preset"`
	Flow            string   `json:"flow,omitempty"`
	ClientID        string   `json:"client_id,omitempty"`
	ClientSecretRef string   `json:"client_secret_ref,omitempty"`
	AuthURL         string   `json:"auth_url,omitempty"`
	TokenURL        string   `json:"token_url,omitempty"`
	DeviceURL       string   `json:"device_url,omitempty"`
	Scopes          []string `json:"scopes,omitempty"`
	KeyringPath     string   `json:"keyring_path,omitempty"`
}

// ProviderPatch adds or updates one `[[providers]]` entry in `models.toml` (DD-041,
// delta `2026-12-provider-patch-oauth`). APIKeyRef MUST be empty (local or OAuth provider)
// or a reference (`keyring:<path>` or `env:<VAR>`); plaintext credentials are strictly
// refused (Art. 4, REQ-SEC-004). APIKeyRef and OAuth are mutually exclusive.
type ProviderPatch struct {
	ID          string            `json:"id"`
	Type        string            `json:"type"`
	BaseURL     string            `json:"base_url,omitempty"`
	APIKeyRef   string            `json:"api_key_ref,omitempty"`
	OAuth       *OAuthPatch       `json:"oauth,omitempty"`
	MaxParallel int               `json:"max_parallel,omitempty"`
	Roles       map[string]string `json:"roles,omitempty"`
}

// ModelsPatch carries optional updates for `models.toml` (`[router]`, `[classes]`, `[[providers]]`).
type ModelsPatch struct {
	Policy              *string             `json:"policy,omitempty"`
	Offline             *bool               `json:"offline,omitempty"`
	MaxCostUSDPerThread *float64            `json:"max_cost_usd_per_thread,omitempty"`
	BreakerFailures     *int                `json:"breaker_failures,omitempty"`
	BreakerCooldownS    *int                `json:"breaker_cooldown,omitempty"`
	Classes             map[string][]string `json:"classes,omitempty"`
	UpsertProvider      *ProviderPatch      `json:"upsert_provider,omitempty"`
	RemoveProviderID    string              `json:"remove_provider_id,omitempty"`
}

// SaveModelsPatch updates `models.toml` atomically, preserving untouched providers and fields,
// refusing plaintext credentials (Art. 4), and validating against `models.schema.json` before
// writing `0o600` (REQ-CFG-004).
func SaveModelsPatch(path string, patch ModelsPatch) (Models, error) {
	target, err := resolveLink(path)
	if err != nil {
		return Models{}, err
	}

	doc := map[string]any{}
	mode := desktopFileMode
	raw, err := os.ReadFile(target) // #nosec G304 -- user models config file
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return Models{}, fmt.Errorf("config: read %s: %w", target, err)
	default:
		if len(strings.TrimSpace(string(raw))) > 0 {
			if err := toml.Unmarshal(raw, &doc); err != nil {
				return Models{}, fmt.Errorf("%w: %s: %w", ErrSettingsInvalid, target, err)
			}
		}
		if info, serr := os.Stat(target); serr == nil {
			if m := info.Mode().Perm() & desktopFileMode; m != 0 {
				mode = m
			}
		}
	}

	// 1. Patch [router].
	if patch.Policy != nil || patch.Offline != nil || patch.MaxCostUSDPerThread != nil ||
		patch.BreakerFailures != nil || patch.BreakerCooldownS != nil {
		router, _ := doc["router"].(map[string]any)
		if router == nil {
			router = map[string]any{}
		}
		if patch.Policy != nil {
			router["policy"] = strings.TrimSpace(*patch.Policy)
		}
		if patch.Offline != nil {
			router["offline"] = *patch.Offline
		}
		if patch.MaxCostUSDPerThread != nil {
			router["max_cost_usd_per_thread"] = *patch.MaxCostUSDPerThread
		}
		if patch.BreakerFailures != nil {
			router["breaker_failures"] = *patch.BreakerFailures
		}
		if patch.BreakerCooldownS != nil {
			router["breaker_cooldown"] = *patch.BreakerCooldownS
		}
		doc["router"] = router
	}

	// 2. Patch [classes].
	if len(patch.Classes) > 0 {
		classes, _ := doc["classes"].(map[string]any)
		if classes == nil {
			classes = map[string]any{}
		}
		for cls, chain := range patch.Classes {
			cleaned := make([]string, 0, len(chain))
			for _, item := range chain {
				if s := strings.TrimSpace(item); s != "" {
					cleaned = append(cleaned, s)
				}
			}
			if len(cleaned) == 0 {
				delete(classes, cls)
			} else {
				classes[cls] = cleaned
			}
		}
		if len(classes) == 0 {
			delete(doc, "classes")
		} else {
			doc["classes"] = classes
		}
	}

	// 3. Patch [[providers]].
	if patch.UpsertProvider != nil || strings.TrimSpace(patch.RemoveProviderID) != "" {
		providers := toMapSlice(doc["providers"])
		if rmID := strings.TrimSpace(patch.RemoveProviderID); rmID != "" {
			filtered := make([]map[string]any, 0, len(providers))
			for _, pr := range providers {
				if id, _ := pr["id"].(string); id != rmID {
					filtered = append(filtered, pr)
				}
			}
			providers = filtered
		}
		if up := patch.UpsertProvider; up != nil {
			if err := validateProviderAPIKeyRef(up.APIKeyRef); err != nil {
				return Models{}, fmt.Errorf("%w: %w", ErrSettingsInvalid, err)
			}
			if err := validateProviderOAuthPatch(up.APIKeyRef, up.OAuth); err != nil {
				return Models{}, fmt.Errorf("%w: %w", ErrSettingsInvalid, err)
			}
			id := strings.TrimSpace(up.ID)
			typ := strings.TrimSpace(up.Type)
			found := false
			for i, pr := range providers {
				if pid, _ := pr["id"].(string); pid == id {
					applyProviderPatch(pr, id, typ, up)
					providers[i] = pr
					found = true
					break
				}
			}
			if !found {
				pr := map[string]any{}
				applyProviderPatch(pr, id, typ, up)
				providers = append(providers, pr)
			}
		}
		if len(providers) == 0 {
			delete(doc, "providers")
		} else {
			doc["providers"] = providers
		}
	}

	encoded, err := toml.Marshal(doc)
	if err != nil {
		return Models{}, fmt.Errorf("%w: encode models.toml: %w", ErrSettingsInvalid, err)
	}
	validated, err := parseModelsBytes(target, encoded)
	if err != nil {
		return Models{}, err
	}
	if patch.UpsertProvider != nil {
		upID := strings.TrimSpace(patch.UpsertProvider.ID)
		for _, rej := range validated.Rejected {
			if rej.ProviderID == upID {
				return Models{}, fmt.Errorf("%w: provider %q rejected on %s: %s", ErrSettingsInvalid, rej.ProviderID, rej.Field, rej.Issue)
			}
		}
	}

	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return Models{}, fmt.Errorf("config: create %s: %w", filepath.Dir(target), err)
	}
	if err := writeAtomically(target, string(encoded), mode); err != nil {
		return Models{}, err
	}
	return validated, nil
}

func validateProviderAPIKeyRef(ref string) error {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil
	}
	if strings.HasPrefix(ref, "keyring:") || strings.HasPrefix(ref, "env:") {
		return nil
	}
	return errors.New("api_key must be a keyring:<path> or env:<VAR> reference, never a plaintext secret")
}

func validateProviderOAuthPatch(apiKeyRef string, oa *OAuthPatch) error {
	if oa == nil {
		return nil
	}
	if strings.TrimSpace(apiKeyRef) != "" {
		return errors.New("provider cannot specify both api_key_ref and oauth")
	}
	if strings.TrimSpace(oa.Preset) == "" {
		return errors.New("oauth.preset is required")
	}
	if err := validateProviderAPIKeyRef(oa.ClientSecretRef); err != nil {
		return fmt.Errorf("oauth.client_secret_ref: %w", err)
	}
	return nil
}

func applyProviderPatch(dst map[string]any, id, typ string, up *ProviderPatch) {
	dst["id"] = id
	dst["type"] = typ
	if u := strings.TrimSpace(up.BaseURL); u != "" {
		dst["base_url"] = u
	} else if def := DefaultProviderBaseURL(typ); def != "" {
		delete(dst, "base_url")
	}
	if up.OAuth != nil {
		delete(dst, "api_key")
		oa := map[string]any{
			"preset": strings.TrimSpace(up.OAuth.Preset),
		}
		if f := strings.TrimSpace(up.OAuth.Flow); f != "" {
			oa["flow"] = f
		}
		if cid := strings.TrimSpace(up.OAuth.ClientID); cid != "" {
			oa["client_id"] = cid
		}
		if cs := strings.TrimSpace(up.OAuth.ClientSecretRef); cs != "" {
			oa["client_secret"] = cs
		}
		if u := strings.TrimSpace(up.OAuth.AuthURL); u != "" {
			oa["auth_url"] = u
		}
		if u := strings.TrimSpace(up.OAuth.TokenURL); u != "" {
			oa["token_url"] = u
		}
		if u := strings.TrimSpace(up.OAuth.DeviceURL); u != "" {
			oa["device_url"] = u
		}
		if len(up.OAuth.Scopes) > 0 {
			oa["scopes"] = append([]string(nil), up.OAuth.Scopes...)
		}
		if kp := strings.TrimSpace(up.OAuth.KeyringPath); kp != "" {
			oa["keyring_path"] = kp
		}
		dst["oauth"] = oa
	} else {
		delete(dst, "oauth")
		if ref := strings.TrimSpace(up.APIKeyRef); ref != "" {
			dst["api_key"] = ref
		} else {
			delete(dst, "api_key")
		}
	}
	if up.MaxParallel > 0 {
		dst["max_parallel"] = up.MaxParallel
	}
	if up.Roles != nil {
		cleaned := map[string]any{}
		for role, model := range up.Roles {
			r := strings.ToLower(strings.TrimSpace(role))
			m := strings.TrimSpace(model)
			if r != "" && m != "" {
				cleaned[r] = m
			}
		}
		if len(cleaned) == 0 {
			delete(dst, "roles")
		} else {
			dst["roles"] = cleaned
		}
	}
}

func toMapSlice(v any) []map[string]any {
	switch s := v.(type) {
	case []map[string]any:
		return s
	case []any:
		out := make([]map[string]any, 0, len(s))
		for _, item := range s {
			if m, ok := item.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	default:
		return nil
	}
}
