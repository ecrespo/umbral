# Delta — Desktop Auto-Resolved Thread CWD, Missing-CWD Pane Fallback & Autostart Diagnostics

- **ID:** `2026-12-desktop-auto-cwd-and-ux-polish`
- **Date:** 2026-12-08
- **Status:** `APPROVED` (explicit user approval during interactive dogfooding session)
- **Specs touched:** `specs/technical/umbral-architecture.md` (DD-024 refinement, v1.134)
- **Requirements touched:** `REQ-DSK-009`, `REQ-WS-009`, `REQ-SEC-025`, `REQ-TERM-009`, `REQ-WS-003`, `REQ-CLI-003`

## Motivation

Real-world desktop testing of `umbral-desktop` surfaced three friction points:

1. **Redundant `CWD:` field on `Threads` list (`REQ-DSK-009`, `DD-024`/`DD-028`):** Since `DD-028` introduced multi-root `+ Add Context` (folders, files, and images attached inside the conversation), forcing an upfront `CWD:` input before clicking `New thread` is unnecessary and frequently carried stale paths across workspaces.
2. **Stale persisted workspace/pane CWD (`REQ-TERM-009`, `REQ-WS-003`):** When a previously created workspace/pane pointed at a directory that was later deleted (for example under `/tmp`), daemon restore (`Restore`), `CreateTab`, and implicit-CWD `SplitPane` failed with `VALIDATION_ERROR: stat ...: no such file or directory`, leaving panes stuck in `no session`.
3. **Opaque 3 s autostart timeout (`REQ-CLI-003`):** When `umbrald` exited immediately during client autostart (for example refusing a `0664` `models.toml` under `REQ-SEC-037`), `client.Connect` still waited the full `StartTimeout` (3 s) and returned a generic timeout without surfacing the error written to `umbrald.log`.

## Decision

1. **Desktop `Threads` auto-CWD (Option B):** Remove the `CWD:` input row from `umbral-desktop`'s `Threads` list. Clicking `New thread` resolves `cwd` automatically in order: `ssh:<host>` remote CWD → first existing attached `workspace_context` folder → focused pane/workspace `cwd` (only if it exists on disk as a directory) → `$HOME` → `/`. Programmatic `CreateThread(cwd, mode)` retains optional explicit `cwd` expansion without leaking stale `customCWD` across workspaces. Workspace creation in the left rail keeps its optional `cwd` input.
2. **Inherited missing-CWD fallback in `internal/workspaces`:** On `Restore` (`restorePane`), `CreateTab`, and `SplitPane` with omitted `params.CWD`, if `terminals.Create` fails with `os.ErrNotExist`, log a warning and retry with the user's home directory (`os.UserHomeDir()`, falling back to `os.TempDir()`/`/`). Explicit caller-supplied nonexistent `cwd` values (`workspace.create`, `pane.split` with explicit `cwd`) continue to fail with `VALIDATION_ERROR`.
3. **Fast-fail autostart log diagnostics in `internal/client`:** Record `umbrald.log` offset before spawning `umbrald`, monitor early process exit during `Connect`'s wait loop (with one final dial check to handle concurrent-start lock races), and surface the newly appended error line from `umbrald.log` (plus a `chmod 600` remediation hint when `0022` / group- or world-writable config permissions are reported) inside `UnavailableError` while preserving `errors.Is(err, ErrDaemonUnavailable)` and exit code `69`.

## Compatibility

- Zero SQLite schema migrations.
- Zero breaking JSON-RPC wire changes (`thread.create` still sends a valid absolute `cwd`).
- All security boundaries (`REQ-SEC-025` `ProtectedWrites`, `REQ-SEC-037` `0022` config file mode rejection, `REQ-WS-011` 1-by-1 folder write approval) remain strictly intact.
