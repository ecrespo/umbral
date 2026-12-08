# Implementation Plan — `2026-12-f3-platform`

1. **Slice F3a — Background Agents (`T-F3-01`…`T-F3-03`):**
   - Migration `0016_background_jobs.sql` + `internal/background/{domain,ports,service}` + SQLite `bgstore` + worker loop + `userOnly` `background.*` RPCs + `umb bg` CLI.
2. **Slice F3b — MCP Server & ACP Server (`T-F3-04`…`T-F3-07`):**
   - `internal/mcpserver` (stdio + loopback Streamable HTTP + redaction + policy-mediated tools) + `umb mcp serve`.
   - `internal/acpserver` (stdio + loopback Streamable HTTP + streaming session/plan/approval bridge) + `umb acp serve`.
3. **Slice F3c — Pure-Go `wazero` WASM Plugins (`T-F3-08`…`T-F3-11`):**
   - `internal/wasm` over `github.com/tetratelabs/wazero` + `internal/tools/adapters/wasmtools` + `internal/plugins` manifest integration + `cmd/umbrald` wiring + F3 E2E test + docs + `README.md` closure.
