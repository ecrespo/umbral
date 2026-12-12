# Umbral Code & Umbral Desktop Guide

Umbral ships two first-class interactive clients over the same `umbrald` daemon:
- **`umbral-code`** (**Umbral Code**): a fast terminal client built with Bubble Tea v2 and `libghostty-vt`, designed for keyboard-first coding directly inside any terminal emulator.
- **`umbral-desktop`** (**Umbral Desktop**): a native pure-Go Fyne v2 window (OpenGL/X11/Wayland on Linux, Cocoa on macOS, Win32 on Windows — zero WebView/WebKitGTK/WebView2) with Umbral's dark theme, drag-and-drop context, visual `/context` inspection, per-hunk worktree review, and full CRUD panels for Agents, Hooks, MCPs, Skills, Providers, Traces, and Usage.

Both clients stay thin: `umbrald` owns all PTYs, command blocks, workspaces, agent threads, hooks, and worktrees. Closing either client leaves your sessions alive, and both reconnect seamlessly across a live daemon handoff (`umbrald --takeover`).

---

## 1. Umbral Code (`umbral-code`)

Launch Umbral Code:

```bash
umbral-code [--socket PATH] [--daemon-path PATH] [--no-autostart] [--no-onboarding] [--resume] [--version]
```

### Global & Shell Mode Shortcuts

All chords below are claimed by `umbral-code`; every other keystroke goes straight to the focused PTY shell:

| Shortcut | Action |
|---|---|
| `f2` / `ctrl+space` / `ctrl+@` | Toggle focus between **Shell** mode and **Agent** panel |
| `ctrl+t` / `ctrl+n` | Open a new tab / cycle to the next tab |
| `ctrl+s` / `ctrl+o` | Split the current pane / focus the next pane |
| `ctrl+b` | Toggle the OSC 133 command block list sidebar |
| `ctrl+p` / `ctrl+g` | Jump to previous / next command block (`ctrl+shift+up` / `ctrl+shift+down` also supported) |
| `alt+f` / `alt+a` | Attach the last failed (or selected) `@block:<id>` directly into the agent composer |
| `alt+s` | Accept an Active AI one-line fix suggestion on a failed command (when shown) |
| `alt+k` / `f1` | Open the fuzzy **Command Palette** (actions, tabs, panes, threads, skills, slash commands) |
| `alt+w` | Open the **Activity Switcher** (threads & panes sorted `blocked → working → done`) |
| `alt+c` | Open the visual **Context Usage Inspector** (`/context`) |
| `alt+g` | Open the **Agents & Subagents Manager** (`/agents`) |
| `alt+m` | Open the **Provider & Model Picker** |
| `alt+p` | Open the **Providers & Auth Manager** (OS keyring API keys, OAuth login, live test) |
| `alt+e` | Open the **MCPs & Skills Manager** |
| `alt+t` | Open the **Trace Inspector** |
| `alt+u` | Open the **Token Usage & Cost** overlay |
| `alt+h` | Open the **Execution Target** selector (`This Computer` vs `SSH Host`) |
| `alt+r` | Toggle **Session Recording** (`REC`) |
| `alt+i` | Open the **About Umbral Code** overlay |
| `ctrl+alt+<key>` | Run an installed declarative plugin key binding |
| `ctrl+q` | Quit `umbral-code` (sessions stay alive in `umbrald`) |

### Agent Panel Shortcuts & Slash Commands

When focused in the agent panel (`f2` / `ctrl+space`):

| Input / Shortcut | Action |
|---|---|
| `enter` | Send prompt (creates a thread on first message) |
| `up` / `down` | Navigate prompt history (or threads when history is empty; `alt+up` / `alt+down` always switch threads) |
| `ctrl+a` | Open **+ Add Context** overlay (attach Folders, Files, Images, Blocks) |
| `tab` (on empty prompt) | Cycle through enabled primary agent profiles (`REQ-TUI-013`) |
| `ctrl+c` | Cancel running turn (or clear input when idle) |
| `ctrl+]` | **Take over** the thread's live PTY (`taken_over`); press `ctrl+]` again to hand back |
| `ctrl+w` / `ctrl+v` | Inspect next held MCP server's full tool listing & digest / pin trust to that exact digest |
| `/agents` | Open **Agents & Subagents Manager** (CRUD, provider/model/fallback/`local_only`/worktree, foreign import) |
| `/agent <name>` | Switch active thread's agent profile to `<name>` |
| `@agent:<name> <goal>` | Delegate a task directly to subagent profile `<name>` |
| `/hooks` | Open **Declarative Lifecycle Hooks Manager** (SHA-256 trust confirmation `t`→`y`, dry-run test `x`, CRUD) |
| `/context` | Open visual **Context Usage** dot grid, category breakdown, loaded files, and delegated subagents (`c` compacts, `r` refreshes) |
| `/compact [focus]` | Proactively compact thread history into a persisted summary checkpoint |
| `/skill <name> [task]` | Direct the turn to load and apply a skill via `skill_load` |
| `/index` | Open **Local Semantic Code Index** overlay (Build / Rebuild / Hybrid Search / Clear) |
| `/settings` | Open interactive categorized **Settings** overlay (`config.toml` & `models.toml`, live vs. restart badges, validation) |
| `/onboarding` | Open the 5-step **Onboarding Setup Wizard** (Ollama detection, OS Keyring-only API key, defaults) |
| `/activity` / `/palette` / `/target` / `/record` / `/about` | Open corresponding overlays directly from the composer |

### Approval Chords (Never Bare Letters)

Approvals use control chords so typing text can never accidentally approve a tool call:

| Shortcut | Decision | Scope |
|---|---|---|
| `ctrl+e` | Toggle unified diff preview | — |
| `ctrl+y` | Approve | `once` |
| `ctrl+r` | Approve | `thread` |
| `ctrl+l` | Approve | `always` (persisted rule) |
| `ctrl+x` | Deny | `once` |

### Native OSC 7501 & OSC 9;4 Signals

`umbral-code` decodes native terminal progress (`OSC 9;4`) and structured agent status (`OSC 7501`) emitted by running tools, rendering live tab badges (such as spinner/progress %, `blocked`, or `done`) without needing external scripts.

---

## 2. Umbral Desktop (`umbral-desktop`, Pure-Go Fyne v2)

Launch Umbral Desktop:

```bash
umbral-desktop [--no-onboarding]
```

### Window Architecture

1. **Top status bar:** Umbral logo (click for localized About dialog + Copy Diagnostics), sidebar collapse toggle (`«`/`»`), live status/error banner, **`● REC`** & **Recordings** manager, and version readout.
2. **Left rail (`Workspaces | Activity` toggle):**
   - **Workspaces mode:** browse, create, rename, focus, and switch workspaces, tabs, and split panes.
   - **Activity mode (`REQ-DSK-015`):** urgency-sorted triage ranking all active threads and panes **`blocked → working → done`** with 1-click focus that preserves unsent chat drafts.
3. **Center pane area:**
   - Native `libghostty-vt` terminals with split panes, scrollback search bar (`Ctrl+Shift+F`), OSC 133 jump-to-prompt (`Ctrl+Shift+↑`/`↓`) with 1-click **Send to Agent**, and active listening TCP port badges (click to open a localhost-only SSH forward).
4. **Right sidebar tabs:**
   - **Threads:** workspace-scoped threads with inline approval cards (hunk-selectable diffs), live `Threads (⚠ N)` badge for approvals on any thread, Provider/Model/Mode selectors, **`Context`** button (visual dot-grid `/context` modal with subagent worktree jump links), **`+ Add Context`** (Files, Folders with 1-by-1 `[RO]`/`[RW]` chips, Images, `@ Mentions`, `/ Actions`), **`This Computer` / `SSH Host`** target selector, persisted per-thread unsent drafts, and `/agents`, `/hooks`, `/agent <name>`, `@agent:<name>`, `/context`, `/compact` slash commands.
   - **Worktrees:** per-file, per-hunk diff viewer with checkboxes (`Reject unchecked`), red landing warnings when a diff touches `core.hooksPath` or `core.fsmonitor`, and confirmed **Merge** (squash commit) or **Discard**.
   - **Files:** browse the active worktree/workspace tree (changed files highlighted) and edit text files up to 1 MiB with optimistic SHA-256 locking.
   - **MCP:** displays a badge count for held servers; click **Show tools** to inspect sanitized tool names, schemas, and `sha256:` digest before clicking **Trust these tools**.
   - **Skills:** inspect, install, toggle enabled/disabled, and remove `SKILL.md` skills.
   - **Agents (`REQ-DSK-017`):** full CRUD over declarative agent & subagent profiles (`+ New Agent` with Provider/Model, Fallback Chain, `local_only`, `isolation: inherit|worktree`, Runtime `native|acp`, Allowed Tools, System Prompt; foreign import bar for `.claude`/`.gemini`/`.opencode`; `Activate` on thread, `Enable/Disable`, `Delete`).
   - **Hooks (`REQ-DSK-017`):** displays a held-count badge (e.g. `Hooks (1)`) when repository hooks await review; renders SHA-256 trust approval cards (`Trust SHA-256`), inline **`Dry-Run Test`** with redacted decision/output, and `+ New Hook` CRUD (`command`, `prompt` with custom model/`local_only`, `wasm`).
   - **Providers:** manage OS keyring API keys (masked input), OAuth PKCE/Device Code login flows, live connectivity tests, and `config.reload`.
   - **Usage:** token and USD cost breakdowns by period (`today`, `7d`, `30d`, `all`), provider, and model.
   - **Traces & Evals:** inspect redacted local agent trajectories, annotate spans, build eval cases, and compare runs.
   - **Blocks:** inspect recent OSC 133 command blocks for the focused pane and send any block to the agent.
   - **Settings (`/settings`, `REQ-CFG-006`):** categorized full-schema editor covering **Appearance**, **Models & Routing** (live reload), **Agents & Harness**, **Semantic Index & Active AI** (Art. 4 warning on remote embeddings), and **Security, Storage & Advanced** with inline validation, live vs. restart-required badges, **Run Setup Wizard** (`/onboarding`) button, EN/ES localization, and strictly local Git config snapshots/rollback.

### Desktop Keyboard Shortcuts & Drag & Drop

| Control / Shortcut | Action |
|---|---|
| `Ctrl+B` (`Cmd+B` on macOS) | Collapse / expand left workspace rail |
| `Ctrl+K` or `Ctrl+Shift+P` | Open fuzzy **Command Palette** (workspaces, tabs, panes, threads, `/agents`, `/hooks`, `/index`, `/settings`, `/onboarding`, `/context`, `/compact`) |
| `Ctrl+Shift+F` | Open terminal scrollback & command block search bar |
| `Ctrl+Shift+↑` / `Ctrl+Shift+↓` | Jump between OSC 133 command blocks |
| `Ctrl+Shift+I` | Open read-only **Terminal & Protocol Inspector** (VT frame, OSC 7501/9;4, ports, SSH forwards) |
| `Ctrl+Enter` (`Cmd+Enter`) | Send message from chat composer (plain `Enter` inserts a newline) |
| Drag & Drop local files/folders/images | Drop onto chat composer to attach context chips (folders prompt for `[RO]`/`[RW]`), or onto a local terminal pane for shell-escaped paths |

### Security Properties of the Desktop Bridge

- `internal/desktop.Bridge` exposes only an explicit allowlist of protocol methods; every mutating or trust-pinning action requires explicit user interaction.
- All untrusted daemon and PTY metadata is sanitized (`SanitizeLine` / `SanitizeMultiline`, stripping ANSI control and Unicode bidi runes) and rendered as native Fyne widgets with zero HTML/JavaScript execution surface.
