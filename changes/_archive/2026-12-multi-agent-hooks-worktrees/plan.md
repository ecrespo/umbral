# Implementation Plan — Multi-Agent Profiles, Heterogeneous Providers/Models, Hooks & Subagent Worktrees (`DD-038` / `DD-039`)

> **Status:** `APPROVED` (Tech Lead approved 2026-12-11; implementing Phases 1–5)
> **Related Delta:** `changes/2026-12-multi-agent-hooks-worktrees/delta-spec.md`
> **Tasks:** `changes/2026-12-multi-agent-hooks-worktrees/tasks.md`

---

## 1. Canonical Directory Structure for `umbral-code` & `umbral-desktop`

Both **Umbral Code** (`umbral-code`) and **Umbral Desktop** (`umbral-desktop`) share the same daemon-owned layout (`umbrald`), so agents, subagents, and hooks created in one client appear immediately in the other and in `umb`:

```text
<repo-root>/
├── AGENTS.md                        # AAIF standard project rules (nearest-first hierarchy)
├── .worktreeinclude                 # Safe allowlist of untracked local files copied to new worktrees
└── .umbral/
    ├── agents/                      # Project-scoped declarative agents & subagents (versioned in Git)
    │   ├── orchestrator.md          # Orchestrator profile (e.g., Anthropic / Gemini plan model)
    │   ├── go-tdd-worker.md         # Worktree-isolated Go TDD implementer (e.g., Sonnet / Codex)
    │   ├── explorer.md              # Fast / local read-only codebase researcher (Ollama / Flash-Lite)
    │   └── security-auditor.md      # Second-opinion security reviewer (e.g., xAI Grok / Opus)
    ├── hooks.toml                   # Project-scoped lifecycle hooks (HELD until SHA-256 trusted!)
    └── hooks/                       # Optional helper scripts referenced by hooks.toml (hashed into digest)
        ├── check-gofumpt.sh
        └── worktree-setup.sh

$XDG_CONFIG_HOME/umbral/             # Global user-scoped config (trusted by default — owned by user)
├── AGENTS.md                        # Global fallback instructions (lowest precedence)
├── config.toml                      # Daemon settings & [agents] defaults
├── models.toml                      # Multi-provider catalog (Anthropic, OpenAI, Google, xAI, Ollama…)
├── agents/                          # Personal global agents & subagents
│   └── my-reviewer.md
└── hooks.toml                       # Personal global hooks
```

> **Interoperability:** `umb agent import` (and the `/agents` Import action) can read and convert `.claude/agents/*.md`, `.gemini/agents/*.md`, and `.opencode/agents/*.md` into `.umbral/agents/*.md` (and import hooks from `.claude/settings.json` / `.gemini/settings.json` into `.umbral/hooks.toml`, always starting `held` until SHA-256 trusted).

---

## 2. Concrete Examples for `umbral-code` (Heterogeneous Providers/Models + Worktrees + Hooks)

### Example 1 — Orchestrator (`plan` model on Google Gemini, delegates to heterogeneous subagents)
**File:** `.umbral/agents/orchestrator.md`
```markdown
---
name: orchestrator
description: Plans multi-step SDD tasks and coordinates specialized subagents across providers and isolated git worktrees.
mode: orchestrator
runtime: native
model: google/gemini-2.5-pro
model_class: plan
fallback_models:
  - anthropic/claude-opus-4-6
  - openai/gpt-5.3-codex
reasoning_effort: high
permission_mode: normal
tools:
  - read_file
  - list_dir
  - grep
  - glob
  - plan_update
  - delegate_subagent
disallowed_tools:
  - write_file
  - edit_file
  - run_command
isolation: inherit
max_steps: 25
budget_tokens: 400000
---
You are Umbral's Tech Lead Orchestrator.
1. Break every task into small, verifiable TDD slices grounded in `specs/` and `AGENTS.md`.
2. Delegate read-only codebase exploration to `@agent:explorer` (fast/local model).
3. Delegate independent code changes in parallel to `@agent:go-tdd-worker` with `isolation: worktree`.
4. Before reporting completion, delegate a final review to `@agent:security-auditor`.
Never merge a subagent's worktree yourself — summarize the branch, diff stat, and test evidence so the user lands it.
```

### Example 2 — Worktree-Isolated Go TDD Worker (Anthropic Sonnet, fallback OpenAI Codex)
**File:** `.umbral/agents/go-tdd-worker.md`
```markdown
---
name: go-tdd-worker
description: Implements Go features and bugfixes strictly test-first inside an isolated git worktree.
mode: subagent
runtime: native
model: anthropic/claude-sonnet-4-6
model_class: code
fallback_models:
  - openai/gpt-5.3-codex
  - openrouter/anthropic/claude-sonnet-4
permission_mode: auto-edit
isolation: worktree
tools:
  - read_file
  - write_file
  - edit_file
  - list_dir
  - grep
  - glob
  - run_command
skills:
  - umbral-core-guide
max_steps: 20
budget_tokens: 180000
---
You are a Go TDD engineer working inside an isolated git worktree.
- Read only the spec sections cited in your task brief.
- Write the failing `_REQ_...` test first, confirm it fails, then implement the minimal fix.
- Run `go test -race` and `golangci-lint run` on every modified package before returning your summary.
```

### Example 3 — Zero-Egress Local Explorer (100% Local Ollama, strictly Read-Only)
**File:** `.umbral/agents/explorer.md`
```markdown
---
name: explorer
description: Fast, strictly local codebase researcher using Ollama with zero cloud egress.
mode: subagent
runtime: native
model: ollama/qwen3:14b
model_class: fast
local_only: true
permission_mode: ask
isolation: inherit
tools:
  - read_file
  - list_dir
  - grep
  - glob
max_steps: 12
budget_tokens: 60000
---
You are a read-only codebase explorer running strictly locally.
Locate relevant symbols, call chains, and line numbers concisely. Never propose unverified paths.
```

### Example 4 — Second-Opinion Security Auditor (xAI Grok or Hosted ACP Agent)
**File:** `.umbral/agents/security-auditor.md`
```markdown
---
name: security-auditor
description: Independent security & Constitution Art. 5 reviewer running on a distinct provider.
mode: subagent
runtime: native
model: xai/grok-4
fallback_models:
  - anthropic/claude-opus-4-6
permission_mode: ask
isolation: inherit
tools:
  - read_file
  - grep
  - glob
max_steps: 10
budget_tokens: 80000
---
Audit the diff against Umbral Constitution Art. 3 (boundaries), Art. 4 (zero secret leaks), and Art. 5 (policy & sandbox floors).
Report findings ordered by severity with file and line references.
```

### Example 5 — Hosted External ACP Worker Profile (e.g., Codex / Claude Code behind Relay + Sandbox)
**File:** `.umbral/agents/codex-worker.md`
```markdown
---
name: codex-worker
description: Delegates a bounded worktree slice to hosted Codex CLI behind Umbral's Model Relay and OS sandbox.
mode: subagent
runtime: acp
acp_agent: codex
isolation: worktree
permission_mode: normal
max_steps: 15
budget_tokens: 150000
---
Follow AGENTS.md and keep all changes strictly inside your assigned git worktree.
```

### Example 6 — Declarative Lifecycle Hooks (`.umbral/hooks.toml`)
```toml
# Project hooks are HELD (untrusted) until explicitly pinned by SHA-256 via `umb hook trust`
# or `/hooks` in Umbral Code / Umbral Desktop (REQ-HOK-004).

[[hooks]]
name = "guard-no-secret-commits"
event = "PreToolUse"
matcher = "write_file|edit_file"
handler_type = "command"
command = ".umbral/hooks/check-no-secrets.sh"
timeout_ms = 5000
fail_mode = "closed"

[[hooks]]
name = "auto-gofumpt"
event = "PostToolUse"
matcher = "write_file|edit_file"
handler_type = "command"
command = ".umbral/hooks/check-gofumpt.sh"
timeout_ms = 8000
fail_mode = "open"

[[hooks]]
name = "worktree-deps-link"
event = "WorktreeCreate"
matcher = "*"
handler_type = "command"
command = ".umbral/hooks/worktree-setup.sh"
timeout_ms = 30000
fail_mode = "closed"

[[hooks]]
name = "verify-tests-before-stop"
event = "Stop"
matcher = "go-tdd-worker"
handler_type = "prompt"
model = "ollama/qwen3:14b"
model_class = "fast"
local_only = true
prompt_template = "Check whether the agent ran `go test -race` after its last edit. Return JSON {\"decision\":\"allow\"} or {\"decision\":\"block\",\"reason\":\"...\"}."
timeout_ms = 15000
fail_mode = "open"
```

### Example 7 — Safe `.worktreeinclude`
```text
# Relative regular files copied into every newly created worktree (REQ-WT-010).
# Traversal (..), escaping symlinks, .git/*, and files >10 MiB are strictly rejected.
.env.development.local
tools/node_modules/.cache-manifest.json
```

---

## 3. Phased Implementation Roadmap (5 Phases, 14 TDD Tasks)

Each phase ships as a clean, CI-verified PR to `develop` with zero breaking changes to existing single-agent threads:

### Phase 1 — Foundation: `AGENTS.md` Alignment, `internal/agentdefs` & Migration `0020`
- **Tasks:** `T-AGH-01`, `T-AGH-02`, `T-AGH-03`
- **Deliverables:**
  - `REQ-CTX-009`: `GEMINI.md` / `.local.md` + global `$XDG_CONFIG_HOME/umbral/AGENTS.md` in `internal/context`.
  - Migration `0020_agents_and_hooks.sql` (`agent_profiles`, `hooks`, `hook_trust`, `threads.agent_profile`, `threads.isolation`).
  - Hexagonal module `internal/agentdefs` (Markdown+YAML parser, project/user/builtin precedence, embedded built-in profiles in `assets/agents`, read-only importer for `.claude`/`.gemini`/`.opencode` agents, `.go-arch-lint.yml` rules).

### Phase 2 — Heterogeneous Multi-Provider Orchestration & Subagent Worktree Isolation
- **Tasks:** `T-AGH-04`, `T-AGH-05`, `T-AGH-06`
- **Deliverables:**
  - `REQ-AGP-002`, `REQ-AGP-004`, `REQ-AGP-006`: Extend `internal/agents` (`Create`, `prepare`, `DelegateSubagent`, `InspectContext`) and `delegate_subagent` tool to resolve named profiles, independent `provider/model` + cross-provider `fallback_models[]` + `local_only` + `runtime: acp`, tool allow/deny scoping, narrow-only permission ceilings, and bounded parallel subagent fan-out.
  - `REQ-WT-009`, `REQ-WT-010`: Per-subagent `isolation: "worktree"` via `internal/worktrees` + safe `.worktreeinclude` materialization with security rejection checks.

### Phase 3 — Declarative Hooks Engine (`internal/hooks`) + SHA-256 Trust Pinning
- **Tasks:** `T-AGH-07`, `T-AGH-08`, `T-AGH-09`
- **Deliverables:**
  - `REQ-HOK-001..006`: Hexagonal module `internal/hooks` (TOML loader, Claude/Gemini settings importer, canonical SHA-256 digest computation over config + referenced script bytes, `held`→`trusted` trust pinning, JSON `stdin`/`stdout` + exit `0`/`2` runner for `command` / `prompt` / `wasm`, redaction, timeouts, OTel spans).
  - `HookMiddleware` plugged into `internal/harness.Pipeline` (preserving immutable `PolicyDecision`), plus `WorktreeCreate`/`WorktreeRemove`, `SubagentStart`/`SubagentStop`, `PreCompact`, and `SessionStart` dispatch wiring in `cmd/umbrald`.

### Phase 4 — API v1.80 (`agent.profile.*`, `hook.*`) & CLI (`umb agent`, `umb hook`)
- **Tasks:** `T-AGH-10`, `T-AGH-11`
- **Deliverables:**
  - `REQ-AGP-003`, `REQ-HOK-005`: JSON-RPC v1.80 §5.61 & §5.62 handlers, `userOnly` enforcement (`agentpeer_wire_test.go`), schema check (`api_schema_check.py`), notifications `agent.profile_changed`, `hook.changed`, `hook.executed`.
  - `REQ-CLI-012`: `umb agent list|show|create|update|enable|disable|rm|import` and `umb hook list|show|create|update|enable|disable|trust|test|rm` (with SHA-256 confirmation preview and `--json`).

### Phase 5 — Interactive UX in Umbral Code (`umbral-code`) & Umbral Desktop (`umbral-desktop`) + Docs & Spec Fold
- **Tasks:** `T-AGH-12`, `T-AGH-13`, `T-AGH-14`
- **Deliverables:**
  - `REQ-TUI-013`: **Umbral Code** `/agents` (`Alt+G`) and `/hooks` overlays (full CRUD, provider/model/fallback & worktree isolation config, SHA-256 trust approval, dry-run test, `/agent <name>` primary switcher, `@agent:<name>` delegation, Command Palette & `/context` subagent visibility).
  - `REQ-DSK-017`: **Umbral Desktop** `Agents` and `Hooks` management views (full CRUD forms, per-agent Provider/Model/Fallback picker, `isolation: worktree` toggle, SHA-256 trust approval cards, dry-run hook tester, jump to `Worktrees` diff/merge).
  - Starter `.umbral/agents/` + `.umbral/hooks.toml` examples for Umbral's own repo, built-in skill docs (`assets/skills/umbral-core-guide`), spec fold into `specs/`, and full CI verification (`task ci`).
