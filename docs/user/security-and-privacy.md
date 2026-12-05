# Security and Privacy

Umbral is built around a strict **local-first, default-deny** security model defined in [`specs/constitution.md`](../../specs/constitution.md). Every remote call, tool execution, extension, and rule update passes through explicit verification gates inside `umbrald`.

```mermaid
flowchart TD
  REQ["Tool Call or Model Request"] --> PEER["Peer Credential Check (SO_PEERCRED / Job Object)"]
  PEER --> POL["Policy Engine (Mode + Signed Rules + Local Rules)"]
  POL -->|Deny| REF["PERMISSION_DENIED"]
  POL -->|Ask| APR["Human Approval (TUI / Desktop)"]
  POL -->|Allow| EXEC{"Exec or Remote Model?"}
  EXEC -->|Exec| SBX["OS Sandbox (Landlock+seccomp / sandbox-exec)"]
  EXEC -->|Model| RED["Secret Redactor + Egress Log"]
  APR -->|Approved| EXEC
  APR -->|Denied| REF
```

## 1. Local-first privacy and egress logging

- **Zero telemetry:** `umbrald` makes no analytics, crash-reporting, or version-check requests by default. Even remote rule checks (`[update] rules_check`) default to `false`.
- **Explicit network destinations:** The only outbound traffic occurs when you configure a remote provider in `models.toml`, add an HTTP MCP server, connect an SSH remote, or explicitly enable `[update] rules_check = true`.
- **Automatic secret redaction:** Before any prompt, tool output, or attachment leaves for a remote model provider, Umbral scans and redacts recognized secret patterns (API keys, private keys, bearer tokens, credentials).
- **Persistent `egress_log`:** Every outbound model request records metadata (provider, model, token count, timestamp, redaction count — never raw secrets) in SQLite's `egress_log` table so you can audit exactly what left your machine.
- **Offline mode:** Set `offline = true` in `models.toml` to block all remote providers at the gateway level (`PROVIDER_UNAVAILABLE`) while keeping local Ollama, `llama.cpp`, LM Studio, and embedded GGUF models working.

## 2. Credentials and the OS keyring

Umbral **refuses plaintext secrets** in `models.toml` and `config.toml` (`CONFIG_INVALID`, exit code `78` on startup).

- Store API keys in your OS keyring (GNOME Keyring / libsecret on Linux, Keychain on macOS, Credential Manager on Windows) and reference them as `keyring:<service>/<account>` (for example `api_key = "keyring:umbral/openrouter"`).
- **Degraded headless mode (`[secrets] allow_env = true`):** On headless servers without a desktop keyring daemon, you may opt in to `env:VAR_NAME` references by setting `[secrets] allow_env = true` in `config.toml`. Umbral marks this as a degraded security posture in `umb status`.

## 3. Policy engine and the destructive-command floor

Every tool call passes through `security.Decide()`. You can test how the policy engine classifies any action without running it:

```bash
umb policy explain --tool run_command --risk Exec --mode full-auto -- "rm -rf /tmp/build"
umb policy explain --tool run_command --risk Exec --thread thr_01... -- "git push --force origin main"
```

Key guarantees:

- **Multi-dialect shell parsing:** Destructive command detection parses `bash`, `zsh`, and `fish` syntax, normalizes canonical flag spellings and compound commands, and catches command substitution (`$(...)`), backticks, and chained pipelines.
- **Untrusted-content tainting (`--tainted`):** When a turn contains untrusted input (for example external tool output or web content), policy rules can escalate actions that would otherwise be allowed.
- **Agent-terminal peer enforcement:** Using kernel peer credentials (`SO_PEERCRED` on Linux, `LOCAL_PEERPID` on macOS, `GetNamedPipeClientProcessId` + Job Objects on Windows), `umbrald` identifies any client spawned inside an agent's PTY or hosted ACP process and refuses privileged methods (`worktree.merge`, `approval.respond`, `skill.install`, `mcp.server.trust`, `rules.*`, `session.input`, `pane.split`, etc.) with `PERMISSION_DENIED`.

## 4. Signed rule bundles and local overrides

Umbral's default destructive-command rules are distributed as **Ed25519-signed bundles** verified against a trust store seeded into the `umbrald` binary.

- **Pinned release key:** `umbral-rules-2026a`
  - Fingerprint: `SHA256:KDVQHGXp79RqucL/1XN2bweYM/CsTnGyLrzNYgDDH9c`
- **No silent downgrade or unverified parse:** Remote bundles (when `[update] rules_check = true`) are signature-checked before JSON parsing, must carry a strictly newer monotonic version, and emit `rules.update_rejected` plus a user notification if verification fails.
- **Manage keys and rollbacks from the CLI:**

```bash
umb rules status
umb rules key list
umb rules rollback
umb rules reset
```

- **Local rule overrides (`rules.local.toml`):** You can place additional rules in your Umbral config directory. Local overrides are **add-only** (they can tighten policy or add custom `ask`/`deny` rules, never weaken the built-in floor), and `umbrald` protects its own config directory from agent writes.

For key rotation, offline verification, and incident recovery, see the [Rule-Signing Runbook](../runbooks/rule-signing.md).

## 5. Kernel sandboxing (`full-auto` and hosted agents)

Under `full-auto` mode (and for hosted ACP agents), `umbrald` confines child processes with OS-native sandboxing by default (`[sandbox] mode = "enforce"`):

- **Linux:** Landlock filesystem restrictions + seccomp syscall filtering.
- **macOS:** Seatbelt (`sandbox-exec`) profile scoping filesystem writes and (when paired with the Model Relay) network egress.
- **Extra writable roots:** You may whitelist clean absolute paths in `[sandbox] write = [...]`, excluding Umbral's protected config/data/runtime directories and any path holding a git repository.

Read [`full-auto` and Sandboxing](full-auto.md) and [Model Relay for Hosted Agents](model-relay.md) for the exact boundaries and limitations.

## 6. Security audit history

Umbral underwent a comprehensive code-level security audit on **2026-11-30**. All identified findings — including peer-credential enforcement, MCP trust pinning, layout `--with-env` consent, worktree hook/`fsmonitor` landing warnings, and shell-dialect parser hardening — were fixed and verified with regression tests.

Read the full report and remediation trail in [2026-11-30 Security Audit & Fixes](../security/audit-2026-11-30/README.md).

## Related guides

- [Data Retention](data-retention.md) — How long command output, blocks, and audit rows are stored.
- [Rule-Signing Runbook](../runbooks/rule-signing.md) — Trust store administration and key rotation.
- [Configuration Reference](../reference/configuration.md) — `[secrets]`, `[sandbox]`, `[update]`, and `[otel]` settings.
