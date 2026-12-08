# Plan — Multi-Agent ACP Manifests, Multi-Provider Model Relay & Providers/Auth UI (`2026-12-acp-agents-auth-ui`)

> Delta Spec: `changes/2026-12-acp-agents-auth-ui/delta-spec.md` (`APPROVED 2026-12-04`).
> Prerequisite: Delta 1 (`changes/2026-12-providers-oauth/`, merged in PR #118).

## Delivery Sequence

1. **`T-AUI-01` — Built-in ACP manifests & `grok` detection:**
   - Extend `internal/acp/domain/manifest.go` with `RelayEnv`, built-in manifests for `claude-code`, `codex`, `gemini-cli`, and `grok`, and `Environment` merging relay env vars safely.
   - Update `internal/acp/adapters/sdk/host.go` so `RelayEnv`-based manifests allocate 1 loopback port and confine network to `Connect: [relayPort]` when `PortFlag == ""`.
   - Add `grok` built-in detection manifest in `internal/integrations/domain/agents.go`.
2. **`T-AUI-02` — Multi-provider + OAuth Model Relay:**
   - Extend `acpdomain.Upstream` with `AuthScheme` (`bearer`, `anthropic`, `google`).
   - Update `internal/acp/adapters/relay/relay.go` to accept per-thread relay tokens in `Authorization: Bearer`, `x-api-key`, or `x-goog-api-key`, allow Anthropic/Google protocol headers in `crossing`, and inject upstream credentials using `AuthScheme`.
   - Wire `*security.AuthService` into `cmd/umbrald/relay.go`, `cmd/umbrald/acp.go`, and `cmd/umbrald/main.go` so OAuth providers dynamically refresh tokens via `authSvc.Token`.
3. **`T-AUI-03` — Typed Desktop Bridge auth & provider methods:**
   - Implement `internal/desktop/auth.go` (`AuthStatus`, `AuthSetKey`, `AuthDeleteKey`, `AuthStartOAuth`, `AuthOAuthStatus`, `AuthCancelOAuth`, `AuthLogout`, `ProviderTest`, `ConfigReload`) with control-character sanitization and unit tests (`internal/desktop/auth_test.go`).
4. **`T-AUI-04` — Fyne Desktop `Providers` tab:**
   - Extend `cmd/umbral-desktop/fyneapp/bridge_iface.go` and add `cmd/umbral-desktop/fyneapp/providers.go` (`ProvidersView`), mounted in `cmd/umbral-desktop/fyneapp/app.go`.
   - Write headless `fyne/v2/test` coverage in `cmd/umbral-desktop/fyneapp/providers_test.go` and verify `scripts/desktop_imports.sh`.
5. **`T-AUI-05` — Bubble Tea v2 TUI Providers & Auth view:**
   - Extend `internal/tui/ports/ports.go` and `internal/tui/adapters/daemon/daemon.go` with auth/provider methods.
   - Add `internal/tui/providers.go` (`alt+p` inside agent mode) and wire into `internal/tui/agent.go` and `internal/tui/update.go`, with Bubble Tea unit tests in `internal/tui/providers_test.go`.
6. **`T-AUI-06` — Spec fold, verification gates & PR:**
   - Fold Delta 2 into `specs/prd/umbral-f2.md`, `specs/prd/umbral-mvp.md`, `specs/technical/umbral-architecture.md`, and `docs/user/providers.md`.
   - Run `task specs`, `task schema`, `task arch`, `task arch:selftest`, `golangci-lint`, `gitleaks`, `go test -race` across all touched packages (including `cmd/umbral-desktop`), open PR to `develop`, and wait for 17/17 CI green.
