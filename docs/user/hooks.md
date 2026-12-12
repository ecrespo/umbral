# Declarative Lifecycle Hooks (with SHA-256 Trust Pinning)

Umbral provides deterministic, user-configurable lifecycle hooks (`DD-039`, `REQ-HOK-001` … `006`) inspired by Claude Code and Gemini CLI, hardened with **cryptographic SHA-256 trust pinning** so cloning an untrusted repository can **never** silently execute shell commands or scripts on your machine.

```mermaid
sequenceDiagram
  participant A as Agent Turn / Worktree
  participant S as security.Decide (Immutable Floor)
  participant H as hooks.Engine
  participant T as hook_trust (SHA-256)

  A->>S: Decide(action, mode, writeRoot)
  S-->>A: PolicyDecision (allow / ask / deny)
  A->>H: Dispatch(PreToolUse, redacted JSON stdin)
  H->>T: Verify project hook canonical SHA-256
  alt Project hook untrusted or edited
    T-->>H: HELD / STALE (skipped, client alerted)
  else Trusted or user-scoped hook
    H->>H: Run command / prompt / wasm handler
    H-->>A: exit 0 (JSON decision) OR exit 2 (deterministic block)
  end
  Note over A,S: A hook may tighten (allow -> ask/deny) or block, NEVER widen PolicyDecision.
```

---

## 1. Where Hooks Live & Precedence

| Scope | Source | Default Trust State |
|---|---|---|
| **User** | `$XDG_CONFIG_HOME/umbral/hooks.toml` (Linux `~/.config/umbral/hooks.toml`, macOS `~/Library/Application Support/Umbral/hooks.toml`, Windows `%APPDATA%\Umbral\hooks.toml`) | `TRUSTED` (authored by you outside repos) |
| **Project** | `<repo>/.umbral/hooks.toml` | **`HELD` (untrusted)** until explicitly pinned by exact SHA-256 |
| **Agent-scoped** | `hooks:` entries inside `.umbral/agents/<name>.md` | **`HELD`** if project-scoped; `TRUSTED` if user-scoped |

Umbral also supports read-only import of hook definitions from `.claude/settings.json` and `.gemini/settings.json` (imported project hooks always start `HELD`).

---

## 2. Supported Lifecycle Events

| Event | Fires When | Default `fail_mode` |
|---|---|---|
| `SessionStart` | An agent thread session starts | `open` |
| `UserPromptSubmit` | Before a user prompt is dispatched to the model | `closed` |
| `BeforeTurn` | Before each reasoning turn loop | `open` |
| `PreToolUse` | After `security.Decide()` and before executing a tool call | `closed` |
| `PostToolUse` | After a tool succeeds | `open` |
| `PostToolUseFailure` | After a tool returns an error | `open` |
| `PreCompact` | Before automatic or `/compact` context compaction | `open` |
| `SubagentStart` | Before a delegated subagent child thread begins | `open` |
| `SubagentStop` | After a delegated subagent finishes | `open` |
| `WorktreeCreate` | Right after a git worktree is created and `.worktreeinclude` applied | `open` |
| `WorktreeRemove` | Before a git worktree is discarded/removed | `open` |
| `Stop` | Before the agent concludes a turn | `open` |
| `Notification` | When a thread emits a user notification | `open` |

Each hook specifies a `matcher` (glob or regex, default `*`) matched against the tool name (e.g. `edit_file|write_file`, `run_command`), subagent profile name, or event subtype.

---

## 3. Handler Types & `.umbral/hooks.toml` Format

Umbral supports three handler types (`REQ-HOK-003`):

1. **`command`:** Runs a non-interactive command with a scrubbed environment, bounded timeout (default `10000` ms, max `120000` ms), and 64 KiB output cap.
2. **`prompt`:** Routes a structured LLM gate through `internal/llmgw` using the hook's own `model` (`provider/model`), `model_class`, and optional `local_only = true` (Art. 4).
3. **`wasm`:** Invokes a registered pure-Go `wazero` WASM plugin from `internal/wasm`.

### Example `.umbral/hooks.toml`

```toml
# 1. Deterministic PreToolUse guard (exit 2 blocks execution)
[[hooks]]
name = "block-force-push"
event = "PreToolUse"
matcher = "run_command"
handler_type = "command"
command = "sh -c 'grep -qE \"git[[:space:]]+push.*(--force|-f)\" && { echo \"force-push blocked\" >&2; exit 2; } || exit 0'"
timeout_ms = 5000
fail_mode = "closed"

# 2. Automatic PostToolUse formatting check
[[hooks]]
name = "gofmt-check"
event = "PostToolUse"
matcher = "edit_file|write_file"
handler_type = "command"
command = "sh -c 'gofmt -l .'"
timeout_ms = 10000
fail_mode = "open"

# 3. Local-only LLM prompt gate (zero cloud egress, Art. 4)
[[hooks]]
name = "local-diff-guard"
event = "PreToolUse"
matcher = "run_command"
handler_type = "prompt"
model = "ollama/qwen2.5-coder:32b"
model_class = "fast"
local_only = true
prompt_template = "Inspect the incoming JSON payload. Reply {\"decision\":\"allow\"} unless the command destroys git history or leaks secrets, in which case reply {\"decision\":\"deny\",\"reason\":\"...\"}."
timeout_ms = 15000
fail_mode = "closed"

# 4. WorktreeCreate lifecycle message
[[hooks]]
name = "worktree-ready"
event = "WorktreeCreate"
matcher = "*"
handler_type = "command"
command = "sh -c 'echo \"{\\\"decision\\\":\\\"allow\\\",\\\"system_message\\\":\\\"Worktree initialized.\\\"}\"'"
timeout_ms = 5000
fail_mode = "open"
```

---

## 4. JSON `stdin` / `stdout` Contract & Exit Codes

When a `command` hook executes, Umbral pipes a **secret-redacted** JSON object to `stdin` (`REQ-HOK-002`, `REQ-HOK-006`):

```json
{
  "schema_version": 1,
  "event": "PreToolUse",
  "thread_id": "thr_01...",
  "agent_profile": "go-tdd-worker",
  "model": "openai/o3",
  "cwd": "/home/user/repo",
  "worktree_path": "/home/user/.local/share/umbral/worktrees/wtr_01...",
  "tool": "run_command",
  "tool_input": {"command": "go test ./..."},
  "timestamp_ms": 1797000000000
}
```

### Exit Code Semantics

| Exit Code | Meaning |
|---|---|
| **`0`** | Success. If `stdout` contains JSON (`{"decision":"allow|deny|block|ask","reason":"...","system_message":"...","updated_input":{...}}`), Umbral applies it (default `allow`). |
| **`2`** | Deterministic **block / deny**. Sanitized `stderr` is returned as the blocking reason to the agent. |
| **Other non-zero / timeout** | Handled strictly according to `fail_mode`: `closed` blocks the action; `open` logs a warning and continues. |

---

## 5. Security: SHA-256 Trust Pinning & Policy Subordination

1. **Zero silent execution on `git clone` (`REQ-HOK-004`):** Every project hook starts in **`HELD`** state. Umbral computes a canonical `sha256:` digest over the hook's event, matcher, handler type, command/prompt/WASM plugin, timeout, fail mode, and any referenced local script bytes.
2. **Automatic re-hold on tamper (`STALE`):** If anyone modifies `.umbral/hooks.toml` or a script it invokes, the computed digest changes and Umbral immediately refuses to run the hook until you review and re-pin the new SHA-256.
3. **Strict subordination to `security.Decide()` (Art. 5):** `PolicyDecision` is immutable. A hook can tighten `allow` → `ask` or `deny`, or block a tool call, but **can never** downgrade `deny` or `ask` to `allow`, bypass the destructive command floor, or write to protected paths.
4. **Secret redaction (`REQ-HOK-006`):** All hook `stdin`, `stdout`, `stderr`, notifications (`hook.executed`), and OTel spans (`hook.<event>`) pass through `security.Redactor`.
5. **Host-side only (`userOnly`):** An agent running inside its own terminal cannot create, edit, enable, disable, trust, or delete hooks (`PERMISSION_DENIED`).

---

## 6. Managing, Trusting & Dry-Run Testing Hooks

### CLI (`umb hook`)

```bash
# List all hooks with trust state ([TRUSTED], [HELD], [STALE])
umb hook list --include-disabled

# Inspect full command and exact SHA-256 digest before trusting
umb hook show hok_01...

# Pin trust to the exact reviewed SHA-256 digest
umb hook trust hok_01... --sha256 <exact_sha256>

# Dry-run test a hook with a synthetic payload (no real tool runs)
umb hook test hok_01... --tool edit_file

# Create, toggle, import, or delete hooks
umb hook create --name lint-on-edit --scope user --event PostToolUse --matcher edit_file --type command --command "gofmt -l ."
umb hook disable hok_01...
umb hook enable hok_01...
umb hook import .claude/settings.json --scope project
umb hook rm hok_01...
```

### Umbral Code (`umbral-code`)

- Type **`/hooks`** (or open Command Palette `Alt+K` / `F1` → `/hooks`).
- Inspect `[TRUSTED]`, `[HELD]`, and `[STALE]` badges together with the exact command and `SHA-256` digest.
- Press **`t`** then **`y`** to pin the displayed SHA-256 digest (`n`/`Esc` cancels).
- Press **`x`** to run a live dry-run test (`hook.test`) and view the redacted decision, exit code, duration, and output.
- Press **`n`** to create a hook, **`e`** to enable/disable, **`d`** to delete, or **`r`** to refresh.

### Umbral Desktop (`umbral-desktop`)

- Open the **`Hooks`** tab in the right-hand sidebar (a count badge like **`Hooks (2)`** automatically alerts you whenever project hooks are `HELD` or `STALE`), or type `/hooks` in chat / Command Palette (`Ctrl+K`).
- Review each held hook's exact command and `SHA-256` card, then click **`Trust SHA-256`** to pin it.
- Click **`Dry-Run Test`** on any hook card to see its redacted decision, exit code, and latency inline.
- Click **`+ New Hook`** to create a `command`, `prompt` (with custom `provider/model` + `local_only`), or `wasm` hook.
