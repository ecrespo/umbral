# Delta `2026-12-session-recording`

- **Date:** 2026-12-07
- **Status:** Ratified (Tech Lead explicit approval on 2026-12-07: terminal asciicast v2 + correlated agent session recording with streaming secret redaction, `capture_input=false` default, open-format exports, Desktop/TUI/CLI controls)
- **Scope:**
  1. **SQLite Migration `0018_recordings.sql` & Core Module (`internal/recordings`, `REQ-REC-001`, `REQ-REC-002`, `REQ-REC-005`):**
     - Adds `recordings` table (`rec_` ULID prefix) storing `kind` (`terminal` | `agent` | `combined`), `session_id`, `thread_id`, `workspace_id`, `title`, `state` (`recording` | `paused` | `stopped`), `cast_path`, `agent_path`, `cols`, `rows`, `capture_input` (`0` default), `started_at`, `ended_at`, `duration_ms`, `bytes_written`, `event_count`, `redaction_count`.
     - Subscribes non-blockingly to `bus.Bus` (`session.output`, `session.resized`, `session.exited`, `block.started`, `block.closed`, `thread.delta`, `thread.tool_call`, `approval.requested`, `thread.turn_finished`, `thread.plan_updated`, `context.compacted`), writing standard asciicast v2 (`.cast`, mode `0600`) with agent step markers (`"m"`) and `.agent.jsonl` timelines.
     - Scrubs every PTY chunk through a sliding-window streaming redactor (512-byte overlap + ANSI SGR stripping) and every agent event through the active `security.Redactor` before writing to disk and on export; enforces configurable `max_bytes_per_recording` (default 100 MiB) with clean auto-stop.
     - Finalizes orphaned `recording`/`paused` rows on daemon startup and when a recorded session exits.
  2. **Exporters, JSON-RPC API & CLI (`REQ-REC-003`):**
     - Exports `cast` (asciicast v2), `markdown` (chronological agent + block transcript), `jsonl` (redacted agent timeline), and `bundle` (`.tar.gz` containing `.cast`, `.agent.jsonl`, `transcript.md`, and SHA-256 `manifest.json`).
     - Adds JSON-RPC methods `recording.start`, `recording.stop`, `recording.pause`, `recording.resume`, `recording.list`, `recording.get`, `recording.export`, `recording.delete` (§5.56; mutating methods `userOnly: true`), notification `recording.state_changed` (§6), and CLI `umb record start|stop|pause|resume|list|show|export|delete`.
  3. **Desktop & TUI Controls (`REQ-REC-004`):**
     - Desktop: top-bar `● REC` / `■ Stop` live timer button + Recordings dialog/view (list, pause/resume, export, delete, `en`/`es`).
     - TUI: `alt+r` / `/record start|stop|status` + live `[● REC MM:SS]` indicator.
- **Architecture:** `DD-031` in `specs/technical/umbral-architecture.md`.
- **Tasks:** `T-REC-01` … `T-REC-06` in `specs/tasks/umbral-hardening-tasks.md`.
