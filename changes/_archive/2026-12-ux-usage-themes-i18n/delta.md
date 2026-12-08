# Delta `2026-12-ux-usage-themes-i18n`

- **Date:** 2026-12-06
- **Status:** Ratified (Tech Lead explicit directive to implement UX & observability features across CLI, TUI, and Desktop)
- **Scope:**
  1. Per-provider & per-model token usage and cost reporting (`usage.summary` over existing SQLite `usage` table, `umb usage`, `umbral-tui` `alt+u` overlay, and `umbral-desktop` `Usage` tab) — `REQ-OBS-006`.
  2. Theme presets (`Umbral Dark`, `Umbral Light`, `High Contrast`, `Nord`, `Solarized Dark`, `Dracula`) + custom accent hex color in `umbral-desktop` persisted in `config.toml` (`[desktop]`) — `REQ-DSK-006`.
  3. Live multi-language UI (`en`, `es`, extensible catalog) + `Settings` tab in `umbral-desktop` persisted in `config.toml` (`[desktop]`) — `REQ-DSK-007`.
  4. Collapsible left workspace sidebar toggle button (`«` / `»`) + shortcut (`Ctrl+B` / `Cmd+B`) in `umbral-desktop` — `REQ-DSK-008`.
- **Architecture:** `DD-026` in `specs/technical/umbral-architecture.md`. Zero SQLite schema migrations required (`usage` table already records `provider`, `model_id`, `in_tokens`, `out_tokens`, `cost_micro_usd`, `status`, `created_at`).
- **Tasks:** `T-UX-01` … `T-UX-05` in `specs/tasks/umbral-hardening-tasks.md`.
