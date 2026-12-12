# Delta Specification — `2026-12-settings-and-onboarding`

| Field | Value |
|---|---|
| **Delta ID** | `2026-12-settings-and-onboarding` |
| **Design Decision** | `DD-041` — Guided First-Run Onboarding & Full-Schema Settings UI (`config.toml` + `models.toml`) |
| **Status** | `APPROVED` 2026-12-12 by the Tech Lead — implementing Phases 1–3 |
| **Date** | 2026-12-12 |
| **Author** | Ernesto Crespo (Tech Lead) · assisted draft |
| **Target Specs** | `specs/prd/umbral-f2.md` (§6.25), `specs/technical/umbral-architecture.md` (`DD-041`, §5.1), `specs/api/umbral-daemon-api-v1.md` (v1.82 §5.64, §2, §6), `specs/tasks/umbral-hardening-tasks.md` (`T-CFG-04` … `T-CFG-12`) |

---

## 1. Problem Statement & Motivation

Today, Umbral's `Settings` tab in `umbral-desktop` exposes only `[desktop]` appearance/language and local Git history/rollback, while `umbral-code` has no interactive `/settings` view and neither client provides a guided first-run onboarding flow. As a result, users must manually create and edit `$XDG_CONFIG_HOME/umbral/config.toml` (15 sections) and `models.toml` (`[router]`, `[classes]`, `[[providers]]`) to:

- configure local Ollama or cloud providers with OS Keyring / OAuth credentials;
- tune `[router]` (`policy`, `offline`, `max_cost_usd_per_thread`) and `[classes]` (`fast`, `code`, `plan`, `embed`);
- adjust `[agents]` budgets/concurrency/auto-compaction, `[harness]` verification & doom-loop limits, `[index]` local semantic index, `[active_ai]`, `[retention]`, `[waits]`, `[worktrees]`, `[notifications]`, `[api]`, `[update]`, `[otel]`, and `[experimental]`.

This delta eliminates routine manual TOML editing while keeping `config.toml` and `models.toml` human-readable, comment-preserving, schema-validated, versioned in Umbral's local-only Git config repository (`REQ-CFG-001`), and strictly secret-free (`Art. 4`).

---

## 2. Architecture Overview (`DD-041`)

```mermaid
flowchart LR
  subgraph Clients["Thin Clients"]
    DSK["umbral-desktop (Fyne Settings + 5-Step Onboarding Modal)"]
    TUI["umbral-code (/settings + 5-Step /onboarding Overlay)"]
    CLI["umb config show|set & umb onboarding status"]
  end
  subgraph Daemon["umbrald (JSON-RPC v1.82 §5.64)"]
    API["config.settings.get|update & config.onboarding.complete (userOnly)"]
    AUTH["security.AuthService (OS Keyring & OAuth)"]
    VER["configver (Local-Only Git Auto-Snapshot)"]
    CFG["internal/config (Lossless Patcher + Schema Validator)"]
    REL["Live Reload (limits, router/providers, desktop prefs)"]
  end
  FILES[("config.toml + models.toml (0600, zero secrets)")]

  DSK --> API
  TUI --> API
  CLI --> API
  API --> AUTH
  API --> VER
  API --> CFG
  CFG --> FILES
  API --> REL
```

### Core Design Rules

1. **Lossless Atomic Persistence (`internal/config`):**
   - `SaveSettingsPatch(path, patch)` updates only the patched keys in `config.toml`, preserves user comments, unknown forward-compatible keys, and the `[sandbox]` / `[acp]` / `[[acp.agents]]` block (`splitACP`), validates the resulting file through `LoadSettings` before atomic rename (`0o600`), and fails closed on any validation error.
   - `SaveModelsPatch(path, patch)` updates `[router]`, `[classes]`, and `[[providers]]` in `models.toml`, validates the resulting TOML against the embedded `models.schema.json` (rejecting any plaintext secret per `REQ-SEC-004`), and writes atomically (`0o600`).
   - New `[onboarding]` section in `config.toml` (`completed = bool`, `version = int`, `completed_at = rfc3339`) shared across `umbral-desktop` and `umbral-code` so completing onboarding in one client marks it done everywhere.
2. **Zero Secrets in Config Files (Art. 4):**
   - Onboarding and Settings NEVER write API keys or tokens into `config.toml` or `models.toml`. Any API key entered in the wizard goes straight to `AuthService.SetKey` (OS Keyring) and `models.toml` records only `credential = "keyring:umbral/<provider>"`.
3. **`userOnly` Enforcement & Auto-Snapshot (Art. 5, `REQ-CFG-001`):**
   - `config.settings.update` and `config.onboarding.complete` are marked `userOnly` (`PERMISSION_DENIED` to any `agent-terminal` peer).
   - Every accepted mutation takes an automatic pre/post local Git snapshot via `configver`, enabling 1-click rollback in `Settings → Config History` or `umb config rollback`.
4. **Honest Live vs. Restart Semantics:**
   - Keys that apply immediately without daemon restart (`[api] max_message_bytes`, `[desktop].*`, `[onboarding].*`, and all `models.toml` `[router]`/`[classes]`/`[[providers]]` changes via live `Reload`) take effect immediately.
   - Startup-only daemon keys (`[agents].*`, `[harness].*`, `[index].*`, `[active_ai].*`, `[retention].*`, `[waits].*`, `[worktrees].*`, `[notifications].*`, `[experimental].*`, `[secrets].*`, `[update].*`, `[otel].*`, `[remote].*`) are persisted safely and explicitly returned in `restart_required: []string` so the UI informs the user transparently instead of pretending a restart-only setting changed live.
5. **Security-Sensitive Toggles Require Explicit Confirmation:**
   - Enabling `secrets.allow_env`, `index.allow_remote_embeddings`, `experimental.pane_history`, or `update.rules_check` displays an explicit privacy/security warning in both Desktop and Code UIs.

---

## 3. New Requirements (EARS) — `specs/prd/umbral-f2.md` §6.25

- **REQ-CFG-004** · MUST · event — WHEN `SaveSettingsPatch` or `SaveModelsPatch` persists configuration updates to `config.toml` or `models.toml`, THE SYSTEM SHALL preserve unrelated sections, comments, and `[sandbox]`/`[acp]` blocks, SHALL validate the resulting document against `LoadSettings` and `models.schema.json` before atomic `0600` rename, SHALL reject any plaintext credential or out-of-range value without modifying disk state (Art. 4), and SHALL record `[onboarding]` (`completed`, `version`, `completed_at`) in `config.toml`.
- **REQ-CFG-005** · MUST · event — WHEN a client calls `config.settings.get`, `config.settings.update`, or `config.onboarding.complete` (API v1.82 §5.64), THE SYSTEM SHALL return the structured `config.toml` sections, secret-free `models.toml` summary (`[router]`, `[classes]`, `[[providers]]`), and `onboarding` state (including local Ollama probe result and `needs_onboarding`), SHALL enforce `userOnly` (`PERMISSION_DENIED` to `agent-terminal` peers) on `config.settings.update` and `config.onboarding.complete`, SHALL create automatic local Git snapshots around mutations (`REQ-CFG-001`), SHALL trigger live reload for live-capable settings/models, SHALL return `restart_required` naming any startup-only keys changed, and SHALL emit `config.updated`.
- **REQ-CFG-006** · MUST · event — WHEN the user opens **Settings** in **Umbral Desktop** (`umbral-desktop`, tab, Command Palette, or `/settings`), THE SYSTEM SHALL organize all configurable `config.toml` and `models.toml` sections into structured categories (*General & Appearance*, *Models & Routing*, *Agents & Harness*, *Semantic Index & Active AI*, *Security, Storage & Advanced*, plus *Config History & Rollback*), SHALL validate inputs inline before saving via `config.settings.update`, SHALL display clear "Applies live" vs. "Requires daemon restart" badges and security warnings on sensitive toggles, and SHALL provide a button to re-run the Onboarding Setup Wizard.
- **REQ-CFG-007** · MUST · event — WHEN the user opens `/settings` (or Command Palette) in **Umbral Code** (`umbral-code`) or runs `umb config show|set` / `umb onboarding status`, THE SYSTEM SHALL allow viewing and updating validated `config.toml` and `models.toml` keys without manual file editing, with sanitized terminal output (`REQ-SEC-035`), inline validation feedback, and `restart_required` disclosure.
- **REQ-ONB-001** · MUST · event — WHEN `umbral-desktop` or `umbral-code` starts and `config.settings.get` reports `onboarding.needs_onboarding == true` (no completed onboarding flag and no user-configured providers, unless `--no-onboarding` is passed), THE SYSTEM SHALL present a guided, skippable **5-step Onboarding Wizard** covering: (1) Language/Theme & Local-First/Offline posture, (2) AI Provider setup (auto-detecting local Ollama or storing API key in OS Keyring / starting OAuth + live connection test), (3) Agent & Safety defaults (budget, concurrency, auto-compact), (4) Local Semantic Index & Active AI (`[classes] embed`), and (5) Review & Save via `config.onboarding.complete`.
- **REQ-ONB-002** · MUST · event — WHEN the user completes or skips the Onboarding Wizard in either `umbral-desktop` or `umbral-code`, THE SYSTEM SHALL persist `[onboarding] completed = true` in `config.toml` so neither client prompts automatically again, SHALL allow re-opening the wizard on demand via `/onboarding`, Command Palette, or `Settings → Run Setup Wizard`, and SHALL NEVER write plaintext secrets to disk during onboarding (Art. 4).
- **REQ-ONB-003** · MUST · event — WHEN the Onboarding Wizard runs in headless or non-interactive test environments, or when the user presses `Skip` / `Esc`, THE SYSTEM SHALL dismiss cleanly without blocking terminal or agent usage and without failing daemon startup.

---

## 4. API Specification Delta — `specs/api/umbral-daemon-api-v1.md` (v1.82)

- **§2 Client kinds (`cli`):** allow `config.settings.get`, `config.settings.update`, `config.onboarding.complete`.
- **§2 An agent's terminal (`userOnly`):** add `config.settings.update`, `config.onboarding.complete`.
- **§5.64 `config.settings.get`, `config.settings.update`, `config.onboarding.complete` — `REQ-CFG-005`, `REQ-ONB-001`:**
  - `config.settings.get` params: `{}` → Result: `{settings: FullSettingsView, models: ModelsConfigView, onboarding: OnboardingStatusView, config_dir: string}`.
  - `config.settings.update` (`userOnly`) params: `{settings?: FullSettingsPatch, models?: ModelsConfigPatch, message?: string}` → Result: `{settings: FullSettingsView, models: ModelsConfigView, applied_live: [string], restart_required: [string], snapshot_rev?: string}`.
  - `config.onboarding.complete` (`userOnly`) params: `{skip?: bool, language?: string, theme?: string, offline?: bool, router_policy?: string, provider?: OnboardingProviderInput, api_key?: string, classes?: map[string][]string, agents?: AgentsSettingsPatch, index?: IndexSettingsPatch, active_ai?: ActiveAISettingsPatch}` → Result: `{onboarding: OnboardingStatusView, settings: FullSettingsView, models: ModelsConfigView, restart_required: [string], snapshot_rev?: string}`. (`api_key`, when supplied, is stored solely via `AuthService.SetKey` in OS Keyring, redacted from logs/traces, and never echoed or written to TOML).
- **§6 Notifications:** add `config.updated` (`{source, applied_live, restart_required, onboarding_completed}`).

---

## 5. Constitution Check

| Article | Compliance |
|---|---|
| **Art. 1 (Code Quality)** | Zero new CGo, full `gofumpt` + `golangci-lint` + `gosec` cleanliness. |
| **Art. 2 (TDD)** | Every REQ (`REQ-CFG-004`…`007`, `REQ-ONB-001`…`003`) has dedicated `-race` tests written first. |
| **Art. 3 (Hexagonal)** | Pure `internal/config` patchers; `internal/api` receives narrow `SettingsService` port; `cmd/umbral-desktop` talks exclusively through `internal/desktop.Bridge` (`scripts/desktop_imports.sh` green). |
| **Art. 4 (Local-First & Zero Secrets)** | Plaintext secrets refused by schema validation; onboarding writes keys exclusively to OS Keyring; local Ollama probed on loopback only (`127.0.0.1:11434`); offline mode respected. |
| **Art. 5 (Security Floor)** | Mutating RPCs strictly `userOnly` (`AgentPeer` refused); no sandbox/security floor bypassed; risky toggles require confirmation. |
| **Art. 6 (Data Hygiene)** | Atomic `0600` writes with pre-validation + automatic local Git snapshots for rollback. |
| **Art. 9 (Specs Truth)** | Delta folded into PRD, Tech, API v1.82, and archived upon completion. |
