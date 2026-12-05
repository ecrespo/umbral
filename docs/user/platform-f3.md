# Phase F3 Platform — Background Agents, MCP/ACP Server & WASM Plugins

Phase F3 turns Umbral into a programmable, local-first agentic platform while upholding every security and privacy guarantee in `specs/constitution.md` (Articles 1–9).

## 1. Background Agents (`umb bg`, `REQ-BKG-001`…`003`)

Submit long-running autonomous jobs to Umbral's persistent SQLite queue (`background_jobs`, migration `0016`):

```bash
# Submit a worktree-isolated background job (requires a git repository)
umb bg submit /path/to/repo \
  --title "Fix parser edge cases" \
  --prompt "Run go test ./internal/parser/... and fix failing edge cases" \
  --mode auto-edit \
  --max-steps 30 \
  --max-cost-micro-usd 500000 \
  --timeout-s 600

# Inspect, pause, resume, or cancel jobs
umb bg list
umb bg get bgj_01...
umb bg pause bgj_01...
umb bg resume bgj_01...
umb bg cancel bgj_01...
```

- **Mandatory git worktree isolation:** Every job executes in its own git worktree (`REQ-WT-001`); non-git directories are refused cleanly.
- **Restart recovery:** Jobs left `running` across a daemon crash recover as `paused` — never silently re-executing unapproved mutations.
- **Policy ceiling:** Default max mode is `auto-edit`. `full-auto` is permitted **only** when kernel OS sandbox confinement (`Landlock`/`seccomp`/`sandbox-exec`) is actively enforcing.

## 2. MCP Server (`umb mcp serve`, `REQ-MCPS-001`…`003`)

Expose Umbral's blocks, workspaces, worktrees, traces, evals, threads, and background jobs to any MCP-compatible external client:

```bash
# Default: stdio transport (zero open TCP ports)
umb mcp serve

# Opt-in: loopback Streamable HTTP with random Bearer token (printed to stderr)
umb mcp serve --http 127.0.0.1:7341
```

- Non-loopback bind addresses (`0.0.0.0`, LAN IPs) are strictly refused.
- Every tool response and resource payload passes through Umbral's secret redactor (`REQ-SEC-004`).
- Mutating tools (`umbral_thread_create`, `umbral_thread_send`, `umbral_background_submit`, `umbral_pane_split`) route through `umbrald` and `security.Decide()`, refusing direct `full-auto` escalation.

## 3. ACP Server (`umb acp serve`, `REQ-ACPS-001`…`002`)

Drive Umbral's own agent runtime from external editors and IDEs (Zed, Neovim, JetBrains, VS Code):

```bash
# Default: stdio transport
umb acp serve

# Opt-in: loopback Streamable HTTP with Bearer authentication
umb acp serve --http 127.0.0.1:7342
```

- Streams `session/update` notifications (`agent_message_chunk`, `tool_call`, `plan`) while keeping every tool action mediated by `security.Decide()`, worktree isolation, and local SQLite traces (`internal/traces`).

## 4. Pure-Go `wazero` WASM Plugins (`REQ-WSM-001`…`003`)

Declare SHA-256 pinned WebAssembly tools inside `umbral-plugin.toml`:

```toml
name = "myplugin"
version = "0.1.0"
description = "Sandboxed WASM utilities"

[[wasm_tools]]
name = "lint"
description = "Analyze files inside /workspace"
module_path = "tools/lint.wasm"
sha256 = "<64-char-hex-sha256>"
risk = "ReadOnly"
read_only_mount = true
max_memory_pages = 256
timeout_ms = 5000
```

- Runs on 100% pure-Go `wazero` (zero cgo, Linux/macOS/Windows) with hard memory page caps, wall-clock timeout termination, and capability-based WASI confinement (no raw sockets, explicit directory mounts only).
- Registered in the daemon tool registry as `wasm_<plugin>_<tool>`.
- Only `ReadOnly` (default) or explicitly granted `WriteFS` risks are permitted (`Exec` and `Network` are forbidden).
- Every WASM tool output is unconditionally marked `tainted = true` (`REQ-SEC-006`).
