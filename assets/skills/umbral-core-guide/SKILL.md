---
name: umbral-core-guide
description: Operate Umbral's daemon, CLI (umb), Bubble Tea TUI, and Fyne Desktop client—workspaces, tabs, panes, command blocks, portable layouts, local Git config history, token usage, and diagnostics. Use whenever a user asks how to use Umbral, automate terminal panes or blocks, inspect status/usage, or recover configuration.
version: 1.0.0
---

# Umbral Core Guide

Use this skill to operate Umbral reliably through its daemon (`umbrald`), scriptable CLI (`umb`), TUI (`umbral-code`), and pure-Go Fyne desktop client (`umbral-desktop`).

## Architecture Mental Model

- **One daemon (`umbrald`) owns all state:** durable PTY sessions (`libghostty-vt`), command blocks (OSC 133), workspace/tab/pane trees, agent threads, approvals, model routing, and SQLite WAL storage.
- **Thin clients:** `umb`, `umbral-code`, and `umbral-desktop` speak versioned JSON-RPC 2.0 over a `0600` local socket (or owner-only Windows named pipe). Closing a client never kills a running terminal session.
- **Structural identifiers:** Address workspaces, tabs, and panes with short stable names: `w1`, `w1:t1`, `w1:p2`. Every other entity uses type-prefixed ULIDs (`ses_`, `blk_`, `thr_`, `wt_`, `skl_`, `trn_`, `bgj_`).

## Core Workflows

### 1. Inspect Health, Providers, Usage, and Metadata
- Check daemon status, active providers, kernel sandbox posture, and MCP servers:
  ```bash
  umb status --json
  ```
- Inspect token and cost usage by period (`today`, `7d`, `30d`, `all`):
  ```bash
  umb usage --period 30d
  ```
- Print canonical version, copyright, Apache-2.0 license, and contact info:
  ```bash
  umb about --json
  ```

### 2. Navigate Workspaces, Tabs, Panes, and Portable Layouts
- Create, list, split, rename, move, or focus panes using structural IDs:
  ```bash
  umb workspace list
  umb pane split w1:t1 --direction horizontal
  ```
- Export a tab's layout and reproduce it in another workspace through a pipe:
  ```bash
  umb layout export w1:t1 --json | umb layout apply w2 --from -
  ```

### 3. Capture and Search Command Blocks
- Retrieve the most recent finished command block or search across history:
  ```bash
  umb block last --json
  umb block search "FAIL" --limit 20
  ```
- Pipe failing command output directly into a read-only agent diagnostic turn:
  ```bash
  go test ./... 2>&1 | umb ai "explain the root cause"
  ```

### 4. Configure, Onboard, Version, and Roll Back Local Configuration Safely
- Configure `config.toml` and `models.toml` without manual file editing via `/settings` or `/onboarding` (in **Umbral Code** and **Umbral Desktop**), or from the CLI (automatic pre/post local Git snapshots, zero plaintext secrets, live vs. restart disclosure):
  ```bash
  umb config show
  umb config set router.policy local-first
  umb onboarding status
  umb config log
  umb config diff
  umb config snapshot -m "before tuning harness"
  umb config rollback <rev>
  ```

### 5. Manage Multi-Agent Profiles, Declarative Hooks & Subagent Worktrees
- Manage declarative Markdown agent/subagent profiles (`.umbral/agents/*.md`, `$XDG_CONFIG_HOME/umbral/agents/*.md`, built-ins) with heterogeneous per-agent providers/models, ordered cross-provider fallbacks, `local_only`, `runtime: acp`, and `isolation: worktree`:
  ```bash
  umb agent list
  umb agent create --name go-tdd-worker --scope project --mode subagent --model openai/o3 --isolation worktree --description "Test-first Go worker"
  umb agent import .claude/agents --scope project
  ```
- Manage declarative lifecycle hooks (`.umbral/hooks.toml`, `$XDG_CONFIG_HOME/umbral/hooks.toml`); project-scoped hooks start **held** until pinned by exact SHA-256 digest:
  ```bash
  umb hook list
  umb hook trust <hook_id> --sha256 <exact_sha256>
  umb hook test <hook_id> --tool edit_file
  ```
- In **Umbral Code** and **Umbral Desktop**, use `/agents` (`Alt+G`), `/hooks`, `/agent <name>`, `@agent:<name>`, and `/context` (including delegated subagent models, tokens, and worktree links).

### 6. Build and Search the Local Hybrid Semantic Code Index
- Build and query a local-first SQLite FTS5 + vector RRF index (pure Go, `allow_remote_embeddings = false` by default, automatic `lexical_only` fallback):
  ```bash
  umb index build
  umb index status
  umb index search "where is hook trust pinning enforced" --top-k 8
  umb index clear
  ```
- Open `/index` in **Umbral Code** or **Umbral Desktop** (or Command Palette) for interactive build/search/clear; agents use the built-in read-only `semantic_search` tool automatically.

## Bundled References

Load these on demand with `skill_load` when detailed lookups are needed:
- `references/cli-cheatsheet.md` — complete `umb` command families and JSON/exit-code conventions (`0`, `1`, `69`).
- `references/shortcuts.md` — keyboard shortcuts across `umbral-code` and `umbral-desktop`.
