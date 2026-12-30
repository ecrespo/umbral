<p align="center">
  <img src="assets/branding/umbral-icons/linux/share/icons/hicolor/256x256/apps/io.github.ecrespo.Umbral.png" width="128" alt="Umbral">
</p>

<h1 align="center">Umbral</h1>

<p align="center">
  <b>A local-first agentic terminal, written in Go.</b><br>
  Command blocks, an agent with explicit permissions, and local models (Ollama, llama.cpp, LM Studio) as first-class citizens.
</p>

<p align="center">
  <a href="https://github.com/ecrespo/umbral/actions/workflows/ci.yml"><img src="https://github.com/ecrespo/umbral/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://ecrespo.github.io/umbral/"><img src="https://img.shields.io/badge/docs-GitHub%20Pages-5A53B8" alt="Documentation"></a>
  <img src="https://img.shields.io/badge/release-v0.1.0%20(337%2F337%20tasks)-brightgreen" alt="status">
  <img src="https://img.shields.io/badge/license-Apache--2.0-blue" alt="license">
  <img src="https://img.shields.io/badge/Go-%E2%89%A51.27-00ADD8" alt="Go">
</p>

> *Umbral* is Spanish for **threshold**: the stone step under a door, the exact point between inside and outside.

---

## Quick Install

📖 **Full Documentation & Guides:** **[https://ecrespo.github.io/umbral/](https://ecrespo.github.io/umbral/)**

Every official release ships **22 Sigstore-attested packages** across Linux, macOS, and Windows (`amd64` + `arm64`) with `SHA256SUMS` and a CycloneDX SBOM.

### Linux & macOS (and Windows Git Bash / MSYS2)

```bash
# Install Umbral Code (TUI) + umb (CLI) + umbrald (daemon) with SHA-256 verification
curl -fsSL https://raw.githubusercontent.com/ecrespo/umbral/main/scripts/install.sh | bash

# Also install Umbral Desktop (AppImage on Linux, Umbral.app on macOS)
curl -fsSL https://raw.githubusercontent.com/ecrespo/umbral/main/scripts/install.sh | bash -s -- --desktop
```

### Windows (PowerShell 5.1 / 7+)

```powershell
# Installs umbrald, umb, umbral-code, and Umbral Desktop per-user with SHA-256 verification
irm https://raw.githubusercontent.com/ecrespo/umbral/main/scripts/install.ps1 | iex
```

Native `.deb` (Debian/Ubuntu), `.rpm` (Fedora), `.flatpak`, `.snap`, `.AppImage`, `.dmg` (`Umbral.app`), and Windows `.exe` installers are also available on the [GitHub Releases](https://github.com/ecrespo/umbral/releases) page — see [`docs/user/installation.md`](docs/user/installation.md) or the [online installation guide](https://ecrespo.github.io/umbral/#install).

```bash
umbral-code       # launch Umbral Code (unified SHELL / AGENT / SETUP terminal)
umbral-desktop    # launch Umbral Desktop (pure-Go Fyne v2 GUI)
umb status        # inspect daemon, sessions, models, MCP, and OS sandbox
```

---

## Status

✅ **Release `v0.1.0` ready — 337 of 337 tracked tasks complete (100%).** F0, F1, F2 (all slices
F2a–F2f, including macOS Liquid Glass `T-PKG-05`), H1–H4, F3, Post-Quantum Crypto, Security Audit
Pass 1 & 2, UX/i18n, Multi-Root/Multimodal Context, Stage 4a–4e (About, Base Skills, Session
Recording, Direct SSH & 6-target Multi-Arch Packaging), `DD-034`–`DD-047` (Umbral Code, OSC
7501/9;4, Activity Mode, `/context`, Multi-Agents & SHA-256 Hooks, Local Hybrid Semantic Index,
Full Settings & Onboarding, Desktop Multi-Tabs/Splits/1:N Bindings, Rich Chat Media/Voice
Notes/Artifacts, Unified Modes, Per-Provider Role Routing, Autonomous Context Continuation
Auto-Fork, and Per-Project Model Overrides), native TUI Markdown rendering, multimodal MCP
`ImageContent` + built-in `@web-qa` Playwright profile, and the 7-day daily-driver soak
(`T-REL-01`, **7/7 days PASS** across Gemini, OpenRouter, and 100% local Ollama) are all
closed and CI-verified across Linux, macOS, and Windows (`amd64` + `arm64`). The full SDD package
(constitution, PRD with EARS, API v1.85, technical design, data model with 23 migrations, plan,
tasks and Analyze — 350/350 MUST REQs, 0 open deltas) stays the current truth, and
[`AGENTS.md`](AGENTS.md) carries the detailed status.

**What is built** — verified against a running daemon, phase by phase:

- **The terminal core (F0, closed 2026-09-26).** `umbrald` owns durable PTY sessions with a
  libghostty emulator and streams them over a 0600 JSON-RPC socket. One block per command from
  the shell integration (bash, zsh, fish), searched across 100,000 blocks in a few milliseconds.
  Workspaces, tabs and panes addressed as `w1`, `w1:t2` and `w1:p3`, with portable layouts;
  after a `kill -9` the tree comes back, and a stored command is typed at the prompt, never run.
- **The agent (F1, closed 2026-10-22).** A permissioned agent in `ask` / `normal` / `auto-edit`
  modes, with approvals, a destructive-command floor and secret redaction; a model gateway over
  Ollama, OpenAI-compatible providers and OpenRouter with fallback; MCP servers (`umb mcp`) and
  skills (`umb skill`); waits a script can drive (`umb thread`, `umb wait`); OpenTelemetry
  traces; signed rule bundles. On an idle local `gpt-oss:20b` the reference scenario passed
  18 of 20 runs with no request leaving the machine.
- **The agentic development environment (F2, closed: F2a on 2026-10-24, F2b–F2f on 2026-12-08 — [checkpoint](docs/checkpoints/2026-12-08-f2-slices-closed.md)).**
  - *F2a:* git worktrees per thread with reviewed squash merges, parallel turns, `full-auto`
    inside a worktree, third-party agents hosted over ACP (OpenCode) with every permission
    mediated, and a policy router.
  - *F2b:* `terminal_interact` on the thread's PTY, an embedded llama.cpp provider, and Active
    AI suggestions from a local model.
  - *F2c:* a pure-Go Fyne v2 desktop client (zero WebView/WebKitGTK/WebView2) with per-hunk review, a file tree editor, and MCP digest-pinned trust.
  - *F2d:* live handoff of running sessions to a new daemon, and remote daemons over ssh.
  - *F2e:* Windows 11 `amd64` + `arm64` (named pipe, ConPTY, Job Objects, PowerShell 7, native Inno Setup installers).
  - *F2f:* declarative plugins and pane graphics.
- **Clients.** `umb` drives all of it from a script and publishes the protocol
  (`umb api schema --json`); `umbral-code` (**Umbral Code**) has tabs, splits, a block list and an agent panel;
  `umbral-desktop` is built and smoke-tested in CI.
- **Multi-provider native LLMs, OAuth 2.0, and multi-agent ACP hosting (2026-12-04, PRs #118 & #119).**
  First-class adapters for **Anthropic**, **OpenAI**, **Google Gemini / Vertex**, and **xAI (Grok)**
  alongside Ollama, llama.cpp, LM Studio, OpenRouter, and yzma; OS keyring R/W and daemon-owned
  OAuth 2.0 (PKCE loopback + RFC 8628 Device Code + single-flight refresh) managed via `umb auth`,
  Fyne Desktop's **Providers** tab, and the TUI's `alt+p` view; built-in ACP hosting manifests for
  `claude-code`, `codex`, `gemini-cli`, `grok`, and `opencode` behind a multi-provider/OAuth Model Relay.
- **Multi-architecture Packaging (`T-PKG-09` … `T-PKG-19`, done 2026-12-07).** Native CI builds,
  checkers, mutant selftests, and container/installer smoke tests across **6 OS×Arch targets
  (22 Sigstore-attested release packages)**:
  - **Linux `amd64` & `arm64` (`ubuntu-latest`, `ubuntu-24.04-arm`):** split `.deb` (Debian 12/13 & Ubuntu 24.04/26.04), split Fedora `.rpm`, `.flatpak`, classic `.snap`, portable `.AppImage` (with bundled `libffi.so.8`), and `.tar.gz` (16 packages);
  - **macOS `arm64` & Intel `amd64` (`macos-latest`, `macos-15-intel`):** headless `.tar.gz` and desktop `.dmg` (`Umbral.app`) (4 packages);
  - **Windows `amd64` & `arm64` (`windows-latest`, `windows-11-arm`):** per-user Inno Setup `.exe` installers with embedded multi-size icons (`IMAGE_FILE_MACHINE_AMD64` / `IMAGE_FILE_MACHINE_ARM64`) and zero WebView2 dependency (2 packages).
  The release workflow (`T-REL-03`) was verified end-to-end on draft release `v0.1.0-rc.2`
  (checksums, SLSA build provenance, CycloneDX SBOM attestations, and stray-commit tag refusal).
- **Phase H3 — Local Trace Store & Native `agentevals` Engine (implemented 2026-12-04).**
  SQLite migrations `0013`–`0014` (`turns`, `trace_spans`, `trace_annotations`, `eval_datasets`,
  `eval_cases`, `eval_runs`, `eval_results`), `internal/traces` and `internal/evals` (pure-Go
  `strict`/`unordered`/`subset`/`superset` trajectory matchers, deterministic state & zero-egress
  graders, `pass@k`/`pass^k`, opt-in LLM-as-a-Judge via `llmgw.Router`), `userOnly` `trace.*` and
  `eval.*` RPCs, `umb trace` / `umb eval` CLI, declarative `US-003`/`US-F2-001`/`US-F2-002`
  datasets, Fyne Desktop's **Traces & Evals** tab, and TUI `alt+t` Trace Inspector.
- **Phase H1 — Loop 1 & Loop 2 Composable Agent Harness (implemented 2026-12-04).**
  Ordered middleware pipeline (`internal/harness`) configured via `[harness]` in `config.toml` and
  strictly subordinate to `security.Decide()` and OS sandbox confinement: `DoomLoopMiddleware`
  (cycle/oscillation nudge + `stop_reason = doom_loop`), sliding-window `ToolRepairMiddleware`,
  deterministic parallel `ReadOnly` tool fan-out, `OffloadMiddleware` + micro-pruning + cache-stable
  system prefix + multi-turn compaction checkpoint reuse, and Loop 2 `BeforeStop`
  `VerificationMiddleware` + opt-in `RubricMiddleware`.
- **Phase H2 — Structured Planning, Scoped Subagents & Thread Fork (implemented 2026-12-05).**
  Built-in `plan_update` tool persisting structured checklists in `threads.plan_json` (`thread.plan.get`
  and `thread.plan_updated` live strips in Fyne Desktop and TUI); `delegate_subagent` spawning scoped
  child threads (`threads.parent_thread_id`) with recursion depth cap (default 2), inherited-or-narrowed
  permission mode (never `full-auto`), deducted parent token/cost budget, parent-child `subagent`
  trace spans, and upward taint propagation (`REQ-SEC-006`); and `thread.fork` (`umb thread fork --step N`)
  for immutable trajectory branching.
- **Phase H4 — Loop 3 Opt-In Event Triggers (implemented 2026-12-05).**
  SQLite migration `0015_triggers.sql` (`triggers`, `trigger_runs`), `internal/triggers` core
  service + `block.closed` bus subscriber, local 5-field cron evaluator, and git/fs hook adapters,
  `userOnly` `trigger.*` RPCs, and `umb trigger` CLI (`docs/user/triggers.md`). Enforces
  disabled-by-default creation, hourly rate limits, deduplication windows, per-run cost/step caps,
  `router.offline = true` skips, and strict refusal of `full-auto`.
- **Phase F3 Platform — Background Agents, MCP/ACP Server & Pure-Go WASM Plugins (implemented 2026-12-05).**
  - *F3a Background Agents:* SQLite migration `0016_background_jobs.sql` (`bgj_`), `internal/background` persistent queue & restart recovery, mandatory git worktree isolation, per-job step/token/cost/timeout budgets, `userOnly` `background.*` RPCs, `umb bg` CLI, and sandbox-gated `full-auto` policy ceiling.
  - *F3b MCP Server & ACP Server:* `internal/mcpserver` (`umb mcp serve`) and `internal/acpserver` (`umb acp serve`) over stdio (default, zero open ports) and opt-in loopback-only (`127.0.0.1`) Streamable HTTP with constant-time Bearer auth, exposing read + policy-mediated mutating surfaces with secret redaction (`REQ-SEC-004`).
  - *F3c Pure-Go WASM Plugins:* `internal/wasm` over pure-Go `github.com/tetratelabs/wazero` (zero cgo) enforcing SHA-256 digest pinning, memory page limits, wall-clock timeout termination, and capability-based WASI mounts; registered as `wasm_<plugin>_<tool>` under `security.Decide()` with mandatory `tainted = true` output propagation (`docs/user/platform-f3.md`).
- **A sandbox for what runs unasked (Hardening, done 2026-11-21).** Hosted agents and the
  shell of a `full-auto` thread are confined by the kernel, with Landlock and seccomp on Linux
  and `sandbox-exec` on macOS (`T-HRD-15` … `17`, `T-HRD-21`): writes only in the thread's
  directory, its isolation root and the git paths a commit needs, no read of Umbral's data or
  runtime directories, no Unix-domain socket. A hosted agent's model traffic goes through a
  per-thread loopback relay that holds the provider's key (`T-HRD-20`), and libffi is loaded
  only from a checked copy on macOS and Windows (`T-HRD-18`). Where the kernel cannot
  confine — Windows, an older Linux kernel, or `[sandbox] mode` off — they are bounded by
  what Umbral decides and by the worktree, and `system.status` says so.
- **A security audit, every lead fixed (Hardening, 2026-12-01).** An audit of 2026-11-30
  raised 15 leads; each was decided by a test, and all 15 are fixed with that test as their
  regression test (`T-HRD-24` … `38`, [results](docs/security/audit-2026-11-30/RESULTS.md)).
  Among the fixes: an untrusted MCP server's tools are not offered to the agent until the user
  has seen them and trusted that exact set, pinned to a digest, from `umb mcp trust`, the TUI's
  agent panel or the desktop's MCP tab (`T-HRD-31`, `39`, `40`); `layout.apply` applies a
  layout's environment only when asked to (`T-HRD-34`); and a hosted agent's permission
  covers only what it was shown (`T-HRD-26`).
- **Rule-signing key verified end-to-end (`T-HRD-01`, closed 2026-12-05).** The embedded trust seed
  (`key_01M7NYMYDJTK4FGC17YAJ1G6XG`, `umbral-rules-2026a`) was verified live against an isolated
  `umbrald`: a `rules.json` v1 bundle signed offline with the USB key is accepted over HTTPS
  (`source: "remote"`, `verified_with: key_01M7NYMYDJTK4FGC17YAJ1G6XG`), and a bundle signed by
  another key is refused (`unknown_key`) with all fetches recorded in `egress_log`.
- **F1 TUI agent panel QA walk passed (`T-REL-02`, closed 2026-12-05).** All 14 manual QA steps in
  [docs/qa/f1-tui.md](docs/qa/f1-tui.md) passed against a real `umbrald` with both Ollama
  (`ollama/gpt-oss:20b`) and Google Gemini (`gemini/gemini-2.5-flash-lite`), including TrueColor VT
  rendering, `alt+m` Provider/Model switching, `alt+e` MCP/Skills management, `ctrl+e` approval
  diffs, `ctrl+c` turn cancellation, notification rate limiting, and `T-HRD-39` digest-pinned MCP
  trust.
- **Post-Quantum Cryptography (`T-PQC-01` … `T-PQC-04`, done 2026-12-05).** Hybrid TLS
  (`X25519MLKEM768` preferred), hybrid `Ed25519 + ML-DSA-65` (FIPS 204) offline rule-bundle
  signing and verification (`rulesign keygen --pqc`), algorithm-agile constant-time digests
  (`sha256:`, `sha3-256:`, `sha3-512:`), and pure-Go `X25519 + ML-KEM-768` + `AES-256-GCM` sealed
  envelopes (`DD-023`).
- **Security Audit Pass 2 & Protected State Floor (`T-HRD-42` … `T-HRD-55`, done 2026-12-06).**
  Closed all 13 deferred surfaces of the 2026-11-30 security audit across High, Medium, and Low
  phases (runtime socket/token exclusion, `.git/*` control-file destructive floor, sanitized git
  worktree operations, hosted ACP non-worktree isolation, Windows IPC, `internal/integrations`,
  and provider hardening), plus a widened write-protection floor covering `umbral.db`, runtime
  sockets/tokens, `$HOME/.ssh`, and `$HOME/.gnupg` (`DD-024`, `DD-025`).
- **UX, Token Usage, Themes & i18n (`T-UX-01` … `T-UX-05`, done 2026-12-06).** `usage.summary`
  aggregation (`umb usage`, TUI `alt+u`, Desktop **Usage** tab), dark/light/colorblind themes,
  and full English/Spanish (`en`/`es`) localization (`DD-026`).
- **Git Config Versioning & On-Demand OS Sandbox (`T-CFG-01`…`03`, `T-SBX-01`…`03`, done 2026-12-06).**
  Local Git-backed configuration snapshots, diff, and rollback (`config.version.*`) plus opt-in
  on-demand OS sandbox confinement for interactive sessions and commands (`DD-027`).
- **Multi-Root Workspaces & Multimodal Context (`T-MW-01` … `T-MW-09`, done 2026-12-06).**
  SQLite migration `0017` (`workspace_context`), persistent attached folders with explicit
  per-folder write approval, attached files, and multimodal image context across daemon, `umb`,
  TUI, and Fyne Desktop (`DD-028`).
- **Stage 4a–4d — About, Base Skills, Session Recording & Direct SSH Agent (`T-ABT`, `T-BSK`, `T-REC`, `T-SSH`, done 2026-12-07).**
  - *4a About & Metadata:* clickable logo About modal in Fyne Desktop, TUI overlay, and `umb about` (`system.about`, `DD-029`).
  - *4b Embedded Base Skills:* 5 built-in Umbral operational skills embedded in the binary (`assets/skills/`, `DD-030`).
  - *4c Synchronized Session Recording:* SQLite migration `0018_recordings.sql`, synchronized PTY + agent turn recording, replay, and export across daemon, CLI, TUI, and Desktop (`DD-031`).
  - *4d Execution Target Selector & Direct SSH PTY / Remote Agent:* SQLite migration `0019_ssh_targets.sql`, `This Computer` / `SSH Host >` target selector in Desktop & TUI (`alt+h`), `umb ssh`, direct SSH PTY (`SSHPTY`), and remote agent `TargetExecutor` over SSH `exec` + pure-Go `sftp` with strict `known_hosts` SHA-256 TOFU / MITM rejection, `Tainted: true`, `egress_log`, and `full-auto` refusal (`DD-032`).
- **Umbral Code, Proactive Compaction, Terminal Protocols & Activity Mode (`DD-034`–`DD-037`, done 2026-12-10…11).**
  Rebranded the TUI binary to **`umbral-code`** (`DD-034`); added proactive context compaction &
  on-demand `/compact` (`thread.compact`), extendable thread token budgets, persistent chat drafts,
  inline hunk approvals without a redundant Approvals tab, native `OSC 7501` status & `OSC 9;4`
  progress reporting, Command Palettes, scrollback search, and safe close (`DD-035`); Activity Mode
  with live TCP port discovery, SSH port forwarding (`umb forward`, `ssh.forward.*`), Drag & Drop,
  and Inspector (`DD-036`); and the visual `/context` token-usage inspector (`thread.context`, `DD-037`).
- **Declarative Multi-Agents, Subagent Worktrees & SHA-256 Lifecycle Hooks (`T-AGH-01`…`14`, done 2026-12-11).**
  SQLite migration `0020_agents_and_hooks.sql`, `internal/agentdefs` & `internal/hooks`, embedded
  base agent profiles + `.umbral/agents/*.md` with heterogeneous per-agent provider/model/fallback/ACP
  routing and `isolation: worktree` (`.worktreeinclude`), `.umbral/hooks.toml` across 13 lifecycle
  events with mandatory SHA-256 trust pinning and dry-run testing strictly subordinate to
  `security.Decide()`, JSON-RPC API v1.80 (`agent.profile.*`, `hook.*`), CLI, Umbral Code, and
  Desktop UIs (`DD-038`, `DD-039`).
- **Local Hybrid Semantic Code Index (`T-IDX-01`…`09`, done 2026-12-12).**
  100% pure-Go `internal/semindex` with SQLite migration `0021_semantic_index.sql`, AST/structural
  chunking, `.gitignore` + secret redaction, local-first `[classes] embed` (`llmgw.Router.Embed`) +
  SQLite FTS5 & cosine RRF with lexical offline fallback, confined `semantic_search` tool, JSON-RPC
  API v1.81 (`index.*`), `umb index`, and `/index` UIs (`DD-040`).
- **Full-Schema Settings UI & 5-Step Onboarding Wizard (`T-CFG-04`…`12`, done 2026-12-12; OAuth PKCE 2026-12-24).**
  Lossless comment-preserving `SaveSettingsPatch` & schema-validated secret-rejecting `SaveModelsPatch`,
  JSON-RPC API v1.82 (`config.settings.*`, `config.onboarding.complete`), OS Keyring-only API keys,
  OpenRouter & Google OAuth 2.0 PKCE in Onboarding/Providers, local Ollama probe, auto-snapshots,
  live vs. restart badges, and full `/onboarding` + `/settings` flows in Desktop, Umbral Code, and
  `umb config` (`DD-041`).
- **Desktop Multi-Tabs, H/V Splits, 1:N Thread Bindings & Live Agent Terminal (`T-MTB-01`…`10`, done 2026-12-13).**
  SQLite migration `0022_thread_panes.sql`, JSON-RPC API v1.83 (`pane.resize`, `thread.panes.*`,
  `thread.delete`, `pinned`), horizontal terminal tab bar (`Ctrl+Shift+T/W`, `Alt+1..9`), compact
  Workspaces rail, persisted H/V split dividers, 1:N thread↔terminal bindings with confined
  `read_pane`, non-interactive Live Agent Terminal split (`Take Over`/`Hand Back`), chronological
  + Pinned thread grouping with `⋮` actions, dynamic auto-titles, follow-up queue/steer, and
  collapsible Plan strip (`DD-042`).
- **Rich Chat Media, Cross-OS Voice Notes & Downloadable Thread Artifacts (`T-RCM-01`…`10`, PRs #202–#204 & #212, done 2026-12-13…24).**
  Markdown chat rendering (raw Markdown preserved on `Copy`), inline chat image thumbnails (`96×72`)
  + modal lightbox + clipboard paste, magic-byte-validated `audio` & `video` attachments forwarded
  as `MediaPart` → `fantasy.FilePart`, zero-CGo cross-OS vector microphone recording + playable
  waveform chat audio bubble (`afplay`/`aplay`/`paplay`/`ffplay` + `ffmpeg`), video poster cards,
  SQLite migration `0023_thread_artifacts.sql`, confined `publish_artifact` tool, JSON-RPC API v1.84
  (`thread.artifacts.list`, `thread.artifact_created`), Desktop inline artifact cards + `Artifacts (N)`
  tray, and `umb thread artifacts` CLI parity (`DD-043`).
- **macOS Liquid Glass `Assets.car` & Apple Silicon Hardware QA (`T-PKG-05`, PR #210, closed 2026-12-20…24).**
  Assembled `assets/branding/umbral-icons/macos/appicon.icon` in Apple Icon Composer and compiled
  `Assets.car` (`xcrun actool`, `CFBundleIconName = appicon`, byte-identical `umbral.icns` fallback
  for macOS ≤ 15), verified by `TestMacOSBundleIncludesAssetsCarAndIconName_REQ_PKG_007`,
  `packaging/macos/check_dmg.sh`, 8/8 mutants in `check_selftest.sh`, and live Apple Silicon QA
  covering Dock/Spotlight rendering, Keychain, Seatbelt, `launchd`, and voice notes ([docs/qa/f2-desktop-macos.md](docs/qa/f2-desktop-macos.md)).
- **Unified Modes, Provider Role Routing, Auto-Continue & Per-Project Models (`DD-044`–`DD-047`, done 2026-12-27…29).**
  Full-screen `SHELL`/`AGENT`/`SETUP` unified TUI modes with launch CWD inheritance and native
  zero-dependency ANSI Markdown rendering (aligned Unicode GFM tables, fenced code blocks,
  headings, inline formatting); per-provider `plan`/`code`/`fast` role routing with `.md` profile
  materialization; autonomous context continuation (`auto_continue = true`, `6` hops) with
  structured handoff checkpoints; per-project `<repo>/.umbral/models(.local).toml` routing
  overrides (`config.project.*`, `/project`, `umb config project`) refusing credential keys;
  multimodal MCP `ImageContent` screenshot propagation + built-in `@web-qa` Playwright subagent;
  and 7/7-day daily-driver soak verified across Google Gemini, OpenRouter, and 100% local Ollama
  (`T-REL-01`, [docs/qa/rel-01-tui-week.md](docs/qa/rel-01-tui-week.md)).
- **Gates, not prose.** Three of the four performance NFRs fail CI on a regression, and CI runs
  25 checks across 6 native OS×Arch runners (`ubuntu-latest`, `ubuntu-24.04-arm`, `macos-latest`,
  `macos-15-intel`, `windows-latest`, `windows-11-arm`).

**Release 0.1.0 status:** **337 of 337 tracked tasks (100%) are closed** (0 open tasks, 0 open
deltas; `T-REL-01` 7/7 soak PASS on 2026-12-29). Pushing tag `v0.1.0` builds, verifies, and
Sigstore-attests all 22 release packages via `.github/workflows/release.yml`.

## What Umbral is

- **A modern terminal:**
  - VT emulation with libghostty;
  - durable sessions that survive closing the UI;
  - **blocks** per command (output, exit code, cwd, duration) with search.
- **An agent that asks first:**
  - reads blocks, files, git and project rules (`AGENTS.md`, `CLAUDE.md`…);
  - proposes and applies changes with explicit approval, in `ask` / `normal` / `auto-edit` modes;
  - is extended with MCP servers (`umb mcp`) and **skills** (`umb skill`): local `SKILL.md` bundles
    whose descriptions it always sees and whose bodies it loads only when a task needs them, as
    untrusted content that can never widen a permission.
- **Truly local-first:**
  - works offline with Ollama, llama.cpp or LM Studio;
  - whatever leaves the machine is redacted and logged.
- **Structure that scripts can drive:**
  - workspaces, tabs and panes owned by the daemon, with portable layouts;
  - one glance tells you which project is blocked, working or ready to review;
  - waits (`thread.wait`, `send --wait`) so another agent or a shell script can drive a thread.
- **Open protocols:** MCP for tools, ACP for external agents (Claude Code, Codex, Gemini CLI, Grok, OpenCode…), OAuth 2.0 (PKCE & Device Code), OpenTelemetry traces, and native provider protocols (Anthropic, OpenAI, Google Gemini, xAI, Ollama).

![Umbral architecture, components, harness, evals and platform](docs/diagrams/umbral-architecture.png)

<sub>Editable source: [`docs/diagrams/umbral-architecture.excalidraw`](docs/diagrams/umbral-architecture.excalidraw) (v3.1 — open at excalidraw.com).</sub>

![Umbral Agent Harness, Four-Loop Stack and Agent Evals](docs/diagrams/umbral-agent-harness-loops.png)

<sub>Editable source: [`docs/diagrams/umbral-agent-harness-loops.excalidraw`](docs/diagrams/umbral-agent-harness-loops.excalidraw) (v2.0 — open at excalidraw.com).</sub>

```mermaid
flowchart LR
  subgraph Clients
    TUI["umbral-code (Umbral Code · Bubble Tea v2)"]
    CLI["umb CLI (mcp/acp serve)"]
    GUI["umbral-desktop (Fyne v2)"]
    IDE["Zed / JetBrains / Neovim"]
  end
  subgraph D["umbrald"]
    API["api JSON-RPC"]
    BUS(("bus"))
    WSP["workspaces + worktrees"]
    SES["sessions: PTY + VT + blocks"]
    AGT["agents + harness (Loop 1/2)"]
    TRG["waits + triggers (Loop 3) + bg jobs"]
    CTX["context + offload + skills"]
    TOOLS["tools + plugins + wazero WASM"]
    MCPC["mcp + acp + relay + servers"]
    GW["llmgw (10 providers + OAuth)"]
    SEC["security + OS sandbox"]
    TRC["traces + evals (Loop 4)"]
    STORE[("store: SQLite WAL + FTS5")]
  end
  LOC["Ollama / llama.cpp / LM Studio / yzma"]
  REM["Anthropic / OpenAI / Gemini / xAI / OpenRouter"]
  EXT["MCP servers / ACP agents / WASM"]
  SKL["skill bundles (SKILL.md)"]
  TUI --> API
  CLI --> API
  GUI --> API
  IDE --> CLI
  API --> BUS
  BUS --> WSP
  BUS --> SES
  BUS --> AGT
  BUS --> TRG
  WSP --> SES
  TRG --> AGT
  AGT --> CTX
  AGT --> TOOLS
  AGT --> SEC
  AGT --> GW
  AGT --> TRC
  TOOLS --> MCPC
  MCPC --> EXT
  CTX --> SKL
  GW --> LOC
  GW --> REM
  SES --> STORE
  WSP --> STORE
  AGT --> STORE
  TRG --> STORE
  TRC --> STORE
```

## Roadmap

| Phase | Content | Status |
|---|---|---|
| F0 Core | daemon, PTY, libghostty, blocks, search, workspaces and layouts, restore, snapshot, TUI, `umb` for blocks and the workspace tree | ✅ closed 2026-09-26 |
| F1 Agentic (MVP) | handshake deadline and frame limit (`umb limits`), permissioned agent, model gateway, MCP (`umb mcp`), skills (`umb skill`), redaction, waits, integrations, notifications, OTel | ✅ closed 2026-10-22 |
| F2a Orchestration | worktrees, parallel threads, `full-auto`, ACP-hosted agents, policy router | ✅ closed 2026-10-24 |
| F2b Full Terminal Use | `terminal_interact`, embedded llama.cpp provider, Active AI | ✅ closed 2026-12-08 (4/4 tasks; local `vim` model baseline noted) |
| F2c Desktop | Pure-Go Fyne v2 client (`ADR-0003`), per-hunk review, file tree, MCP trust, Wayland QA walk (PASS 2026-12-05), macOS Liquid Glass `Assets.car` (`T-PKG-05`) & Apple Silicon QA (PASS 2026-12-24) | ✅ closed (12/12 tasks) |
| F2d Handoff and remote | live PTY handoff, remote daemons over ssh | ✅ closed 2026-12-08 (3/3 tasks) |
| F2e Windows | Windows 11 `amd64` + `arm64` (ConPTY, named pipe, Credential Manager, Inno Setup `.exe`) | ✅ closed 2026-12-08 (1/1 task, CI-verified on both arches) |
| F2f Plugins | declarative plugins, pane graphics | ✅ closed 2026-12-08 (2/2 tasks) |
| Hardening → release 0.1 | signed releases (`T-REL-03`), rule-signing key (`T-HRD-01`), F1 QA walk (`T-REL-02`), 7-day soak (`T-REL-01`), OS sandbox + Model Relay, multi-provider & OAuth 2.0, Audit Pass 1 & 2, 22 multi-arch packages, `DD-034`–`DD-047` | ✅ closed (337/337 tasks, 2026-12-29) |
| H3 Traces & `agentevals` (Loop 4) | local SQLite trace store, `trace.*`/`eval.*` RPCs, pure-Go `agentevals` matchers, state graders, opt-in LLM judge, Desktop tab & TUI `alt+t` | ✅ done (2026-12-04) |
| H1 Harness Core (Loop 1 & 2) | composable `internal/harness` middleware pipeline, doom-loop breaker, sliding-window repair, parallel `ReadOnly` fan-out, offload + cache-safe compaction, `BeforeStop` verification gate | ✅ done (2026-12-04) |
| H2 Planning, Subagents & Fork | `plan_update` checklists (`thread.plan.get`), scoped `delegate_subagent` (depth/policy/budget/taint), `thread.fork` (`umb thread fork --step N`), Fyne & TUI live plan strip | ✅ done (2026-12-05) |
| H4 Loop 3 Event Triggers | opt-in local triggers (failed blocks, cron, git/fs hooks) with rate limits, dedup, cost/step caps, offline & policy floor (`trigger.*`, `umb trigger`) | ✅ done (2026-12-05) |
| F3 Platform | background agents (`background_jobs` + git worktrees, `umb bg`), MCP & ACP Server (`umb mcp\|acp serve`, stdio + `127.0.0.1` HTTP), pure-Go `wazero` WASM plugins (`wasm_<plugin>_<tool>`) | ✅ done (11/11, 2026-12-05) |
| PQC & Audit Pass 2 | hybrid TLS (`X25519MLKEM768`), `Ed25519 + ML-DSA-65` signatures, `X25519 + ML-KEM-768` envelopes, protected state floor, all 13 deferred audit surfaces closed (`T-PQC-01..04`, `T-HRD-42..55`) | ✅ done (18/18, 2026-12-06) |
| UX, Config Git, Sandbox & Multi-Root | `usage.summary`, dark/light/colorblind themes, `en`/`es` i18n, Git config versioning, on-demand OS sandbox, multi-root workspaces & multimodal attachments (`T-UX`, `T-CFG`, `T-SBX`, `T-MW`) | ✅ done (20/20, 2026-12-06) |
| Stage 4a–4e (About, Skills, Recording, SSH & Multi-Arch) | About modal/CLI, 5 embedded base skills, synchronized PTY + agent session recording, `This Computer`/`SSH Host` selector with direct SSH PTY & SFTP/exec remote agent, 6-target / 22-package multi-arch CI & release | ✅ done (24/24, 2026-12-07) |
| Umbral Code, Terminal UX & `/context` (`DD-034`–`DD-037`) | `umbral-code` rebrand, proactive `/compact`, `OSC 7501`/`9;4`, Command Palettes, scrollback search, Activity Mode, TCP port discovery, `umb forward`, DnD & `/context` token inspector (`T-TUX-01..13`) | ✅ done (2026-12-10…11) |
| Multi-Agents, Hooks & Worktrees (`DD-038`, `DD-039`) | `.umbral/agents/*.md` heterogeneous multi-provider routing, subagent `isolation: worktree`, `.umbral/hooks.toml` across 13 events with SHA-256 trust pinning & dry-run (`T-AGH-01..14`, migration `0020`) | ✅ done (14/14, 2026-12-11) |
| Local Hybrid Semantic Index (`DD-040`) | pure-Go `internal/semindex`, AST chunking, local-first embeddings + FTS5 cosine RRF, confined `semantic_search` tool, `umb index` & `/index` UI (`T-IDX-01..09`, migration `0021`) | ✅ done (9/9, 2026-12-12) |
| Full Settings & Onboarding (`DD-041`) | lossless `config.toml`/`models.toml` patchers, OAuth 2.0 PKCE (OpenRouter/Google), OS Keyring-only keys, categorized `/settings` & 5-step `/onboarding` across Desktop, Code & CLI (`T-CFG-04..12`) | ✅ done (9/9, 2026-12-12…24) |
| Desktop Multi-Tabs, Splits & 1:N Bindings (`DD-042`) | horizontal terminal tab bar, compact Workspaces rail, H/V splits (`pane.resize`), 1:N `thread_panes` + `read_pane`, Live Agent Terminal split, chronological/Pinned threads & auto-titles (`T-MTB-01..10`, migration `0022`) | ✅ done (10/10, 2026-12-13) |
| Rich Chat Media, Voice Notes & Artifacts (`DD-043`) | Markdown chat rendering, inline image thumbnails + lightbox, audio/video `MediaPart`, cross-OS vector mic & playable waveform audio bubble, video posters, `publish_artifact` + `Artifacts (N)` tray & CLI (`T-RCM-01..10`, PR #212, migration `0023`) | ✅ done (10/10, 2026-12-13…24) |
| Unified Modes, Role Routing, Auto-Continue & Project Models (`DD-044`–`DD-047`) | full-screen `SHELL`/`AGENT`/`SETUP` TUI + ANSI Markdown rendering, per-provider role routing, autonomous `auto_continue` fork, `<repo>/.umbral/models(.local).toml`, MCP `ImageContent` + `@web-qa` profile, `T-REL-01` 7/7 soak PASS | ✅ done (2026-12-27…29) |

## Documentation

| Document | Purpose |
|---|---|
| [`docs/index.md`](docs/index.md) | full documentation home: user guides, CLI/daemon/config/protocol references, and architecture |
| [`docs/user/installation.md`](docs/user/installation.md) & [`quickstart.md`](docs/user/quickstart.md) | install Umbral (Linux, macOS, Windows, or from source) and step-by-step getting started guide |
| [`docs/user/tui-and-desktop.md`](docs/user/tui-and-desktop.md) | complete guide to **Umbral Code** (`umbral-code`) and **Umbral Desktop** (`umbral-desktop`) |
| [`docs/user/agents-and-subagents.md`](docs/user/agents-and-subagents.md) & [`hooks.md`](docs/user/hooks.md) | multi-provider agents & subagents (`.umbral/agents/*.md`), SHA-256 trust-pinned lifecycle hooks, and [starter examples](docs/examples/umbral-multi-agent/README.md) |
| [`docs/user/agent-and-worktrees.md`](docs/user/agent-and-worktrees.md) & [`extensions.md`](docs/user/extensions.md) | git worktrees (`.worktreeinclude`, hunk review), `/context`, MCP servers, `SKILL.md` skills, plugins, and SSH port forwarding |
| [`docs/reference/cli.md`](docs/reference/cli.md) & [`daemon.md`](docs/reference/daemon.md) | complete `umb` CLI, `umbrald` daemon, `umbral-code`, and `umbral-desktop` reference |
| [`docs/reference/configuration.md`](docs/reference/configuration.md) | `config.toml` and `models.toml` schema, defaults, and bounds |
| [`docs/reference/protocol.md`](docs/reference/protocol.md) | JSON-RPC 2.0 transport, handshake, error codes, notifications, and live schema |
| [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) | research (Warp, Wave, Crush, Zed/ACP) and conceptual architecture |
| [`docs/adr/`](docs/adr/) | architectural style (ADR-0001), orchestration surface (ADR-0002), and pure-Go Fyne v2 desktop (ADR-0003) |
| [`specs/constitution.md`](specs/constitution.md) | non-negotiable principles |
| [`specs/`](specs/README.md) | PRD, API, technical design, data model, plan, tasks and Analyze |
| [`changes/`](changes/) | change proposals (deltas): the folded ones under `_archive/`, the open ones beside it |
| [`docs/security/`](docs/security/audit-2026-11-30/README.md) | the 2026-11-30 security audit: its leads, what each test showed, and the fixes |
| [`docs/checkpoints/`](docs/checkpoints/) | verified state at each milestone, including the [F0](docs/checkpoints/2026-09-26-f0-closed.md), [F1](docs/checkpoints/2026-10-22-f1-closed.md), [F2a](docs/checkpoints/2026-10-24-f2a-closed.md), [F2b–F2f](docs/checkpoints/2026-12-08-f2-slices-closed.md), and [2026-12-24 pre-release](docs/checkpoints/2026-12-24-pre-release-status.md) checkpoints |
| [`docs/qa/`](docs/qa/) | live hardware QA walkthroughs: [F0 TUI](docs/qa/f0-tui.md), [F1 TUI](docs/qa/f1-tui.md), [F2 Desktop Linux](docs/qa/f2-desktop.md), [F2 Desktop macOS](docs/qa/f2-desktop-macos.md), and [`T-REL-01` 7-day soak](docs/qa/rel-01-tui-week.md) |
| [`docs/GETTING-STARTED.md`](docs/GETTING-STARTED.md) | how to start development with Claude Code |
| [`assets/branding/umbral-icons/`](assets/branding/umbral-icons/README.md) | icons for Linux, Windows and macOS |

## Development

The project follows **Spec-Driven Development** in *spec-anchored* mode:

1. `specs/` is the current truth.
2. Every task cites its requirements (`REQ-XXX-NNN`).
3. Every test cites the requirement it verifies.
4. Changes to specified behavior enter as a Delta in `changes/`.

Read [`CONTRIBUTING.md`](CONTRIBUTING.md) and [`AGENTS.md`](AGENTS.md) before opening a PR.

```bash
python3 tools/sdd_check.py     # REQ → task coverage and schema validation
node tools/mermaid_check.mjs   # validates Mermaid diagrams (run npm install --prefix tools first)
```

## Rule-signing key

Rule bundles that arrive over the network are verified against a public key built into the
binary (Constitution Art. 5, [`docs/runbooks/rule-signing.md`](docs/runbooks/rule-signing.md)).
The current key, `umbral-rules-2026a`, has the fingerprint:

```
SHA256:KDVQHGXp79RqucL/1XN2bweYM/CsTnGyLrzNYgDDH9c
```

## License

[Apache-2.0](LICENSE) © 2026 Ernesto Crespo
