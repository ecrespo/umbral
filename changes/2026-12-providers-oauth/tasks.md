# Tasks — Multi-Provider LLM Adapters & OAuth 2.0 (`2026-12-providers-oauth`)

> Delta: `changes/2026-12-providers-oauth/delta-spec.md` (`APPROVED 2026-12-04`).
> Plan: `changes/2026-12-providers-oauth/plan.md`.
> Every task follows TDD-first: write failing tests citing the REQ ID before implementation, verify `go test -race ./...`, and kill mutations.

### [x] 2026-12-04 T-PRV-01 · Keyring R/W (`Set`/`Delete`), `xai-` redaction, and pure OAuth/PKCE domain model
- **What:** Extend `internal/security/domain` with `OAuthTokenBundle` (JSON serialization, expiry/skew check, redacted `String()`), pure stdlib RFC 7636 PKCE verifier/S256 challenge generation, and `xai_key` (`xai-...`) redaction in `redact.go`. Extend `internal/security/ports.Keyring` with `Set` and `Delete`, and implement them in `internal/security/adapters/keyring` (`zalando/go-keyring`) plus fake keyrings used in tests.
- **REQ:** REQ-SEC-019, REQ-SEC-020
- **Files:** `internal/security/domain/oauth.go`, `internal/security/domain/oauth_test.go`, `internal/security/domain/redact.go`, `internal/security/domain/redact_test.go`, `internal/security/ports/keyring.go`, `internal/security/adapters/keyring/keyring.go`, `internal/security/adapters/keyring/keyring_test.go`
- **Depends on:** Delta `2026-12-providers-oauth` approval
- **Done:** `TestOAuthTokenBundleRedactsAndChecksExpiry_REQ_SEC_020`, `TestPKCEChallengeMatchesRFC7636_REQ_SEC_020`, `TestRedactCatchesXAIKey_REQ_SEC_019`, and `TestKeyringSetAndDelete_REQ_SEC_019` pass under `-race` and redden when mutated.

### [x] 2026-12-04 T-PRV-02 · Provider configuration schema for `anthropic`, `openai`, `google`, `xai`, and `[providers.oauth]`
- **What:** Extend `internal/config/models.go` and `internal/config/models.schema.json` to accept provider types `anthropic`, `openai`, `google`, and `xai` (with default base URLs when omitted or explicit custom URLs, plus provider options like `use_responses_api`, `organization`, `project`, `vertex_project`, `vertex_location`), `auth = "oauth:<id>"` (or `[providers.oauth]` with `preset = "google" | "openrouter" | "custom"`, `flow = "pkce" | "device"`, `client_id`, `auth_url`, `token_url`, `device_url`, `scopes`, optional `client_secret = "keyring:..."`). Keep strict refusal of plaintext secrets in `api_key`, `client_secret`, and `options` (`REQ-SEC-004`). Update `examples/models.toml`.
- **REQ:** REQ-LLM-001, REQ-LLM-010, REQ-SEC-020
- **Files:** `internal/config/models.go`, `internal/config/models.schema.json`, `internal/config/models_test.go`, `examples/models.toml`
- **Depends on:** T-PRV-01
- **Done:** `TestModelsConfigAcceptsNativeProvidersAndOAuth_REQ_LLM_010` and `TestModelsConfigRefusesPlaintextOAuthSecret_REQ_SEC_020` pass under `-race`; `examples/models.toml` still loads strictly via its existing test.

### [x] 2026-12-04 T-PRV-03 · Daemon `AuthService`, OAuth 2.0 adapter (PKCE + Device Code), and single-flight `TokenSource`
- **What:** Add `internal/security/ports/oauth.go`, `internal/security/adapters/oauth/` (loopback `127.0.0.1:0` PKCE callback server with CSRF `state` check, RFC 8628 Device Code polling, OpenRouter PKCE API-key exchange, Google OAuth preset, custom OIDC/OAuth2 endpoints, and refresh-token exchange — all routed through an offline-checking, egress-logging HTTP transport), and `internal/security/auth.go` (`AuthService`: `SetKey`, `DeleteKey`, `StartOAuth`, `OAuthStatus`, `CancelOAuth`, `Logout`, `Status`, and single-flight `TokenSource` with keyring write-back on refresh). Update `.go-arch-lint.yml`.
- **REQ:** REQ-SEC-019, REQ-SEC-020
- **Files:** `internal/security/ports/oauth.go`, `internal/security/adapters/oauth/**`, `internal/security/auth.go`, `internal/security/auth_test.go`, `.go-arch-lint.yml`
- **Depends on:** T-PRV-01, T-PRV-02
- **Done:** `TestOAuthPKCELoginStoresBundleInKeyringAndLogsEgress_REQ_SEC_020`, `TestOAuthDeviceCodeFlowAndSingleFlightRefresh_REQ_SEC_020`, `TestOAuthBlockedWhenOffline_REQ_SEC_020`, and `TestAuthServiceNeverLeaksSecrets_REQ_SEC_019` pass under `-race`; `task arch` and `task arch:selftest` pass.

### [x] 2026-12-04 T-PRV-04 · Native `anthropic`, `openai`, `google`, and `xai` LLM adapters + dynamic `AuthTransport`
- **What:** Add `fantasyconv.AuthTransport` (dynamic `TokenSource` per-request header injection for `Authorization: Bearer`, `x-api-key`, `x-goog-api-key` layered cleanly with `EgressTransport` so credentials never reach `egress_log`) and header-aware `fantasyconv.GetJSON`. Implement `internal/llmgw/adapters/{anthropic,openai,google,xai}` wrapping `charm.land/fantasy v0.45.2` (zero new external modules), including native discovery (`/v1/models`, `/v1beta/models`), streaming, tool calls, and usage/cost reporting. Wire all 10 provider types and dynamic `TokenSource` resolution in `cmd/umbrald/{gateway.go,providers.go}` and `.go-arch-lint.yml`.
- **REQ:** REQ-LLM-001, REQ-LLM-010
- **Files:** `internal/llmgw/adapters/fantasyconv/**`, `internal/llmgw/adapters/anthropic/**`, `internal/llmgw/adapters/openai/**`, `internal/llmgw/adapters/google/**`, `internal/llmgw/adapters/xai/**`, `cmd/umbrald/gateway.go`, `cmd/umbrald/providers.go`, `.go-arch-lint.yml`
- **Depends on:** T-PRV-02, T-PRV-03
- **Done:** `TestAnthropicAdapterStreamsWithAPIKeyAndOAuth_REQ_LLM_010`, `TestOpenAIAdapterStreamsAndDiscovers_REQ_LLM_010`, `TestGoogleGeminiAdapterSupportsAPIKeyAndOAuth_REQ_LLM_010`, `TestXAIAdapterStreamsGrokAndLogsEgress_REQ_LLM_010`, and `TestNativeProvidersWiredInGateway_REQ_LLM_001` pass under `-race`; `task arch` passes.

### [x] 2026-12-04 T-PRV-05 · JSON-RPC `auth.*`, `provider.test`, and `cli` access to `config.reload`
- **What:** Add JSON-RPC handlers and schema types for `auth.set_key`, `auth.delete_key`, `auth.oauth.start`, `auth.oauth.status`, `auth.oauth.cancel`, `auth.logout`, `auth.status`, and `provider.test` in `internal/api/`, wired to `AuthService` and the gateway in `cmd/umbrald/`. Widen `config.reload` in API §2 from interactive-only to interactive + `cli`. Enforce `userOnly` on all `auth.*`, `provider.test`, and `config.reload` methods so hosted agent peers receive `PERMISSION_DENIED` (`REQ-ORC-004`). Update `specs/api/umbral-daemon-api-v1.md` so `task schema` stays green.
- **REQ:** REQ-SEC-019, REQ-SEC-020, REQ-CLI-010
- **Files:** `internal/api/auth.go`, `internal/api/auth_test.go`, `internal/api/config.go`, `internal/api/jsonrpc.go`, `internal/api/system.go`, `cmd/umbrald/main.go`, `cmd/umbrald/auth.go`, `specs/api/umbral-daemon-api-v1.md`
- **Depends on:** T-PRV-03, T-PRV-04
- **Done:** `TestAuthRPCsStoreInKeyringAndRefuseHostedAgents_REQ_SEC_019`, `TestAuthOAuthRPCsDriveLoginLifecycle_REQ_SEC_020`, `TestProviderTestAndConfigReloadAllowedForCLI_REQ_CLI_010`, and `task schema` pass under `-race`.

### [x] 2026-12-04 T-PRV-06 · CLI commands: `umb auth`, `umb provider`, `umb model`, and `umb config reload`
- **What:** Implement `umb auth set-key <provider> [--stdin]`, `umb auth login <provider> [--no-browser] [--timeout D]`, `umb auth status [--json]`, `umb auth logout <provider>`, `umb provider list [--json]`, `umb provider test <id> [--json]`, `umb model list [--json]`, `umb model route <class> [--json]`, and `umb config reload [--json]` in `cmd/umb/`. Refuse secrets passed as CLI arguments; read keys strictly via no-echo TTY prompt or `--stdin`; follow `REQ-CLI-004` formatting and exit codes.
- **REQ:** REQ-CLI-010, REQ-SEC-019, REQ-SEC-020
- **Files:** `cmd/umb/main.go`, `cmd/umb/auth.go`, `cmd/umb/auth_test.go`, `cmd/umb/provider.go`, `cmd/umb/provider_test.go`
- **Depends on:** T-PRV-05
- **Done:** `TestUmbAuthSetKeyReadsStdinAndNeverEchoes_REQ_CLI_010`, `TestUmbAuthLoginPollsAndPrintsStatus_REQ_CLI_010`, `TestUmbProviderModelAndConfigReload_REQ_CLI_010` pass under `-race`.

### [x] 2026-12-04 T-PRV-07 · End-to-end integration tests, spec fold, and user docs
- **What:** Add real-daemon integration tests covering end-to-end `umb auth set-key` + `umb auth login` (mock OAuth PKCE/Device Code server) + transparent token refresh + streaming completion across mock `anthropic`, `openai`, `google`, and `xai` servers + `egress_log` redaction + `offline = true` blocking. Fold Delta 1 into `specs/prd/umbral-mvp.md`, `specs/technical/umbral-architecture.md`, `docs/user/providers.md`, and `docs/reference/cli.md`; verify `task ci` and `lat check`.
- **REQ:** REQ-LLM-001, REQ-LLM-010, REQ-SEC-019, REQ-SEC-020, REQ-CLI-010
- **Files:** `cmd/umbrald/providers_oauth_e2e_test.go`, `specs/prd/umbral-mvp.md`, `specs/technical/umbral-architecture.md`, `docs/user/providers.md`, `docs/reference/cli.md`
- **Depends on:** T-PRV-06
- **Done:** `TestEndToEndNativeProvidersAndOAuthFlow_REQ_LLM_010`, `task specs`, `task schema`, `task arch`, `task lint`, `task test:hygiene`, and `lat check` all pass green.

## Traceability matrix

| REQ | Tasks | Verification |
|---|---|---|
| REQ-LLM-001 | T-PRV-02, T-PRV-04, T-PRV-07 | `TestNativeProvidersWiredInGateway_REQ_LLM_001` + existing `REQ_LLM_001` tests |
| REQ-LLM-010 | T-PRV-02, T-PRV-04, T-PRV-07 | `TestModelsConfigAcceptsNativeProvidersAndOAuth_REQ_LLM_010`, `TestAnthropicAdapterStreamsWithAPIKeyAndOAuth_REQ_LLM_010`, `TestOpenAIAdapterStreamsAndDiscovers_REQ_LLM_010`, `TestGoogleGeminiAdapterSupportsAPIKeyAndOAuth_REQ_LLM_010`, `TestXAIAdapterStreamsGrokAndLogsEgress_REQ_LLM_010`, `TestEndToEndNativeProvidersAndOAuthFlow_REQ_LLM_010` |
| REQ-SEC-019 | T-PRV-01, T-PRV-03, T-PRV-05, T-PRV-06, T-PRV-07 | `TestKeyringSetAndDelete_REQ_SEC_019`, `TestRedactCatchesXAIKey_REQ_SEC_019`, `TestAuthServiceNeverLeaksSecrets_REQ_SEC_019`, `TestAuthRPCsStoreInKeyringAndRefuseHostedAgents_REQ_SEC_019` |
| REQ-SEC-020 | T-PRV-01, T-PRV-02, T-PRV-03, T-PRV-05, T-PRV-06, T-PRV-07 | `TestOAuthTokenBundleRedactsAndChecksExpiry_REQ_SEC_020`, `TestPKCEChallengeMatchesRFC7636_REQ_SEC_020`, `TestModelsConfigRefusesPlaintextOAuthSecret_REQ_SEC_020`, `TestOAuthPKCELoginStoresBundleInKeyringAndLogsEgress_REQ_SEC_020`, `TestOAuthDeviceCodeFlowAndSingleFlightRefresh_REQ_SEC_020`, `TestOAuthBlockedWhenOffline_REQ_SEC_020`, `TestAuthOAuthRPCsDriveLoginLifecycle_REQ_SEC_020` |
| REQ-CLI-010 | T-PRV-05, T-PRV-06, T-PRV-07 | `TestProviderTestAndConfigReloadAllowedForCLI_REQ_CLI_010`, `TestUmbAuthSetKeyReadsStdinAndNeverEchoes_REQ_CLI_010`, `TestUmbAuthLoginPollsAndPrintsStatus_REQ_CLI_010`, `TestUmbProviderModelAndConfigReload_REQ_CLI_010` |
