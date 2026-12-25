# Umbral Documentation

> *Umbral* is Spanish for **threshold**: the stone step under a door, the exact point between inside and outside.

Umbral is a **local-first agentic terminal** written in Go. A single background daemon (`umbrald`) owns durable PTY sessions, VT emulation (`libghostty-vt`), command blocks, workspaces, git worktrees, declarative multi-agent & subagent profiles, SHA-256 trust-pinned lifecycle hooks, the permissioned agent runtime, the multi-provider model gateway, and MCP/ACP integrations. Thin clients — **`umbral-code`** (Bubble Tea v2), **`umb`** (scriptable CLI), and **`umbral-desktop`** (pure-Go Fyne v2) — connect over a local `0600` JSON-RPC 2.0 socket or owner-only Windows named pipe.

```mermaid
flowchart LR
  subgraph Clients["Thin Clients"]
    TUI["umbral-code (Bubble Tea v2)"]
    CLI["umb (Scriptable CLI)"]
    GUI["umbral-desktop (Pure-Go Fyne v2)"]
  end
  subgraph Daemon["umbrald (JSON-RPC 2.0 API v1.84)"]
    API["JSON-RPC Server & userOnly Guards"]
    WSP["Workspaces, Layouts & Recordings"]
    SES["PTY + libghostty + OSC 133/7501/9;4"]
    AGP["Agent Profiles (.umbral/agents/*.md)"]
    HOK["Lifecycle Hooks (SHA-256 Trust Pin)"]
    AGT["Multi-Agent Runtime & Worktrees"]
    SEC["Policy Engine, Redactor & OS Sandbox"]
    GW["Multi-Provider Gateway & Model Relay"]
    STORE[("SQLite WAL + FTS5")]
  end
  LOC["Ollama / llama.cpp / LM Studio / Embedded yzma"]
  REM["Anthropic / OpenAI / Google Gemini / xAI / OpenRouter"]
  EXT["MCP Servers, Skills, WASM Plugins & ACP Agents"]

  TUI --> API
  CLI --> API
  GUI --> API
  API --> WSP
  API --> SES
  API --> AGP
  API --> HOK
  API --> AGT
  AGT --> AGP
  AGT --> HOK
  AGT --> SEC
  AGT --> GW
  AGT --> EXT
  GW --> LOC
  GW --> REM
  SES --> STORE
  WSP --> STORE
  AGT --> STORE
```

---

## Documentation Map

### Getting Started & Core Clients

| Guide | What you will learn |
|---|---|
| [Installation](user/installation.md) | System requirements, signed release verification, 22 multi-arch packages (`.deb`, `.rpm`, Flatpak, Snap, AppImage, `.dmg`, `.exe`, `.tar.gz`), and building from source (`umbrald`, `umb`, `umbral-code`, `umbral-desktop`). |
| [Step-by-Step Getting Started](user/quickstart.md) | End-to-end walkthrough from `umb status` and launching `umbral-code`/`umbral-desktop` to providers, `/context`, multi-provider agents, SHA-256 hooks, MCP, Skills, and git worktrees. |
| [Umbral Code & Umbral Desktop](user/tui-and-desktop.md) | Complete guide to every shortcut, overlay (`/onboarding`, `/settings`, `/agents`, `Alt+G`, `/hooks`, `/index`, `/context`, `/activity`, `/palette`), horizontal terminal tabs & H/V splits, 1:N thread-terminal bindings, Live Agent Terminal, rich chat media/voice notes, downloadable artifacts, Drag & Drop, inline approvals, and terminal take-over (`ctrl+]`). |
| [Workspaces and Layouts](user/workspaces-and-layouts.md) | Durable `w1` / `w1:t2` / `w1:p3` addressing, portable layouts, `--with-env` consent, restart recovery, and live PTY handoff (`--takeover`). |

### Agents, Subagents, Hooks & Worktrees

| Guide | What you will learn |
|---|---|
| [Agents, Subagents & Multi-Provider Routing](user/agents-and-subagents.md) | `AGENTS.md`/`CLAUDE.md`/`GEMINI.md` hierarchy, built-in profiles, `.umbral/agents/*.md`, independent provider/model/fallback/`local_only`/ACP routing, `@agent:<name>`, foreign import, and CRUD across CLI/Code/Desktop. |
| [Declarative Lifecycle Hooks](user/hooks.md) | `.umbral/hooks.toml`, all 13 events, `command`/`prompt`/`wasm` handlers, JSON `stdin`/`stdout` + exit `0`/`2` contract, SHA-256 trust pinning, policy subordination, and dry-run testing. |
| [Agent, Modes, Context & Worktrees](user/agent-and-worktrees.md) | Permission modes, `/context` & `/compact`, top-level & subagent `isolation: worktree`, safe `.worktreeinclude`, per-hunk diff review, `.git` hook landing warnings, parallel turns, and hosted ACP agents. |
| [Local Hybrid Semantic Code Index](user/semantic-index.md) | Pure-Go AST/structural chunking, `.gitignore` + secret redaction, local-first `[classes] embed` (Ollama/llama.cpp), SQLite FTS5 + cosine RRF, `semantic_search` tool, `umb index`, and `/index` in Code & Desktop. |
| [Starter Multi-Agent Example Pack](examples/umbral-multi-agent/README.md) | Copy-pasteable `.umbral/agents/*.md`, `.umbral/hooks.toml`, and `.worktreeinclude` mixing Anthropic, OpenAI, Gemini, local Ollama (`local_only`), and hosted Claude ACP. |

### MCP, Skills, Security & Providers

| Guide | What you will learn |
|---|---|
| [MCP, Skills, Plugins & Remotes](user/extensions.md) | MCP client (digest-pinned trust) & server (`umb mcp serve`), `SKILL.md` skills & built-ins, declarative & WASM plugins, external agent pane reporting, remote SSH daemons, and localhost port forwarding (`umb forward`). |
| [Model Providers](user/providers.md) | Writing `models.toml`, native providers (Anthropic, OpenAI, Google, xAI), OS keyring & OAuth PKCE/Device Code, offline mode, routing policies, and per-thread cost caps. |
| [Security and Privacy](user/security-and-privacy.md) | Local-first guarantees, secret redaction, `egress_log`, OS keyring, destructive-command & `.git` control floors, signed rule bundles, post-quantum crypto, and kernel sandboxing. |
| [`full-auto` and Sandboxing](user/full-auto.md) | What Landlock/seccomp (Linux) and `sandbox-exec` (macOS) confine, what they do not confine, and degraded disclosures. |
| [Model Relay for Hosted Agents](user/model-relay.md) | Routing a hosted ACP agent's model calls through Umbral's per-thread loopback relay with network confinement. |
| [Evals & Trajectories](user/evals.md) | Inspecting local trajectories (`umb trace`), curating datasets, running `agentevals`, and regression gating. |
| [Event Triggers](user/triggers.md) | Opt-in Loop 3 triggers (`block_failed`, `cron`, `git_hook`, `fs_watch`) with guardrails. |
| [Platform F3 (Background Jobs, MCP/ACP Server & WASM)](user/platform-f3.md) | Unattended git-worktree background jobs (`umb bg`), MCP/ACP servers, and pure-Go `wazero` WASM plugins. |
| [Data Retention](user/data-retention.md) | What SQLite keeps, retention windows in `config.toml`, and daily maintenance trimming. |

### Reference

| Reference | Scope |
|---|---|
| [CLI Reference (`umb`)](reference/cli.md) | Every `umb` command (`agent`, `hook`, `thread`, `worktree`, `workspace`, `mcp`, `skill`, `forward`, `config`, `auth`, `trace`, `eval`, `bg`, etc.), flags, and exit codes. |
| [Daemon, Code & Desktop Reference](reference/daemon.md) | `umbrald`, `umbral-code`, and `umbral-desktop` flags, exit codes, per-OS paths, diagnostics, injected env vars, and `systemd`/`launchd` service units. |
| [Configuration Reference](reference/configuration.md) | Complete schema, defaults, and bounds for `config.toml`, `models.toml`, `[harness]`, `[agents]`, `[desktop]`, and `[[acp.agents]]`. |
| [Protocol Reference](reference/protocol.md) | JSON-RPC 2.0 transport, authentication, client kinds, frame limits, and live schema export (`umb api schema --json`). |

### Architecture, Operations, and Specifications

- **Architecture:** [Conceptual architecture & research](ARCHITECTURE.md), [ADR-0001 (Modular Monolith)](adr/ADR-0001-architectural-style.md), [ADR-0002 (Orchestration Surface)](adr/ADR-0002-orchestration-surface.md), [ADR-0003 (Desktop Toolkit — Fyne v2)](adr/ADR-0003-desktop-toolkit-fyne.md), and [Architecture Diagram](diagrams/README.md).
- **Security & Operations:** [Rule-Signing Runbook](runbooks/rule-signing.md), [2026-11-30 Security Audit & Fixes](security/audit-2026-11-30/README.md), and [External Agent Integration Prompts](integration-prompts.md).
- **Specifications (normative SDD truth):** [`specs/constitution.md`](../specs/constitution.md), [`specs/prd/umbral-mvp.md`](../specs/prd/umbral-mvp.md), [`specs/prd/umbral-f2.md`](../specs/prd/umbral-f2.md), [`specs/api/umbral-daemon-api-v1.md`](../specs/api/umbral-daemon-api-v1.md), [`specs/technical/umbral-architecture.md`](../specs/technical/umbral-architecture.md), and [`specs/data-model/umbral-schema.md`](../specs/data-model/umbral-schema.md).
- **QA Checklists & Contributing:** [F0 TUI QA](qa/f0-tui.md), [F1 TUI QA](qa/f1-tui.md), [F2 Desktop Linux QA](qa/f2-desktop.md), [F2 Desktop macOS QA](qa/f2-desktop-macos.md), [`T-REL-01` 7-Day Soak](qa/rel-01-tui-week.md), [2026-12-24 Pre-Release Checkpoint](checkpoints/2026-12-24-pre-release-status.md), and [Developer Getting Started](GETTING-STARTED.md).
