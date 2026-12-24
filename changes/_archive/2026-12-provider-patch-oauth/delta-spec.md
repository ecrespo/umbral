# Delta Spec — `ProviderPatch.oauth` for OpenRouter and Google OAuth in Onboarding & Providers UI

> **Delta ID:** `2026-12-provider-patch-oauth`
> **Date:** 2026-12-20
> **Status:** Approved by Tech Lead (Ernesto Crespo) and folded into API Spec §5.64
> **Affected REQs:** `REQ-SEC-020`, `REQ-ONB-001`, `REQ-ONB-002`, `REQ-CFG-005`, `REQ-DSK-005`

## Summary

Extends `ProviderPatch` (used by `config.settings.update` and `config.onboarding.complete`, API Spec §5.64) with an optional `oauth` object (`OAuthPatch`) so interactive clients (Fyne Desktop Onboarding Wizard, Fyne Providers tab, and TUI) can configure OAuth 2.0 PKCE / Device Code authentication for **OpenRouter** (`preset = "openrouter"`, zero `client_id` required), **Google Gemini** (`preset = "google"`, `client_id` supplied by user), and **custom** OAuth providers directly from the UI — even when `models.toml` does not yet contain a `[providers.oauth]` block.

## Protocol & Schema Changes (Backward-Compatible, API v1.x)

1. **`ProviderPatch` (`internal/config`, `internal/api`, `internal/desktop`, `internal/tui/ports`):**
   Adds optional field `oauth?: OAuthPatch`:
   ```json
   {
     "preset": "openrouter | google | custom",
     "flow": "pkce | device",
     "client_id": "string (optional for openrouter; required for google/custom)",
     "client_secret_ref": "keyring:<path> | env:<VAR> (optional, never plaintext)",
     "auth_url": "string (optional)",
     "token_url": "string (optional)",
     "device_url": "string (optional)",
     "scopes": ["string"],
     "keyring_path": "string (optional, defaults to umbral/oauth/<id>)"
   }
   ```
2. **Mutual Exclusion & Secret Hygiene (Constitution Art. 4 & Art. 5):**
   - A provider patch MUST NOT specify both `api_key_ref` (or `OnboardingCompleteParams.api_key`) and `oauth`.
   - `oauth.client_secret_ref`, if present, MUST be a `keyring:<path>` or `env:<VAR>` reference; plaintext secrets are refused with `CONFIG_INVALID`.
   - When `oauth` is set on an upsert, any previous `api_key` entry on that provider is removed; when `api_key_ref` is set without `oauth`, any previous `oauth` table on that provider is removed.
   - `SaveModelsPatch` validates the resulting `models.toml` against `models.schema.json` and `parseModelsBytes` before atomic write.
3. **Desktop Onboarding & Providers UI Behavior:**
   - Cloud provider presets visibly pre-fill their official default API endpoints (`https://api.anthropic.com`, `https://api.openai.com/v1`, `https://generativelanguage.googleapis.com`, `https://api.x.ai/v1`, `https://openrouter.ai/api/v1`).
   - Selecting **OpenRouter** or **Google Gemini** in Onboarding Step 2 or `+ Add Provider` offers both **API Key (OS Keyring)** and **OAuth 2.0 (Browser PKCE)** regardless of whether `[providers.oauth]` exists in `models.toml`.
   - Saving an OAuth provider persists `[providers.oauth]` via `config.onboarding.complete` / `config.settings.update`, reloads daemon providers, and initiates `auth.oauth.start` (opening the browser authorization URL).

## Constitution Check

- **Art. 2 (Traceable tests):** covered by `TestSaveModelsPatchSupportsOAuthOpenRouterAndGoogle_REQ_SEC_020`, `TestOnboardingModelsSchemaCompatibilityAndCloudPresets_REQ_ONB_002`, and `TestFyneProvidersViewAddCloudProviderWithKeyring_REQ_DSK_005`.
- **Art. 4 & 5 (Privacy & Agent safety):** OAuth tokens live exclusively in the OS keyring (`umbral/oauth/<id>`); `client_secret_ref` forbids plaintext; `config.settings.update` and `config.onboarding.complete` remain `userOnly` (`PERMISSION_DENIED` from agent terminals).
- **Art. 8 & 9 (Versioned contracts & Process):** additive optional field on v1.x `ProviderPatch`; folded into API Spec §5.64 and verified by `task schema`.
