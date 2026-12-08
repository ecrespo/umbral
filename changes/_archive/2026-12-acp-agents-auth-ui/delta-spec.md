# Delta — Multi-Agent ACP Manifests, Multi-Provider Model Relay & Providers/Auth UI (`2026-12-acp-agents-auth-ui`)

| Field | Value |
|---|---|
| **Status** | `APPROVED 2026-12-04` — Delta 2 of 2 (builds on Delta 1 `2026-12-providers-oauth` merged in PR #118) |
| **Date** | 2026-12-04 |
| **Tasks** | `T-AUI-01` … `T-AUI-06` (in `changes/2026-12-acp-agents-auth-ui/tasks.md`) |
| **REQs** | Amends `REQ-SBX-009`, `REQ-XAG-001`; adds `REQ-ACP-010`, `REQ-DSK-005`, `REQ-TUI-005`; preserves `REQ-ACP-001`…`009`, `REQ-DSK-001`, `REQ-TUI-001`…`004`, `REQ-SEC-019`, `REQ-SEC-020` |
| **Raised by** | Tech Lead request (2026-12-04: multi-agent ACP hosting, multi-provider/OAuth Model Relay, and Providers/Auth UI in Fyne Desktop and TUI) |

## Motivation & Evidence

Delta 1 (`changes/2026-12-providers-oauth/`, PR #118) added native `anthropic`, `openai`, `google`, and `xai` (Grok) LLM adapters, OS keyring R/W, daemon-owned OAuth 2.0 (PKCE + Device Code + single-flight refresh), `userOnly` `auth.*` / `provider.test` / `config.reload` JSON-RPC methods, and the `umb auth` / `umb provider` / `umb model` CLI. Three user-facing and hosting gaps remain:

1. **Hosted ACP manifests & detection:** `internal/acp/domain.Builtin()` only ships the `opencode` manifest, and `internal/integrations/domain.Builtins()` detects `claude-code`, `codex`, `gemini-cli`, `goose`, and `opencode` but not `grok`. Users cannot host `claude-code`, `codex`, `gemini-cli`, or `grok` behind Umbral's permission/sandbox/relay guardrails.
2. **Multi-provider & OAuth Model Relay:** `internal/acp/adapters/relay/relay.go` accepts only `Authorization: Bearer` from hosted agents and injects only static `Authorization: Bearer` upstream, so Anthropic (`x-api-key` + `anthropic-version`), Google Gemini (`x-goog-api-key` or OAuth Bearer), and OAuth-backed providers (dynamic `AuthService.Token` refresh) cannot be relayed safely.
3. **Interactive UI for Providers & Auth:** Both Fyne Desktop (`cmd/umbral-desktop/fyneapp/`) and the Bubble Tea v2 TUI (`internal/tui/`) lack a Providers & Auth view, forcing desktop and TUI users to drop to the CLI to set keys, complete OAuth logins, test providers, or reload `models.toml`.

## Requirement Changes (EARS)

### Amended requirements

- **REQ-SBX-009** · MUST · optional *(amends `specs/prd/umbral-f2.md`)* — WHERE a hosted ACP agent is configured with a `relay`, THE SYSTEM SHALL route the agent's model HTTP traffic through a per-thread loopback relay that authenticates the agent via a per-thread relay token (`Authorization: Bearer`, `x-api-key`, or `x-goog-api-key`), strips agent credentials, injects the upstream provider's credential using the provider's native header scheme (`x-api-key` + `anthropic-version` for Anthropic API keys, `x-goog-api-key` for Google API keys, or `Authorization: Bearer` for OpenAI/xAI/OpenRouter/OAuth), refreshes OAuth tokens transparently via `AuthService.Token`, and records every non-loopback request in `egress_log` fail-closed before forwarding.
- **REQ-XAG-001** · MUST · ubiquitous *(amends `specs/prd/umbral-f2.md`)* — THE SYSTEM SHALL ship built-in detection manifests for `claude-code`, `codex`, `gemini-cli`, `goose`, `grok`, and `opencode`, each matching its executable basename or Node/CLI argv pattern without ever exposing raw process arguments in `agent.explain`.

### New requirements

- **REQ-ACP-010** · MUST · ubiquitous — THE SYSTEM SHALL ship built-in ACP hosting manifests for `claude-code`, `codex`, `gemini-cli`, and `grok` (in addition to `opencode`), each enforcing ask-before-side-effect defaults, refusing repository-local agent configuration files (`project_config`), reserving the agent's configuration and credential environment prefixes, disabling self-updates/telemetry/unsolicited network egress, and supporting environment-variable Model Relay routing (`RelayEnv`) with single-port loopback confinement (`Connect: [relayPort]`) when the agent does not bind a server port of its own.
- **REQ-DSK-005** · MUST · event — WHEN the user opens the `Providers` tab in Fyne Desktop (`cmd/umbral-desktop/fyneapp`), THE SYSTEM SHALL list configured providers and their live authentication status through typed `*desktop.Bridge` methods (`auth.status`, `auth.set_key`, `auth.delete_key`, `auth.oauth.start|status|cancel`, `auth.logout`, `provider.test`, `config.reload`), SHALL accept API keys exclusively through masked password inputs, SHALL drive OAuth PKCE/Device Code login with live status polling and cancellation via `fyne.Do`, SHALL never display or log raw secrets, and SHALL preserve `scripts/desktop_imports.sh` boundaries.
- **REQ-TUI-005** · MUST · event — WHEN the user toggles the Providers & Auth view inside the Bubble Tea v2 TUI agent panel (`alt+p`), THE SYSTEM SHALL list configured providers with live auth status and expiry over `tui/ports.Daemon`, SHALL support masked API key entry (`k`), OAuth login (`l`) with URL/user-code display, polling, and cancellation (`c`), live provider testing (`t`), credential removal / logout (`d`), and live config reload (`r`), and SHALL never render raw API keys or OAuth tokens in `View()`.

## Architecture Decisions

1. **Env-based Model Relay in `internal/acp/domain.Manifest` & `sdk.Host`:**
   - Add `RelayEnv func(upstream, origin, token string) (map[string]string, error)` to `domain.Manifest`.
   - When `entry.Relay != ""`:
     - If `m.PortFlag != ""` (OpenCode): allocate 2 loopback ports (`relayPort`, `own`), rewrite config via `m.Relay`, pass `m.PortFlag own`, confine network to `Connect: [relayPort, own]`, `Bind: [own]`.
     - If `m.PortFlag == ""` and `m.RelayEnv != nil` (`claude-code`, `codex`, `gemini-cli`, `grok`): allocate 1 loopback port (`relayPort`), inject relay endpoint + token env vars via `m.RelayEnv` (merged after `FixedEnv` and overriding any agent auth env), and confine network strictly to `Connect: [relayPort]` (`Bind: nil`).
   - Built-in manifests in `domain.Builtin()`:
     - `claude-code`: `ConfigPath: claude/settings.json`, `ProjectConfig: [".claude", "CLAUDE.local.md"]`, `EnvPrefixes: ["CLAUDE_", "ANTHROPIC_"]`, `FixedEnv` disabling telemetry/autoupdater, `RelayEnv` setting `ANTHROPIC_BASE_URL` and `ANTHROPIC_API_KEY`.
     - `codex`: `ConfigPath: codex/config.json`, `ProjectConfig: [".codex"]`, `EnvPrefixes: ["CODEX_", "OPENAI_"]`, `FixedEnv` disabling update check/telemetry, `RelayEnv` setting `OPENAI_BASE_URL` and `OPENAI_API_KEY`.
     - `gemini-cli`: `ConfigPath: gemini/settings.json`, `ProjectConfig: [".gemini"]`, `EnvPrefixes: ["GEMINI_", "GOOGLE_"]`, `FixedEnv` disabling telemetry/updates, `RelayEnv` setting `GEMINI_API_BASE` and `GEMINI_API_KEY`.
     - `grok`: `ConfigPath: grok/config.json`, `ProjectConfig: [".grok"]`, `EnvPrefixes: ["GROK_", "XAI_"]`, `FixedEnv` disabling telemetry/updates, `RelayEnv` setting `XAI_BASE_URL` and `XAI_API_KEY`.
2. **Multi-provider + OAuth Model Relay (`internal/acp/adapters/relay/` + `cmd/umbrald/relay.go`):**
   - Add `AuthScheme` (`"bearer"`, `"anthropic"`, `"google"`) to `acpdomain.Upstream`.
   - `Relay.authorized(req)` accepts the per-thread relay token from `Authorization: Bearer <tok>`, `x-api-key: <tok>`, or `x-goog-api-key: <tok>` via `subtle.ConstantTimeCompare`.
   - `crossing` allowlist gains `Anthropic-Version`, `Anthropic-Beta`, `X-Goog-Api-Client`, `OpenAI-Organization`, and `OpenAI-Project` (still stripping all cookies and auth headers).
   - `Relay.rewrite` applies the configured upstream `AuthScheme` (`x-api-key` + default `anthropic-version: 2023-06-01`, `x-goog-api-key`, or `Authorization: Bearer`).
   - `cmd/umbrald/relay.go` wires `*security.AuthService` into `relayKeys` and `acpRelays`: OAuth providers always resolve fresh tokens via `authSvc.Token(ctx, oauthCfg)` and use `AuthScheme: "bearer"`, while Anthropic/Google API-key providers use `"anthropic"` / `"google"`.
3. **Desktop Bridge & Fyne `Providers` tab (`internal/desktop/auth.go`, `cmd/umbral-desktop/fyneapp/providers.go`):**
   - Add typed methods on `*desktop.Bridge` (`AuthStatus`, `AuthSetKey`, `AuthDeleteKey`, `AuthStartOAuth`, `AuthOAuthStatus`, `AuthCancelOAuth`, `AuthLogout`, `ProviderTest`, `ConfigReload`) with control-character sanitization — keeping `desktop.Methods` narrow and `scripts/desktop_imports.sh` green.
   - Mount `ProvidersView` as the `Providers` tab in `Shell.MountWorkspace`, using `widget.NewPasswordEntry()` for API keys and `fyne.Do` for background OAuth status polling.
4. **Bubble Tea v2 TUI Providers & Auth view (`internal/tui/providers.go`):**
   - Extend `internal/tui/ports.Daemon` and `internal/tui/adapters/daemon/daemon.go` with the 9 auth/provider methods.
   - Open via `alt+p` inside agent mode (`m.agent.mode`), leaving shell mode's `alt+p` completely untouched. Masked key input stores runes in a dedicated slice wiped on submit or cancel and renders `*` characters only.

## Architecture Diagram

```mermaid
flowchart LR
    subgraph Clients["Interactive Clients"]
        Fyne["Fyne Desktop (Providers Tab)"]
        TUI["Bubble Tea TUI (alt+p View)"]
    end

    subgraph Daemon["umbrald"]
        Bridge["desktop.Bridge / tui.Daemon"]
        API["JSON-RPC auth.* / provider.test / config.reload"]
        Auth["security.AuthService + OS Keyring"]
        Relay["Per-Thread Multi-Provider Model Relay"]
    end

    subgraph Hosted["Sandboxed ACP Agents"]
        Agents["claude-code / codex / gemini-cli / grok / opencode"]
    end

    Fyne --> Bridge
    TUI --> Bridge
    Bridge --> API
    API --> Auth
    Agents -->|"relay token via env/config"| Relay
    Relay -->|"fresh API key or OAuth token"| Auth
```

## Constitution Check

- **Art. 1 (Code quality):** `gofumpt`, `go vet`, `golangci-lint`, `gitleaks`, zero new external dependencies.
- **Art. 2 (Traceable tests):** Every new/amended MUST requirement (`REQ-SBX-009`, `REQ-XAG-001`, `REQ-ACP-010`, `REQ-DSK-005`, `REQ-TUI-005`) has TDD-first tests under `-race` citing the REQ ID.
- **Art. 3 (Architecture boundaries):** `go-arch-lint` and `scripts/desktop_imports.sh` (including `--selftest`) remain green.
- **Art. 4 (Local-first & privacy):** Model Relay continues recording every non-loopback request in `egress_log` fail-closed and blocks OAuth token refresh while `router.offline = true`.
- **Art. 5 (Agent safety & secrets):** Hosted agents never receive raw provider API keys or OAuth tokens when using `relay`; Desktop and TUI never render or log raw secrets; all `auth.*` RPCs stay `userOnly`.
- **Art. 9 (Process):** Approved Delta 2 Spec validated by `task specs` (including Mermaid validation) and folded into canonical `specs/` in `T-AUI-06`.
