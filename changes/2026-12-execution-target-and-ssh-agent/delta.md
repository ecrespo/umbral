# Delta `2026-12-execution-target-and-ssh-agent`

- **Date:** 2026-12-07
- **Status:** Ratified (Tech Lead explicit approval on 2026-12-07: `This Computer` / `SSH Host` execution target selector inspired by Antigravity, direct/agentless SSH terminal PTY + remote agent execution via SSH Exec & pure-Go SFTP, strict `known_hosts` TOFU SHA-256 verification, zero `full-auto` on direct SSH, and clean extensibility for future Android/iPhone mobile remote control)
- **Scope:**
  1. **SQLite Migration `0019_ssh_targets.sql` & `internal/ssh` Hexagonal Module (`REQ-RMT-004`, `REQ-RMT-009`):**
     - Adds `ssh_hosts` table (`ssh_` ULID prefix) storing `name` (UNIQUE), `hostname`, `port`, `username`, `identity_file`, `remote_cwd`, `mode` (`direct` | `daemon`), `known_host_fingerprint`, `created_at`, `last_connected_at`.
     - Adds backward-compatible additive column `execution_target TEXT NOT NULL DEFAULT 'local'` to `threads` and `sessions`.
     - Implements `ExecutionTarget` (`local` | `ssh_direct` | `remote_daemon`), strict host/user/port/cwd validation (never accepts passwords in URLs/config), read-only `~/.ssh/config` discovery (`github.com/kevinburke/ssh_config`), connection pool over `golang.org/x/crypto/ssh` authenticating exclusively via `SSH_AUTH_SOCK` (`github.com/xanzy/ssh-agent`) or OS-keyring-protected private keys, and strict `github.com/skeema/knownhosts` host-key verification with explicit SHA-256 TOFU confirmation (`ErrUnknownHostKey` on new hosts, `ErrHostKeyMismatch` on changed keys — never `InsecureIgnoreHostKey`).
  2. **Direct SSH Terminal PTY (`SSHPTY`, `REQ-RMT-005`):**
     - Implements `sessions/ports.PTY` over an interactive `golang.org/x/crypto/ssh` session (`RequestPty`, `WindowChange`, `Signal`), rendering inside `libghostty-vt`, supporting resize/signals/session recording (`REQ-REC-001`), and degrading shell integration cleanly (`integration: none`).
  3. **Transport-Agnostic Agent Tool Execution (`TargetExecutor` & `SSHExecutor`, `REQ-RMT-006`, `REQ-RMT-007`):**
     - Introduces `tools/ports.TargetExecutor` (`RunCommand`, `ReadFile`, `WriteFile`, `ListDir`, `Grep`, `Glob`) so `run_command`, `read_file`, `write_file`, `edit_file`, `list_dir`, `grep`, and `glob` route transparently to `SSHExecutor` (SSH `exec` + pure-Go `github.com/pkg/sftp`) whenever `env.ExecutionTarget` targets an `ssh:<name>` host.
     - Enforces Art. 5 security: every remote `WriteFS`/`Exec` passes `security.Decide()` + destructive floor; approval prompts display `[SSH: <host>]`; `full-auto` is refused with `VALIDATION_ERROR` on `ssh_direct` threads; every remote tool result returns `Tainted: true`; remote executions record entries in `egress_log`.
  4. **JSON-RPC API, CLI, Desktop & TUI Target Selector (`REQ-RMT-008`, `REQ-DSK-011`, `REQ-TUI-008`):**
     - Adds `ssh.host.list`, `ssh.host.discover`, `ssh.host.add`, `ssh.host.remove`, `ssh.host.test`, `ssh.host.trust_fingerprint` (§5.57; mutating/trust methods `userOnly: true`), notification `ssh.host_state_changed` (§6), optional `execution_target` on `thread.create`/`session.create`, and CLI `umb ssh list|discover|add|remove|test|trust`.
     - Adds Antigravity-style execution target selector (`This Computer` / `SSH Host >` with saved hosts, `~/.ssh/config` hosts, `+ Add SSH Host…`, SHA-256 TOFU confirmation dialog, and `[SSH: host]` badges in composer & approvals) to `umbral-desktop` (`en`/`es`) and `umbral-tui` (`alt+h`).
  5. **Future Mobile Remote-Control Extensibility Blueprint (`REQ-RMT-009`):**
     - Documents clean capability & scoped-device-token extension points in `DD-032` for a future Android/iPhone thin client over Zero-Trust transport (Tailscale/WireGuard/SSH reverse tunnel/mTLS) without adding dead code or weakening local peer-UID checks.
- **Architecture:** `DD-032` in `specs/technical/umbral-architecture.md`.
- **Tasks:** `T-SSH-01` … `T-SSH-08` in `specs/tasks/umbral-hardening-tasks.md`.
