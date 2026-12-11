---
name: umbral-remote-ssh-and-recording
description: Work with remote machines over SSH in Umbral (federated remote daemons via umb remote and SSH host workflows) and plan or execute terminal and agent session recordings with secret redaction. Use when connecting to remote servers, running remote diagnostics, or capturing/exporting reproducible terminal and agent transcripts.
version: 1.0.0
---

# Umbral Remote SSH & Session Recording

Use this skill when working across remote SSH servers or capturing auditable, redacted session transcripts in Umbral.

## 1. Federated Remote Daemons over SSH (`umb remote`)

When a remote machine runs `umbrald`, connect via SSH Unix-socket forwarding (never an exposed TCP port, `REQ-RMT-001`…`003`):

```bash
umb remote add staging ssh://deploy@staging.example.internal
umb remote list
```

- Remote workspaces appear prefixed with `<host>/` (for example `staging/w1:p1`).
- If the SSH link drops, remote PTY sessions remain alive on the remote daemon and automatically reconnect with exponential backoff (1s → 2s → 4s → 8s → 16s → 30s).
- Remote agent turns, approvals, and `egress_log` entries stay strictly on the remote daemon.

## 2. Direct / Agentless SSH Targets (`umb ssh`, Desktop & TUI)

When a remote server does NOT run `umbrald`, connect directly over SSH + SFTP (`DD-032`, `REQ-RMT-004`…`009`):

```bash
umb ssh discover                                       # read-only ~/.ssh/config discovery
umb ssh add prod-api 10.0.1.5 --user deploy --cwd /srv/api
umb ssh test prod-api                                  # returns SHA-256 fingerprint on first connect
umb ssh trust prod-api SHA256:<verified-fingerprint>   # explicit TOFU trust
umb ssh list
```

- **Switch targets live:** Click **This Computer / SSH Host >** in Umbral Desktop's composer or press **`alt+h`** (`/target`) in `umbral-code`. Active SSH targets show a prominent `[SSH: <host>]` badge on the composer and on every approval prompt.
- **Direct SSH terminal & remote agent:** Terminal sessions open an interactive SSH PTY rendered in `libghostty-vt` (recordable with `umb record` / `● REC` / `alt+r`); agent threads with `execution_target = "ssh:<host>"` route `run_command` over SSH `exec` and `read_file`/`write_file`/`edit_file`/`list_dir` atomically over pure-Go SFTP.
- **Security invariants (Art. 4 & 5):**
  - **Never pass passwords in SSH URLs, CLI arguments, config files, or logs.** Authenticate via `ssh-agent` (`SSH_AUTH_SOCK`) or OS-keyring-protected private keys.
  - **Strict `known_hosts` verification:** Never bypass host-key verification. Confirm SHA-256 fingerprints explicitly via TOFU on first connection and stop immediately on any mismatch (MITM protection).
  - **No `full-auto` on direct SSH:** Local OS kernel confinement cannot bound a remote server, so `full-auto` is refused with `VALIDATION_ERROR` (`REQ-RMT-007`). Every remote `Exec`/`WriteFS` passes `security.Decide()` with the `[SSH: <host>]` label shown in approvals.
  - **Remote output is untrusted (`tainted = true`):** All remote command outputs and SFTP reads taint the turn (`REQ-SEC-006`) and log entries in `egress_log`.

## 3. Capturing & Exporting Synchronized Terminal + Agent Session Recordings

- **Start, pause, stop, list, and export synchronized recordings (`umb record`, Desktop `● REC`, TUI `alt+r` / `/record`):**
  ```bash
  umb record start --session <ses_id> --thread <thr_id> --title "release verification"
  umb record list
  umb record stop <rec_id>
  umb record export <rec_id> --format cast -o session.cast
  umb record export <rec_id> --format markdown -o session.md
  umb record export <rec_id> --format bundle -o session.tar.gz
  ```
- **What gets captured:** Standard asciicast v2 (`.cast`, replayable with `asciinema play`) with embedded agent step markers (`"m"`) synchronized with `.agent.jsonl` (deltas, tool calls, approvals, blocks, turns).
- **Privacy rule (Art. 4 & 5):** Every terminal chunk passes through a 512-byte sliding-window ANSI-aware secret redactor before hitting disk and again on export; `capture_input` defaults to `false` so passwords are never recorded.
- **Turn trajectories & blocks:** Use `umb trace export <trn_id>` and `umb block get <blk_id>` for single-turn or single-command snapshots.
