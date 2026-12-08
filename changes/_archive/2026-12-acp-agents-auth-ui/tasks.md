# Tasks — Multi-Agent ACP Manifests, Multi-Provider Model Relay & Providers/Auth UI (`2026-12-acp-agents-auth-ui`)

> Delta: `changes/2026-12-acp-agents-auth-ui/delta-spec.md` (`APPROVED 2026-12-04`).
> Plan: `changes/2026-12-acp-agents-auth-ui/plan.md`.
> Every task follows TDD-first: write failing tests citing the REQ ID before implementation, verify `go test -race ./...`, and kill mutations.

### [x] 2026-12-04 T-AUI-01 · Built-in ACP hosting manifests (`claude-code`, `codex`, `gemini-cli`, `grok`), `RelayEnv`, and `grok` detection
- **What:** Add `RelayEnv` support to `internal/acp/domain/manifest.go`, `internal/acp/domain/env.go`, and `internal/acp/adapters/sdk/host.go` (single-port loopback confinement when `PortFlag == ""`), ship built-in ACP manifests for `claude-code`, `codex`, `gemini-cli`, and `grok` alongside `opencode`, and add the `grok` built-in detection manifest in `internal/integrations/domain/agents.go`.
- **REQ:** REQ-ACP-010, REQ-XAG-001
- **Files:** `internal/acp/domain/manifest.go`, `internal/acp/domain/env.go`, `internal/acp/domain/relay_entry_test.go`, `internal/acp/adapters/sdk/host.go`, `internal/acp/adapters/sdk/relay_test.go`, `internal/integrations/domain/agents.go`, `internal/integrations/domain/agents_test.go`
- **Depends on:** Delta `2026-12-acp-agents-auth-ui` approval
- **Done:** `TestBuiltinACPManifestsEnforceGuardrailsAndRelayEnv_REQ_ACP_010`, `TestHostLaunchesEnvRelayManifestWithSinglePort_REQ_ACP_010`, and `TestBuiltinDetectionIncludesGrok_REQ_XAG_001` pass under `-race`.

### [x] 2026-12-04 T-AUI-02 · Multi-provider + OAuth Model Relay (`x-api-key`, `x-goog-api-key`, Bearer, dynamic `AuthService.Token`)
- **What:** Extend `acpdomain.Upstream` with `AuthScheme` (`bearer`, `anthropic`, `google`), update `internal/acp/adapters/relay/relay.go` to validate the per-thread relay token across `Authorization: Bearer`, `x-api-key`, and `x-goog-api-key`, forward provider protocol headers (`Anthropic-Version`, `Anthropic-Beta`, `X-Goog-Api-Client`, `OpenAI-Organization`, `OpenAI-Project`), and inject upstream credentials per `AuthScheme`. Wire `*security.AuthService` into `cmd/umbrald/relay.go`, `cmd/umbrald/acp.go`, and `cmd/umbrald/main.go` so OAuth providers transparently refresh tokens via `AuthService.Token`.
- **REQ:** REQ-SBX-009
- **Files:** `internal/acp/domain/relay.go`, `internal/acp/adapters/relay/relay.go`, `internal/acp/adapters/relay/relay_test.go`, `cmd/umbrald/relay.go`, `cmd/umbrald/relay_test.go`, `cmd/umbrald/acp.go`, `cmd/umbrald/main.go`
- **Depends on:** T-AUI-01
- **Done:** `TestRelayMultiProviderAuthSchemesAndHeaders_REQ_SBX_009` and `TestRelayKeysResolvesOAuthTokenAndScheme_REQ_SBX_009` pass under `-race`.

### [x] 2026-12-04 T-AUI-03 · Typed Desktop Bridge auth and provider methods
- **What:** Add `AuthStatus`, `AuthSetKey`, `AuthDeleteKey`, `AuthStartOAuth`, `AuthOAuthStatus`, `AuthCancelOAuth`, `AuthLogout`, `ProviderTest`, and `ConfigReload` methods on `*desktop.Bridge` in `internal/desktop/auth.go` with control-character sanitization and zero secret caching, keeping `desktop.Methods` narrow.
- **REQ:** REQ-DSK-005
- **Files:** `internal/desktop/auth.go`, `internal/desktop/auth_test.go`
- **Depends on:** Delta `2026-12-acp-agents-auth-ui` approval
- **Done:** `TestDesktopBridgeAuthAndProviderMethods_REQ_DSK_005` passes under `-race`.

### [x] 2026-12-04 T-AUI-04 · Fyne Desktop `Providers` tab (API key password entry, OAuth login/poll/cancel, test, reload)
- **What:** Extend `cmd/umbral-desktop/fyneapp/bridge_iface.go`, implement `ProvidersView` in `cmd/umbral-desktop/fyneapp/providers.go`, mount the `Providers` tab in `cmd/umbral-desktop/fyneapp/app.go`, update fake bridges in existing tests, and add headless `fyne/v2/test` coverage in `cmd/umbral-desktop/fyneapp/providers_test.go` verifying masked API key input, OAuth login/polling/cancel, provider test, logout/delete, config reload, and zero secret echo.
- **REQ:** REQ-DSK-005
- **Files:** `cmd/umbral-desktop/fyneapp/bridge_iface.go`, `cmd/umbral-desktop/fyneapp/providers.go`, `cmd/umbral-desktop/fyneapp/providers_test.go`, `cmd/umbral-desktop/fyneapp/app.go`, `cmd/umbral-desktop/fyneapp/app_test.go`
- **Depends on:** T-AUI-03
- **Done:** `TestFyneProvidersViewAPIKeyOAuthAndTest_REQ_DSK_005` and `scripts/desktop_imports.sh` pass under `-race`.

### [x] 2026-12-04 T-AUI-05 · Bubble Tea v2 TUI Providers & Auth view (`alt+p`)
- **What:** Extend `internal/tui/ports/ports.go` and `internal/tui/adapters/daemon/daemon.go` with auth/provider methods, implement the `alt+p` Providers & Auth view in `internal/tui/providers.go` (wired into `internal/tui/agent.go` and `internal/tui/update.go`), supporting masked API key input (`k`), OAuth login (`l`) + polling + cancel (`c`), provider test (`t`), delete/logout (`d`), and config reload (`r`) with zero raw secret rendering.
- **REQ:** REQ-TUI-005
- **Files:** `internal/tui/ports/ports.go`, `internal/tui/adapters/daemon/daemon.go`, `internal/tui/adapters/daemon/daemon_test.go`, `internal/tui/providers.go`, `internal/tui/providers_test.go`, `internal/tui/agent.go`, `internal/tui/update.go`, `internal/tui/model_test.go`
- **Depends on:** Delta `2026-12-acp-agents-auth-ui` approval
- **Done:** `TestTUIProvidersViewMaskedKeyOAuthAndTest_REQ_TUI_005` passes under `-race`.

### [x] 2026-12-04 T-AUI-06 · Spec fold, documentation, full CI verification, and PR
- **What:** Fold Delta 2 into `specs/prd/umbral-f2.md`, `specs/prd/umbral-mvp.md`, `specs/technical/umbral-architecture.md`, and `docs/user/providers.md`; run `task specs`, `task schema`, `task arch`, `task arch:selftest`, `lat check`, `golangci-lint`, `gitleaks`, and `go test -race` across all touched packages (including `cmd/umbral-desktop`); open PR to `develop`.
- **REQ:** REQ-ACP-010, REQ-SBX-009, REQ-XAG-001, REQ-DSK-005, REQ-TUI-005
- **Files:** `specs/prd/umbral-f2.md`, `specs/prd/umbral-mvp.md`, `specs/technical/umbral-architecture.md`, `docs/user/providers.md`, `changes/2026-12-acp-agents-auth-ui/tasks.md`
- **Depends on:** T-AUI-01, T-AUI-02, T-AUI-03, T-AUI-04, T-AUI-05
- **Done:** `task specs`, `task schema`, `task arch`, `golangci-lint`, `gitleaks`, `go test -race`, and headless Fyne tests all pass green.

## Traceability matrix

| REQ | Tasks | Verification |
|---|---|---|
| REQ-ACP-010 | T-AUI-01, T-AUI-06 | `TestBuiltinACPManifestsEnforceGuardrailsAndRelayEnv_REQ_ACP_010`, `TestHostLaunchesEnvRelayManifestWithSinglePort_REQ_ACP_010` |
| REQ-XAG-001 | T-AUI-01, T-AUI-06 | `TestBuiltinDetectionIncludesGrok_REQ_XAG_001` + existing `REQ_XAG_001` tests |
| REQ-SBX-009 | T-AUI-02, T-AUI-06 | `TestRelayMultiProviderAuthSchemesAndHeaders_REQ_SBX_009`, `TestRelayKeysResolvesOAuthTokenAndScheme_REQ_SBX_009` + existing `REQ_SBX_009` tests |
| REQ-DSK-005 | T-AUI-03, T-AUI-04, T-AUI-06 | `TestDesktopBridgeAuthAndProviderMethods_REQ_DSK_005`, `TestFyneProvidersViewAPIKeyOAuthAndTest_REQ_DSK_005` |
| REQ-TUI-005 | T-AUI-05, T-AUI-06 | `TestTUIProvidersViewMaskedKeyOAuthAndTest_REQ_TUI_005` |
