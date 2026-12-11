# Umbral Documentation

> *Umbral* is Spanish for **threshold**: the stone step under a door, the exact point between inside and outside.

Umbral is a **local-first agentic terminal** written in Go. A single background daemon (`umbrald`) owns durable PTY sessions, VT emulation (`libghostty-vt`), command blocks, workspaces, git worktrees, the permissioned agent runtime, the model gateway, and MCP/ACP integrations. Thin clients — `umbral-code` (Bubble Tea v2), `umb` (scriptable CLI), and `umbral-desktop` (pure-Go Fyne v2) — connect over a local `0600` JSON-RPC 2.0 socket or Windows named pipe.

```mermaid
flowchart LR
  subgraph Clients
    TUI["umbral-code"]
    CLI["umb"]
    GUI["umbral-desktop"]
  end
  subgraph Daemon["umbrald"]
    API["JSON-RPC 2.0 API"]
    WSP["Workspaces & Layouts"]
    SES["PTY + libghostty + Blocks"]
    AGT["Agent Runtime & Worktrees"]
    SEC["Policy Engine & Sandbox"]
    GW["Model Gateway & Relay"]
    STORE[("SQLite WAL + FTS5")]
  end
  LOC["Ollama / llama.cpp / LM Studio / Embedded GGUF"]
  REM["OpenRouter / Hugging Face / OpenAI-compat"]
  EXT["MCP Servers & ACP Agents"]

  TUI --> API
  CLI --> API
  GUI --> API
  API --> WSP
  API --> SES
  API --> AGT
  AGT --> SEC
  AGT --> GW
  AGT --> EXT
  GW --> LOC
  GW --> REM
  SES --> STORE
  WSP --> STORE
  AGT --> STORE
```

## Documentation map

### Getting started

| Guide | What you will learn |
|---|---|
| [Installation](user/installation.md) | System requirements, signed release verification, packages (Debian/Ubuntu `.deb`, Fedora `.rpm`, Flatpak, Snap, AppImage, Windows `.exe`, macOS `.dmg`/`.tar.gz`), and building from source. |
| [Quickstart](user/quickstart.md) | Launch `umbral-code`, connect a local Ollama model, inspect command blocks, run `umb ai`, and approve an agent action. |
| [TUI and Desktop Clients](user/tui-and-desktop.md) | Keyboard shortcuts, tabs, splits, block list, agent panel, MCP trust, terminal take-over (`ctrl+]`), and the pure-Go Fyne v2 desktop window. |

### User guides

| Guide | What you will learn |
|---|---|
| [Workspaces and Layouts](user/workspaces-and-layouts.md) | Durable `w1` / `w1:t2` / `w1:p3` addressing, portable layouts, `--with-env` consent, restart recovery, and live PTY handoff (`--takeover`). |
| [Agent, Modes, and Worktrees](user/agent-and-worktrees.md) | Permission modes (`ask`, `normal`, `auto-edit`, `full-auto`), git worktree isolation, per-hunk review, landing warnings, parallel turns, and ACP hosted agents. |
| [Extensions, Integrations, and Remotes](user/extensions.md) | MCP servers with digest-pinned trust, local skills (`SKILL.md`), declarative plugins, pane state reporting, and remote daemons over SSH. |
| [Security and Privacy](user/security-and-privacy.md) | Local-first guarantees, secret redaction, `egress_log`, OS keyring, destructive-command floor, signed rule bundles, and kernel sandboxing. |
| [Model Providers](user/providers.md) | Writing `models.toml`, keyring references, offline mode, routing policies, presets (Hugging Face, OmniRoute), and per-thread cost caps. |
| [`full-auto` and Sandboxing](user/full-auto.md) | What Landlock/seccomp (Linux) and `sandbox-exec` (macOS) confine, what they do not confine, and degraded disclosures. |
| [Model Relay for Hosted Agents](user/model-relay.md) | Routing a hosted ACP agent's model calls through Umbral's per-thread loopback relay with network confinement. |
| [Data Retention](user/data-retention.md) | What SQLite keeps, retention windows in `config.toml`, and how daily maintenance trims old output and audit rows. |

### Reference

| Reference | Scope |
|---|---|
| [CLI Reference (`umb`)](reference/cli.md) | Every `umb` command, subcommand, flag, exit code, and JSON scripting pattern. |
| [Daemon & TUI Reference](reference/daemon.md) | `umbrald` and `umbral-code` flags, exit codes, per-OS paths, injected environment variables, and service units. |
| [Configuration Reference](reference/configuration.md) | Complete schema, defaults, and bounds for `config.toml` and `models.toml`. |
| [Protocol Reference](reference/protocol.md) | JSON-RPC 2.0 transport, authentication, client kinds, frame limits, and live schema export (`umb api schema --json`). |

### Architecture, Operations, and Specifications

- **Architecture:** [Conceptual architecture & research](ARCHITECTURE.md), [ADR-0001 (Modular Monolith)](adr/ADR-0001-architectural-style.md), [ADR-0002 (Orchestration Surface)](adr/ADR-0002-orchestration-surface.md), [ADR-0003 (Desktop Toolkit — Fyne v2)](adr/ADR-0003-desktop-toolkit-fyne.md), and [Architecture Diagram](diagrams/README.md).
- **Security & Operations:** [Rule-Signing Runbook](runbooks/rule-signing.md), [2026-11-30 Security Audit & Fixes](security/audit-2026-11-30/README.md), and [External Agent Integration Prompts](integration-prompts.md).
- **Specifications (normative SDD truth):** [`specs/constitution.md`](../specs/constitution.md), [`specs/prd/umbral-mvp.md`](../specs/prd/umbral-mvp.md), [`specs/prd/umbral-f2.md`](../specs/prd/umbral-f2.md), [`specs/api/umbral-daemon-api-v1.md`](../specs/api/umbral-daemon-api-v1.md), [`specs/technical/umbral-architecture.md`](../specs/technical/umbral-architecture.md), and [`specs/data-model/umbral-schema.md`](../specs/data-model/umbral-schema.md).
- **QA Checklists & Contributing:** [F0 TUI QA](qa/f0-tui.md), [F1 TUI QA](qa/f1-tui.md), [F2 Desktop QA](qa/f2-desktop.md), and [Developer Getting Started](GETTING-STARTED.md).
