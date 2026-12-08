# Implementation Plan — Multi-Provider LLM Adapters & OAuth 2.0 (`2026-12-providers-oauth`)

> Delta: `changes/2026-12-providers-oauth/delta-spec.md` (`APPROVED 2026-12-04`)
> Tasks: `changes/2026-12-providers-oauth/tasks.md` (`T-PRV-01` … `T-PRV-07`)

## Execution Order

1. **Foundation (`T-PRV-01` & `T-PRV-02`):**
   - Extend `internal/security/domain` (OAuth token bundle, PKCE S256 math, `xai-` redaction) and `internal/security/ports.Keyring` + `internal/security/adapters/keyring` (`Set`, `Delete`).
   - Extend `internal/config/models.go` and `models.schema.json` with `anthropic`, `openai`, `google`, `xai` provider types, `auth = "oauth:<id>"`, and `[providers.oauth]` (`google`, `openrouter`, `custom` PKCE/Device Code), keeping strict secret-in-config refusal (`REQ-SEC-004`).
2. **OAuth Runtime (`T-PRV-03`):**
   - Add `internal/security/ports/oauth.go`, `internal/security/adapters/oauth` (PKCE loopback `127.0.0.1:0` + RFC 8628 Device Code + token refresh, routed through an offline-guarded `egress_log` transport), and `internal/security/auth.go` (`AuthService` + single-flight `TokenSource`).
   - Register the new adapter in `.go-arch-lint.yml` and verify `task arch` + `task arch:selftest`.
3. **Native LLM Providers (`T-PRV-04`):**
   - Add `fantasyconv.AuthTransport` and header-aware `GetJSON` in `internal/llmgw/adapters/fantasyconv`.
   - Implement `internal/llmgw/adapters/{anthropic,openai,google,xai}` wrapping `charm.land/fantasy v0.45.2` (zero new dependencies).
   - Wire all 10 provider types and dynamic `TokenSource` resolution in `cmd/umbrald/{gateway.go,providers.go}`.
4. **Daemon RPC & CLI (`T-PRV-05` & `T-PRV-06`):**
   - Add `auth.set_key`, `auth.delete_key`, `auth.oauth.start`, `auth.oauth.status`, `auth.oauth.cancel`, `auth.logout`, `auth.status`, and `provider.test` in `internal/api/` + `specs/api/umbral-daemon-api-v1.md`; widen `config.reload` to `cli` (`userOnly`, refused to hosted agents).
   - Verify `task schema` passes against the updated API spec.
   - Implement `umb auth`, `umb provider`, `umb model`, and `umb config reload` in `cmd/umb/` with no-echo TTY / `--stdin` secret input.
5. **End-to-End Verification & Spec Fold (`T-PRV-07`):**
   - Integration tests against real `umbrald` + local mock HTTPS OAuth/Anthropic/OpenAI/Gemini/xAI servers verifying API-key flow, PKCE & Device Code OAuth login + transparent refresh, `egress_log`, and `offline = true` blocking.
   - Fold Delta 1 into `specs/prd/umbral-mvp.md`, `specs/api/umbral-daemon-api-v1.md`, `specs/technical/umbral-architecture.md`, `examples/models.toml`, and `docs/user/providers.md`.

## Handoff to Delta 2 (`changes/2026-12-acp-agents-auth-ui/`)

Once Delta 1 merges cleanly into `develop`, Delta 2 builds directly on `AuthService.TokenSource` and `auth.*` RPCs:
- Built-in ACP hosting manifests for `claude-code`, `codex`, `gemini-cli`, and `grok` (plus `grok` passive pane detection in `internal/integrations`).
- Multi-provider + OAuth Model Relay (`internal/acp/adapters/relay/relay.go`): Anthropic (`x-api-key`, `anthropic-version`, `anthropic-beta`), Google (`x-goog-api-key`, `x-goog-api-client`), OpenAI/xAI (`Bearer`), and per-request `TokenSource` refresh.
- Providers & Auth views in Fyne Desktop (`cmd/umbral-desktop/fyneapp/`) and TUI (`internal/tui/`).

## Constitution Check

- **Art. 1–3:** Every task is TDD-first with `-race`, mutation verification, `gofumpt`/`golangci-lint`/`gosec`, and `go-arch-lint`.
- **Art. 4–5:** Offline mode blocks OAuth and remote providers; all outbound HTTP calls go through `egress_log`; secrets stay strictly in the OS keyring.
- **Art. 8–9:** API schema validated by `task schema`; specs updated and verified by `task specs` before closing.
