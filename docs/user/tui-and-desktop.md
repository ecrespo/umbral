# Umbral Code & Umbral Desktop Guide

Umbral ships two first-class interactive clients over the same `umbrald` daemon:
- **`umbral-code`** (**Umbral Code**): a fast terminal client built with Bubble Tea v2 and `libghostty-vt`, designed for keyboard-first coding directly inside any terminal emulator.
- **`umbral-desktop`** (**Umbral Desktop**): a native pure-Go Fyne v2 window (OpenGL/X11/Wayland on Linux, Cocoa on macOS, Win32 on Windows — zero WebView/WebKitGTK/WebView2) with Umbral's dark theme, drag-and-drop context, visual `/context` inspection, per-hunk worktree review, and full CRUD panels for Agents, Hooks, MCPs, Skills, Providers, Traces, and Usage.

Both clients stay thin: `umbrald` owns all PTYs, command blocks, workspaces, agent threads, hooks, and worktrees. Closing either client leaves your sessions alive, and both reconnect seamlessly across a live daemon handoff (`umbrald --takeover`).

---

## 1. Umbral Code (`umbral-code`)

Launch Umbral Code:

```bash
umbral-code [--mode ask|normal|auto-edit|auto] [--socket PATH] [--daemon-path PATH] [--no-autostart] [--no-onboarding] [--resume] [--version]
```

> **macOS Conflict-Free Keymap (`darwin`):** Because macOS binds `F1`/`F2` to display brightness, `Ctrl+Space` to input source switching, and `Option` (`⌥`) to Unicode symbols/dead keys instead of `Alt`, `umbral-code` on macOS automatically enables **`ctrl+f`** to toggle Shell ↔ Agent and **`ctrl+k <letter>`** as a leader chord mirroring every `alt+<letter>` shortcut below (for example `ctrl+k m` for Models, `ctrl+k p` for Providers, `ctrl+k k` for the Command Palette, `ctrl+k o` to cycle permission mode, `ctrl+k y` to copy the last command block, `ctrl+k ↑/↓` to switch threads, and `ctrl+k x` for terminal takeover). All standard `f2`/`ctrl+space`/`alt+*` bindings remain active as fallbacks, while Linux and Windows stay completely unchanged.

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
| `alt+o` | Cycle thread permission mode (`normal → auto-edit → ask`; `ctrl+k o` on macOS) |
| `ctrl+alt+<key>` | Run an installed declarative plugin key binding |
| `ctrl+q` | Quit `umbral-code` (sessions stay alive in `umbrald`) |

### Agent Panel Shortcuts & Slash Commands

When focused in the agent panel (`f2` / `ctrl+space`):

| Input / Shortcut | Action |
|---|---|
| `enter` | Send prompt (creates a thread on first message) |
| `up` / `down` | Navigate prompt history (or threads when history is empty; `alt+up` / `alt+down` or `ctrl+k ↑/↓` on macOS always switch threads) |
| `ctrl+u` / `ctrl+d` (`pgup` / `pgdn`, `shift+↑/↓`) | Scroll the agent transcript up/down (`esc` snaps back to live bottom; `/mouse` toggles optional trackpad wheel capture while keeping native mouse select & copy by default) |
| `shift+tab` | Cycle active thread permission mode (`normal → auto-edit → ask`) |
| `!<command>` | Run `<command>` directly in the focused shell pane from the agent prompt without starting an LLM turn |
| `/auto` / `/mode [ask\|normal\|auto-edit]` | Switch or cycle the thread permission mode live |
| `/budget [+200k\|500k]` / `/fork [prompt]` | Extend the active thread's token budget, or fork with a fresh budget (optionally sending `prompt` immediately to the forked child) |
| `/copy` / `/copy cmd` | Copy the last assistant response or last fenced command block to the OS clipboard (`ctrl+k y` on macOS) |
| `/models` / `/providers` / `/mcp` / `/traces` / `/usage` | Open the corresponding overlay directly from the chat composer |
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
   - **Workspaces mode (`REQ-DSK-018`):** compact workspace list showing readable folder/label, tab count, active highlight, attention badge, `⋮` actions menu (**New Tab**, **Rename Workspace…**, **Close Workspace**), and **`+ New Workspace`** modal.
   - **Activity mode (`REQ-DSK-015`):** urgency-sorted triage ranking all active threads and panes **`blocked → working → done`** with 1-click focus that preserves unsent chat drafts.
3. **Center pane area (`REQ-DSK-018`, `REQ-DSK-019`):**
   - Persistent horizontal **Terminal Tab Bar** above the panes (stays visible even when the left sidebar is collapsed) with live attention/progress badges, `+ Tab`, inline Rename (`✎`), safe-close (`×`), and quick `Split H` / `Split V` buttons.
   - Native `libghostty-vt` terminals with recursive horizontal/vertical splits, distinct focused-pane accent highlight, debounced split-divider ratio persistence (`pane.resize`), pane-header `🔗` thread-link toggle, scrollback search bar (`Ctrl+Shift+F`), OSC 133 jump-to-prompt (`Ctrl+Shift+↑`/`↓`) with 1-click **Send to Agent**, and active listening TCP port badges.
4. **Right sidebar tabs:**
   - **Threads (`REQ-DSK-020`, `REQ-DSK-021`):** grouped with **Pinned** at top (outside date grouping) followed by execution-date sections (`Today`, `Yesterday`, `Previous 7 Days`, `Previous 30 Days`, `Older`, EN/ES), dynamic auto-title from the first user prompt alongside compact thread ID, `⋮` menu (**Pin/Unpin**, **Rename**, **Delete**), scope filter (`All Workspace | Current Tab | Focused Terminal`), 1:N **Bound Terminals** chip bar (`[w1:p1 ★ ×] [+ Link Terminal]`, 1-click jump across tabs, `/terminals`), **Live Agent Terminal** split viewer (`🖥` button showing `run_command` execution in real time with `Take Over` / `Hand Back`), inline approval cards (hunk-selectable diffs), live `Threads (⚠ N)` badge, Provider/Model/Mode selectors, **`Context`** button, **`+ Add Context`**, **`This Computer` / `SSH Host`**, and persisted per-thread unsent drafts.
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
| `Ctrl+B` (`Cmd+B` on macOS) | Collapse / expand left workspace rail (horizontal terminal tab bar stays visible) |
| `Ctrl+Shift+T` / `Ctrl+Shift+W` | Create a new terminal tab / safe-close the active terminal tab |
| `Ctrl+Tab` / `Ctrl+Shift+Tab` | Cycle next / previous terminal tab in the active workspace |
| `Alt+1` … `Alt+9` | Jump directly to terminal tab 1…9 |
| `Ctrl+Shift+D` / `Ctrl+Shift+E` | Split focused pane horizontally (Right) / vertically (Down) |
| `Ctrl+Alt+←/→/↑/↓` | Move focus spatially between split panes |
| `Ctrl+K` or `Ctrl+Shift+P` | Open fuzzy **Command Palette** (workspaces, tabs, panes, splits, threads, `/agents`, `/hooks`, `/index`, `/settings`, `/onboarding`, `/context`, `/compact`) |
| `Ctrl+Shift+F` | Open terminal scrollback & command block search bar |
| `Ctrl+Shift+↑` / `Ctrl+Shift+↓` | Jump between OSC 133 command blocks |
| `Ctrl+Shift+I` | Open read-only **Terminal & Protocol Inspector** (VT frame, OSC 7501/9;4, ports, SSH forwards) |
| `Ctrl+Enter` (`Cmd+Enter`) | Send message from chat composer (plain `Enter` inserts a newline) |
| Drag & Drop local files/folders/images | Drop onto chat composer to attach context chips (folders prompt for `[RO]`/`[RW]`), or onto a local terminal pane for shell-escaped paths |

### Security Properties of the Desktop Bridge

- `internal/desktop.Bridge` exposes only an explicit allowlist of protocol methods; every mutating or trust-pinning action requires explicit user interaction.
- All untrusted daemon and PTY metadata is sanitized (`SanitizeLine` / `SanitizeMultiline`, stripping ANSI control and Unicode bidi runes) and rendered as native Fyne widgets with zero HTML/JavaScript execution surface.

### Rich Chat, Multimodal Audio/Video, Voice Notes & Downloadable Artifacts (`DD-043`)
- **Formatted Markdown & Clean Copy:** Assistant and compacted-summary responses render as formatted Markdown (headings, bold/italic, lists, inline and fenced code blocks, quotes, clickable links) while every row's **Copy** button copies the exact unmodified raw Markdown source.
- **Inline Image Thumbnails & Lightbox:** User messages carrying image attachments display clickable `96×72` thumbnails directly inside the chat history (both immediately on send and after reload). Clicking a thumbnail opens a modal preview lightbox with a native **Save as…** button.
- **Audio, Video & Voice Notes (`🎙`):**
  - Attach `audio` (`wav`, `mp3`, `ogg`, `flac`, `m4a`, `webm`; `<= 20 MiB`, max 2/turn) and `video` (`mp4`, `webm`, `mov`; `<= 32 MiB`, max 1/turn) via `+ Add Context`, Drag & Drop, or clipboard paste. Supported multimodal providers (Gemini for audio & video; OpenAI/OpenRouter for WAV/MP3) receive the binary media directly; unsupported models fail fast with clear model guidance.
  - Click **🎙** in the composer toolbar to record a 16 kHz mono WAV voice note using OS-native tools (`pw-record`/`arecord`/`ffmpeg` on Linux, `ffmpeg` on macOS/Windows), with live elapsed timer, **Stop**, and **Cancel**.
  - Audio clips play inline in the chat (`▶ Play / ⏹ Stop`, elapsed timer, **Save as…**). Video clips display a cached `ffmpeg` poster thumbnail with duration badge, **▶ Play** (`ffplay` / native OS media player), and **Save as…**.
- **Downloadable Thread Artifacts (`publish_artifact`):** When the agent generates a deliverable (HTML/Reveal/PPTX/PDF presentation, Markdown/PDF report, SVG/PNG diagram, CSV/XLSX spreadsheet, or generated media) and calls `publish_artifact`, the daemon stores an immutable copy under `$XDG_DATA_HOME/umbral/artifacts/<thread_id>/`. `umbral-desktop` renders an inline artifact card in the chat and a collapsible **Artifacts (N)** tray with **Open** and **Download / Save as…** buttons.
