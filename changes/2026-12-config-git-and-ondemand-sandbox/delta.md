# Delta `2026-12-config-git-and-ondemand-sandbox`

- **Date:** 2026-12-06
- **Status:** Ratified (Tech Lead explicit directive to implement strictly local Git config versioning with `go-git/v5`, agent config self-use, on-demand/taint-escalated sandbox, Windows process isolation, and cross-OS QEMU MicroVM isolation before release `v0.1.0` closure)
- **Scope:**
  1. **Strictly Local Configuration Versioning (`REQ-CFG-001` … `REQ-CFG-003`):**
     - Dedicated hexagonal module `internal/configver/{domain,ports,adapters/gogit}` backed by pure-Go `github.com/go-git/go-git/v5` (`>= v5.19.2`, zero CGo, zero `git` binary dependency).
     - **100% local only (Art. 4):** operates exclusively inside the user's local Umbral configuration directory (`$XDG_CONFIG_HOME/umbral`, `%APPDATA%\Umbral`, `~/Library/Application Support/Umbral`); zero Git remotes, zero push/fetch/pull, and zero network traffic — never published to GitHub or any external repository.
     - **Zero secrets in history (Art. 4):** allowlists only config files (`config.toml`, `models.toml`, `rules/*.toml`, `agents/*.toml`, `.gitignore`) and runs Umbral's active redactor on every candidate file before staging/committing, refusing any file with unredacted secret patterns.
     - Exposes `config.history`, `config.diff`, `config.snapshot`, and `userOnly` `config.rollback` over JSON-RPC (§5.54), `umb config log|diff|snapshot|rollback`, and Desktop `Settings` history/rollback controls.
     - Exposes agent built-in tools `config_history`, `config_diff` (`RiskReadFS`), and `config_propose_change` (`RiskWriteFS`, routed through `security.Decide()` with `AllowAlways = false` under `UmbralConfig`, TOML-validated, recording pre/post local snapshots).
  2. **On-Demand, Risk-Triggered, Windows & QEMU MicroVM Sandbox (`REQ-SBX-010` … `REQ-SBX-013`):**
     - Supports `[sandbox] mode = "enforce" | "auto" | "off"` plus per-call on-demand confinement (`run_command` `sandbox: "auto" | "on" | "off"`) and ephemeral `sandbox_run` built-in tool (`isolation: "kernel" | "vm"`), failing closed when confinement is explicitly requested and unavailable.
     - Automatic confinement escalation in `auto` mode whenever a turn becomes tainted (`REQ-SEC-006`).
     - Cross-OS Windows process-isolation adapter `internal/sandbox/adapters/winjob` (Job Object limits + restricted process controls) with honest `system.status` disclosure.
     - Cross-OS optional hypervisor adapter `internal/sandbox/adapters/qemu` (pure-Go QEMU MicroVM orchestration supporting Linux KVM, macOS HVF, Windows WHPX, and optional TCG, with `-net none`, `-nodefaults`, scoped `virtio-9p` workdir only, and fail-closed `isolation: "vm"` enforcement).
- **Architecture:** `DD-027` in `specs/technical/umbral-architecture.md`. Zero SQLite schema migrations required.
- **Tasks:** `T-CFG-01`, `T-CFG-02`, `T-CFG-03`, `T-SBX-01`, `T-SBX-02`, `T-SBX-03` in `specs/tasks/umbral-hardening-tasks.md`.
