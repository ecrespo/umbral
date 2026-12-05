# Delta Spec — `2026-12-f3-platform` (Phase F3 Platform)

**Status:** APPROVED (2026-12-05)
**Author:** E. Crespo (assisted draft)
**Scope:** Adds Phase F3 Platform capabilities: Background Agents (`F3a`), MCP Server & ACP Server (`F3b`), and pure-Go `wazero` WASM Plugins (`F3c`).

## Summary of Approved Decisions

1. **Background Agents (`DD-020`, `REQ-BKG-001`…`003`):**
   - Persistent SQLite WAL table `background_jobs` (`bgj_`, migration `0016_background_jobs.sql`).
   - Mandatory git worktree isolation per job; per-job step, token, cost, and timeout budgets.
   - `userOnly` `background.*` RPCs (`submit`, `list`, `get`, `pause`, `resume`, `cancel`) and `umb bg` CLI.
   - Strict policy ceiling: `auto-edit` max by default; `full-auto` permitted **only** when kernel OS sandbox confinement is actively enforcing.

2. **MCP Server & ACP Server (`DD-021`, `REQ-MCPS-001`…`003`, `REQ-ACPS-001`…`002`):**
   - Default transport: **stdio** (`umb mcp serve`, `umb acp serve`) with zero open TCP ports (Art. 4).
   - Optional transport: **Streamable HTTP strictly on `127.0.0.1`** with constant-time bearer token auth; non-loopback bind addresses are refused (Art. 5).
   - Full read + policy-mediated mutating surface routed through `umbrald` and `security.Decide()` with visible approvals and mandatory secret redaction (`REQ-SEC-004`).

3. **Pure-Go WASM Plugins (`DD-022`, `REQ-WSM-001`…`003`):**
   - Runtime: `github.com/tetratelabs/wazero` (100% pure-Go, zero cgo, cross-platform Linux/macOS/Windows, Art. 1).
   - Enforces memory page caps, wall-clock timeouts, WASI capability confinement (no network sockets, explicit mount paths only), and mandatory SHA-256 digest verification.
   - Tools exposed as `wasm_<plugin>_<tool>` in `internal/tools`, mediated by `security.Decide()`, with mandatory `tainted = true` output propagation (`REQ-SEC-006`).
