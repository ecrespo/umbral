# PRD — Umbral Phase F3 Platform (Background Agents, MCP/ACP Server & WASM Plugins)

## Metadata

| Field | Value |
|---|---|
| **Document** | PRD — Phase F3 Platform |
| **Version** | `0.1` |
| **Status** | `APPROVED 2026-12-05` (SDD package `changes/2026-12-f3-platform/`) |
| **Author** | E. Crespo (assisted draft) |
| **Constitution** | `specs/constitution.md` (Articles 1–9) |
| **Prerequisites** | F0–F2 built, Hardening sandbox + Model Relay, Multi-Provider & OAuth 2.0, Loop Engineering H1–H4 |
| **Tasks** | `specs/tasks/umbral-f3-tasks.md` (`T-F3-01`…`T-F3-11`) |

---

## 1. Motivation & Architectural Decisions

With F0–F2 and Loop Engineering (H1–H4) complete, Umbral becomes a **programmable local-first agentic platform** across three capabilities approved on 2026-12-05:

1. **Background Agents (`F3a`):** Persistent SQLite job queue (`background_jobs`, migration `0016`) executing long-running autonomous tasks inside mandatory git worktrees (`REQ-WT-001`) with per-job step/cost/time budgets, pause/resume/cancel lifecycle controls, and a strict policy ceiling (`auto-edit` default; `full-auto` **only** when OS sandbox confinement is actively enforcing).
2. **MCP Server & ACP Server (`F3b`):** Expose Umbral itself to external agents and editors (Zed, Neovim, JetBrains, VS Code, Claude Desktop, scripts) via **stdio** (`umb mcp serve`, `umb acp serve` — zero open TCP ports by default) and opt-in **Streamable HTTP bound strictly to `127.0.0.1`** with constant-time bearer token authentication. Every read and mutating action routes through `umbrald`, redacts secrets, and enforces `security.Decide()` with visible approvals in Desktop and TUI.
3. **Pure-Go WASM Plugins (`F3c`):** Execute sandboxed WebAssembly plugin tools using pure-Go `github.com/tetratelabs/wazero` (zero cgo, cross-platform Linux/macOS/Windows, Art. 1/5) with memory/time limits, capability-based WASI confinement, SHA-256 digest pinning, and upward taint propagation (`REQ-SEC-006`).

---

## 2. Requirements (EARS)

### 2.1 Slice F3a — Background Agents

- **REQ-BKG-001** · MUST · ubiquitous — THE SYSTEM SHALL persist background agent jobs in SQLite WAL (`background_jobs`, migration `0016`) surviving daemon restarts, SHALL require git worktree isolation for every background job (refusing non-git directories cleanly rather than mutating the main working copy), and SHALL enforce per-job step, token, cost (`max_cost_micro_usd`), and wall-clock timeout budgets.
- **REQ-BKG-002** · MUST · event — WHEN the user submits, inspects, pauses, resumes, or cancels background jobs via `userOnly` `background.*` RPCs (`background.submit|list|get|pause|resume|cancel`), `umb bg`, or Desktop/TUI status views, THE SYSTEM SHALL persist every state transition (`queued` → `running` → `paused` | `completed` | `failed` | `cancelled`), SHALL recover interrupted jobs on daemon restart without silently re-executing unapproved mutations, and SHALL link each job to its thread and worktree IDs.
- **REQ-BKG-003** · MUST · ubiquitous — THE SYSTEM SHALL enforce a strict policy ceiling on every background job: maximum mode `auto-edit` by default, permitting `full-auto` strictly when kernel sandbox confinement (`Landlock`/`seccomp`/`sandbox-exec`) is actively enforcing, and SHALL route every destructive, network, or tainted action through `security.Decide()` with visible user approvals (Art. 5).

### 2.2 Slice F3b — MCP Server & ACP Server

- **REQ-MCPS-001** · MUST · event — WHEN the user launches Umbral's MCP server via `umb mcp serve` (stdio by default, zero open TCP ports) or with opt-in `--http 127.0.0.1:<port>` requiring a cryptographically random bearer token validated in constant time, THE SYSTEM SHALL speak JSON-RPC 2.0 Model Context Protocol (`initialize`, `tools/list`, `tools/call`, `resources/list`, `resources/read`) and SHALL refuse non-loopback bind addresses (Art. 4, Art. 5).
- **REQ-MCPS-002** · MUST · ubiquitous — THE SYSTEM SHALL expose Umbral's read surfaces (`sessions`, `blocks`, `search`, `workspaces`, `panes`, `threads`, `worktrees`, `diff`, `traces`, `evals`) and policy-mediated mutating tools (`thread_create`, `thread_send`, `thread_wait`, `background_submit`, `pane_split`) through the MCP server, routing every mutation through `umbrald` and `security.Decide()` with approvals visible in Desktop/TUI.
- **REQ-MCPS-003** · MUST · ubiquitous — THE SYSTEM SHALL redact secrets on every MCP server tool response and resource payload (`REQ-SEC-004`) and SHALL never allow an external MCP client to bypass `userOnly` restrictions, `router.offline = true`, or OS sandbox confinement (Art. 5).
- **REQ-ACPS-001** · MUST · event — WHEN an external editor or IDE connects to Umbral's ACP server via `umb acp serve` (stdio by default) or opt-in loopback Streamable HTTP (`127.0.0.1` + bearer token), THE SYSTEM SHALL serve ACP session lifecycle and prompt execution (`initialize`, `session/new`, `session/prompt`, `session/cancel`) backed by Umbral's own agent runtime and stream deltas, tool-call updates, and structured plan checklists.
- **REQ-ACPS-002** · MUST · ubiquitous — THE SYSTEM SHALL mediate every tool execution triggered through the ACP server via `security.Decide()`, worktree isolation, and local trace persistence (`internal/traces`), and SHALL prevent external ACP clients from escalating permission modes or bypassing destructive-command approvals (Art. 5).

### 2.3 Slice F3c — Pure-Go WASM Plugins

- **REQ-WSM-001** · MUST · ubiquitous — THE SYSTEM SHALL execute WebAssembly plugin modules using pure-Go `wazero` (`internal/wasm`, zero cgo, Linux/macOS/Windows, Art. 1) enforcing configurable memory page caps, wall-clock execution timeouts, and context cancellation so a misbehaving or infinite-loop WASM module cannot exhaust daemon CPU or RAM.
- **REQ-WSM-002** · MUST · ubiquitous — THE SYSTEM SHALL confine every WASM module under capability-based WASI isolation (no raw network sockets, no access to Umbral's config/data/runtime directories or secrets, and filesystem access restricted strictly to explicitly granted directories) and SHALL verify the module's SHA-256 digest against its pinned manifest before compilation or invocation (Art. 5).
- **REQ-WSM-003** · MUST · event — WHEN a trusted plugin declares WASM tools, THE SYSTEM SHALL register them in `internal/tools` under `wasm_<plugin>_<tool>` with declared risk classification (`ReadOnly` default, `WriteFS` only when explicitly granted and mediated by `security.Decide()`), and SHALL mark every WASM tool output as untrusted (`tainted = true`, `REQ-SEC-006`).

---

## 3. Constitution Check

- **Art. 1 (Code quality):** Pure-Go `wazero` (zero cgo), zero mandatory cloud, `gofumpt`, `golangci-lint`, `gosec`, `gitleaks`.
- **Art. 2 (Traceable tests):** All 11 MUST requirements map 1:1 to TDD-first `-race` tests in `specs/tasks/umbral-f3-tasks.md`.
- **Art. 3 (Hexagonal boundaries):** `internal/background`, `internal/mcpserver`, `internal/acpserver`, and `internal/wasm` maintain strict `domain` / `ports` / `adapters` separation enforced by `.go-arch-lint.yml`.
- **Art. 4 (Local-first & privacy):** Stdio by default (zero open ports); opt-in HTTP strictly on `127.0.0.1` with bearer auth; offline-safe local queue and WASM execution.
- **Art. 5 (Safety & secrets):** Mandatory worktree isolation and sandbox-gated `full-auto` for background jobs; `security.Decide()` mediation + redaction on MCP/ACP servers; SHA-256 pinned, memory/time-bounded, WASI-confined WASM plugins with mandatory taint propagation.
- **Art. 6 (Data integrity):** Forward-only migration `0016_background_jobs.sql`, prefixed ULIDs (`bgj_`), epoch ms timestamps, micro-USD costs.
