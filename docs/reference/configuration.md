# Configuration Reference

Umbral uses two TOML files in your config directory (`~/.config/umbral/` on Linux, `~/Library/Application Support/Umbral/` on macOS, `%APPDATA%\Umbral\` on Windows):

- **`config.toml`** — Daemon behavior, retention windows, timeouts, sandbox, ACP agents, and security toggles.
- **`models.toml`** — Model providers, task classes, routing policy, offline mode, circuit breaker, and per-thread spend caps.

**Strict validation & zero-TOML editing:** `umbrald` validates both files at startup (and via `umbrald --check`). Unknown keys, out-of-range values, invalid URLs, or plaintext secrets stop `umbrald` with exit code `78` (`EX_CONFIG`) rather than silently falling back to defaults. You can inspect and edit all settings without touching TOML manually via **`/settings`** or **`/onboarding`** (in `umbral-desktop` and `umbral-code`), or via `umb config show` / `umb config set KEY VALUE` — every update preserves comments and `[sandbox]`/`[acp]` blocks, creates an automatic local Git snapshot, and reports whether each key applied live (`[desktop].*`, `[onboarding].*`, `[api] max_message_bytes`, and all `models.toml` changes) or requires restarting `umbrald`.

---

## `config.toml`

### Complete reference table

| Section | Key | Type | Default | Valid values / bounds |
|---|---|---|---|---|
| `[experimental]` | `pane_history` | bool | `false` | Restore recent pane scrollback across daemon restarts. |
| `[api]` | `max_message_bytes` | int | `4194304` (4 MiB) | `1048576` (1 MiB) – `67108864` (64 MiB). Live-updatable via `umb limits set`. |
| `[secrets]` | `allow_env` | bool | `false` | Allow `env:VAR` secret references in degraded headless environments. |
| `[notifications]` | `enabled` | bool | `true` | Enable foreground client notifications (`notification.show`). |
| `[update]` | `rules_check` | bool | `false` | Opt in to checking for signed remote rule bundles. |
| `[update]` | `rules_url` | string | `https://github.com/ecrespo/umbral/releases/latest/download/rules.json` | Must use `https://` with no embedded credentials. |
| `[otel]` | `endpoint` | string | `""` (disabled) | `http://` or `https://` loopback host only; no path, query, or credentials. |
| `[retention]` | `raw_output_days` | int | `30` | `1` – `3650` days. |
| `[retention]` | `plain_output_days` | int | `180` | `1` – `3650` days. |
| `[retention]` | `closed_structure_days` | int | `30` | `1` – `3650` days. |
| `[retention]` | `audit_days` | int | `365` | `1` – `3650` days. |
| `[waits]` | `stall_local_s` | int | `120` | `5` – `3600` seconds before emitting `thread.stalled` for local models. |
| `[waits]` | `stall_remote_s` | int | `30` | `5` – `3600` seconds before emitting `thread.stalled` for remote models. |
| `[worktrees]` | `commit_timeout` | int | `60` | `5` – `3600` seconds for `git commit` during `worktree.merge`. |
| `[agents]` | `max_concurrent_turns` | int | `3` | `1` – `64` parallel agent turns across threads (and parallel subagent fan-out). |
| `[agents]` | `compact_threshold_tokens` | int | `0` (server default) | Optional token threshold overriding when auto-compaction triggers (shown in `/context`). |
| `[desktop]` | `theme` / `accent` / `language` / `sidebar_collapsed` | table | `"umbral-dark"` / `""` / `"en"` / `false` | Persisted Fyne Desktop appearance, locale (`en`/`es`), and sidebar state (applies live). |
| `[onboarding]` | `completed` / `version` / `completed_at` | table | `false` / `0` / `""` | Shared first-run Onboarding Wizard state across `umbral-desktop` and `umbral-code` (`DD-041`, `REQ-ONB-002`). |
| `[active_ai]` | `enabled` | bool | `false` | Opt in to local-only `fast` model hints on failed commands. |
| `[active_ai]` | `per_minute` | int | `4` | `1` – `60` hints per sliding minute. |
| `[remote]` | `ssh` | string | `"ssh"` | SSH binary used for `umb remote` tunnels. |
| `[remote]` | `umb` | string | `"umb"` | Remote `umb` binary invoked on remote hosts (`umb remote endpoint`). |
| `[acp]` | `silence_timeout` | int | `600` | `5` – `86400` seconds before a silent hosted ACP agent terminates with `agent_error`. |
| `[acp]` | `max_terminals` | int | `4` | `1` – `32` concurrent terminals per hosted ACP thread. |
| `[sandbox]` | `mode` | string | `"enforce"` | `"enforce"` or `"off"`. |
| `[sandbox]` | `write` | string[] | `[]` | Extra clean absolute writable paths (must not reach Umbral's protected dirs or hold a git repo). |

### `[[acp.agents]]` entries

Each hosted ACP agent is declared as an array-of-tables entry:

| Key | Type | Required | Description |
|---|---|---|---|
| `name` | string | Yes | Unique name passed to `umb thread create --agent <name>`. |
| `manifest` | string | No | Built-in manifest name (`"claude-code"`, `"codex"`, `"gemini-cli"`, `"grok"`, or `"opencode"`). |
| `command` | string | Conditional | Executable to spawn (optional if supplied by `manifest`). |
| `args` | string[] | No | Command arguments. |
| `env_refs` | map[string]string | No | Environment variables injected from keyring (`keyring:<service>/<account>`). Mutually exclusive with `relay = true`. |
| `config` | string | No | Optional agent config path / workspace config reference. |
| `relay` | bool | No (`false`) | Route model calls through Umbral's per-thread loopback Model Relay (zero keys in agent process). Mutually exclusive with `env_refs`. |

### Full annotated `config.toml` example

```toml
[experimental]
pane_history = false

[api]
max_message_bytes = 4194304

[secrets]
allow_env = false

[notifications]
enabled = true

[update]
rules_check = false
# rules_url = "https://github.com/ecrespo/umbral/releases/latest/download/rules.json"

[otel]
endpoint = ""

[retention]
raw_output_days = 30
plain_output_days = 180
closed_structure_days = 30
audit_days = 365

[waits]
stall_local_s = 120
stall_remote_s = 30

[worktrees]
commit_timeout = 60

[agents]
max_concurrent_turns = 3

[active_ai]
enabled = false
per_minute = 4

[remote]
ssh = "ssh"
umb = "umb"

[acp]
silence_timeout = 600
max_terminals = 4

# Example hosted ACP agent using Umbral's keyless Model Relay:
# [[acp.agents]]
# name = "opencode"
# manifest = "opencode"
# relay = true

[sandbox]
mode = "enforce"
write = []
```

---

## `models.toml`

See [`examples/models.toml`](../../examples/models.toml) and [Model Providers](../user/providers.md) for detailed provider recipes.

### `[router]`

| Key | Type | Default | Description |
|---|---|---|---|
| `policy` | string | `"local-first"` | `"local-first"`, `"cost"`, or `"quality"` (keeps `[classes]` list order). |
| `offline` | bool | `false` | When `true`, only providers with a loopback `base_url` (or embedded `yzma`) are eligible. |
| `max_cost_usd_per_thread` | float | unset (unlimited) | Stops a thread with `stop_reason = "budget"` once spent. |
| `breaker_failures` | int | `3` | Consecutive failures before opening a provider's circuit breaker. |
| `breaker_cooldown` | int | `60` | Seconds a tripped provider is skipped before a probe call retries it. |

### `[classes]`

Maps task classes (`fast`, `code`, `plan`, `embed`) to ordered lists of `<provider-id>/<model-name>` candidates:

```toml
[classes]
fast  = ["ollama/qwen2.5-coder:1.5b"]
code  = ["ollama/gpt-oss:20b", "openrouter/moonshotai/kimi-k2"]
plan  = ["ollama/qwen3:8b"]
embed = ["ollama/nomic-embed-text"]
```

### `[[providers]]`

| Key | Type | Description |
|---|---|---|
| `id` | string | Unique short ID referenced in `[classes]` (e.g. `"ollama"`, `"hf"`, `"openrouter"`). |
| `type` | string | Adapter type: `"anthropic"`, `"openai"`, `"google"`, `"xai"`, `"ollama"`, `"lmstudio"`, `"llamacpp"`, `"openai-compat"`, `"openrouter"`, or `"yzma"` (embedded GGUF). |
| `base_url` | string | HTTP(S) endpoint (optional for native cloud providers; not used for `type = "yzma"`). Loopback URLs count as local. |
| `api_key` | string | Secret reference: `keyring:<service>/<account>` (or `env:<VAR>` only when `[secrets] allow_env = true`). Plaintext keys are rejected. |
| `[providers.oauth]` | table | Optional OAuth 2.0 PKCE / Device Code settings (`google`, `openrouter`, or custom provider; tokens stored in OS keyring). |
| `lib_path` | string | (`yzma` only) Path to `llama.cpp` shared library installed by `task deps:llama`. |
| `models_dir` | string | (`yzma` only) Directory containing `<name>.gguf` files exposed as `<id>/<name>`. |
| `[providers.options]` | table | Adapter-specific options such as `num_ctx` and `keep_alive`. |

Validate any configuration edit before restarting `umbrald`:

```bash
umbrald --check
```

---

### `[harness]` (Loop 1 & Loop 2 Agent Harness, Phase H1)

Configures Umbral's composable Agent Harness middleware pipeline in `config.toml` (`REQ-HRN-001`…`005`):

| Key | Type | Default | Description |
|---|---|---|---|
| `profile` | string | `"default"` | Named harness profile recorded on persisted turns. |
| `doom_loop_threshold` | int | `3` | Identical or oscillating tool calls in the window before nudging / breaking (`0` disables). |
| `doom_loop_window` | int | `8` | Sliding window size for doom-loop detection. |
| `tool_repair_consecutive` | int | `2` | Maximum consecutive invalid tool calls before stopping with `tool_error`. |
| `tool_repair_per_turn` | int | `6` | Maximum total invalid tool calls allowed per turn. |
| `readonly_parallel_limit` | int | `4` | Maximum concurrent `ReadOnly` tool calls fanned out per step (`1` disables fan-out). |
| `offload_threshold_bytes` | int | `16384` | Tool outputs larger than this are offloaded to local artifact files with a compact pointer (`0` disables). |
| `verify_command` | string | `""` | Deterministic Loop 2 `BeforeStop` verifier command (e.g. `"go test ./..."`); skipped in read-only `ask` mode. |
| `verify_timeout_s` | int | `60` | Per-command timeout in seconds (`5`–`600`). |
| `max_verify_retries` | int | `2` | Maximum Loop 2 self-correction retries before allowing stop (`0`–`10`). |
| `rubric_model` | string | `""` | Optional opt-in Loop 2 judge model (`provider/model`) routed through `llmgw.Router`. |
| `rubric_prompt` | string | `""` | Custom rubric evaluated when `rubric_model` is set. |

---

### `[index]` (Local Hybrid Semantic Code Index, `DD-040`)

Configures Umbral's local-first pure-Go semantic code index in `config.toml` (`REQ-IDX-001`…`006`). Pair with `[classes] embed = ["ollama/nomic-embed-text"]` in `models.toml` for hybrid vector + BM25 search:

| Key | Type | Default | Description |
|---|---|---|---|
| `enabled` | bool | `true` | Enable or disable `index.*` RPCs and `semantic_search`. |
| `allow_remote_embeddings` | bool | `false` | Art. 4 default: only local embedding providers (`LocalOnly = true`). Set `true` to permit remote embedding endpoints (redacted, logged in `egress_log`). |
| `max_file_bytes` | int | `1048576` | Maximum regular file size in bytes indexed (`4096`–`16777216`). |
| `max_chunks_per_root` | int | `50000` | Maximum chunks stored per repository root (`100`–`500000`). |
| `chunk_lines` | int | `80` | Target line window for structural/fallback chunking (`10`–`500`). |
| `chunk_overlap_lines` | int | `12` | Overlapping context lines between adjacent chunks (`0` to `chunk_lines - 1`). |
