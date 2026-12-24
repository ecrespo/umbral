# CLI Reference (`umb`)

`umb` is Umbral's scriptable command-line client. It connects to `umbrald` over the local JSON-RPC 2.0 socket (or Windows named pipe), autostarting `umbrald` when needed unless `--no-autostart` is set.

## Common flags

Every subcommand supports the connection flags below, and every command **except `umb ai`** supports `--json` to print the daemon's raw JSON response for scripting. Flags may be placed before or after positional arguments.

| Flag | Default | Description |
|---|---|---|
| `--socket PATH` | `$UMBRAL_SOCKET_PATH` or OS runtime path | Explicit path to the daemon socket / named pipe. |
| `--daemon-path PATH` | `umbrald` on `PATH` (or `$UMBRAL_BIN_PATH`) | Path to the `umbrald` binary used for autostart. |
| `--no-autostart` | `false` | Fail instead of launching `umbrald` if no daemon is running. |
| `--json` | `false` | Print the daemon's response verbatim as JSON (all commands except `umb ai`). |

## Exit codes

| Code | Meaning |
|---|---|
| `0` | Success. |
| `1` | Usage error, validation error, or daemon-reported command error. |
| `69` (`EX_UNAVAILABLE`) | Daemon unavailable (not running with `--no-autostart`, unreachable socket, or failed autostart). |

---

## Status, blocks, and quick AI

### `umb status`
Print daemon health, uptime, active sessions, rules bundle status, degraded security posture, and connected remotes.

```bash
umb status
umb status --json
```

### `umb block last`
Print the last finished command block's metadata and output.

```bash
umb block last [--session SESSION_ID] [--json]
```

- `--session SESSION_ID` — Scope to one session (defaults to `$UMBRAL_SESSION_ID`, or the whole history if unset).

### `umb ai`
Run a one-shot prompt through the configured model gateway. Standard input (if piped, up to 1 MiB) is attached automatically.

```bash
umb ai PROMPT [--model PROVIDER/MODEL] [--timeout DURATION]
```

- `--model` — Override the default `code` class model (e.g. `ollama/gpt-oss:20b`).
- `--timeout` — Wait deadline (`1s` to `1h`).

```bash
umb ai "Explain Go's io.Pipe backpressure"
git diff | umb ai --model ollama/qwen2.5-coder:7b "Review this patch for race conditions"
```

---

## Workspaces, tabs, panes, and layouts

### `umb workspace`

```bash
umb workspace create [CWD] [--label LABEL] [--tab-label LABEL] [--no-focus]
umb workspace list
umb workspace focus WORKSPACE_ID
umb workspace rename WORKSPACE_ID LABEL
umb workspace close WORKSPACE_ID
umb workspace context list WORKSPACE_ID [--json]
umb workspace context add WORKSPACE_ID --folder|--file|--image PATH [--label LABEL] [--approve-write]
umb workspace context approve WORKSPACE_ID ITEM_ID [--revoke]
umb workspace context remove WORKSPACE_ID ITEM_ID
umb workspace context clear WORKSPACE_ID [--kind folder|file|image]
```

### `umb tab`

```bash
umb tab create WORKSPACE_ID [--label LABEL] [--no-focus]
umb tab list WORKSPACE_ID
umb tab focus TAB_ID
umb tab rename TAB_ID LABEL
umb tab close TAB_ID
```

### `umb pane`

```bash
umb pane split PANE_ID [--direction right|down] [--ratio 0.1-0.9] [--cwd DIR] [--no-focus] [-- COMMAND [ARGS...]]
umb pane list TAB_ID
umb pane get PANE_ID
umb pane focus PANE_ID
umb pane rename PANE_ID LABEL
umb pane resize PANE_ID --ratio 0.1-0.9 [--json]
umb pane close PANE_ID
```

**External agent state reporting:**

```bash
umb pane report_state STATE [PANE_ID] --source SOURCE [--agent AGENT] [--message TEXT] [--seq N]
umb pane release_state [PANE_ID] --source SOURCE
```

- `PANE_ID` defaults to `$UMBRAL_PANE_ID`.
- `--source` is required (`[A-Za-z0-9:._-]`, 1–80 chars).
- `--seq` drops stale out-of-order reports per source.

### `umb layout`

```bash
umb layout export [TAB_ID] [--json]
umb layout apply WORKSPACE_ID --from FILE|- [--tab-label LABEL] [--no-focus] [--with-env]
```

- Pass `--json` on `layout export` to emit the machine-readable tree accepted by `layout apply --from`.
- `--with-env` explicitly opts into applying pane environment variables from the layout (disabled by default for security).

---

## Threads, waits, worktrees, and agent detection

### `umb thread`

```bash
umb thread create [CWD] [--mode MODE] [--title TITLE] [--model PROVIDER/MODEL] [--agent-profile NAME] [--agent ACP_NAME] [--worktree] [--workspace WORKSPACE_ID] [--pane PANE_ID]...
umb thread send THREAD_ID TEXT [--audio PATH]... [--video PATH]... [--wait STATES] [--timeout DURATION]
umb thread wait THREAD_ID --until STATES [--timeout DURATION]
umb thread get THREAD_ID
umb thread context THREAD_ID [--json]
umb thread compact THREAD_ID [--focus TEXT] [--json]
umb thread cancel THREAD_ID
umb thread delete THREAD_ID [--json]
umb thread fork THREAD_ID [--step N] [--title TITLE]
umb thread panes list THREAD_ID [--json]
umb thread panes attach THREAD_ID PANE_ID... [--primary PANE_ID] [--json]
umb thread panes detach THREAD_ID PANE_ID... [--json]
umb thread artifacts list THREAD_ID [--json]
umb thread artifacts export THREAD_ID ARTIFACT_ID --out PATH [--json]
```

- `--mode` — `ask`, `normal`, `auto-edit`, or `full-auto`.
- `--agent-profile` — Bind a declarative agent profile (`.umbral/agents/*.md`, user scope, or built-in) to the thread.
- `--agent` — Host a configured ACP agent from `config.toml` instead of Umbral's built-in agent.
- `--worktree` — Provision an isolated git worktree for the thread.
- `umb thread context` — Print the read-only token breakdown (categories, auto-compact threshold, loaded rules/skills/workspace files, and delegated subagents).
- `umb thread compact` — Proactively compact an idle thread into a persisted summary checkpoint.
- `--wait` / `--until` — Comma-separated states: `idle`, `done`, `blocked`, `stopped`.
- `--timeout` — Wait deadline (`1s` to `1h`).

### `umb wait`

```bash
umb wait ls
umb wait cancel WAIT_ID
```

### `umb worktree`

```bash
umb worktree list [--thread THREAD_ID | --workspace WORKSPACE_ID]
umb worktree diff WORKTREE_ID
umb worktree merge WORKTREE_ID [--message MESSAGE] [--yes]
umb worktree discard WORKTREE_ID [--yes]
```

- `merge` and `discard` prompt for confirmation unless `--yes` is given.
- If the diff adds or modifies files under git `core.hooksPath` or `core.fsmonitor`, `diff` and `merge` surface a prominent landing warning.

### `umb agent`

Manage declarative multi-agent & subagent profiles (`REQ-CLI-012`, `REQ-AGP-001`…`005`) and inspect pane agent detection:

```bash
umb agent list [--repo PATH] [--mode primary|subagent|orchestrator|all] [--include-disabled] [--json]
umb agent show ID_OR_NAME [--repo PATH] [--json]
umb agent create --name NAME --description TEXT [--scope user|project] [--repo PATH] [--mode subagent|primary|orchestrator|all] [--runtime native|acp] [--acp-agent ID] [--model PROVIDER/MODEL] [--model-class fast|code|plan] [--fallback PROVIDER/MODEL]... [--local-only] [--isolation inherit|worktree] [--tools a,b] [--prompt TEXT] [--json]
umb agent update ID [--description TEXT] [--model PROVIDER/MODEL] [--fallback PROVIDER/MODEL]... [--local-only] [--isolation inherit|worktree] [--prompt TEXT] [--json]
umb agent enable ID [--json]
umb agent disable ID [--json]
umb agent rm ID [--json]
umb agent import SOURCE_DIR [--scope user|project] [--repo PATH] [--overwrite] [--json]
umb agent explain PANE_ID
```

- `umb agent explain PANE_ID` shows which external agent (if any) Umbral detected inside `PANE_ID` and why.

### `umb hook`

Manage declarative lifecycle hooks, pin exact SHA-256 trust for repository hooks, and run dry-run tests (`REQ-CLI-012`, `REQ-HOK-001`…`006`):

```bash
umb hook list [--repo PATH] [--event EVENT] [--include-disabled] [--json]
umb hook show HOOK_ID [--json]
umb hook create --name NAME --event EVENT [--scope user|project] [--repo PATH] [--matcher GLOB] [--type command|prompt|wasm] [--command CMD] [--prompt TEXT] [--model PROVIDER/MODEL] [--local-only] [--wasm PLUGIN] [--timeout-ms N] [--fail-mode open|closed] [--json]
umb hook update HOOK_ID [--matcher GLOB] [--command CMD] [--prompt TEXT] [--model PROVIDER/MODEL] [--fail-mode open|closed] [--json]
umb hook enable HOOK_ID [--json]
umb hook disable HOOK_ID [--json]
umb hook trust HOOK_ID [--sha256 DIGEST] [--yes] [--json]
umb hook test HOOK_ID [--tool TOOL] [--cwd DIR] [--thread THREAD_ID] [--json]
umb hook import SOURCE_FILE [--scope user|project] [--repo PATH] [--json]
umb hook rm HOOK_ID [--json]
```

- `umb hook trust` previews the hook's command and exact SHA-256 digest before confirming (refuses with `CONFLICT` if the file changed after inspection).

---

## Extensions and remotes

### `umb mcp`

```bash
umb mcp add NAME --stdio [--env NAME=REF]... -- COMMAND [ARGS...]
umb mcp add NAME --http URL
umb mcp list
umb mcp trust NAME [--yes]
umb mcp remove NAME
```

### `umb skill`

```bash
umb skill inspect PATH [--json]
umb skill install PATH [--yes] [--replace]
umb skill list [--json]
umb skill show NAME [--body] [--json]
umb skill enable NAME
umb skill disable NAME
umb skill remove NAME
umb skill export-builtins DEST_DIR
```

### `umb plugin`

```bash
umb plugin inspect PATH
umb plugin install PATH [--yes]
umb plugin list
umb plugin show NAME
umb plugin remove NAME
umb plugin run PLUGIN COMMAND [--pane PANE_ID]
```

### `umb remote` & `umb forward`

```bash
umb remote add NAME ssh://[user@]host[:port]
umb remote list
umb remote remove NAME
umb remote endpoint

umb forward add HOST --remote-port PORT [--remote-host 127.0.0.1] [--local-port PORT] [--json]
umb forward list [HOST] [--json]
umb forward remove FORWARD_ID [--json]
```

- `umb remote endpoint` is run by a local `umbrald` on a remote host over SSH to retrieve the remote socket path and auth token.
- `umb forward` creates localhost-only (`127.0.0.1`) TCP port forwards over an authenticated SSH connection (`REQ-RMT-011`).

---

## Providers, models, and authentication

### `umb auth`
Manage provider API keys and OAuth 2.0 sessions inside the OS keyring (`REQ-SEC-019`, `REQ-SEC-020`, `REQ-CLI-010`). Raw secrets are never accepted as positional CLI arguments and are never printed.

```bash
umb auth set-key PROVIDER [--stdin] [--json]
umb auth delete-key PROVIDER [--json]
umb auth login PROVIDER [--no-browser] [--timeout DURATION] [--json]
umb auth status [--json]
umb auth logout PROVIDER [--json]
```

- `set-key` prompts without echo on a TTY or reads one line from `--stdin`.
- `login` drives a daemon-owned OAuth 2.0 PKCE loopback or RFC 8628 Device Code flow, opening the browser unless `--no-browser` is passed.

### `umb provider`
Inspect configured providers and probe live connectivity and model discovery:

```bash
umb provider list [--json]
umb provider test PROVIDER_ID [--json]
```

### `umb model`
Inspect the live model catalog or dry-run the router's ordered candidates for a task class:

```bash
umb model list [--refresh] [--json]
umb model route CLASS [--json]
```

- `CLASS` is one of `fast`, `code`, `plan`, or `embed`.

### `umb config` & `umb onboarding`
Inspect and update validated `config.toml`/`models.toml` keys without manual file editing, reload live, or manage Umbral's strictly local-only Git configuration history (`REQ-CFG-001`…`007`, `REQ-ONB-001`…`003`):

```bash
umb config show [--json]
umb config set KEY VALUE [--message TEXT] [--json]
umb config reload [--json]
umb config log [--limit N] [--json]
umb config diff [REV]
umb config snapshot [-m MESSAGE] [--json]
umb config rollback REV [--json]
umb onboarding status [--json]
umb onboarding skip [--json]
```

- `umb config set` uses dot-notation keys (e.g. `router.policy`, `router.offline`, `agents.max_concurrent_turns`, `index.enabled`, `api.max_message_bytes`), validates before atomic `0600` write, takes an automatic local Git snapshot, and discloses whether the change applied live or requires restarting `umbrald`.
- `umb onboarding status` reports `[onboarding]` completion state, local Ollama reachability, detected Ollama models, and configured providers without exposing any secrets.

### `umb usage` & `umb record`
Inspect token/USD cost summaries and capture terminal + agent session recordings:

```bash
umb usage [--period today|7d|30d|all] [--json]
umb record start [--session SES_ID] [--thread THR_ID] [--title TITLE] [--json]
umb record stop RECORDING_ID [--json]
umb record list [--json]
umb record export RECORDING_ID --format md|cast|bundle --out PATH
```

### `umb trace`
Inspect, annotate, and export redacted local agent trajectories (`REQ-TRC-001`, `REQ-TRC-002`):

```bash
umb trace list [--thread ID] [--status S] [--stop-reason R] [--limit N] [--json]
umb trace show TRACE_OR_TURN_ID [--json]
umb trace annotate TRACE_OR_TURN_ID --label LABEL [--score F] [--comment TEXT] [--json]
umb trace export TRACE_OR_TURN_ID [--format agentevals_json|jsonl] [--out FILE]
```

### `umb eval`
Curate local evaluation datasets from real traces, run offline deterministic or opt-in LLM-as-a-judge evaluations, and gate regressions against baselines (`REQ-EVL-001`…`004`):

```bash
umb eval dataset create NAME [--description TEXT] [--json]
umb eval dataset list [--json]
umb eval dataset from-trace DATASET TRACE_ID [--name CASE] [--mode strict|unordered|subset|superset] [--tags a,b] [--json]
umb eval run DATASET [--k N] [--model M] [--profile P] [--judge PROVIDER/MODEL] [--baseline RUN_ID] [--fail-under SCORE] [--json]
umb eval results RUN_ID [--json]
umb eval compare BASELINE_RUN_ID CANDIDATE_RUN_ID [--json]
```

- `umb eval run` and `umb eval compare` exit non-zero when `--fail-under` is not met or any regression is detected against `--baseline`.

### `umb trigger`
Manage opt-in Loop 3 local event triggers (`block_failed`, `cron`, `git_hook`, `fs_watch`) with mandatory guardrails (`REQ-TRG-001`, `REQ-TRG-002`):

```bash
umb trigger add --name NAME --kind block_failed|git_hook|fs_watch|cron --prompt TEXT [--mode ask|normal|auto-edit] [--exit-code N] [--command-regex RE] [--path-glob GLOB] [--branch-regex RE] [--schedule CRON] [--cwd DIR] [--workspace W] [--rate-limit N] [--max-cost-micro-usd N] [--json]
umb trigger list [--json]
umb trigger enable ID_OR_NAME [--json]
umb trigger disable ID_OR_NAME [--json]
umb trigger remove ID_OR_NAME [--json]
umb trigger runs [ID_OR_NAME] [--limit N] [--json]
```

- Every trigger is created **disabled** by default and refuses `full-auto` mode (`REQ-TRG-002`).
- Every `trigger.*` RPC is `userOnly`: an agent running inside its own terminal cannot add, enable, or disable triggers (`REQ-ORC-004`).

### `umb bg`
Manage persistent, git-worktree-isolated background agent jobs (`REQ-BKG-001`…`003`):

```bash
umb bg submit [CWD] --prompt TEXT [--title TITLE] [--mode ask|normal|auto-edit|full-auto] [--max-steps N] [--budget-tokens N] [--max-cost-micro-usd N] [--timeout-s N] [--workspace W] [--json]
umb bg list [--status queued|running|paused|completed|failed|cancelled] [--limit N] [--json]
umb bg get JOB_ID [--json]
umb bg pause JOB_ID [--json]
umb bg resume JOB_ID [--json]
umb bg cancel JOB_ID [--json]
```

- Every job requires a git repository for mandatory worktree isolation (`REQ-BKG-001`).
- `full-auto` is permitted **only** when kernel OS sandbox confinement is actively enforcing (`REQ-BKG-003`).

### `umb mcp serve` and `umb acp serve`
Expose Umbral as an MCP server or ACP server over stdio (default, zero open TCP ports) or opt-in loopback-only (`127.0.0.1`) Streamable HTTP with Bearer authentication (`REQ-MCPS-001`…`003`, `REQ-ACPS-001`…`002`):

```bash
umb mcp serve [--http 127.0.0.1:PORT] [--token-env ENV_VAR]
umb acp serve [--http 127.0.0.1:PORT] [--token-env ENV_VAR]
```

- Non-loopback `--http` addresses are strictly refused.
- Every response is redacted through Umbral's secret redactor, and every mutating action routes through `umbrald` and `security.Decide()`.

---

## Security, policy, notifications, and API diagnostics

### `umb policy explain`
Dry-run the policy engine for a hypothetical tool call without executing anything:

```bash
umb policy explain --tool TOOL --risk RISK (--mode MODE | --thread THREAD_ID) [--tainted] [--] TARGET
```

- `--risk` — `ReadOnly`, `WriteFS`, `Exec`, or `Network`.
- `--mode` — `ask`, `normal`, or `auto-edit` (overrides `--thread` if both are given).
- `--tainted` — Simulate a turn holding untrusted content.

### `umb rules`
Inspect signed rule bundles, manage the Ed25519 trust store, or roll back/reset rules offline:

```bash
umb rules status
umb rules key list
umb rules key add PUBKEY --confirm FINGERPRINT
umb rules key remove FINGERPRINT [--force]
umb rules key rotate OLD_FINGERPRINT NEW_PUBKEY --confirm NEW_FINGERPRINT
umb rules rollback
umb rules reset
```

- Running `key add` or `key rotate` without `--confirm` prints the computed fingerprint and makes no change.

### `umb notify`
Post a notification to the foreground connected client:

```bash
umb notify TITLE --source SOURCE [--body TEXT] [--sound none|done|request]
```

### `umb limits`
Inspect or live-update the JSON-RPC frame size limit (`1MiB` to `64MiB`):

```bash
umb limits
umb limits set --max-message SIZE
```

### `umb api schema`
Emit the live JSON Schema (draft 2020-12) describing every JSON-RPC method, parameter, result, and whether this daemon build serves it:

```bash
umb api schema --json
```

### `umb index`
Manage and query the local hybrid semantic code index (`DD-040`, `REQ-IDX-006`):

```bash
umb index status [--repo DIR] [--json]
umb index build [--repo DIR] [--force] [--json]
umb index search QUERY [--repo DIR] [--top-k N] [--path-prefix P] [--kind K] [--json]
umb index clear [--repo DIR] [--json]
```

### `umb about` / `umb version` / `umb help`

```bash
umb about [--json]
umb version
umb help
```
