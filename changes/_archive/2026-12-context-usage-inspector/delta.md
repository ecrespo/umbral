# Delta `2026-12-context-usage-inspector`

- **Date:** 2026-12-11
- **Status:** Approved & folded (Tech Lead standing instruction for per-task F2 deltas)
- **Design Decision:** `DD-037`
- **API Version:** `v1.79` (additive within `protocol_version = 1`)
- **Tasks:** `T-TUX-13`
- **Requirements:** `REQ-CTX-008`

## Summary

Adds live, read-only Context Usage inspection for any native Umbral agent thread across daemon, JSON-RPC API, CLI (`umb thread context`), **Umbral Code** (`umbral-code` — `/context`, `Alt+C`, Command Palette), and **Umbral Desktop** (`umbral-desktop` — `/context`, header `Context` trigger, Command Palette):

1. **Daemon & API (`thread.context`, API v1.79 §5.60):**
   - Read-only RPC callable by `cli`, `tui`, and `desktop` (no `userOnly` restriction; never mutates messages or triggers model calls).
   - Computes per-category estimated token counts from the thread's real prompt assembly (`SystemInput`, `Tools`, `rebuildHistory`, `Summary`, `WorkspaceContext`, `Budget`): `user_messages`, `agent_responses`, `tool_calls`, `system_prompt`, `system_tools`, `rules`, `workspace`, `skills`, `mcp_tools`, `compaction_summary`, and `free_space`.
   - Reports model name/class, context window tokens, reserve tokens, auto-compact threshold (`effectiveCompactionWindow` + `[agents] compact_threshold_tokens` override hint), thread token budget usage, and itemized lists of loaded skill files (`skill_files`), auto-loaded rules files (`system_files`), and attached workspace context items (`workspace_files`).
2. **Umbral Code (`internal/tui/context_view.go`):**
   - Visual Context Usage overlay opened via `/context`, `Alt+C`, or Command Palette, rendering a proportional color-coded dot/hollow-square grid (`●` per category, `□` free space), right-hand category breakdown with token counts & percentages, auto-compact settings, itemized loaded skill/rules/workspace files, and `[c] Compact / [r] Refresh / [Esc] Close` actions.
3. **Umbral Desktop (`cmd/umbral-desktop/fyneapp/context_usage.go`):**
   - Visual Context Usage modal opened via `/context`, the thread header `Context` button, or Command Palette (`Ctrl+K`), rendering a custom Fyne canvas dot/square grid colored per category, model & auto-compact summary, color-coded category legend, scrollable loaded skill/rules/workspace file breakdown, and `Compact now` / `Refresh` / `Close` buttons.
