# Daemon, Umbral Code & Umbral Desktop Reference

This page documents command-line flags, exit codes, filesystem paths, injected environment variables, diagnostics, and service units for `umbrald`, `umbral-code`, and `umbral-desktop`.

## `umbrald`

### Flags

| Flag | Default | Description |
|---|---|---|
| `--version` | `false` | Print version and exit `0`. |
| `--db PATH` | OS data path (`umbral.db`) | Override the SQLite database file path. |
| `--socket PATH` | OS runtime socket / named pipe | Override the JSON-RPC socket path. |
| `--check` | `false` | Validate `config.toml`, `models.toml`, and database access without serving, then exit. Cannot be combined with `--takeover`. |
| `--takeover` | `false` | Perform a live PTY handoff from an already-running `umbrald` (Linux and macOS only). Cannot be combined with `--check`. |

### Exit codes

| Code | Sysexits name | Meaning |
|---|---|---|
| `0` | `EX_OK` | Clean shutdown, `--check` succeeded, or another `umbrald` already owns the socket cleanly. |
| `64` | `EX_USAGE` | Invalid flags or conflicting options (e.g. `--takeover` with `--check`). |
| `65` | `EX_DATAERR` | Database unusable or written by a newer schema version. |
| `69` | `EX_UNAVAILABLE` | Socket path unavailable or peer unreachable. |
| `73` | `EX_CANTCREAT` | Cannot create runtime, data, or config directory/file with required permissions. |
| `75` | `EX_TEMPFAIL` | Database is held by another runtime directory, or `--takeover` failed. |
| `78` | `EX_CONFIG` | Malformed `config.toml` or `models.toml`, or invalid security configuration (e.g. plaintext secret). |

---

## `umbral-code`

### Flags

| Flag | Default | Description |
|---|---|---|
| `--socket PATH` | `$UMBRAL_SOCKET_PATH` or OS runtime path | Explicit path to the daemon socket / named pipe. |
| `--daemon-path PATH` | `umbrald` on `PATH` | Path to the `umbrald` binary used for autostart. |
| `--no-autostart` | `false` | Exit with code `69` instead of starting `umbrald` if no daemon is running. |
| `--version` | `false` | Print version and exit `0`. |

### Exit codes

| Code | Meaning |
|---|---|
| `0` | Clean exit. |
| `1` | Usage or runtime error. |
| `69` | Daemon unavailable (`--no-autostart` or failed connection/autostart). |

---

## `umbral-desktop`

### Launch & Flags

```bash
umbral-desktop [--socket PATH] [--daemon-path PATH] [--no-autostart] [--version]
```

- `umbral-desktop` connects to `umbrald` over the same local `0600` JSON-RPC socket / Windows named pipe and autostarts `umbrald` if needed.
- On Linux Wayland, native builds use `-tags wayland`; release packages work across both X11 and Wayland with standard OpenGL (`libGL`) and zero WebKitGTK.

---

## Filesystem paths by OS

| Purpose | Linux | macOS | Windows |
|---|---|---|---|
| **Config** (`config.toml`, `models.toml`, `rules.local.toml`, `AGENTS.md`, `agents/*.md`, `hooks.toml`) | `$XDG_CONFIG_HOME/umbral` (`~/.config/umbral`) | `~/Library/Application Support/Umbral` | `%APPDATA%\Umbral` |
| **Data** (`umbral.db`, worktrees, installed skills/plugins, recordings) | `$XDG_DATA_HOME/umbral` (`~/.local/share/umbral`) | `~/Library/Application Support/Umbral` | `%LOCALAPPDATA%\Umbral` |
| **Runtime** (socket, auth token, `umbrald.log`, hosted agent isolated `HOME`) | `$XDG_RUNTIME_DIR/umbral` (fallback `$TMPDIR/umbral-<uid>`, enforced `0700` owned by UID) | `~/Library/Application Support/Umbral` | `%LOCALAPPDATA%\Umbral\run` + named pipe `\\.\pipe\umbral-<16 hex>` |

**Troubleshooting daemon startup:**
1. Run `umbrald --check` to validate `config.toml`, `models.toml`, and SQLite schema migrations without launching a listener.
2. Inspect `$XDG_RUNTIME_DIR/umbral/umbrald.log` (or the exact log path printed by `umb` / `umbral-desktop` when autostart fails fast).
3. Run `umbrald --socket /tmp/test.sock` in a foreground terminal to observe live startup logs directly.

**Security note:** On Unix, `umbrald` enforces `0700` permissions on the runtime directory and `0600` on the socket and auth token file. On Windows, the named pipe carries an owner-only DACL.

---

## Environment variables injected into panes

Every interactive shell or command pane started by `umbrald` receives:

| Variable | Description |
|---|---|
| `UMBRAL_SESSION_ID` | Current PTY session ID (`ses_...`). |
| `UMBRAL_PANE_ID` | Current pane structural ID (`w<n>:p<m>`). |
| `UMBRAL_WORKSPACE_ID` | Current workspace structural ID (`w<n>`). |
| `UMBRAL_SOCKET_PATH` | Path to the owning daemon's local socket / named pipe. |
| `UMBRAL_BIN_PATH` | Path to the `umbrald` binary's directory for locating `umb`. |
| `UMBRAL_AGENT_SESSION` | Set to `1` inside thread-owned agent shells (informational; security enforcement uses kernel peer credentials, never this variable). |

---

## Service units

### Linux (`systemd --user`)

The `.deb` package installs `umbrald.service` (source: [`packaging/systemd/umbrald.service`](../../packaging/systemd/umbrald.service)):

```bash
systemctl --user enable --now umbrald.service
systemctl --user status umbrald.service
journalctl --user -u umbrald.service -f
```

### macOS (`launchd`)

A user LaunchAgent plist is provided at [`packaging/launchd/io.github.ecrespo.umbral.umbrald.plist`](../../packaging/launchd/io.github.ecrespo.umbral.umbrald.plist):

```bash
cp packaging/launchd/io.github.ecrespo.umbral.umbrald.plist ~/Library/LaunchAgents/
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/io.github.ecrespo.umbral.umbrald.plist
```

See [Installation](../user/installation.md) for platform-specific installation details.
