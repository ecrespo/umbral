# Delta `2026-12-activity-mode-and-port-forwarding`

- **Status:** Approved (per Tech Lead approval of Phase B SDD plan `v0.2` — Activity Mode, Active TCP Ports & SSH Port Forwarding)
- **Date:** 2026-12-11
- **Design Decision:** `DD-036`
- **API Version:** `1.78` (additive within `protocol_version = 1`; 3 new `ssh.forward.*` RPC methods, 1 new notification `ssh.forward_changed`, optional `Pane.listening_ports`; zero database migrations)
- **Tasks:** `T-TUX-07`, `T-TUX-08`, `T-TUX-09`, `T-TUX-10`, `T-TUX-11`, `T-TUX-12`
- **Requirements:** `REQ-DSK-015`, `REQ-TUI-012`, `REQ-RMT-010`, `REQ-RMT-011`, `REQ-DSK-016`

## Decisions

1. **Activity Mode (`REQ-DSK-015`, `REQ-TUI-012`):**
   - `umbral-desktop` adds a `Workspaces | Activity` toggle at the top of the left rail showing all live threads and panes sorted by urgency (`blocked` → `working` → unread `done`), with 1-click focus that preserves unsent chat drafts.
   - `umbral-code` adds an Activity Switcher overlay (`Alt+A` when block list is closed, `Alt+W` or `/activity` anytime) listing active/waiting threads and panes sorted by urgency (`blocked → working → done`), jumping directly on `Enter`.
2. **Read-Only Local Listening TCP Port Discovery (`REQ-RMT-010`):**
   - `internal/sessions/adapters/portscan` inspects listening TCP ports owned by local managed PTY process trees (read-only `/proc/<pid>/fd` + `/proc/net/tcp{,6}` on Linux; graceful fallback on non-Linux), capped at 16 sorted unique TCP ports per pane, refreshed periodically and exposed on `Pane.listening_ports` (API §4, omitted when empty) + `pane.updated`.
3. **Localhost-Only SSH TCP Port Forwarding (`REQ-RMT-011`):**
   - `internal/ssh/forward.go` opens authenticated local TCP tunnels (`127.0.0.1:<local_port>` → remote `<remote_host>:<remote_port>`) over the existing pooled `sshclient` connections (`DialTCP`).
   - Security invariants: listener binds strictly to `127.0.0.1` (never `0.0.0.0`); `remote_host` restricted to loopback (`127.0.0.1`, `localhost`, `::1`); `ssh.forward.add` and `ssh.forward.remove` are strictly `userOnly`; all tunnels tear down cleanly on host removal, disconnect, or daemon shutdown.
   - Exposed via `ssh.forward.list`, `ssh.forward.add`, `ssh.forward.remove` (API §5.59), `ssh.forward_changed` notification (§6), `umb forward list|add|remove` CLI, and 1-click Desktop port badges.
4. **Desktop Port Badges, Drag & Drop & Read-Only Terminal Inspector (`REQ-DSK-016`):**
   - Pane headers render detected `:PORT` badges with 1-click open-in-browser (local) or SSH port-forward trigger.
   - `umbral-desktop` handles Drag & Drop of local files, folders (with 1-by-1 write approval), and images onto the composer or shell-escaped paths into a local terminal pane.
   - Read-only Terminal & Protocol Inspector modal (`Ctrl+Shift+I` or Command Palette) surfaces `vtframe` dimensions/stats, OSC 7501/9;4 states, `listening_ports`, active SSH forwards, and daemon health.
