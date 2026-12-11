# Delta: Rebranding `umbral-tui` → Umbral Code (`umbral-code`)

- **ID:** `2026-12-rebrand-umbral-code`
- **Date:** 2026-12-11
- **Status:** `RATIFIED` (approved by user prior to `v0.1.0`)
- **Design Decision:** `DD-034`
- **Related REQs:** `REQ-TUI-001`, `REQ-TUI-007`, `REQ-TUI-009`, `REQ-PKG-001`…`017`

## Context

Prior to cutting `v0.1.0`, Umbral's product suite had a generic binary name (`umbral-tui`) for the interactive Bubble Tea v2 terminal/coding client. Renaming it cleanly to **Umbral Code** (`umbral-code`) establishes an unmistakable three-tier product lineup before any public release packages exist:

- `umbrald` — shared local-first daemon
- `umbral-desktop` — **Umbral** (Fyne v2 desktop client)
- `umbral-code` — **Umbral Code** (Bubble Tea v2 interactive terminal/coding client)
- `umb` — non-interactive scriptable CLI

## Decisions

1. Move `cmd/umbral-tui/` to `cmd/umbral-code/` and ship the binary as `umbral-code` (`umbral-code.exe` on Windows) across all build scripts, `Taskfile.yml`, GitHub Actions workflows, and all 8 distribution packagers (`.deb`, `.rpm`, Flatpak, Snap, AppImage, macOS `.dmg`, Windows `.exe`/installer, and `.tar.gz`).
2. Identify the interactive terminal client as **Umbral Code** in its terminal window title (`Umbral Code — <cwd>` / `Umbral Code`), startup welcome banner, empty agent card, and `/about` overlay (`REQ-TUI-009`).
3. Keep `client_kind: "tui"` on the JSON-RPC v1 wire (`protocol_version = 1`) so zero protocol changes or breaking wire changes are introduced.
