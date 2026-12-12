# Agent, Modes, Context, and Git Worktrees

Umbral's agent runtime lives inside `umbrald`. You can drive it from **`umbral-code`**, **`umbral-desktop`**, or **`umb`**, using Umbral's built-in multi-agent loop, declarative `.umbral/agents/*.md` profiles, or hosted external ACP agents (`claude-code`, `codex`, `gemini-cli`, `grok`, `opencode`) — all under the same workspace, worktree, hook, and security model.

---

## 1. Permission Modes & Hard Safety Floor

Every thread carries a permission mode enforced by `security.Decide()` before every tool call executes:

| Mode | `ReadOnly` | `WriteFS` (inside write root) | `Exec` | `Network` / `WriteFS` outside root |
|---|---|---|---|---|
| `ask` | Allow | Ask | Ask | Ask |
| `normal` | Allow | Ask | Ask | Ask |
| `auto-edit` | Allow | Allow | Ask | Ask |
| `full-auto` | Allow | Allow | Allow (kernel OS sandbox required) | Ask / Blocked by sandbox |

**Hard safety floors (enforced in every mode, including `full-auto`):**
- Destructive commands (`rm -rf /`, disk wipes, fork bombs, `git push --force`, dynamic obfuscated shell expressions) **always ask or deny**.
- Protected state directories (`$XDG_CONFIG_HOME/umbral`, `$XDG_DATA_HOME/umbral`, `$XDG_RUNTIME_DIR/umbral`, `$HOME/.ssh`, `$HOME/.gnupg`) and `.git` control files (`.git/*`, `.gitmodules`) are never writable without explicit user confirmation (`REQ-SEC-025`, `REQ-SEC-027`).
- Privileged RPCs (`worktree.merge`, `approval.respond`, `skill.install`, `mcp.server.trust`, `agent.profile.create/update/delete`, `hook.create/trust/delete`, `rules.*`) are `userOnly`: any process running inside an agent terminal receives `PERMISSION_DENIED`.
- See [`full-auto` and Sandboxing](full-auto.md) for Linux Landlock/seccomp and macOS Seatbelt details.

---

## 2. Project Instructions, Context Inspection (`/context`) & Compaction (`/compact`)

- **Auto-loaded project rules (`REQ-CTX-001`, `REQ-CTX-009`):** `umbrald` walks nearest-first from `cwd` to the repository root loading `AGENTS` → `CLAUDE` → `GEMINI` → `WARP` → `CRUSH` (each `.local.md` above its base file), plus optional user-global `$XDG_CONFIG_HOME/umbral/AGENTS.md` at lowest precedence.
- **Visual Context Usage Inspector (`REQ-CTX-008`, `REQ-AGP-006`):** Run `/context` (`Alt+C` in `umbral-code`, **Context** button in `umbral-desktop`, or `umb thread context <thread_id>`) to see a read-only breakdown of the active context window: proportional dot grid, token counts by category, auto-compact threshold, itemized loaded rules/skills/workspace files, active `agent_profile`, and delegated subagents (with resolved `provider/model`, tokens, and worktree links).
- **Proactive & automatic compaction (`/compact`):** When a thread approaches `[agents] compact_threshold_tokens` (or when you run `/compact [focus]` or `umb thread compact <thread_id>`), Umbral summarizes earlier turns into a durable checkpoint without losing recent state.

---

## 3. Git Worktree Isolation (Threads & Subagents)

### Top-Level Thread Worktrees

Give any thread its own isolated git worktree so the agent edits files on a separate branch without touching your main working tree:

```bash
# Start a thread with an isolated git worktree
umb thread create ~/src/myrepo --worktree --title "Fix token parser"

# Drive the thread and block until done or waiting for approval
umb thread send thr_01... "Add boundary tests for empty tokens" --wait idle,done,blocked

# List active worktrees and inspect the unified diff
umb worktree list
umb worktree diff wtr_01...

# Land the reviewed revision as a single squash commit (prompts unless --yes)
umb worktree merge wtr_01... --message "fix: handle empty tokens"

# Or discard cleanly
umb worktree discard wtr_01...
```

### Subagent Worktree Isolation (`isolation: worktree`, `REQ-WT-009`)

Any subagent profile declaring `isolation: worktree` (or any `delegate_subagent` call passing `isolation: "worktree"`) automatically gets its own isolated git worktree before its turn runs:

- All child `WriteFS` and `Exec` tools are confined to the child worktree.
- Multiple specialist subagents can fan out in parallel across independent worktrees without conflicting edits.
- When the subagent completes, `SubagentResult` returns `worktree_id`, `branch`, `changed_files`, and `diff_stat` to the orchestrator — **Umbral never auto-merges a subagent's worktree**. Review and land it manually via `umb worktree diff`/`merge` or Desktop's `Worktrees` tab (also reachable via the **`Inspect Worktree`** button in `/context`).

### Safe `.worktreeinclude` Materialization (`REQ-WT-010`)

When a repository contains a `.worktreeinclude` file at its root, Umbral copies only the listed regular files (for example `.env.example` or sample dev configs) into each newly created worktree.

**Built-in safety protections:** Umbral skips and records a warning for any entry that:
- Attempts path traversal (`..`) or escapes the repository root via a symlink,
- Targets `.git` control files (`REQ-SEC-027`) or protected directories (`REQ-SEC-025`),
- Exceeds size limits (**10 MiB** per file / **50 MiB** total).

### Worktree Lifecycle Hooks (`WorktreeCreate` / `WorktreeRemove`)

If you have trusted hooks matching `WorktreeCreate` or `WorktreeRemove` (see [Declarative Lifecycle Hooks](hooks.md)), `umbrald` dispatches them right after `.worktreeinclude` materialization and right before worktree cleanup.

### Per-Hunk Review & Git Hook / `fsmonitor` Landing Warnings

- **Desktop review drawer:** `umbral-desktop` renders file-by-file, hunk-by-hunk checkboxes (`worktree.reject_hunks`), inline file editing (`Files` tab), and confirmed Merge/Discard.
- **Landing warnings (`REQ-WT-003`):** Before `worktree.merge`, `umbrald` inspects the main repository's effective `core.hooksPath` and `core.fsmonitor`. If the diff adds or modifies any file they execute, both `umb worktree diff`/`merge` and `umbral-desktop` show a prominent red warning listing every affected path.
- **Commit timeout:** `worktree.merge` enforces `[worktrees] commit_timeout` in `config.toml` (default `60` s, range `5`–`3600` s).

---

## 4. Parallel Turns, Scriptable Waits & Background Jobs

- **Parallel turns:** Up to `[agents] max_concurrent_turns` (default `3`, range `1`–`64`) run simultaneously; additional sends queue cleanly.
- **Scriptable waits:**
  ```bash
  umb thread send thr_01... "Run go test ./..." --wait done,blocked --timeout 10m
  umb thread wait thr_01... --until idle,done,blocked --timeout 5m
  umb wait ls
  umb wait cancel wt_01...
  ```
- **Background worktree jobs (`umb bg`):** Submit unattended git-worktree-isolated jobs (`umb bg submit --prompt "..."`) with step, token, cost, and time caps (`REQ-BKG-001`…`003`).

---

## 5. Hosting External ACP Agents

Umbral hosts external Agent Client Protocol (ACP) agents — including built-in manifests for **`claude-code`**, **`codex`**, **`gemini-cli`**, **`grok`**, and **`opencode`** — either directly (`umb thread create --agent opencode`) or inside a declarative subagent profile (`runtime: acp`, `acp_agent: claude-code`).

Hosted agents run in an isolated `HOME` with Umbral's OS sandbox, worktrees, approval engine, and optional keyless **Model Relay** (`relay = true`). See [Model Relay for Hosted Agents](model-relay.md).

---

## Related Guides

- [Agents, Subagents, and Multi-Provider Routing](agents-and-subagents.md) — Profiles, heterogeneous models, built-ins, and foreign import.
- [Declarative Lifecycle Hooks](hooks.md) — `PreToolUse`, `PostToolUse`, `WorktreeCreate`, SHA-256 trust pinning, and dry-run testing.
- [Model Providers](providers.md) — `models.toml`, keyring/OAuth, routing policies, and budgets.
- [`full-auto` and Sandboxing](full-auto.md) — OS confinement details and limits.
