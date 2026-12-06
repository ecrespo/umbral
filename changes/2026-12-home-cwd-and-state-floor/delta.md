# Delta `2026-12-home-cwd-and-state-floor`

- **Date:** 2026-12-05
- **Status:** Approved (per Tech Lead standing instruction)
- **Touches:** `specs/prd/umbral-mvp.md` (`REQ-SEC-025`), `specs/technical/umbral-architecture.md` (`DD-024`), `specs/tasks/umbral-hardening-tasks.md` (`T-HRD-42`)

## Context
During live desktop testing against a user's `$HOME/books` directory, three ergonomic issues and one
deferred security-audit surface (`docs/security/audit-2026-11-30/coverage-ledger.json` #2) came up together:
1. A model saw an external MCP server restricted to `/tmp` (`mcp_files_*`) and assumed built-in tools
   (`list_dir`, `read_file`, `write_file`, `edit_file`, `run_command`) were also restricted to `/tmp`.
2. When a customized shell prompt suppressed OSC 7 directory reports, `umbrald` kept reporting the
   pane's creation CWD (`/tmp/qa-f1-tui`) even after `cd ~/books`.
3. `umbral-desktop` offered no editable directory (`CWD`) or thread mode (`ask` / `normal` / `auto-edit`)
   controls when creating workspaces or threads.
4. Allowing threads to work naturally inside `$HOME` (or `$HOME/books`) requires widening the
   protected write floor (`Policy.ProtectedWrites`) beyond `$XDG_CONFIG_HOME/umbral` to cover
   `$XDG_DATA_HOME/umbral` (`umbral.db`), `$XDG_RUNTIME_DIR/umbral` (sockets & auth token),
   `$HOME/.ssh`, and `$HOME/.gnupg`.

## Decisions
1. **REQ-SEC-025 (Protected state & credential write floor, `T-HRD-42`):** `umbrald` wires the
   resolved config directory, data directory (`umbral.db`), runtime directory (`umbral.sock`, `token`),
   `$HOME/.ssh`, and `$HOME/.gnupg` into `Policy.ProtectedWrites`. Any `WriteFS` into those paths
   asks in every mode (`auto-edit` and `full-auto` included, even when `WriteRoot` is `$HOME`) and
   never permits `always`.
2. **Live PTY CWD fallback (Linux):** `sessions.Service.LiveCWD(sessionID)` reads `/proc/<pid>/cwd`
   for running sessions, and `workspaces.Service` applies it when building pane snapshots so `cd` in
   a shell without OSC 7 immediately updates the pane's reported CWD.
3. **Native-vs-MCP prompt clarity:** `internal/context/domain/templates/system.tmpl` explicitly
   states that external MCP server directory limits do not restrict Umbral's built-in tools.
4. **Desktop CWD & mode controls:** `umbral-desktop` displays each thread's `CWD`, allows specifying
   an editable CWD (with `~/` expansion) on workspace/thread creation, and allows selecting/switching
   thread mode (`ask`, `normal`, `auto-edit`) via `thread.update`.
