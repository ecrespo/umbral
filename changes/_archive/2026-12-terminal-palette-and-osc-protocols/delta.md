# Delta `2026-12-terminal-palette-and-osc-protocols`

- **Status:** Approved (per Tech Lead approval of Phase A SDD plan `v0.1.x` — Quick Wins & Native OSC 7501/9;4)
- **Date:** 2026-12-11
- **Design Decision:** `DD-035`
- **API Version:** `1.77` (additive within `protocol_version = 1`; zero new RPC methods; zero database migrations)
- **Tasks:** `T-TUX-01`, `T-TUX-02`, `T-TUX-03`, `T-TUX-04`, `T-TUX-05`, `T-TUX-06`
- **Requirements:** `REQ-INT-007`, `REQ-INT-008`, `REQ-DSK-012`, `REQ-DSK-013`, `REQ-DSK-014`, `REQ-TUI-010`, `REQ-TUI-011`

## Decisions

1. **Native OSC 7501 (`REQ-INT-007`):** `internal/sessions/domain/osc_status.go` parses `ESC ] 7501 ; <key=val;...> BEL/ST` (and bare state tokens) emitted by CLIs or external coding agents inside managed PTYs, sanitizing `message` (max 240 printable runes, control sequences stripped) and `agent` (max 80 runes). The daemon forwards parsed status events to `internal/integrations` under source `osc:7501` (mapping `error` → `blocked` for attention urgency), strictly obeying `REQ-INT-006` (never displacing Umbral's own agent on a thread pane). Clearing (`state=clear|none`) releases `osc:7501`.
2. **Native OSC 9;4 Progress (`REQ-INT-008`):** `internal/sessions/domain/osc_status.go` parses ConEmu/Ghostty `ESC ] 9 ; 4 ; <st> [; <pr>] BEL/ST` (`0=none`, `1=normal`, `2=error`, `3=indeterminate`, `4=paused`, `pr` clamped `0..100`). Live progress is held ephemerally on `liveSession`, attached to `Pane.progress_state` and `Pane.progress_percent` (API §4, omitted when `none`), and announced via `pane.updated` coalesced to ≤10 Hz per pane (always emitting state transitions immediately).
3. **Desktop Command Palette (`REQ-DSK-012`):** `Ctrl+K` / `Ctrl+Shift+P` (`Cmd+K` / `Cmd+Shift+P` on macOS) opens a fuzzy keyboard-navigable overlay over workspaces, tabs, panes, threads, and built-in actions (`/compact`, switch theme, toggle sidebar, toggle recording, open settings, open about) displaying each keybinding.
4. **Desktop Scrollback Search, Block Navigation & Progress (`REQ-DSK-013`):** `Ctrl+Shift+F` opens a non-intrusive search bar over the focused terminal/block output with next/previous match navigation; `Ctrl+Shift+Up/Down` steps through OSC 133 blocks for the focused pane and offers 1-click **"Send to Agent"** attaching `@block:<id>` into the active thread composer; pane headers render a compact `OSC 9;4` progress bar when active.
5. **Desktop Safe Close (`REQ-DSK-014`):** Closing a pane or tab whose latest OSC 133 block is `running` or whose associated thread is actively running prompts for explicit confirmation before invoking `pane.close` / `tab.close`.
6. **Umbral Code Palette, Block-to-Agent & OSC Badges (`REQ-TUI-010`, `REQ-TUI-011`):** `Alt+K` / `F1` (and `/palette` in agent mode, preserving `Ctrl+P` for previous-block jump) opens a fuzzy Command Palette over panes, threads, skills, slash commands, and active keybindings. `Ctrl+Shift+Up/Down` (alongside `Ctrl+P`/`Ctrl+G`) jumps blocks, `Alt+F` attaches the most recent failed (or selected) block `@block:<id>` to the agent composer in one keypress, and the top tab strip renders `OSC 7501` status icons and `OSC 9;4` progress percentages.
