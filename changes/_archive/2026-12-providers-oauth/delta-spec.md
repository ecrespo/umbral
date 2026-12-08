# Delta — Multi-Provider LLM Adapters & OAuth 2.0 Authentication (`2026-12-providers-oauth`)

| Field | Value |
|---|---|
| **Status** | `APPROVED 2026-12-04` — Delta 1 of 2 (Delta 2 `2026-12-acp-agents-auth-ui` follows for ACP hosting manifests, multi-provider Model Relay, and Desktop/TUI auth UI) |
| **Date** | 2026-12-04 |
| **Tasks** | `T-PRV-01` … `T-PRV-07` (in `changes/2026-12-providers-oauth/tasks.md`) |
| **REQs** | Amends `REQ-LLM-001`; adds `REQ-LLM-010`, `REQ-SEC-019`, `REQ-SEC-020`, `REQ-CLI-010`; preserves `REQ-LLM-002`…`009`, `REQ-SEC-001`, `REQ-SEC-002`, `REQ-SEC-004`, `REQ-SEC-012`, `REQ-ORC-004`, `REQ-CLI-004` |
| **Raised by** | Tech Lead request (2026-12-04: native Anthropic, OpenAI, Google Gemini, and xAI Grok support with OS keyring API keys and OAuth 2.0 authentication) |

## Motivation & Evidence

Umbral's model gateway currently wires six provider types (`ollama`, `openai-compat`, `lmstudio`, `llamacpp`, `openrouter`, `yzma`) in `internal/config/models.schema.json` and `cmd/umbrald/gateway.go`, even though `charm.land/fantasy v0.45.2` (already pinned in `go.mod`) ships first-class `anthropic`, `openai`, and `google` adapters. As a result:
- Anthropic (`/v1/messages`, `x-api-key` + `anthropic-version`) and native Google Gemini / Vertex AI (`x-goog-api-key` or Google OAuth Bearer) cannot be used directly;
- OpenAI and xAI (Grok) lack first-class provider types, native discovery/options, and `xai-` secret redaction;
- `internal/security/ports.Keyring` is read-only (`Probe` + `Get` only), forcing users to run `secret-tool`/`security` manually and restart `umbrald` after adding a key;
- there is no OAuth 2.0 flow (PKCE or Device Code), no per-request dynamic token refresh (`TokenSource`), and no `umb auth`, `umb provider`, `umb model`, or `umb config reload` CLI commands.

## Requirement Changes (EARS)

### Amended requirement

- **REQ-LLM-001** · MUST · ubiquitous *(amends `specs/prd/umbral-mvp.md` §6.4)* — THE SYSTEM SHALL support local (`ollama`, `openai-compat`, `lmstudio`, `llamacpp`, `yzma`) and native remote (`anthropic`, `openai`, `google`, `xai`, `openrouter`) model providers behind its `llm.Provider` port, with provider-specific wire protocols and authentication headers (`Authorization: Bearer`, `x-api-key` + `anthropic-version`, `x-goog-api-key`) and zero plaintext credentials in configuration.

### New requirements

- **REQ-LLM-010** · MUST · ubiquitous — THE SYSTEM SHALL provide first-class adapters for `anthropic` (`/v1/messages`, prompt caching, `/v1/models` discovery), `openai` (native Chat Completions and optional Responses API, `organization`/`project`, `/v1/models` discovery), `google` (Gemini Developer API via `x-goog-api-key` and Vertex AI / Google OAuth via Bearer token, `/v1beta/models` discovery), and `xai` (Grok, defaulting to `https://api.x.ai/v1`, `/v1/models` discovery), each routing every outbound HTTP call through secret redaction and `egress_log` (Art. 4) and injecting per-request credentials through a dynamic `TokenSource`.
- **REQ-SEC-019** · MUST · event — WHEN the user sets or removes a provider API key or OAuth token bundle through Umbral's `auth.*` surface, THE SYSTEM SHALL persist and delete the secret exclusively in the OS keyring (`keyring.Set`/`Delete`), SHALL never persist raw secrets or OAuth tokens to SQLite, `models.toml`, or logs, SHALL redact `xai-` keys alongside Anthropic, OpenAI, Google, and JWT credentials, and SHALL refuse all `auth.*` RPC methods from hosted agent peers (`REQ-ORC-004`).
- **REQ-SEC-020** · MUST · event — WHEN a provider is configured with OAuth 2.0 (`[providers.oauth]` supporting `preset = "google" | "openrouter" | "custom"`, PKCE loopback `127.0.0.1:0` callback, and RFC 8628 Device Code), THE SYSTEM SHALL execute login and single-flight token refresh inside `umbrald`, SHALL store the resulting token bundle (or OpenRouter API key) exclusively in the OS keyring, SHALL record every non-loopback OAuth token exchange and refresh request in `egress_log` with credentials redacted (fail-closed), and SHALL refuse OAuth login and token refresh when `router.offline = true` (Art. 4).
- **REQ-CLI-010** · MUST · event — WHEN `umb auth set-key`, `umb auth login`, `umb auth status`, `umb auth logout`, `umb provider list`, `umb provider test`, `umb model list`, `umb model route`, or `umb config reload` runs, THE SYSTEM SHALL invoke the corresponding daemon RPC (`auth.*`, `provider.test`, `model.*`, `config.reload`), SHALL read secrets only from a no-echo TTY prompt or `--stdin` (never as a positional CLI argument), SHALL never print raw secrets or OAuth tokens, and SHALL follow `REQ-CLI-004` JSON and exit-code conventions.

## Architecture & Security Decisions

1. **Daemon-owned `AuthService` and dynamic `TokenSource` (Art. 3, Art. 5):**
   - `internal/security/domain` stays pure stdlib and adds:
     - `OAuthTokenBundle` (JSON marshal/unmarshal, expiry skew math, safe `String()` returning `[REDACTED]`);
     - pure RFC 7636 PKCE verifier/S256 challenge generator (`crypto/rand`, `crypto/sha256`);
     - `xai_key` (`xai-[A-Za-z0-9]{20,}`) redaction pattern in `redact.go`.
   - `internal/security/ports.Keyring` gains `Set(service, account string, secret domain.Secret) error` and `Delete(service, account string) error`, implemented by `internal/security/adapters/keyring` (`zalando/go-keyring`).
   - `internal/security/ports.OAuthClient` and `internal/security/adapters/oauth` execute PKCE loopback (`127.0.0.1:0`, state CSRF check, HTML confirmation page with zero token echo) and RFC 8628 Device Code flows, plus refresh-token exchange, using an HTTP client wrapped with egress redaction + `egress_log` + offline refusal.
   - `internal/security.AuthService` owns active login flows, keyring persistence (`service="umbral"`, `account="oauth/<provider-id>"`), and per-provider `TokenSource` instances with single-flight refresh (`sync.Mutex` per provider so concurrent turns never race on refresh-token rotation).
2. **OAuth presets and anti-spoofing policy:**
   - Official public presets:
     - `google`: Google OAuth 2.0 PKCE (`https://accounts.google.com/o/oauth2/v2/auth`, `https://oauth2.googleapis.com/token`, scopes `https://www.googleapis.com/auth/generative-language.retriever` / `cloud-platform` configurable, user-supplied `client_id` or default desktop OAuth config).
     - `openrouter`: OpenRouter official PKCE (`https://openrouter.ai/auth`, `https://openrouter.ai/api/v1/auth/keys`), exchanging the authorization code directly for an OpenRouter API key persisted in the keyring.
     - `custom`: generic OAuth 2.0 / OIDC (`flow = "pkce" | "device"`, explicit `client_id`, `auth_url`, `token_url`, optional `device_url`, `scopes`, optional `client_secret = "keyring:..."`), enabling enterprise OIDC / Azure Entra ID or user-configured OAuth clients for Anthropic, OpenAI, Google, or xAI without hardcoding or spoofing proprietary third-party CLI client IDs.
3. **Native `internal/llmgw/adapters/` wiring (zero new third-party dependencies):**
   - Reuse `charm.land/fantasy v0.45.2` already pinned in `go.mod`:
     - `internal/llmgw/adapters/anthropic` (`charm.land/fantasy/providers/anthropic`)
     - `internal/llmgw/adapters/openai` (`charm.land/fantasy/providers/openai`)
     - `internal/llmgw/adapters/google` (`charm.land/fantasy/providers/google`)
     - `internal/llmgw/adapters/xai` (`charm.land/fantasy/providers/openaicompat` with xAI defaults and discovery)
   - Introduce `fantasyconv.AuthTransport` (wrapping `fantasyconv.EgressTransport`) that calls `TokenSource(ctx)` per request and applies the provider's header scheme (`Authorization: Bearer`, `x-api-key`, or `x-goog-api-key`) without exposing credentials in `egress_log`.
   - Extend `fantasyconv.GetJSON` to accept provider-specific auth/version headers (`anthropic-version: 2023-06-01`, `x-api-key`, `x-goog-api-key`, `Authorization: Bearer`).
4. **API §2 & CLI surface (`REQ-CLI-010`, `REQ-ORC-004`):**
   - New JSON-RPC methods (all `userOnly`, permitted to `interactive` and `cli`, refused to hosted agents with `PERMISSION_DENIED`):
     - `auth.set_key`, `auth.delete_key`, `auth.oauth.start`, `auth.oauth.status`, `auth.oauth.cancel`, `auth.logout`, `auth.status`, `provider.test`.
   - Widen `config.reload` in API §2 from `interactive` to `interactive` + `cli` (still `userOnly`).
   - New `umb` subcommands: `umb auth set-key|login|status|logout`, `umb provider list|test`, `umb model list|route`, `umb config reload`.
5. **Scope boundary with Delta 2 (`changes/2026-12-acp-agents-auth-ui/`):**
   - Delta 1 delivers core LLM providers, keyring R/W, daemon OAuth 2.0 + refresh, JSON-RPC API, and CLI.
   - Delta 2 builds on Delta 1's `TokenSource` and `auth.*` RPCs to add: (a) ACP hosting manifests for `claude-code`, `codex`, `gemini-cli`, and `grok` (plus `grok` detection), (b) multi-provider + OAuth Model Relay (`REQ-SBX-009`), and (c) Providers & Auth UI in Fyne Desktop and TUI.

## Auth Flow Architecture

```mermaid
sequenceDiagram
    participant Client as umb / TUI / Desktop
    participant API as umbrald JSON-RPC (userOnly)
    participant Auth as security.AuthService
    participant KR as OS Keyring
    participant IdP as OAuth Provider
    participant Egress as egress_log

    Client->>API: auth.oauth.start(provider_id)
    API->>Auth: StartLogin(ctx, cfg)
    Auth->>Auth: Check offline == false & generate PKCE/state
    Auth-->>API: flow_id, auth_url (or user_code)
    API-->>Client: flow_id, auth_url
    Note over Client,IdP: User authorizes in browser
    IdP-->>Auth: Loopback 127.0.0.1 callback (code, state)
    Auth->>Egress: Record redacted token exchange (fail-closed)
    Auth->>IdP: POST token_url (code + code_verifier)
    IdP-->>Auth: access_token, refresh_token, expires_in
    Auth->>KR: Set("umbral", "oauth/<provider>", bundle)
    Auth->>API: Reload provider TokenSource
    Client->>API: auth.oauth.status(flow_id)
    API-->>Client: state=completed, expires_at
```

## Constitution Check

- **Art. 1 (Code quality):** `gofumpt`, `go vet`, `golangci-lint` (with `gosec`), `govulncheck`, and `gitleaks` remain green; zero new third-party dependencies added.
- **Art. 2 (Traceable tests):** Every new/amended MUST requirement (`REQ-LLM-001`, `REQ-LLM-010`, `REQ-SEC-019`, `REQ-SEC-020`, `REQ-CLI-010`) has TDD-first `go test -race` tests citing its REQ ID and verified with mutations.
- **Art. 3 (Architecture boundaries):** `internal/security/domain` remains pure stdlib; OAuth I/O stays in `internal/security/adapters/oauth`; new LLM providers stay in `internal/llmgw/adapters/*`; `cmd/umbrald` does all wiring; `.go-arch-lint.yml` enforces boundaries.
- **Art. 4 (Local-first & privacy):** Local providers remain default and zero-account; `offline = true` blocks remote calls, OAuth login, and refresh; every remote provider and OAuth HTTP exchange is redacted and recorded in `egress_log` before leaving the machine.
- **Art. 5 (Agent safety & secrets):** API keys and OAuth tokens are stored exclusively in the OS keyring (`keyring.Set`/`Delete`), never in SQLite, `models.toml`, logs, or CLI args; all `auth.*` and `config.reload` RPCs are `userOnly` and refused to hosted agents (`REQ-ORC-004`).
- **Art. 8 (Open protocols):** Adds native Anthropic, OpenAI, Google Gemini, and xAI protocols plus standard RFC 7636 PKCE / RFC 8628 Device Code OAuth 2.0, with versioned JSON-RPC schemas validated by `task schema`.
- **Art. 9 (Process):** Approved Delta Spec in `changes/2026-12-providers-oauth/`, Mermaid diagram validated, and specs folded into `specs/` on completion (`T-PRV-07`).
