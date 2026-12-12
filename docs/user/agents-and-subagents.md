# Agents, Subagents, and Multi-Provider Routing

Umbral implements a declarative, `AGENTS.md`-compatible multi-agent architecture (`DD-038`, `REQ-CTX-009`, `REQ-AGP-001` … `006`) where **orchestrators, primary agents, subagents, and prompt hooks** can each run on a different LLM provider and model — mixing local inference (Ollama, llama.cpp, LM Studio, embedded `yzma`) with remote providers (Anthropic, OpenAI, Google Gemini, xAI, OpenRouter) or hosted ACP agents (`claude-code`, `codex`, `gemini-cli`, `grok`, `opencode`) under one unified security and budget boundary.

```mermaid
flowchart LR
  U["User (/agent, Tab, @agent:)"] --> O["Orchestrator (e.g. anthropic/claude-sonnet-4-5)"]
  O -->|delegate_subagent| E["local-explorer (ollama/qwen2.5-coder:32b · local_only)"]
  O -->|delegate_subagent + isolation: worktree| W["go-tdd-worker (openai/o3 · isolated git worktree)"]
  O -->|delegate_subagent| R["sec-reviewer (google/gemini-2.5-pro · read-only)"]
  O -->|delegate_subagent + runtime: acp| A["claude-acp-specialist (hosted ACP · sandboxed)"]
  E --> B["Parent Budget & Traces (per-provider cost attribution)"]
  W --> B
  R --> B
  A --> B
```

---

## 1. Project Instructions Hierarchy (`AGENTS.md` Standard)

Before any agent turn begins, `umbrald` discovers instruction files walking from the thread's working directory (`cwd`) up to the repository root (`REQ-CTX-001`, `REQ-CTX-009`).

**Precedence inside each directory (highest to lowest):**
1. `AGENTS.local.md` → `AGENTS.md`
2. `CLAUDE.local.md` → `CLAUDE.md`
3. `GEMINI.local.md` → `GEMINI.md`
4. `WARP.local.md` → `WARP.md`
5. `CRUSH.local.md` → `CRUSH.md`

Directories closer to `cwd` take precedence over parent directories. At lowest precedence, Umbral appends your optional user-global file:
- Linux: `~/.config/umbral/AGENTS.md` (`$XDG_CONFIG_HOME/umbral/AGENTS.md`)
- macOS: `~/Library/Application Support/Umbral/AGENTS.md`
- Windows: `%APPDATA%\Umbral\AGENTS.md`

All auto-loaded instruction files are bounded by the context budget and visible in **`/context`** (`umb thread context <thread_id>`).

---

## 2. Built-in Agent Profiles

`umbrald` ships five read-only built-in profiles embedded in the binary (`assets/agents`, `REQ-AGP-005`). They work immediately with zero configuration and can be disabled, cloned, or overridden by creating a user or project profile with the same name:

| Profile | Mode | Purpose | Default Isolation |
|---|---|---|---|
| `orchestrator` | `orchestrator` | Plans multi-step work and delegates to specialist subagents | `inherit` |
| `coder` | `all` | General implementation and refactoring agent | `inherit` |
| `explorer` | `subagent` | Fast read-only codebase search and reconnaissance | `inherit` |
| `reviewer` | `subagent` | Read-only code, architecture, and diff reviewer | `inherit` |
| `security-auditor` | `subagent` | Read-only security and policy-boundary auditor | `inherit` |

---

## 3. Declarative Agent Profile Format (`.umbral/agents/*.md`)

Profiles are Markdown files with YAML frontmatter stored in two writable scopes:

| Scope | Directory | Precedence |
|---|---|---|
| **Project** | `<repo>/.umbral/agents/<name>.md` | Highest (overrides user and built-in) |
| **User** | `$XDG_CONFIG_HOME/umbral/agents/<name>.md` | Overrides built-in |
| **Built-in** | Embedded in `umbrald` (`assets/agents`) | Lowest (read-only) |

### Full Frontmatter Schema

```markdown
---
name: go-tdd-worker
description: Implements Go features strictly test-first inside an isolated git worktree.
mode: subagent                     # primary | subagent | orchestrator | all
runtime: native                    # native | acp
acp_agent: ""                      # required when runtime: acp (e.g. claude-code, opencode)
model: openai/o3                   # explicit provider/model (optional)
model_class: code                  # fast | code | plan (used when model is empty or unavailable)
fallback_models:                   # ordered cross-provider fallback chain
  - anthropic/claude-sonnet-4-5
  - ollama/qwen2.5-coder:32b
local_only: false                  # true refuses any remote provider (Art. 4)
reasoning_effort: high             # optional reasoning effort hint
permission_mode: auto-edit         # ceiling: ask | normal | auto-edit | full-auto (narrow-only!)
isolation: worktree                # inherit | worktree
tools:                             # allowlist (empty = inherit allowed tools)
  - read_file
  - edit_file
  - write_file
  - list_dir
  - grep_search
  - run_command
disallowed_tools: []               # explicit denylist applied after allowlist
skills:                            # skills auto-offered to this agent
  - umbral-core-guide
mcp_servers: []                    # subset of trusted MCP servers visible to this agent
max_steps: 30
budget_tokens: 120000
---

You are a Go TDD worker operating inside an isolated git worktree.
Always write a failing test before implementing production code.
```

See the complete multi-provider starter pack in [`docs/examples/umbral-multi-agent/`](../examples/umbral-multi-agent/README.md).

---

## 4. Heterogeneous Provider & Model Routing

Every agent profile resolves its provider and model independently (`REQ-AGP-002`):

1. **Explicit `model` (`provider/model`):** e.g. `anthropic/claude-sonnet-4-5` for the orchestrator, `openai/o3` for a coding worker, `google/gemini-2.5-pro` for a second-opinion reviewer, and `ollama/qwen2.5-coder:32b` for fast local exploration.
2. **Ordered cross-provider `fallback_models[]`:** if the primary model fails or trips its circuit breaker, Umbral walks `fallback_models` in order across providers before falling back to `model_class`.
3. **Strict `local_only: true` (Art. 4):** refuses any remote provider with `PROVIDER_UNAVAILABLE`, guaranteeing zero cloud egress for sensitive reconnaissance or private codebases.
4. **Hosted ACP subagents (`runtime: acp`):** delegates a subagent directly to an installed external ACP agent (`acp_agent: claude-code | codex | gemini-cli | grok | opencode`) running inside Umbral's OS sandbox and optional worktree.
5. **Budget & cost attribution:** every outbound request respects `[router] offline` and writes to `egress_log`. Subagent token and micro-USD costs are recorded per resolved `provider/model` in `traces` and `umb usage`, while still deducting from the parent thread's budget ceiling.

---

## 5. Security Invariants for Subagents

- **Narrow-only permission ceiling (`REQ-AGP-004`):** A subagent profile can restrict permissions (e.g. a read-only `explorer` with `permission_mode: ask` and `disallowed_tools: [edit_file, run_command]`), but **can never escalate** above its parent thread's permission mode or bypass `security.Decide()` floors (destructive commands, protected Umbral/SSH directories, `.git` control files).
- **Depth & concurrency caps:** Subagent nesting is bounded by `MaxSubagentDepth` (default `2`) and parallel fan-out respects `[agents] max_concurrent_turns`.
- **Upward taint propagation:** If a subagent reads untrusted external data (web fetch or MCP output), taint propagates back to the parent thread (`REQ-SEC-006`).
- **Host-side CRUD (`userOnly`):** Mutating `agent.profile.*` RPCs (`create`, `update`, `delete`, `set_enabled`, `import`) are rejected with `PERMISSION_DENIED` if invoked from inside an agent's terminal.

---

## 6. Importing Foreign Agent Profiles

Umbral can import Markdown agent definitions from **Claude Code** (`.claude/agents`), **Gemini CLI** (`.gemini/agents`), and **OpenCode** (`.opencode/agents`) in read-only mode without modifying the source files:

```bash
# Import into project scope (.umbral/agents/)
umb agent import .claude/agents --scope project

# Import into user scope ($XDG_CONFIG_HOME/umbral/agents/)
umb agent import ~/.gemini/agents --scope user
```

---

## 7. Managing Agents Across CLI, Umbral Code & Umbral Desktop

### CLI (`umb agent`)

```bash
# List all active & disabled profiles across builtin, user, and project scopes
umb agent list --include-disabled

# Inspect one profile (including full system prompt)
umb agent show go-tdd-worker

# Create a heterogeneous subagent profile with worktree isolation
umb agent create \
  --name go-tdd-worker \
  --scope project \
  --mode subagent \
  --model openai/o3 \
  --fallback anthropic/claude-sonnet-4-5 \
  --isolation worktree \
  --description "Test-first Go implementer" \
  --prompt "Always write a failing test first."

# Update, toggle, or delete (built-in profiles cannot be deleted; disable or override instead)
umb agent update agp_01... --model google/gemini-2.5-pro
umb agent disable agp_01...
umb agent enable agp_01...
umb agent rm agp_01...

# Start a thread bound to a specific agent profile
umb thread create --agent-profile orchestrator --title "Implement auth cache"
```

### Umbral Code (`umbral-code`)

- Open the **Agents Manager** overlay: press **`Alt+G`**, type **`/agents`**, or select it from the Command Palette (`Alt+K` / `F1`).
  - `↑`/`↓` (`j`/`k`): browse profiles with scope, mode, provider/model, `[local]`, and `[worktree]` badges.
  - `Enter`: activate the selected profile on the current thread.
  - `n`: open the create form (`Ctrl+S` toggles `user`/`project` scope, `Ctrl+L` toggles `local_only`).
  - `e`: enable/disable; `d`: delete user/project profile; `i`: import from `.claude/agents`, `.gemini/agents`, or `.opencode/agents`.
- Switch primary agent profile quickly: type **`/agent <name>`** or press **`Tab`** on an empty prompt to cycle through enabled primary profiles.
- Delegate directly from the composer: type **`@agent:<name> <task>`** (for example `@agent:local-explorer map internal/hooks`).
- Inspect delegated subagents, resolved models, tokens, and child worktree IDs: press **`Alt+C`** or type **`/context`**.

### Umbral Desktop (`umbral-desktop`)

- Open the **`Agents`** tab in the right-hand sidebar (or via Command Palette `Ctrl+K` → `/agents`, or by typing `/agents` in the chat composer).
- Click **`+ New Agent`** to configure Name, Description, Scope, Mode, Runtime (`native` / `acp`), Provider/Model, Fallback Chain, `local_only` checkbox, Isolation (`inherit` / `worktree`), Allowed Tools, and System Prompt.
- Use the top **Import** bar to import foreign `.claude/agents`, `.gemini/agents`, or `.opencode/agents` folders.
- Click **`Activate`** on any profile card to bind it to the currently open thread, or type `/agent <name>` / `@agent:<name> <goal>` directly in chat.
- Open **`/context`** (or click **Context** in the thread header) to view delegated subagents and click **`Inspect Worktree`** to jump directly to the subagent's diff in the `Worktrees` tab.
