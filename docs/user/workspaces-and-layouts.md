# Workspaces and Layouts

Umbral organizes terminal sessions into a durable hierarchy owned by `umbrald`: **workspaces → tabs → split panes → PTY sessions**. Every client — `umbral-code`, `umbral-desktop`, and `umb` — reads and mutates the same live tree.

## Addressing: `w1`, `w1:t1`, `w1:p1`

Structural objects use short, stable identifiers allocated by the daemon:

| Object | Pattern | Example | Stability |
|---|---|---|---|
| Workspace | `w<n>` | `w1` | Stable for the life of the workspace; never reused while alive. |
| Tab | `w<n>:t<m>` | `w1:t2` | Scoped to its workspace. |
| Pane | `w<n>:p<m>` | `w1:p3` | Scoped to its workspace. After a pane moves, its previous ID remains valid as an alias. |

Inside any shell started by Umbral, `umbrald` exports `UMBRAL_WORKSPACE_ID`, `UMBRAL_PANE_ID`, and `UMBRAL_SESSION_ID` so scripts and tools know where they are running.

## Managing workspaces, tabs, and panes from `umb`

```bash
# Create a workspace rooted at ~/src/api
umb workspace create ~/src/api --label api --tab-label dev

# List all workspaces (or add --json for scripting)
umb workspace list

# Add a tab and split its first pane horizontally (right) and vertically (down)
umb tab create w1 --label ops
umb pane split w1:p1 --direction right --ratio 0.6 --cwd ~/src/api
umb pane split w1:p2 --direction down --ratio 0.5 -- git status -sb

# Focus, rename, or close nodes
umb pane rename w1:p2 tests
umb pane focus w1:p1
umb workspace rename w1 backend
umb tab close w1:t2
```

When you pass a command after `--` to `umb pane split`, Umbral launches that command instead of an interactive shell. Command panes are marked with `integration: none` because they do not run a shell prompt with OSC 133 hooks.

## Portable layouts

Any tab's split geometry — directions, ratios, working directories, labels, and optional pending commands — can be exported as portable JSON and applied to any workspace (even on another machine):

```bash
# Export the active tab (or a specific tab ID) as JSON for `layout apply`
umb layout export w1:t1 --json > layout-dev.json

# Apply the layout as a new tab in workspace w1
umb layout apply w1 --from layout-dev.json --tab-label dev-copy

# Pipe directly from export to apply
umb layout export w1:t1 --json | umb layout apply w2 --from - --tab-label mirrored
```

### Portable paths and safety defaults

- Working directories inside a layout are resolved against the target environment; a path that does not exist falls back cleanly rather than crashing the workspace.
- **Pending commands never auto-run:** If a layout includes a pane `command`, Umbral starts the user's shell and types the command at the prompt (ANSI-C quoted so metacharacters stay literal) **without pressing Enter**. You inspect the line and press Enter yourself.
- **Environment variables require explicit consent (`--with-env`):** A layout may declare pane environment variables, which could otherwise execute code on shell startup (for example `BASH_ENV`, `ENV`, `ZDOTDIR`, or `LD_PRELOAD`). By default, `umb layout apply` ignores layout `env` maps; pass `--with-env` only for layouts you trust.

## Daemon restarts and recovery

When `umbrald` stops and starts again (for example after a reboot):

1. It restores the workspace, tab, and split-pane hierarchy from SQLite and keeps your previous focus.
2. Each pane gets a fresh interactive shell in its saved working directory.
3. Any stored pane command comes back **pending** (typed at the prompt, never executed automatically).
4. Recent scrollback history is restored only if you opt in via `[experimental] pane_history = true` in `config.toml` (off by default).

## Live PTY handoff (`umbrald --takeover`)

When upgrading `umbrald` on Linux or macOS, you can replace a running daemon **without killing open shells or TUI sessions**:

```bash
umbrald --takeover
```

```mermaid
sequenceDiagram
  participant New as "New umbrald (--takeover)"
  participant Old as "Running umbrald"
  participant Client as "umbral-code / umbral-desktop"

  New->>Old: Request live handoff over control socket
  Old-->>New: Transfer open PTY master FDs (SCM_RIGHTS) + live state
  New->>New: Re-open SQLite + bind socket
  Old->>Client: Close old connection
  Client->>New: Auto-reconnect + session.snapshot
```

What survives a live handoff:

- Every open PTY master file descriptor is passed over Unix `SCM_RIGHTS` and adopted by the new daemon.
- Running foreground programs (`vim`, `htop`, SSH sessions, compilers) keep running uninterrupted.
- Connected `umbral-code` and `umbral-desktop` clients automatically reconnect and re-sync via `session.snapshot`.

What to know about live handoff:

- **Exit codes of adopted processes:** Because the child processes were spawned by the previous `umbrald` process, the new daemon cannot `waitpid()` on them; when an adopted process eventually exits, `session.exited` reports `exit_code: null`.
- **Linux `systemd --user` caveat:** Under `systemd --user`, `KillMode=process` keeps the unit alive, or stopping the service kills the old daemon; when upgrading under `systemd`, either run a planned `systemctl --user restart umbrald` (which restores workspaces with fresh shells) or invoke `--takeover` only for non-systemd daemons.
- **Not supported on Windows:** `--takeover` relies on POSIX file-descriptor passing (`SCM_RIGHTS`) and is unavailable on Windows.

## Related guides

- [TUI and Desktop Clients](tui-and-desktop.md) — Interactive split, tab, and workspace shortcuts.
- [CLI Reference (`umb`)](../reference/cli.md) — Exact flags for `workspace`, `tab`, `pane`, and `layout`.
- [Daemon & TUI Reference](../reference/daemon.md) — `--takeover`, `--check`, paths, and exit codes.
