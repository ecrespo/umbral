# Agent, Modes, and Worktrees

Umbral's agent runtime lives inside `umbrald`. You can interact with it from the TUI agent panel, the Desktop app, or the `umb` CLI, and you can either use Umbral's built-in agent loop or host an external ACP agent (such as OpenCode) under the same workspace, worktree, and security model.

## Permission modes

Every thread has a permission mode that controls how `security.Decide()` classifies tool calls before execution:

| Mode | `ReadOnly` | `WriteFS` (inside workspace) | `Exec` | `Network` / `WriteFS` outside root |
|---|---|---|---|---|
| `ask` | Allow | Ask | Ask | Ask |
| `normal` | Allow | Ask | Ask | Ask |
| `auto-edit` | Allow | Allow | Ask | Ask |
| `full-auto` | Allow | Allow | Allow (confined by OS sandbox) | Ask / Blocked by sandbox |

**Hard safety floor (all modes, including `full-auto`):**
- Built-in destructive command rules (`rm -rf /`, disk wipes, fork bombs, `git push --force` to protected branches, etc.) **always ask or deny** regardless of mode.
- Any call from a process running **inside an agent's terminal** is refused `PERMISSION_DENIED` on privileged daemon methods (`worktree.merge`, `approval.respond`, `skill.install`, `mcp.server.trust`, `rules.*`, `session.input`, `pane.split`, etc.), so an agent can never approve or merge its own work.
- Read [`full-auto` and Sandboxing](full-auto.md) for the exact kernel confinement guarantees on Linux and macOS.

## Project instructions and attachments

When a thread starts in a directory, Umbral discovers project rules automatically (such as `AGENTS.md` and `CLAUDE.md`) and respects context budgets, compacting long histories automatically (`context.compacted`) before hitting a model's window limit.

From the CLI, you can also pipe standard input directly into `umb ai` (up to 1 MiB decoded):

```bash
git diff HEAD~1 | umb ai "Summarize the behavioral risk in this diff"
umb block last | umb ai "Explain why this command failed"
```

## Git worktree isolation

Give a thread its own git worktree so the agent edits files on an isolated branch without touching your working tree until you review and land the changes:

```bash
# Start a thread with an isolated git worktree
umb thread create ~/src/myrepo --worktree --title "Fix token parser"

# Send a prompt and wait until the turn finishes or blocks for approval
umb thread send thr_01... "Add boundary tests for empty tokens" --wait idle,done,blocked

# List active worktrees
umb worktree list

# Inspect the full unified diff
umb worktree diff wtr_01...

# Land the worktree onto your branch (prompts for confirmation unless --yes)
umb worktree merge wtr_01... --message "fix: handle empty tokens"

# Or discard it cleanly
umb worktree discard wtr_01...
```

### Per-hunk review and landing warnings

- **Desktop review drawer:** `umbral-desktop` renders a file-by-file and hunk-by-hunk diff viewer where you can reject individual hunks (`worktree.reject_hunks`), edit files directly before landing, or close an entire group of worktrees together.
- **Git hook and `fsmonitor` landing warnings:** Before `worktree.merge` runs, `umbrald` inspects the repository's effective `core.hooksPath` and `core.fsmonitor` configuration (including relative and external paths, with symlink resolution). If the worktree diff adds or modifies a file under `core.hooksPath` or the path named by `core.fsmonitor`, both `umb worktree diff`/`merge` and `umbral-desktop` display a prominent warning and require explicit confirmation — even when `--yes` is not passed, review the warning carefully because git executes those files automatically on subsequent git commands.
- **Commit timeout:** `worktree.merge` uses `[worktrees] commit_timeout` in `config.toml` (default `60` s, range `5`–`3600` s) so slow pre-commit hooks do not hang the daemon indefinitely.

## Parallel turns and scriptable waits

Multiple threads can run concurrently up to `[agents] max_concurrent_turns` (default `3`, range `1`–`64`). Additional sends queue cleanly and run as slots open.

For CI scripts, multi-agent orchestration, or shell automation, Umbral provides blocking waits with explicit deadlines (1 s to 1 h):

```bash
# Send and block until the thread reaches a target attention state
umb thread send thr_01... "Run go test ./..." --wait done,blocked --timeout 10m

# Or wait separately on an existing thread
umb thread wait thr_01... --until idle,done,blocked --timeout 5m

# Inspect or cancel active waits
umb wait ls
umb wait cancel wt_01...
```

If a running turn goes quiet longer than `[waits] stall_local_s` (default `120` s) or `[waits] stall_remote_s` (default `30` s), `umbrald` emits a `thread.stalled` notification so clients can surface the stall without killing the turn.

## Hosting external ACP agents

Umbral can host external Agent Client Protocol (ACP) agents such as **OpenCode** inside a managed thread (`umb thread create --agent opencode`). Hosted agents:

- Run in an isolated `HOME` inside the runtime directory with an allowlisted environment (`env_refs` from keyring) or zero provider keys when paired with Umbral's **Model Relay** (`relay = true`).
- Share Umbral's worktrees, sandbox confinement, approval prompts, and peer-credential restrictions.
- Enforce `[acp] silence_timeout` (default `600` s) and `[acp] max_terminals` (default `4` per thread).

See [Model Relay for Hosted Agents](model-relay.md) and the `[acp]` section of the [Configuration Reference](../reference/configuration.md) to configure `[[acp.agents]]`.

## Active AI (opt-in error hints)

When `[active_ai] enabled = true` (or toggled with `alt+s` in `umbral-code`), Umbral asks a **local `fast` model** for a one-line hint whenever a user command finishes with a non-zero exit code (other than `130` / Ctrl+C). Active AI:

- Never sends command output to a remote provider.
- Never persists suggestions to disk.
- Rate-limits itself to `[active_ai] per_minute` (default `4`, max `60`) and runs at most one suggestion at a time.

## Related guides

- [Model Providers](providers.md) — Configuring `models.toml`, routing policies, and budgets.
- [`full-auto` and Sandboxing](full-auto.md) — OS confinement details and limits.
- [Model Relay for Hosted Agents](model-relay.md) — Keyless hosted ACP agents.
- [CLI Reference (`umb`)](../reference/cli.md) — Full `thread`, `worktree`, `wait`, and `ai` syntax.
