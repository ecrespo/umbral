# Implementation Plan — `2026-12-settings-and-onboarding`

> **Delta:** `changes/2026-12-settings-and-onboarding/delta-spec.md` (`DD-041`)
> **Delivery Strategy:** 3 incremental phases (1 PR per phase to `develop`, 1 commit per task, CI 25/25 green before each merge).

---

## Phase 1 — Lossless Config Patchers, Daemon Settings/Onboarding Service, JSON-RPC v1.82 & CLI (`T-CFG-04` … `T-CFG-06`)

1. **`T-CFG-04` (`REQ-CFG-004`):** Add `[onboarding]` section to `internal/config/settings.go` (`OnboardingPrefs`), implement lossless comment- & ACP-preserving `SaveSettingsPatch` in `internal/config/settings_write.go`, and implement schema-validated `SaveModelsPatch` in `internal/config/models_write.go` (strictly rejecting plaintext credentials per Art. 4) with comprehensive `-race` unit tests.
2. **`T-CFG-05` (`REQ-CFG-005`):** Bump `specs/api/umbral-daemon-api-v1.md` to **v1.82** (§5.64 `config.settings.get`, `config.settings.update` `userOnly`, `config.onboarding.complete` `userOnly`, §6 `config.updated`), implement `internal/api/settings.go` + wire tests (`agentpeer_wire_test.go`, `settings_wire_test.go`), and wire the daemon `SettingsService` in `cmd/umbrald/settings.go` (loopback Ollama detection, `AuthService.SetKey`, `configver` auto-snapshot, live `limits`/`providers` reload, `restart_required` diffing).
3. **`T-CFG-06` (`REQ-CFG-007`):** Extend `cmd/umb/config.go` with `umb config show [--json]`, `umb config set <section.key> <value>`, and `umb onboarding status [--json]` with `REQ-SEC-035` sanitized output and tests.

**Exit Gate Phase 1:** `go test -race ./internal/config/... ./internal/api/... ./cmd/umb/...`, `python3 tools/api_schema_check.py`, `go-arch-lint check`, `golangci-lint`, PR CI 25/25 green → squash-merge to `develop`.

---

## Phase 2 — Umbral Desktop Full Settings View & 5-Step Onboarding Modal (`T-CFG-07` … `T-CFG-09`)

1. **`T-CFG-07` (`REQ-CFG-005`, `REQ-CFG-006`):** Add typed `FullSettingsView`, `ModelsConfigView`, `OnboardingStatusView`, and Bridge methods (`SettingsGet`, `SettingsUpdate`, `OnboardingComplete`) in `internal/desktop/settings.go` + `cmd/umbral-desktop/fyneapp/bridge_iface.go` + `workspace_test.go` (`fakeBridge`).
2. **`T-CFG-08` (`REQ-CFG-006`):** Upgrade `cmd/umbral-desktop/fyneapp/settings.go` into a categorized full-schema Settings UI (*General & Appearance*, *Models & Routing*, *Agents & Harness*, *Semantic Index & Active AI*, *Security, Storage & Advanced*, *Config History & Rollback*) with live vs. restart badges, security warnings, `/settings` slash command & Command Palette entry, localized EN/ES strings (`i18n.go`), and headless Fyne tests.
3. **`T-CFG-09` (`REQ-ONB-001`, `REQ-ONB-002`, `REQ-ONB-003`):** Implement `cmd/umbral-desktop/fyneapp/onboarding.go` — 5-step guided Onboarding Wizard modal (auto-shown on first run when `needs_onboarding == true` unless `--no-onboarding`, re-openable via `/onboarding`, Command Palette, or `Settings → Run Setup Wizard`, live Ollama detection, Keyring API key / OAuth + Test Connection, Skip/Esc safe dismissal, EN/ES localization) and headless Fyne tests.

**Exit Gate Phase 2:** `go test -race ./internal/desktop/...`, `cd cmd/umbral-desktop && go test -race ./fyneapp/... && golangci-lint run ./...`, `scripts/desktop_imports.sh`, PR CI 25/25 green → squash-merge to `develop`.

---

## Phase 3 — Umbral Code `/onboarding` & `/settings` Overlays, Docs & Spec Fold (`T-CFG-10` … `T-CFG-12`)

1. **`T-CFG-10` (`REQ-ONB-001`, `REQ-ONB-002`, `REQ-ONB-003`):** Add `SettingsClient` port in `internal/tui/ports/ports.go` & `internal/tui/adapters/daemon/settings.go`, and implement the keyboard-driven 5-step Onboarding Wizard overlay in `internal/tui/onboarding.go` (auto-prompt on first run unless `--no-onboarding`, re-openable via `/onboarding` & Command Palette, masked API key input → Keyring, Skip/Esc) + tests.
2. **`T-CFG-11` (`REQ-CFG-007`):** Implement the interactive `/settings` overlay in `internal/tui/settings_view.go` (category navigation, inline edit/toggle, validation, live vs. restart notice, Command Palette entry) + tests.
3. **`T-CFG-12` (Art. 1, Art. 2, Art. 9):** Update user docs (`docs/user/quickstart.md`, `docs/user/tui-and-desktop.md`, `docs/reference/configuration.md`, `docs/reference/cli.md`, `assets/skills/umbral-core-guide/`), fold `DD-041`, `REQ-CFG-004`…`007`, `REQ-ONB-001`…`003`, and `T-CFG-04`…`12` into ratified `specs/`, archive delta under `changes/_archive/2026-12-settings-and-onboarding/`, rebuild local binaries, and verify full CI green.

**Exit Gate Phase 3:** `python3 tools/sdd_check.py`, `node tools/mermaid_check.mjs`, `python3 tools/api_schema_check.py`, `go-arch-lint check`, `scripts/desktop_imports.sh`, `golangci-lint`, PR CI 25/25 green → squash-merge to `develop`.
