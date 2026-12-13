# Umbral Keyboard Shortcuts

## Umbral Code (`umbral-code`)

| Shortcut | Scope | Action |
|---|---|---|
| `f2` / `ctrl+space` / `ctrl+@` | Global | Toggle focus between shell and agent panel |
| `ctrl+t` / `ctrl+n` | Shell | New tab / cycle tabs |
| `ctrl+s` / `ctrl+o` | Shell | Split pane / cycle panes |
| `ctrl+b` / `ctrl+p` / `ctrl+g` | Shell | Toggle block list / jump previous or next block (`ctrl+shift+up/down` also supported) |
| `alt+f` / `alt+a` | Global / Block list | Attach last failed (or selected) `@block:<id>` directly to agent prompt |
| `alt+k` / `f1` / `/palette` | Global / Agent | Open fuzzy Command Palette (actions, panes, threads, skills, slash commands) |
| `alt+w` / `/activity` | Global / Agent | Open Activity Switcher (blocked → working → done threads and panes) |
| `alt+c` / `/context` | Global / Agent | Open visual Context Usage breakdown (dot grid, categories, auto-compact, loaded files, delegated subagents) |
| `alt+g` / `/agents` | Global / Agent | Open Agents & Subagents Manager (CRUD, provider/model/fallback/worktree, import) |
| `/hooks` | Agent composer | Open Declarative Lifecycle Hooks Manager (SHA-256 trust confirmation, dry-run test, CRUD) |
| `/agent <name>` / `Tab` | Agent composer | Switch active primary agent profile (or `Tab` on empty prompt to cycle primary agents) |
| `@agent:<name>` | Agent composer | Delegate a task directly to a named subagent profile |
| `ctrl+a` | Agent panel | Open **+ Add Context** overlay (Folders, Files, Images, Blocks) |
| `alt+m` | Global / Agent | Open Provider & Model picker |
| `alt+p` | Global / Agent | Open Providers & Auth manager (API keys & OAuth) |
| `alt+e` | Global / Agent | Open MCPs & Skills manager |
| `alt+t` | Global / Agent | Open Trace Inspector |
| `alt+u` | Global / Agent | Open Token Usage & Cost overlay |
| `alt+i` / `/about` | Global / Agent | Open About Umbral overlay (version, license, contact) |
| `/index` | Agent composer | Open Local Semantic Code Index overlay (Build / Rebuild / Hybrid Search / Clear) |
| `/settings` | Agent composer | Open interactive categorized Settings overlay (`config.toml` & `models.toml`, live vs. restart) |
| `/onboarding` | Agent composer | Open 5-step Guided Onboarding Setup Wizard (`--no-onboarding` suppresses auto-open) |
| `/skill <name>` | Agent composer | Direct the turn to load and follow a skill |
| `ctrl+y` / `ctrl+r` / `ctrl+l` / `ctrl+x` | Approval | Approve once / thread / always / deny |
| `ctrl+q` | Global | Quit TUI (daemon and PTY sessions keep running) |

## Fyne Desktop (`umbral-desktop`)

| Control / Shortcut | Action |
|---|---|
| Click **Umbral logo** (top bar) | Open localized About Umbral dialog (`en`/`es`) + Copy Diagnostics |
| `Ctrl+B` or `«` / `»` button | Collapse / expand left workspace sidebar (horizontal terminal tab bar remains visible) |
| `Ctrl+Shift+T` / `Ctrl+Shift+W` | New terminal tab / safe-close active terminal tab |
| `Ctrl+Tab` / `Ctrl+Shift+Tab` / `Alt+1..9` | Cycle or jump directly between open terminal tabs |
| `Ctrl+Shift+D` / `Ctrl+Shift+E` | Split focused pane horizontally (Right) / vertically (Down) |
| `Ctrl+Alt+←/→/↑/↓` | Move focus spatially between split panes |
| `Ctrl+K` / `Ctrl+Shift+P` (`Cmd` on macOS) | Open fuzzy Command Palette (workspaces, tabs, panes, splits, threads, actions) |
| `/terminals` or `+ Link Terminal` / `🔗` | Link 1..N user terminal panes to a thread (read-only `read_pane`) or toggle Live Agent Terminal split (`🖥`) |
| `Ctrl+Shift+F` | Open terminal scrollback & block output search bar |
| `Ctrl+Shift+↑` / `Ctrl+Shift+↓` | Jump between OSC 133 command blocks + 1-click **Send to Agent** (`@block:<id>`) |
| `Ctrl+Shift+I` | Open read-only Terminal & Protocol Inspector (VT frame, OSC 7501/9;4, ports, SSH forwards) |
| `Workspaces` / `Activity` rail toggle | Switch left rail between workspace tree and urgency-sorted Activity triage (`blocked → working → done`) |
| Drag & Drop local files/folders/images | Drop onto chat composer to attach context chips (1-by-1 write approval for folders), or onto local terminal for shell-escaped paths |
| `Ctrl+Enter` (`Cmd+Enter` on macOS) | Send prompt in agent composer |
| `/context` or **Context** button | Open visual Context Usage modal (proportional dot grid, categories, auto-compact, loaded files, subagent worktree jump, 1-click Compact) |
| `/agents` / `/hooks` / `/agent <name>` / `@agent:<name>` | Manage agent profiles, trust-pin/dry-run hooks, switch thread profile, or delegate to a named subagent |
| `/index` | Open Local Semantic Code Index modal (Build / Rebuild / Hybrid Search / Clear) |
| `/settings` / `/onboarding` | Open full-schema categorized Settings tab or 5-step Onboarding Setup Wizard modal |
| `+ Add Context` button | Attach Files, Folders (Repositories), Images, `@ Mentions`, `/ Actions` (including `/skill`) |
| Click `[RO]` / `[RW]` on folder chip | Toggle 1-by-1 write approval for that attached repository |
| Right-hand tabs | `Threads`, `Worktrees`, `Files`, `MCP`, `Skills`, `Agents`, `Hooks`, `Providers`, `Usage`, `Traces & Evals`, `Blocks`, `Settings` |
