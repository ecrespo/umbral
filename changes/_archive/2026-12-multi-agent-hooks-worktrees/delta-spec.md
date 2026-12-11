# Delta Spec `2026-12-multi-agent-hooks-worktrees`

> **Status:** `APPROVED` (Tech Lead approved 2026-12-11; implementing Phases 1–5)
> **Date:** 2026-12-11
> **Design Decisions:** `DD-038` (Declarative Multi-Agent Profiles & Heterogeneous Provider/Model Routing), `DD-039` (Declarative Lifecycle Hooks with SHA-256 Trust Pinning & Subagent Worktree Isolation)
> **Target API Version:** `v1.80` (strictly additive within `protocol_version = 1`)
> **Target Migration:** `0020_agents_and_hooks.sql` (forward-only, Art. 6)
> **Scope:** `umbrald`, `umb`, **Umbral Code** (`umbral-code`), **Umbral Desktop** (`umbral-desktop`)

---

## 1. Repository Audit & Gap Analysis

An audit of `umbral` (`develop` @ `238f5df`) against the **AGENTS.md** open standard (Linux Foundation / AAIF) and modern agentic coding ecosystems (**Claude Code**, **Gemini CLI**, **OpenCode**) found the following baseline and gaps:

| Dimension | Already Implemented in Umbral | Gaps Addressed by This Delta |
|---|---|---|
| **`AGENTS.md` Context Hierarchy** | `internal/context/domain/rules.go` (`REQ-CTX-001`) loads `AGENTS.md`, `CLAUDE.md`, `WARP.md`, `CRUSH.md` (+ `.local.md`) nearest-first from repo root to thread `cwd`. | Missing `GEMINI.md` / `GEMINI.local.md` in fallback precedence, missing user-global `$XDG_CONFIG_HOME/umbral/AGENTS.md` fallback, and missing `.worktreeinclude` safe file materialization. |
| **Multi-Agent & Subagent Profiles** | `internal/agents/subagent.go` (`REQ-HRN-007`) provides `delegate_subagent` with depth cap (`DefaultMaxSubagentDepth = 2`), narrow-only permission mode, sub-budget deduction, trace spans, and upward taint propagation. `internal/acp/` hosts external ACP agents (`claude-code`, `codex`, `gemini-cli`, `grok`, `opencode`). | `delegate_subagent` spawns only anonymous ad-hoc child threads. No declarative `.umbral/agents/*.md` profiles, no `mode: primary \| subagent \| orchestrator \| all`, no per-agent system prompt / tool allow-deny / skill / MCP scoping, no `@agent:<name>` or `/agent <name>`, and no CRUD (`list/create/edit/enable/disable/delete/import`). |
| **Heterogeneous Provider & Model Routing** | `internal/llmgw` supports Anthropic, OpenAI, Google Gemini, xAI, OpenRouter, Ollama, llama.cpp, LM Studio, and embedded `yzma` with OAuth, `router.offline`, cost tracking, and `egress_log`. | `internal/agents/subagent.go:90-91` **hardcodes** `Model: parent.Model` and `ModelClass: parent.ModelClass`. Orchestrators, primary agents, subagents, and prompt hooks cannot independently pick different providers/models, ordered cross-provider fallback chains, `local_only` constraints, or ACP runtimes. |
| **Worktree Isolation for Subagents** | `internal/worktrees` (`REQ-WT-001..008`) and `internal/background` (`REQ-BKG-001..003`) support top-level thread and background-job worktrees, hunk review, merge/discard, and `.git` hooks/fsmonitor landing warnings (`T-HRD-41`). | `delegate_subagent` hardcodes `Cwd: parent.Cwd` and has **no `isolation: worktree`** mode, no parallel multi-worktree subagent fan-out, no `.worktreeinclude`, and no `WorktreeCreate` / `WorktreeRemove` hook lifecycle. |
| **Declarative Lifecycle Hooks** | `internal/harness` (`DD-018`) defines internal Go `Middleware` (`BeforeTurn`, `BeforeModel`, `AfterModel`, `BeforeTool`, `AfterTool`, `BeforeStop`, `OnError`) preserving immutable `PolicyDecision`. `internal/triggers` handles Loop 3 cron/fs triggers; `internal/wasm` runs `wazero` plugins. | Zero user-configurable declarative hooks (`.umbral/hooks.toml`, `$XDG_CONFIG_HOME/umbral/hooks.toml`), zero JSON `stdin`/`stdout` + exit-code `0`/`2` contract, zero `command`/`prompt`/`wasm` hook handlers, zero SHA-256 trust pinning for project hooks, and zero `/hooks` CRUD or dry-run testing. |
| **Management Surface (CRUD)** | Full CRUD exists for skills, MCP servers, providers, worktrees, recordings, and SSH hosts. | No `agent.profile.*` or `hook.*` RPCs, no `umb agent` / `umb hook` CLI, no `/agents` or `/hooks` overlays in `umbral-code`, and no `Agents` / `Hooks` views in `umbral-desktop`. |

---

## 2. Industry Standards Alignment Matrix

| Feature | AGENTS.md (AAIF) | Claude Code | Gemini CLI | OpenCode | **Umbral Target (`DD-038` / `DD-039`)** |
|---|---|---|---|---|---|
| **Project Instructions** | `AGENTS.md` (nested nearest-first) | `CLAUDE.md` (+ `.local.md`) | `GEMINI.md` / `AGENTS.md` | `AGENTS.md` | Nearest-first `AGENTS` → `CLAUDE` → `GEMINI` → `WARP` → `CRUSH` (+ `.local.md`) + global `$XDG_CONFIG_HOME/umbral/AGENTS.md` (`REQ-CTX-009`) |
| **Agent / Subagent Files** | Companion dirs | `.claude/agents/*.md`, `~/.claude/agents/*.md` | `.gemini/agents/*.md`, `~/.gemini/agents/*.md` | `.opencode/agents/*.md`, `opencode.json` | `.umbral/agents/*.md`, `$XDG_CONFIG_HOME/umbral/agents/*.md` + SQLite index + read-only import from `.claude`/`.gemini`/`.opencode` (`REQ-AGP-001`, `REQ-AGP-003`) |
| **Agent Roles / Modes** | — | Subagents + main | Custom expert subagents | `primary \| subagent \| all` (`Tab` switch, `@name`) | `primary \| subagent \| orchestrator \| all` (`/agent <name>`, `@agent:<name>`, `Tab` cycle, `delegate_subagent`) (`REQ-AGP-001`, `REQ-AGP-004`) |
| **Heterogeneous Provider / Model** | — | `model: sonnet\|opus\|haiku\|inherit` | Model overrides in settings | `model: provider/model` per agent | **Full multi-provider per agent/subagent/orchestrator/hook**: `provider/model`, `model_class`, `fallback_models[]`, `local_only`, `reasoning_effort`, or `runtime: acp` (`REQ-AGP-002`) |
| **Worktree Isolation** | — | `isolation: worktree`, `.worktreeinclude`, `WorktreeCreate` | — | Session/worktree plugins | Native `isolation: inherit \| worktree` per subagent via `internal/worktrees`, safe `.worktreeinclude`, `WorktreeCreate`/`WorktreeRemove` hooks (`REQ-WT-009`, `REQ-WT-010`) |
| **Lifecycle Hooks** | — | `settings.json`: `PreToolUse`, `PostToolUse`, `Stop`, `SubagentStart`, `WorktreeCreate`, exit `0`/`2` | `settings.json`: `BeforeTool`, `AfterTool`, `BeforeAgent`, `AfterAgent`, `/hooks`, exit `0`/`2` | `opencode.json` hooks & plugins | `.umbral/hooks.toml` + global `hooks.toml` + per-agent hooks; JSON `stdin`/`stdout` + exit `0`/`2`; `command` / `prompt` / `wasm`; **SHA-256 trust pinning** for repo hooks (`REQ-HOK-001..006`) |

---

## 3. Architectural Decisions

### DD-038 · Declarative Multi-Agent Profiles & Heterogeneous Provider/Model Routing
- **Decision:** Add hexagonal module `internal/agentdefs/{domain,ports,adapters/{filestore,sqlstore,importer}}` + `internal/agentdefs/service.go` (registered in `.go-arch-lint.yml`, Art. 3) backed by migration `0020_agents_and_hooks.sql` (`agent_profiles`, prefix `agp_`). Canonical agent profiles are stored as Markdown files with YAML frontmatter in `.umbral/agents/<name>.md` (project scope) and `$XDG_CONFIG_HOME/umbral/agents/<name>.md` (user scope), mirrored/indexed in SQLite for fast RPC listing and enabled-state tracking, with embedded built-in profiles (`orchestrator`, `coder`, `explorer`, `reviewer`, `security-auditor`) shipped compile-time via `assets/agents` (mirroring `assets/skills` / `DD-030`). Every profile independently declares its model routing (`model`, `model_class`, `fallback_models`, `local_only`, `reasoning_effort`, `runtime: native | acp`, `acp_agent`), tool allow/deny lists, permission ceiling, `isolation: inherit | worktree`, skills, MCP servers, and optional scoped hooks. `internal/agents` consumes `agentdefs/ports.Registry` to resolve primary threads and `delegate_subagent` calls across different providers and models while enforcing narrow-only permission ceilings (Art. 5), budget deduction, `router.offline` / `egress_log` (Art. 4), and per-provider cost attribution.
- **Rationale:** Decouples agent roles from a single model/provider so an orchestrator (e.g., Anthropic/Gemini `plan`) can delegate codebase exploration to a fast/local model (Ollama/Flash-Lite), TDD implementation in an isolated worktree to a coding specialist (Sonnet/Codex), and security review to a second-opinion provider, without breaking existing single-thread behavior.
- **Consequence:** Adds `internal/agentdefs` component rules in `.go-arch-lint.yml`, additive columns on `threads` (`agent_profile`, `isolation`) in migration `0020`, and `agent.profile.*` RPCs in API v1.80.

### DD-039 · Declarative Lifecycle Hooks with SHA-256 Trust Pinning & Subagent Worktree Isolation
- **Decision:** Add hexagonal module `internal/hooks/{domain,ports,adapters/{tomlconfig,sqlstore,runner}}` + `internal/hooks/service.go` (registered in `.go-arch-lint.yml`) backed by `hooks` and `hook_trust` tables in migration `0020_agents_and_hooks.sql` (prefix `hok_`), wired into `internal/harness` as a composable `HookMiddleware` and into `internal/worktrees` / `internal/agents` for session, compaction, subagent, and worktree lifecycle events. Project-scoped hooks (`.umbral/hooks.toml` or imported from `.claude/settings.json` / `.gemini/settings.json`) are **strictly held (`trust = untrusted`)** until the user explicitly pins their canonical SHA-256 digest via `hook.trust` (`userOnly`, mirroring MCP trust pinning `REQ-SEC-006`). Any change to a hook's command, script contents, matcher, or timeout invalidates the digest and re-holds it. Hooks execute strictly **subordinate** to `security.Decide()` (`PolicyDecision` remains immutable; hooks may block or tighten, never widen or bypass Art. 5 floors). Extend `delegate_subagent` with `isolation: "worktree"` (via `internal/worktrees`) and add safe `.worktreeinclude` materialization inside `internal/worktrees`.
- **Rationale:** Delivers deterministic Claude/Gemini-style guardrails, auto-formatters, worktree setup, and completion verifiers without turning untrusted cloned repositories into remote-code-execution vectors.
- **Consequence:** Zero silent hook execution on `git clone`; full OTel span observability (`hook.<event>`, Art. 7), secret redaction on all hook I/O, and `hook.*` RPCs in API v1.80.

### Architecture & Execution Flow Diagrams

```mermaid
flowchart LR
    subgraph Clients["Thin Clients"]
        TUI["Umbral Code (/agents, /hooks, @agent:)"]
        DSK["Umbral Desktop (Agents & Hooks views)"]
        CLI["umb agent / umb hook"]
    end

    subgraph Daemon["umbrald (API v1.80)"]
        API["internal/api (userOnly guards)"]
        AGP["internal/agentdefs (Registry & Profiles)"]
        HOK["internal/hooks (Trust-Pinned Engine)"]
        AGT["internal/agents (Orchestrator & Subagents)"]
        HRN["internal/harness (Pipeline + HookMiddleware)"]
        SEC["internal/security (Decide + Redactor)"]
        WT["internal/worktrees (.worktreeinclude)"]
        GW["internal/llmgw (Multi-Provider Router)"]
        ACP["internal/acp (Hosted Agents + Relay)"]
        WASM["internal/wasm (Wazero Plugins)"]
    end

    Clients --> API
    API --> AGP
    API --> HOK
    API --> AGT
    AGT --> AGP
    AGT --> HRN
    AGT --> WT
    AGT --> GW
    AGT --> ACP
    HRN --> HOK
    HOK --> SEC
    HOK --> GW
    HOK --> WASM
    WT --> HOK
```

```mermaid
sequenceDiagram
    participant U as User / Orchestrator
    participant A as internal/agents
    participant R as agentdefs.Registry
    participant W as internal/worktrees
    participant H as hooks.Engine
    participant S as security.Decide
    participant M as llmgw.Router

    U->>A: delegate_subagent(agent="go-tdd-worker", isolation="worktree")
    A->>R: Resolve("go-tdd-worker", parentCwd)
    R-->>A: Profile(model="anthropic/claude-sonnet-4-6", fallback=["openai/gpt-5.3-codex"], tools, isolation="worktree")
    A->>W: Create(childThreadID, repoRoot, base) + apply .worktreeinclude
    W->>H: Dispatch(WorktreeCreate, trust-pinned check)
    H-->>W: allow / context
    A->>H: Dispatch(SubagentStart)
    A->>M: Stream(child model/provider + fallback chain)
    M-->>A: ToolCall(edit_file / run_command)
    A->>S: Decide(action, narrowed child mode, worktree writeRoot)
    S-->>A: PolicyDecision (immutable floor)
    A->>H: Dispatch(PreToolUse, stdin JSON)
    H-->>A: exit 0 allow OR exit 2 block (cannot widen PolicyDecision)
    A->>H: Dispatch(PostToolUse, e.g. gofumpt / go test)
    A->>H: Dispatch(SubagentStop)
    A-->>U: SubagentResult(child_thread_id, worktree_id, branch, diff_stat, provider_usage, summary)
```

---

## 4. EARS Requirements (New / Modified)

### 4.1 `AGENTS.md` Standard Alignment (`CTX`)

- **REQ-CTX-009** · MUST · event — WHEN a turn's prompt is assembled (`REQ-CTX-001`), THE SYSTEM SHALL include `GEMINI.md` and `GEMINI.local.md` in the per-directory precedence chain (`AGENTS` → `CLAUDE` → `GEMINI` → `WARP` → `CRUSH`, each `.local.md` above its own file, nearest directory to `cwd` first) and SHALL append an optional user-global `$XDG_CONFIG_HOME/umbral/AGENTS.md` at lowest precedence when present, bounded by `REQ-CTX-005` and surfaced in `thread.context` (`REQ-CTX-008`).

### 4.2 Multi-Agent & Subagent Profiles with Heterogeneous Providers (`AGP`)

- **REQ-AGP-001** · MUST · event — WHEN the daemon discovers or loads agent profiles for a workspace or thread, THE SYSTEM SHALL parse Markdown files with YAML frontmatter from `.umbral/agents/<name>.md` (project scope) and `$XDG_CONFIG_HOME/umbral/agents/<name>.md` (user scope) using project > user > built-in precedence, supporting `name`, `description`, `mode` (`primary | subagent | orchestrator | all`), `runtime` (`native | acp`), `acp_agent`, `model`, `model_class`, `fallback_models`, `local_only`, `reasoning_effort`, `permission_mode`, `tools`, `disallowed_tools`, `skills`, `mcp_servers`, `isolation` (`inherit | worktree`), `max_steps`, `budget_tokens`, `hooks`, and the Markdown body as the agent's system prompt, AND SHALL support read-only import/conversion from `.claude/agents/*.md`, `.gemini/agents/*.md`, and `.opencode/agents/*.md` without mutating foreign files.
- **REQ-AGP-002** · MUST · event — WHEN an orchestrator, primary agent, or subagent starts a turn or delegates to a child profile, THE SYSTEM SHALL resolve that agent's own provider and model independently from its profile (or explicit per-delegation override): canonical `provider/model`, `model_class` (`fast | code | plan`), ordered cross-provider `fallback_models[]`, `local_only: true` (refusing any remote provider with `PROVIDER_UNAVAILABLE` per Art. 4), or `runtime: acp` (`acp_agent` behind Umbral's Model Relay & OS Sandbox), SHALL honor `router.offline` and record every outbound call in `egress_log`, and SHALL attribute token and micro-USD cost usage per resolved `provider/model` in `traces` and `usage_summary` while still deducting child spend from the parent thread budget.
- **REQ-AGP-003** · MUST · event — WHEN a client calls `agent.profile.list`, `agent.profile.get`, `agent.profile.create`, `agent.profile.update`, `agent.profile.delete`, `agent.profile.set_enabled`, or `agent.profile.import` (API §5.61), THE SYSTEM SHALL validate profile schemas (rejecting invalid names, path traversal, unknown modes, or `full-auto` without sandbox/worktree with `VALIDATION_ERROR`), SHALL persist metadata in SQLite (`agent_profiles`, prefix `agp_`, migration `0020`) synchronized atomically with the canonical Markdown file on disk, SHALL mark all mutating methods (`create`, `update`, `delete`, `set_enabled`, `import`) as `userOnly` (`PERMISSION_DENIED` to `agent-terminal` peers), and SHALL emit `agent.profile_changed` after persistence (DD-007).
- **REQ-AGP-004** · MUST · event — WHEN `delegate_subagent` (or `@agent:<name>`) invokes a named agent profile, THE SYSTEM SHALL apply the profile's system prompt, tool allowlist/denylist, skills, MCP filter, model/provider routing, step/budget caps, and `isolation` mode, SHALL enforce narrow-only permission ceilings so no subagent profile can escalate above its parent's mode or bypass `security.Decide()` / destructive / protected-write / `.git` control-file floors (Art. 5), SHALL support parallel bounded subagent fan-out within `[agents] max_concurrent_turns` and `MaxSubagentDepth`, and SHALL propagate child taint upward (`REQ-SEC-006`).
- **REQ-AGP-005** · MUST · ubiquitous — THE SYSTEM SHALL embed a curated set of read-only built-in agent profiles (`orchestrator`, `coder`, `explorer`, `reviewer`, `security-auditor`) compiled into `umbrald` (`assets/agents`, `origin = "builtin"`) that validate cleanly at startup, work out of the box without user configuration, and MAY be disabled, cloned, or overridden by user/project profiles of the same name without mutating embedded defaults.
- **REQ-AGP-006** · MUST · event — WHEN a thread has an assigned `agent_profile` or active/completed child subagents, `thread.get`, `thread.list`, `thread.context` (`REQ-CTX-008`), and trace details SHALL expose `agent_profile`, resolved `provider/model` per subagent, subagent token/cost attribution, and any child `worktree_id` so users can inspect multi-agent context and spend in one view.

### 4.3 Declarative Lifecycle Hooks (`HOK`)

- **REQ-HOK-001** · MUST · event — WHEN the daemon evaluates lifecycle hooks for a thread or workspace, THE SYSTEM SHALL load declarative hook definitions from `.umbral/hooks.toml` (project scope), `$XDG_CONFIG_HOME/umbral/hooks.toml` (user scope), and optional profile-scoped `hooks` entries (plus read-only import from `.claude/settings.json` and `.gemini/settings.json`), supporting lifecycle events `SessionStart`, `UserPromptSubmit`, `BeforeTurn`, `PreToolUse`, `PostToolUse`, `PostToolUseFailure`, `PreCompact`, `SubagentStart`, `SubagentStop`, `WorktreeCreate`, `WorktreeRemove`, `Stop`, and `Notification`, filtered by glob/regex `matcher` on tool name, agent profile name, or event subtype.
- **REQ-HOK-002** · MUST · event — WHEN a matched hook executes, THE SYSTEM SHALL deliver a versioned JSON payload on `stdin` (`schema_version`, `event`, `thread_id`, `agent_profile`, `model`, `cwd`, `worktree_path`, `tool`, `tool_input`, `tool_output`, `timestamp_ms`), SHALL parse structured JSON from `stdout` (`decision`: `allow | deny | block | ask`, `reason`, `system_message`, `updated_input`), and SHALL enforce deterministic exit-code semantics: exit `0` applies JSON output (default `allow`), exit `2` deterministically blocks/denies the action feeding sanitized `stderr` back as the rejection reason, and any other non-zero exit code is handled per the hook's `fail_mode` (`closed` or `open`).
- **REQ-HOK-003** · MUST · event — THE SYSTEM SHALL support three declarative hook handler types: `command` (bounded timeout, non-interactive argv/shell execution inside OS sandbox when enforcing, scrubbed env), `prompt` (LLM gate routed through `internal/llmgw` using the hook's own configurable `provider/model`, `model_class`, and `local_only` policy, honoring `router.offline` and `egress_log`), and `wasm` (invoking a registered `wazero` plugin from `internal/wasm`).
- **REQ-HOK-004** · MUST · unwanted — IF a hook originates from a project repository (`.umbral/hooks.toml`, project `.umbral/agents/*.md`, or imported external config) and its canonical SHA-256 digest (`sha256:` over event, matcher, type, command/prompt/plugin, timeout, and referenced local script bytes) has not been explicitly pinned via `hook.trust` (`userOnly`), THEN THE SYSTEM SHALL hold that hook in `untrusted` state, SHALL NOT execute it, and SHALL alert interactive clients; furthermore, hooks SHALL remain strictly subordinate to `security.Decide()` (`PolicyDecision` is immutable — a hook MAY tighten `allow → ask/deny` or block execution, and SHALL NEVER downgrade `deny`/`ask` to `allow` or bypass Art. 5 floors).
- **REQ-HOK-005** · MUST · event — WHEN a client calls `hook.list`, `hook.get`, `hook.create`, `hook.update`, `hook.delete`, `hook.set_enabled`, `hook.trust`, or `hook.test` (API §5.62), THE SYSTEM SHALL validate definitions and persist state/trust pins in SQLite (`hooks`, `hook_trust`, prefix `hok_`, migration `0020`), SHALL mark mutating/trust methods (`create`, `update`, `delete`, `set_enabled`, `trust`) as `userOnly`, SHALL support deterministic dry-run execution via `hook.test` with a synthetic event payload, and SHALL emit `hook.changed` and `hook.executed` notifications plus OTel spans (`hook.<event>`, Art. 7).
- **REQ-HOK-006** · MUST · ubiquitous — THE SYSTEM SHALL scrub all hook `stdin`, `stdout`, `stderr`, and `hook.executed` trace/notification payloads through `security.Redactor` (Art. 4, Art. 7), SHALL enforce per-hook execution timeouts (default 10 s, max 120 s) and output caps (64 KiB), and SHALL default `fail_mode` to `closed` for `PreToolUse`/`UserPromptSubmit` security gates and `open` for `PostToolUse`/`Notification` hooks unless explicitly overridden.

### 4.4 Subagent Worktrees & `.worktreeinclude` (`WT`)

- **REQ-WT-009** · MUST · event — WHEN a subagent profile declares `isolation: worktree` or `delegate_subagent` passes `isolation: "worktree"`, THE SYSTEM SHALL create an isolated git worktree for the child thread via `internal/worktrees` before the child turn runs, SHALL dispatch `WorktreeCreate` hooks (if trusted), SHALL run all child file/shell tools confined to that worktree, SHALL dispatch `WorktreeRemove` on discard/cleanup, and SHALL return `worktree_id`, `branch`, `changed_files`, and `diff_stat` in `SubagentResult` without auto-merging into the main working copy (landing stays `userOnly` via `worktree.merge`).
- **REQ-WT-010** · MUST · unwanted — WHEN a worktree is created in a repository containing `.worktreeinclude`, THE SYSTEM SHALL copy only listed regular files relative to the repository root into the new worktree, and IF any entry attempts path traversal (`..`), follows a symlink escaping the repository root, targets `.git` control files (`REQ-SEC-027`) or protected directories (`REQ-SEC-025`), or exceeds size limits (10 MiB per file / 50 MiB total), THEN THE SYSTEM SHALL skip that entry, record a warning, and never copy it.

### 4.5 CLI, Umbral Code & Umbral Desktop Surfaces (`CLI`, `TUI`, `DSK`)

- **REQ-CLI-012** · MUST · event — WHEN the user runs `umb agent list|show|create|update|enable|disable|rm|import` or `umb hook list|show|create|update|enable|disable|trust|test|rm`, THE SYSTEM SHALL invoke the corresponding `agent.profile.*` / `hook.*` RPCs, SHALL support `--json` and sanitized terminal output (`REQ-SEC-035`), and SHALL display the exact SHA-256 digest and script/command preview before confirming `umb hook trust`.
- **REQ-TUI-013** · MUST · event — WHEN the user opens `/agents` (`Alt+G` / Command Palette) or `/hooks` (Command Palette) in **Umbral Code** (`umbral-code`), THE SYSTEM SHALL provide interactive overlays to list, inspect, create (from templates or custom fields including provider/model/fallback/isolation), edit, enable/disable, delete, and import agents/subagents, and to list, inspect, SHA-256 trust-approve held repo hooks, enable/disable, dry-run test, create, and delete hooks; users SHALL also be able to switch active primary agent via `/agent <name>` (or `Tab` on empty prompt) and invoke subagents via `@agent:<name>`.
- **REQ-DSK-017** · MUST · event — WHEN the user opens the **Agents** or **Hooks** views in **Umbral Desktop** (`umbral-desktop`, via side panel / Command Palette / `/agents` / `/hooks`), THE SYSTEM SHALL render full CRUD management UIs with per-agent Provider, Model, Fallback Chain, `local_only`, Tools, and `isolation: worktree` selectors, SHA-256 trust approval cards for held project hooks, a dry-run hook tester, and direct jump links from subagent worktrees into the existing `Worktrees` diff/merge view.

---

## 5. Data Model Additions (`0020_agents_and_hooks.sql`)

Forward-only SQLite migration `0020_agents_and_hooks.sql` (strictly additive, Art. 6):

```sql
CREATE TABLE agent_profiles (
    id                TEXT PRIMARY KEY,          -- agp_<ULID>
    name              TEXT NOT NULL,
    scope             TEXT NOT NULL CHECK (scope IN ('builtin','user','project')),
    workspace_id      TEXT NOT NULL DEFAULT '',  -- non-empty for project scope
    repo_root         TEXT NOT NULL DEFAULT '',
    file_path         TEXT NOT NULL DEFAULT '',
    mode              TEXT NOT NULL CHECK (mode IN ('primary','subagent','orchestrator','all')),
    runtime           TEXT NOT NULL DEFAULT 'native' CHECK (runtime IN ('native','acp')),
    acp_agent         TEXT NOT NULL DEFAULT '',
    description       TEXT NOT NULL,
    model             TEXT NOT NULL DEFAULT '',
    model_class       TEXT NOT NULL DEFAULT '',
    fallback_json     TEXT NOT NULL DEFAULT '[]',
    local_only        INTEGER NOT NULL DEFAULT 0,
    reasoning_effort  TEXT NOT NULL DEFAULT '',
    permission_mode   TEXT NOT NULL DEFAULT '',
    isolation         TEXT NOT NULL DEFAULT 'inherit' CHECK (isolation IN ('inherit','worktree')),
    tools_json        TEXT NOT NULL DEFAULT '[]',
    disallowed_json   TEXT NOT NULL DEFAULT '[]',
    skills_json       TEXT NOT NULL DEFAULT '[]',
    mcp_servers_json  TEXT NOT NULL DEFAULT '[]',
    hooks_json        TEXT NOT NULL DEFAULT '[]',
    max_steps         INTEGER NOT NULL DEFAULT 0,
    budget_tokens     INTEGER NOT NULL DEFAULT 0,
    system_prompt     TEXT NOT NULL DEFAULT '',
    sha256            TEXT NOT NULL,
    enabled           INTEGER NOT NULL DEFAULT 1,
    created_at        INTEGER NOT NULL,
    updated_at        INTEGER NOT NULL,
    UNIQUE(scope, repo_root, name)
);

CREATE TABLE hooks (
    id                TEXT PRIMARY KEY,          -- hok_<ULID>
    name              TEXT NOT NULL,
    scope             TEXT NOT NULL CHECK (scope IN ('user','project','agent')),
    repo_root         TEXT NOT NULL DEFAULT '',
    agent_name        TEXT NOT NULL DEFAULT '',
    file_path         TEXT NOT NULL DEFAULT '',
    event             TEXT NOT NULL,
    matcher           TEXT NOT NULL DEFAULT '*',
    handler_type      TEXT NOT NULL CHECK (handler_type IN ('command','prompt','wasm')),
    command           TEXT NOT NULL DEFAULT '',
    prompt_template   TEXT NOT NULL DEFAULT '',
    model             TEXT NOT NULL DEFAULT '',
    model_class       TEXT NOT NULL DEFAULT 'fast',
    local_only        INTEGER NOT NULL DEFAULT 0,
    wasm_plugin       TEXT NOT NULL DEFAULT '',
    timeout_ms        INTEGER NOT NULL DEFAULT 10000,
    fail_mode         TEXT NOT NULL DEFAULT 'closed' CHECK (fail_mode IN ('open','closed')),
    sha256            TEXT NOT NULL,
    enabled           INTEGER NOT NULL DEFAULT 1,
    created_at        INTEGER NOT NULL,
    updated_at        INTEGER NOT NULL,
    UNIQUE(scope, repo_root, agent_name, name)
);

CREATE TABLE hook_trust (
    hook_id           TEXT PRIMARY KEY REFERENCES hooks(id) ON DELETE CASCADE,
    trusted_sha256    TEXT NOT NULL,
    trusted_at        INTEGER NOT NULL
);

ALTER TABLE threads ADD COLUMN agent_profile TEXT NOT NULL DEFAULT '';
ALTER TABLE threads ADD COLUMN isolation TEXT NOT NULL DEFAULT 'inherit';
```

---

## 6. JSON-RPC API v1.80 Additions (Additive within `protocol_version = 1`)

### §5.61 `agent.profile.*` (`REQ-AGP-001..005`)
- `agent.profile.list` (`cli`/`tui`/`desktop`): `{workspace_id?, repo_root?, mode?, include_disabled?}` → `{profiles: [AgentProfile]}`
- `agent.profile.get` (`cli`/`tui`/`desktop`): `{id?, name?, repo_root?}` → `{profile: AgentProfile}`
- `agent.profile.create` (`userOnly`, `cli`/`tui`/`desktop`): `{scope, repo_root?, name, mode, runtime?, acp_agent?, description, model?, model_class?, fallback_models?, local_only?, reasoning_effort?, permission_mode?, isolation?, tools?, disallowed_tools?, skills?, mcp_servers?, hooks?, max_steps?, budget_tokens?, system_prompt}` → `{profile: AgentProfile}`
- `agent.profile.update` (`userOnly`, `cli`/`tui`/`desktop`): `{id, ...mutable fields...}` → `{profile: AgentProfile}`
- `agent.profile.set_enabled` (`userOnly`, `cli`/`tui`/`desktop`): `{id, enabled}` → `{profile: AgentProfile}`
- `agent.profile.delete` (`userOnly`, `cli`/`tui`/`desktop`): `{id}` → `{deleted: bool}`
- `agent.profile.import` (`userOnly`, `cli`/`tui`/`desktop`): `{source_path, scope, repo_root?, overwrite?}` → `{imported: [AgentProfile], warnings: [string]}`

### §5.62 `hook.*` (`REQ-HOK-001..006`)
- `hook.list` (`cli`/`tui`/`desktop`): `{repo_root?, event?, agent_name?, include_disabled?}` → `{hooks: [HookView]}` (each `HookView` includes `trust_state: "trusted" | "held" | "stale_digest"` and `sha256`)
- `hook.get` (`cli`/`tui`/`desktop`): `{id}` → `{hook: HookView}`
- `hook.create` (`userOnly`, `cli`/`tui`/`desktop`): `{scope, repo_root?, agent_name?, name, event, matcher?, handler_type, command?, prompt_template?, model?, model_class?, local_only?, wasm_plugin?, timeout_ms?, fail_mode?}` → `{hook: HookView}`
- `hook.update` (`userOnly`, `cli`/`tui`/`desktop`): `{id, ...mutable fields...}` → `{hook: HookView}`
- `hook.set_enabled` (`userOnly`, `cli`/`tui`/`desktop`): `{id, enabled}` → `{hook: HookView}`
- `hook.trust` (`userOnly`, `cli`/`tui`/`desktop`): `{id, expected_sha256}` → `{hook: HookView}` (fails with `CONFLICT` if digest changed!)
- `hook.test` (`cli`/`tui`/`desktop`): `{id, sample_payload}` → `{decision, reason, system_message, exit_code, duration_ms, stdout_redacted, stderr_redacted}`
- `hook.delete` (`userOnly`, `cli`/`tui`/`desktop`): `{id}` → `{deleted: bool}`

### §5.19 / §6 Extensions
- `thread.create` gains optional `agent_profile?: string` (resolving initial model/class/mode/system prompt/tools/worktree).
- Notifications (§6):
  - `agent.profile_changed`: `{id, name, scope, action}`
  - `hook.changed`: `{id, name, scope, action, trust_state}`
  - `hook.executed`: `{hook_id, name, event, thread_id, decision, duration_ms, blocked}`

---

## 7. Spec Files to Modify Upon Approval

Once approved, the following ratified files in `specs/` and repo config will be updated atomically with the implementation:
1. `specs/prd/umbral-f2.md`: Add §6.23 (`REQ-CTX-009`, `REQ-AGP-001..006`, `REQ-HOK-001..006`, `REQ-WT-009..010`, `REQ-CLI-012`, `REQ-TUI-013`, `REQ-DSK-017`).
2. `specs/technical/umbral-architecture.md`: Add `DD-038`, `DD-039`, §5.2 dependency boundaries for `internal/agentdefs` and `internal/hooks`, and §5.3 security invariants.
3. `specs/api/umbral-daemon-api-v1.md`: Bump to `v1.80`, add §5.61 `agent.profile.*`, §5.62 `hook.*`, `thread.create.agent_profile`, §6 notifications, and §2 `userOnly` rows.
4. `specs/data-model/umbral-schema.md`: Add migration `0020_agents_and_hooks.sql` DDL (`agent_profiles`, `hooks`, `hook_trust`, `threads` columns).
5. `specs/tasks/umbral-hardening-tasks.md`: Fold `T-AGH-01`..`T-AGH-14` and traceability matrix rows when ratified/closed.
6. `.go-arch-lint.yml`: Register `agentdefs-*`, `hooks-*`, and `builtinagents` (`assets/agents`) components obeying Art. 3.
