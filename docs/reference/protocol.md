# Protocol Reference (JSON-RPC 2.0)

Every Umbral client — `umbral-code`, `umbral-desktop`, `umb`, and third-party tools — talks to `umbrald` over **newline-delimited JSON-RPC 2.0** on a local Unix domain socket (`0600`) or Windows named pipe (owner-only DACL).

The normative specification lives in [`specs/api/umbral-daemon-api-v1.md`](../../specs/api/umbral-daemon-api-v1.md). This page summarizes the wire contract, authentication, error model, notifications, and live schema inspection.

## Transport and handshake

1. Connect to the socket in your OS runtime directory (or `$UMBRAL_SOCKET_PATH`).
2. Read the hex auth token from the sibling `0600` token file in the runtime directory.
3. Within **5 seconds** of connecting, send `system.hello` with an explicit request `id` and `protocol_version`:

```json
{"jsonrpc":"2.0","id":1,"method":"system.hello","params":{"token":"<token>","client_kind":"cli","client_version":"0.1.0","protocol_version":1}}
```

Response:

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "result": {
    "daemon_version": "0.1.0",
    "protocol_version": 1,
    "capabilities": ["sessions", "blocks", "threads", "mcp", "models", "workspaces", "layouts", "waits", "integrations", "notifications", "policy_explain", "wait_admin", "rules", "skills", "limits", "config", "agent_detection", "worktrees"],
    "connection_id": "con_01J9Z3K8T2QH6W4V5X7Y8Z9A0B",
    "max_message_bytes": 4194304
  }
}
```

- `protocol_version` is required. Missing or incompatible versions return `UNSUPPORTED_PROTOCOL_VERSION` with `data.supported`.
- `capabilities` is derived dynamically from the methods this daemon build actually serves (`system` and `api` are always available and never listed).
- Clients that render Kitty graphics escapes can pass `"capabilities": ["graphics"]` in `system.hello`; otherwise graphics escapes are filtered out of `session.output` and snapshots.

## Client kinds and agent-terminal enforcement

| `client_kind` | Intended client | Allowed methods |
|---|---|---|
| `tui` | `umbral-code` | All served methods. |
| `desktop` | `umbral-desktop` | All served methods. |
| `cli` | `umb` and scripts | Full CLI allowlist (`system.*`, `api.*`, `limits.*`, `block.*`, `workspace.*`, `tab.*`, `pane.*` except `pane.move`, `layout.*`, `thread.create/send/cancel/get/wait`, `model.list/route`, `notification.show`, `policy.explain`, `rules.*`, `wait.*`, `skill.*`, `plugin.*`, `mcp.server.*`, `remote.*`, `agent.explain`, `worktree.list/get/diff/merge/discard/files/read_file`). |

**Kernel peer-credential enforcement:** Regardless of `client_kind`, `umbrald` inspects the connecting PID (`SO_PEERCRED` on Linux, `LOCAL_PEERPID` on macOS, `GetNamedPipeClientProcessId` + Job Objects on Windows). Any client running inside an agent's PTY shell or hosted ACP agent process is refused with `PERMISSION_DENIED` on privileged methods (including `worktree.merge`, `worktree.discard`, `approval.respond`, `thread.update`, `skill.install`, `mcp.server.add/trust`, `plugin.install/run`, `remote.add`, `rules.*`, `session.input`, `thread.take_over/hand_back`, and any process-spawning method such as `pane.split` or `layout.apply`).

## Live JSON Schema export

Query the running daemon for the exact JSON Schema (draft 2020-12) of every registered method, its params/results, and whether it is served:

```bash
umb api schema --json | jq '.methods | keys'
```

Methods known to the protocol whose optional module is disabled return `NOT_IMPLEMENTED` (`-32012`) rather than `METHOD_NOT_FOUND` (`-32601`).

## Identifiers, time, and money

- **Entity IDs** are type-prefixed ULIDs: `ses_`, `blk_`, `thr_`, `msg_`, `tc_`, `apr_`, `mcp_`, `con_`, `trn_`, `wt_`, `skl_`, `plg_`, `wtr_`, `key_`.
- **Structural IDs** are human-addressable: `w<n>` (workspace), `w<n>:t<m>` (tab), `w<n>:p<m>` (pane; previous IDs remain resolvable as aliases after a move).
- **Timestamps** (`*_at`) are integer UTC epoch milliseconds.
- **Costs** (`*_micro_usd`) are integer micro-USD.

## Error codes

All errors include `error.data.domain_code`. Unexpected `INTERNAL_ERROR` responses also carry `error.data.trace_id` (the active OpenTelemetry trace ID or `connection_id`).

| JSON-RPC `code` | `domain_code` | Meaning |
|---|---|---|
| `-32700` | `PARSE_ERROR` | Malformed JSON. |
| `-32600` | `INVALID_REQUEST` | Not a valid JSON-RPC 2.0 envelope. |
| `-32601` | `METHOD_NOT_FOUND` | Unknown method, or disallowed for `client_kind`. |
| `-32602` | `VALIDATION_ERROR` | Invalid parameters (may include `data.reason` on worktree/ACP refusals). |
| `-32001` | `UNAUTHORIZED` | Missing/invalid `system.hello`, bad token, or 5 s handshake timeout. |
| `-32002` | `NOT_FOUND` | Unknown entity or structural identifier. |
| `-32003` | `CONFLICT` | Incompatible state (e.g. merge conflict with `data.paths`, or busy thread). |
| `-32004` | `PERMISSION_DENIED` | Policy `deny` rule or agent-terminal peer restriction. |
| `-32005` | `PROVIDER_UNAVAILABLE` | No model candidate available (including `offline = true`). |
| `-32006` | `BUDGET_EXCEEDED` | Per-thread token or cost budget exhausted. |
| `-32007` | `UNSUPPORTED_PROTOCOL_VERSION` | Protocol version not accepted (`data.supported` lists valid versions). |
| `-32008` | `INPUT_LOCKED` | Session input is locked by an active agent turn. |
| `-32009` | `CONFIG_INVALID` | Rejected config (e.g. plaintext secret). |
| `-32010` | `THREAD_BLOCKED` | `thread.send` with `wait` on a thread awaiting approval. |
| `-32011` | `TIMEOUT` | Wait reached its deadline (`data.last_state` reports last observed state). |
| `-32012` | `NOT_IMPLEMENTED` | Known protocol method whose module is disabled in this build. |
| `-32013` | `CANCELLED` | Wait cancelled via `wait.cancel`. |
| `-32014` | `RESULT_TOO_LARGE` | Response exceeded connection frame limit (`data.size_bytes`, `data.limit_bytes`); connection stays open. |
| `-32603` | `INTERNAL_ERROR` | Unexpected daemon error (always includes `trace_id`). |

## Notifications and sequence numbers

Every daemon → client notification carries a daemon-wide envelope `seq`. Clients bootstrap state with `session.snapshot` (which returns its cutoff `seq`) and apply notifications above that `seq`:

- **PTY & blocks:** `session.output` (batched every 4 ms or 32 KiB, carrying per-session byte `seq`), `session.resized`, `session.exited`, `session.integration`, `session.input_owner`, `session.unsubscribed`, `block.started`, `block.updated`, `block.closed`, `block.suggestion`.
- **Workspaces:** `workspace.*`, `tab.*`, `pane.*`, `pane.moved`, `pane.state_changed`, `layout.updated`.
- **Agent & approvals:** `thread.delta`, `thread.tool_call`, `approval.requested`, `thread.turn_finished`, `thread.attention_changed`, `thread.stalled`, `context.compacted`.
- **Platform & security:** `model.health_changed`, `mcp.server_state`, `remote.state_changed`, `skill.changed`, `plugin.changed`, `rules.update_rejected`, `notification.posted`, `limits.notification_dropped`.

## Operational limits

| Resource | Limit |
|---|---|
| Pre-handshake JSON frame | `4 MiB` (including `\n`). |
| Post-handshake frame limit (`[api] max_message_bytes`) | `1 MiB` – `64 MiB` (default `4 MiB`). |
| `session.input` payload | `64 KiB` per message. |
| `stdin` attachment on `thread.send` | `1 MiB` decoded. |
| Concurrent client connections | `32`. |
| Concurrent waits per connection | `32` (timeouts `1 s` – `1 h`). |
| Per-subscription output queue | `8 MiB` (overflow emits `session.unsubscribed` with `reason: "slow_client"`). |
| Per-connection control notification queue | `8 MiB` (overflow closes the slow connection; client reconnects and snapshots). |
| State/metadata reports (`pane.report_*`) | `10 / s` per `source` (max `16` keys/report, `32` keys/pane). |
