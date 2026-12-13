# Tasks — `2026-12-settings-and-onboarding`

> **Delta:** `changes/2026-12-settings-and-onboarding/delta-spec.md` (`DD-041`)
> **Status:** Approved 2026-12-12 — implementing Phases 1–3

---

## Phase 1 — Lossless Config Patchers, Daemon Settings/Onboarding Service, JSON-RPC v1.82 & CLI

### [x] 2026-12-12 T-CFG-04 · `[onboarding]` schema + lossless `SaveSettingsPatch` & `SaveModelsPatch`
- **What:** Add `OnboardingPrefs` (`[onboarding]`) to `internal/config/settings.go`, implement comment- & ACP-preserving atomic `SaveSettingsPatch` in `internal/config/settings_write.go`, and schema-validated atomic `SaveModelsPatch` in `internal/config/models_write.go` (refusing plaintext credentials per Art. 4).
- **REQ:** REQ-CFG-004
- **Files:** `internal/config/settings.go`, `internal/config/settings_write.go`, `internal/config/models_write.go`, `internal/config/settings_write_test.go`
- **Depends on:** Delta `2026-12-settings-and-onboarding` approval
- **Done:** `TestSaveSettingsAndModelsPatchPreservesCommentsAndRejectsSecrets_REQ_CFG_004` passes under `-race`.

### [x] 2026-12-12 T-CFG-05 · JSON-RPC API v1.82 §5.64 (`config.settings.*`, `config.onboarding.complete`, `config.updated`) & `umbrald` wiring
- **What:** Bump `specs/api/umbral-daemon-api-v1.md` to v1.82 (§5.64, §2 `userOnly`, §6 `config.updated`), implement `internal/api/settings.go` + schema/notify wiring, wire `SettingsService` in `cmd/umbrald/settings.go` (loopback Ollama probe, Keyring `SetKey`, `configver` auto-snapshot, live reload, `restart_required`), and test `agent-terminal` refusal.
- **REQ:** REQ-CFG-005
- **Files:** `specs/api/umbral-daemon-api-v1.md`, `internal/api/{settings.go,settings_wire_test.go,server.go,system.go,notify.go,schema.go,agentpeer_wire_test.go}`, `cmd/umbrald/{settings.go,main.go}`
- **Depends on:** T-CFG-04
- **Done:** `TestConfigSettingsAndOnboardingRPCUserOnlyAndSnapshots_REQ_CFG_005` passes under `-race`; `task schema` green.

### [x] 2026-12-12 T-CFG-06 · CLI `umb config show|set` & `umb onboarding status`
- **What:** Add `umb config show [--json]`, `umb config set KEY VALUE`, and `umb onboarding status [--json]` in `cmd/umb/config.go` with `REQ-SEC-035` sanitized output and tests.
- **REQ:** REQ-CFG-007
- **Files:** `cmd/umb/config.go`, `cmd/umb/config_settings_test.go`, `cmd/umb/main.go`
- **Depends on:** T-CFG-05
- **Done:** `TestUmbConfigShowSetAndOnboardingStatus_REQ_CFG_007` passes under `-race`.

---

## Phase 2 — Umbral Desktop Full Settings UI & 5-Step Onboarding Modal

### [x] 2026-12-12 T-CFG-07 · Desktop Bridge typed Settings & Onboarding methods
- **What:** Add `FullSettingsView`, `ModelsConfigView`, `OnboardingStatusView`, and `SettingsGet`/`SettingsUpdate`/`OnboardingComplete` to `internal/desktop/settings.go`, `cmd/umbral-desktop/fyneapp/bridge_iface.go`, and `workspace_test.go` (`fakeBridge`).
- **REQ:** REQ-CFG-005, REQ-CFG-006
- **Files:** `internal/desktop/settings.go`, `cmd/umbral-desktop/fyneapp/{bridge_iface.go,workspace_test.go}`
- **Depends on:** T-CFG-05
- **Done:** `go test -race ./internal/desktop/...` and `scripts/desktop_imports.sh` pass.

### [x] 2026-12-12 T-CFG-08 · Umbral Desktop categorized full-schema Settings UI (`/settings`)
- **What:** Upgrade `cmd/umbral-desktop/fyneapp/settings.go` to cover all `config.toml` & `models.toml` sections in organized categories with inline validation, live vs. restart badges, security warnings on sensitive toggles, EN/ES localization (`i18n.go`), `/settings` slash command + Command Palette entry, and "Run Setup Wizard" action.
- **REQ:** REQ-CFG-006
- **Files:** `cmd/umbral-desktop/fyneapp/{settings.go,settings_full_test.go,i18n.go,app.go,threads.go}`
- **Depends on:** T-CFG-07
- **Done:** `TestDesktopFullSettingsCategoriesSaveAndRestartBadges_REQ_CFG_006` passes under `-race`.

### [x] 2026-12-12 T-CFG-09 · Umbral Desktop 5-step Onboarding Wizard modal (`/onboarding`)
- **What:** Build `cmd/umbral-desktop/fyneapp/onboarding.go` (auto-open on first run when `needs_onboarding` unless `--no-onboarding`, re-openable via `/onboarding`, Command Palette, or Settings; 5 steps: Welcome/Theme/Offline → Provider/Ollama/Keyring/OAuth/Test → Agent/Safety → Semantic Index/Active AI → Review & Save; Skip/Esc safe dismissal; EN/ES i18n).
- **REQ:** REQ-ONB-001, REQ-ONB-002, REQ-ONB-003
- **Files:** `cmd/umbral-desktop/fyneapp/{onboarding.go,onboarding_test.go,app.go,threads.go,i18n.go}`, `cmd/umbral-desktop/main.go`
- **Depends on:** T-CFG-07, T-CFG-08
- **Done:** `TestDesktopOnboardingWizardCompletionAndSkip_REQ_ONB_001` passes under `-race`.

---

## Phase 3 — Umbral Code `/onboarding` & `/settings` Overlays, Docs & Spec Fold

### [x] 2026-12-12 T-CFG-10 · Umbral Code 5-step Onboarding Wizard overlay (`/onboarding`)
- **What:** Add `SettingsClient` port in `internal/tui/ports/ports.go` & `internal/tui/adapters/daemon/settings.go`, and implement keyboard-first 5-step Onboarding Wizard overlay in `internal/tui/onboarding.go` (auto-open on first run unless `--no-onboarding`, re-openable via `/onboarding` & Command Palette, masked API key → Keyring, Skip/Esc).
- **REQ:** REQ-ONB-001, REQ-ONB-002, REQ-ONB-003
- **Files:** `internal/tui/ports/ports.go`, `internal/tui/adapters/daemon/settings.go`, `internal/tui/{onboarding.go,onboarding_test.go,agent.go,model.go,palette.go}`, `cmd/umbral-code/main.go`
- **Depends on:** T-CFG-05
- **Done:** `TestUmbralCodeOnboardingWizardCompleteAndSkip_REQ_ONB_001` passes under `-race`.

### [x] 2026-12-12 T-CFG-11 · Umbral Code interactive `/settings` overlay
- **What:** Implement categorized `/settings` interactive overlay in `internal/tui/settings_view.go` (view/edit/toggle `config.toml` & `models.toml` sections, validation, live vs. restart notices, Command Palette entry).
- **REQ:** REQ-CFG-007
- **Files:** `internal/tui/{settings_view.go,settings_view_test.go,agents_manager.go,agent.go,model.go,palette.go}`
- **Depends on:** T-CFG-10
- **Done:** `TestUmbralCodeSettingsOverlayEditAndValidation_REQ_CFG_007` passes under `-race`.

### [x] 2026-12-12 T-CFG-12 · User docs, spec fold (`DD-041`), delta archive & full CI verification
- **What:** Update `docs/user/{quickstart,tui-and-desktop}.md`, `docs/reference/{cli,configuration}.md`, and `assets/skills/umbral-core-guide/`, fold `DD-041`, `REQ-CFG-004`…`007`, `REQ-ONB-001`…`003`, and `T-CFG-04`…`12` into ratified `specs/`, archive delta under `changes/_archive/2026-12-settings-and-onboarding/`, rebuild local binaries, and verify full CI green.
- **REQ:** Art. 1, Art. 2, Art. 9
- **Files:** `docs/**`, `assets/skills/umbral-core-guide/*`, `specs/**`
- **Depends on:** T-CFG-04 … T-CFG-11
- **Done:** Full CI green across all gates.

---

## Traceability matrix

| REQ | Tasks | Verification |
|---|---|---|
| REQ-CFG-004 | T-CFG-04 | `TestSaveSettingsAndModelsPatchPreservesCommentsAndRejectsSecrets_REQ_CFG_004` |
| REQ-CFG-005 | T-CFG-05, T-CFG-07 | `TestConfigSettingsAndOnboardingRPCUserOnlyAndSnapshots_REQ_CFG_005` |
| REQ-CFG-006 | T-CFG-07, T-CFG-08 | `TestDesktopFullSettingsCategoriesSaveAndRestartBadges_REQ_CFG_006` |
| REQ-CFG-007 | T-CFG-06, T-CFG-11 | `TestUmbConfigShowSetAndOnboardingStatus_REQ_CFG_007`, `TestUmbralCodeSettingsOverlayEditAndValidation_REQ_CFG_007` |
| REQ-ONB-001 | T-CFG-09, T-CFG-10 | `TestDesktopOnboardingWizardCompletionAndSkip_REQ_ONB_001`, `TestUmbralCodeOnboardingWizardCompleteAndSkip_REQ_ONB_001` |
| REQ-ONB-002 | T-CFG-09, T-CFG-10 | `TestOnboardingCompletionPersistsAndNeverWritesSecrets_REQ_ONB_002` |
| REQ-ONB-003 | T-CFG-09, T-CFG-10 | `TestOnboardingSkipAndHeadlessDismissal_REQ_ONB_003` |
