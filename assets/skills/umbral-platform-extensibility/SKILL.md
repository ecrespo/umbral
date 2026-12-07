---
name: umbral-platform-extensibility
description: Configure and operate Umbral's extensibility surfaces—MCP client/server with digest-pinned trust, hosted ACP external agents (Claude Code, Codex, Gemini CLI, OpenCode), background worktree jobs, opt-in event triggers, pure-Go WASM plugins, and local trace/eval grading. Use when integrating external tools, agents, automations, or evaluations.
version: 1.0.0
---

# Umbral Platform Extensibility (MCP, ACP, Background, Triggers, WASM & Evals)

Use this skill to extend Umbral using open protocols (Constitution Art. 8) without giving up approval mediation or secret redaction.

## 1. MCP Servers (Client & Server)
- **Connect external MCP servers safely:** Newly added servers start `untrusted` with all tools held until the user inspects the exact tool list and pins its SHA-256 digest (`REQ-SEC-006`):
  ```bash
  umb mcp add fs -- npx -y @modelcontextprotocol/server-filesystem /tmp
  umb mcp list
  umb mcp trust fs
  ```
- Never pass plaintext secrets in `--env`; reference OS keyring entries (`keyring:<path>`).
- **Expose Umbral over MCP:** Run `umb mcp serve` (stdio by default, zero open ports; opt-in `127.0.0.1` Streamable HTTP with Bearer auth).

## 2. Hosted External Agents (ACP)
- Umbral hosts external coding agents (`claude-code`, `codex`, `gemini-cli`, `opencode`) via ACP behind its permission mediator and per-thread loopback Model Relay (recording model calls in `egress_log` without exposing provider keys to the hosted process).
- Manage provider credentials cleanly via OS keyring or daemon-owned OAuth 2.0 (PKCE / Device Code):
  ```bash
  umb auth status
  umb auth login gemini
  umb provider test anthropic
  ```
- Expose Umbral itself as an ACP server via `umb acp serve`.

## 3. Background Agents & Opt-In Event Triggers
- **Background worktree jobs (`umb bg`):** Queue long-running tasks with mandatory git worktree isolation and hard step/token/cost/timeout budgets:
  ```bash
  umb bg submit --repo /path/to/repo --prompt "add unit tests for parser"
  umb bg list
  ```
- **Event triggers (`umb trigger`):** Create disabled-by-default triggers on `block.closed`, local 5-field cron schedules, or git/filesystem hooks with hourly rate limits, deduplication windows, and strict refusal of `full-auto`.

## 4. Pure-Go WASM Plugins
- Install sandboxed WASM plugins (`wazero`, zero cgo) pinned by SHA-256 digest with memory page limits, wall-clock timeouts, and explicit WASI mounts:
  ```bash
  umb plugin install /path/to/plugin
  umb plugin list
  ```
- WASM tool outputs always propagate `tainted = true` and pass through `security.Decide()`.

## 5. Local Traces & Native `agentevals`
- Inspect persisted SQLite turn trajectories (messages, spans, tool calls, token/cache/reasoning accounting) and run regression evaluations locally with zero external collector:
  ```bash
  umb trace list
  umb trace export <trn_id> --format json
  umb eval run <dataset>
  ```
- Fork an existing thread at any prior step to test an alternative fix without mutating history:
  ```bash
  umb thread fork <thr_id> --step 3
  ```
