# TUI and Desktop Clients

Umbral ships two interactive clients over the same `umbrald` daemon:
- **`umbral-code`**: a fast terminal client built with Bubble Tea v2 and `libghostty-vt`.
- **`umbral-desktop`**: a native pure-Go Fyne v2 window (OpenGL/X11/Wayland on Linux, Cocoa on macOS, Win32 on Windows — zero WebView/WebKitGTK/WebView2) with Umbral's dark theme by default, per-hunk diff review, a file tree editor, and MCP digest-pinned trust.

Both clients stay thin: `umbrald` owns all PTYs, blocks, workspaces, and agent threads. Closing either client leaves your sessions running, and both automatically reconnect across a live daemon handoff (`umbrald --takeover`).

---

## `umbral-code`

Start the TUI:

```bash
umbral-code [--socket PATH] [--daemon-path PATH] [--no-autostart] [--version]
```

### Terminal mode shortcuts

All control chords below are handled by `umbral-code`; every other keystroke goes straight to the focused shell.

| Shortcut | Action |
|---|---|
| `ctrl+t` | Open a new tab |
| `ctrl+n` | Switch to the next tab |
| `ctrl+s` | Split the current pane |
| `ctrl+o` | Focus the next pane |
| `ctrl+b` | Toggle the block list sidebar |
| `ctrl+p` | Jump to the previous command block |
| `ctrl+g` | Jump to the next command block |
| `alt+a` | Attach the selected block to the agent panel (when block list is open) |
| `alt+s` | Accept an Active AI suggestion on a failed command (when shown) |
| `ctrl+space` | Toggle the agent panel (switch between terminal and agent mode) |
| `ctrl+alt+<key>` | Run an installed plugin's key binding (types its command at the shell prompt) |
| `ctrl+q` | Quit `umbral-code` (sessions remain alive in `umbrald`) |

### Agent panel shortcuts

When the agent panel is open (`ctrl+space`):

| Shortcut | Action |
|---|---|
| `up` / `down` | Select a thread in the focused workspace |
| `enter` | Send the typed prompt to the selected thread (or create one if none exists) |
| `ctrl+c` | Cancel the running turn (or clear the current input if idle) |
| `ctrl+]` | **Take over** the selected thread's terminal; press `ctrl+]` again to hand it back |
| `ctrl+w` | Inspect the next **held (untrusted)** MCP server's tools and digest |
| `ctrl+v` | Trust the MCP server whose full tool list is currently displayed (pinned to its digest) |
| `esc` | Close MCP tool view, clear input, or close the agent panel |

### Approval shortcuts (in agent mode)

Approvals are intentionally bound to control chords — never bare letters — so typing a message cannot accidentally approve a write or persist a rule when an approval arrives:

| Shortcut | Decision | Scope |
|---|---|---|
| `ctrl+e` | Toggle the unified diff preview | — |
| `ctrl+y` | Approve | `once` |
| `ctrl+r` | Approve | `thread` (remembered for this thread) |
| `ctrl+l` | Approve | `always` (persisted rule) |
| `ctrl+x` | Deny | `once` |

### Thread terminal take-over (`ctrl+]`)

When a thread is running an interactive command (or paused on one), pressing `ctrl+]` in the agent panel hands the thread's PTY to you and locks the agent out (`taken_over`). Every key — including `ctrl+c` — goes directly to that terminal until you press `ctrl+]` again to hand control back. If the shell is back at its prompt on hand-back, any unentered text left on the line is cleared before the agent resumes.

### Extensions & MCP trust in the TUI

The agent panel shows configured MCP servers (`mcp:`) and installed skills (`skills:`). An untrusted MCP server is marked with its held tools. Press `ctrl+w` to inspect every tool's name, description, and input schema together with its `sha256:` digest, then press `ctrl+v` to pin trust to that exact digest. If the listing is too tall to fit the panel without truncation, `ctrl+v` is disabled and the panel instructs you to use `umb mcp trust NAME` instead.

### Active AI suggestions

When `[active_ai] enabled = true` in `config.toml`, a failed shell command produces a one-line fix suggestion from the first **local** model in `[classes] fast` (never sent to a remote provider). Press `alt+s` to insert the suggestion at the prompt.

---

## `umbral-desktop` (Fyne v2)

Launch the desktop window:

```bash
bin/umbral-desktop
```

The window layout has three regions:
1. **Left sidebar — Workspace tree:** browse, create, focus, and switch workspaces, tabs, and split panes.
2. **Center — Live terminals:** libghostty-rendered panes with click-to-focus, resize sync, and live handoff reconnection.
3. **Right sidebar — Tabs:**
   - **Threads:** lists threads in the focused workspace with attention state (`idle`, `working`, `blocked`, `done`), `queued` badge, worktree ID, pending approval count, and confinement/egress disclosures (`confined`, `unconfined`, `unobserved`). Supports creating threads, sending prompts, and cancelling turns.
   - **Approvals:** shows pending tool approvals with per-hunk checkboxes (`hunks_selectable`) so you can approve all hunks or only the checked hunks (`once`).
   - **Worktrees:** lists worktrees for the focused workspace. Clicking **Diff** shows every file and hunk with checkboxes:
     - Uncheck unwanted hunks and click **Reject unchecked** (`worktree.reject_hunks`) to revert them in the worktree before merging.
     - If the diff adds or modifies any file under the repository's `core.hooksPath` or named by `core.fsmonitor`, a red warning banner appears above the diff, each offending file header is marked, and the **Merge** confirmation dialog repeats the warned paths.
     - **Merge** lands the exact reviewed revision as a single squash commit.
   - **Files:** browse the active worktree's file tree (changed files highlighted), view files, and edit text files up to 1 MiB with optimistic SHA-256 locking (`worktree.write_file`).
   - **Blocks:** inspect recent command blocks for the focused pane.
   - **MCP:** badge displays the count of untrusted servers with held tools. Click **Show tools** to inspect sanitized tool names, descriptions, schemas, and the pinned `sha256:` digest, then click **Trust these tools** to trust that exact digest.

### Security properties of the desktop bridge

- `internal/desktop.Bridge` exposes only an explicit allowlist of protocol methods (`desktop.Methods`); configuration, rule keys, skills, and adding/removing MCP servers remain CLI-only (`umb`).
- Trusting an MCP server goes through dedicated `McpTools` / `TrustMcp` bridge methods that verify the digest drawn on screen matches the last listing handed to `MCPView` and disarm immediately on `CONFLICT` or error.
- All untrusted daemon and PTY metadata (block commands, tool names/descriptions/schemas, notifications) is sanitized (`SanitizeLine` / `SanitizeMultiline`, stripping control and Unicode bidi format runes) and rendered as native Fyne widgets with zero HTML/JavaScript execution surface.
