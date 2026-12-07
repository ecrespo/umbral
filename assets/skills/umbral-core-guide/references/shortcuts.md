# Umbral Keyboard Shortcuts

## Bubble Tea TUI (`umbral-tui`)

| Shortcut | Scope | Action |
|---|---|---|
| `f2` / `ctrl+space` / `ctrl+@` | Global | Toggle focus between shell and agent panel |
| `ctrl+t` / `ctrl+n` | Shell | New tab / cycle tabs |
| `ctrl+s` / `ctrl+o` | Shell | Split pane / cycle panes |
| `ctrl+b` / `ctrl+p` / `ctrl+g` | Shell | Toggle block list / jump previous or next block |
| `alt+a` | Block list | Attach selected `@block:<id>` to agent prompt |
| `ctrl+a` | Agent panel | Open **+ Add Context** overlay (Folders, Files, Images, Blocks) |
| `alt+m` | Global / Agent | Open Provider & Model picker |
| `alt+p` | Global / Agent | Open Providers & Auth manager (API keys & OAuth) |
| `alt+e` | Global / Agent | Open MCPs & Skills manager |
| `alt+t` | Global / Agent | Open Trace Inspector |
| `alt+u` | Global / Agent | Open Token Usage & Cost overlay |
| `alt+i` / `/about` | Global / Agent | Open About Umbral overlay (version, license, contact) |
| `/skill <name>` | Agent composer | Direct the turn to load and follow a skill |
| `ctrl+y` / `ctrl+r` / `ctrl+l` / `ctrl+x` | Approval | Approve once / thread / always / deny |
| `ctrl+q` | Global | Quit TUI (daemon and PTY sessions keep running) |

## Fyne Desktop (`umbral-desktop`)

| Control / Shortcut | Action |
|---|---|
| Click **Umbral logo** (top bar) | Open localized About Umbral dialog (`en`/`es`) + Copy Diagnostics |
| `Ctrl+B` or `«` / `»` button | Collapse / expand left workspace sidebar |
| `+ Add Context` button | Attach Files, Folders (Repositories), Images, `@ Mentions`, `/ Actions` (including `/skill`) |
| Click `[RO]` / `[RW]` on folder chip | Toggle 1-by-1 write approval for that attached repository |
| Right-hand tabs | `Threads`, `Approvals`, `Worktrees`, `Files`, `MCP`, `Skills`, `Providers`, `Usage`, `Traces & Evals`, `Blocks`, `Settings` |
