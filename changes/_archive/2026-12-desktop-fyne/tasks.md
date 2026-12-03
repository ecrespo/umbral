# Tasks — Pure-Go Fyne v2 Desktop Client (`2026-12-desktop-fyne`)

> Delta: `changes/2026-12-desktop-fyne/delta-spec.md` (`PROPOSED`).
> ADR: `docs/adr/ADR-0003-desktop-toolkit-fyne.md`.
> Plan: `changes/2026-12-desktop-fyne/plan.md`.
> Every task follows TDD-first: write failing headless Fyne tests (`fyne.io/fyne/v2/test`) or smoke assertions before implementation and verify mutations redden them.

### [x] 2026-12-02 T-FYN-01 · Fyne module bootstrap, Art. 9 dependency check, Umbral theme, and window identity (`WM_CLASS` / `app_id`)
- **What:** Pin `fyne.io/fyne/v2` (≥ v2.6) in `cmd/umbral-desktop/go.mod` (Art. 9 license/CVE check), create the Fyne app shell (`io.github.ecrespo.Umbral`), custom Umbral dark/light `fyne.Theme`, embedded kit icon (`//go:embed` verified against `CHECKSUMS.sha256`, no regeneration per `REQ-PKG-006`), `fyne.Do` event dispatcher over `desktop.Bridge`, and update `packaging/desktop/Dockerfile` from GTK4/WebKitGTK to OpenGL/X11/Wayland dev headers on the `glibc ≥ 2.36` baseline. Verify `WM_CLASS` (`xwininfo` under `xvfb`) and `set_app_id` (`WAYLAND_DEBUG=client`) equal `io.github.ecrespo.Umbral`.
- **REQ:** REQ-DSK-001, REQ-DSK-004, REQ-PKG-004, REQ-PKG-006
- **Files:** `cmd/umbral-desktop/go.mod`, `cmd/umbral-desktop/go.sum`, `cmd/umbral-desktop/main.go`, `cmd/umbral-desktop/theme.go`, `cmd/umbral-desktop/icon_check_test.go`, `packaging/desktop/Dockerfile`, `scripts/desktop_imports.sh`
- **Depends on:** Delta `2026-12-desktop-fyne` ratification
- **Done:** `go test -race ./...` inside `cmd/umbral-desktop` passes with headless `fyne/v2/test`; `scripts/desktop_imports.sh` passes; Docker build produces `bin/umbral-desktop` with zero WebKitGTK dependency; `xwininfo` under `xvfb` reports `WM_CLASS = io.github.ecrespo.Umbral`.

### [x] 2026-12-02 T-FYN-02 · Custom Fyne VT terminal pane widget over `vtframe.Frame`
- **What:** Build the native Fyne terminal widget (`cmd/umbral-desktop/ui/terminal.go`) that paints `vtframe.Frame` rows (styled runs, foreground/background RGB/256/default colors, bold/italic/underline/inverse, cursor cell), calculates `(cols, rows)` from monospace font metrics and resizes via `Bridge.Resize`, handles keyboard input (`TypedRune`, `TypedKey`, Ctrl/Alt/arrow/function/escape chords, clipboard copy/paste, `ctrl+]` take-over) via `Bridge.Input`, and throttles repaints cleanly on `fyne.Do`.
- **REQ:** REQ-DSK-001, REQ-DSK-004, REQ-FTU-002
- **Files:** `cmd/umbral-desktop/ui/terminal.go`, `cmd/umbral-desktop/ui/terminal_keys.go`, `cmd/umbral-desktop/ui/terminal_test.go`
- **Depends on:** T-FYN-01
- **Done:** Headless `fyne/v2/test` suite verifies styled frame rendering, cursor updates, resize calculations, key-to-VT byte encoding (including Ctrl-C, arrows, UTF-8, `ctrl+]`), and thread-safe `fyne.Do` updates under `-race` (`TestTerminalWidgetRendersVTFrame_REQ_DSK_004`, `TestTerminalWidgetEncodesKeysAndResize_REQ_DSK_004`).

### [x] 2026-12-02 T-FYN-03 · Workspaces, tabs, recursive split panes, blocks, notifications, and live-handoff reconnect
- **What:** Implement the main workspace shell in Fyne: sidebar with workspace list and `attention_state` rollups, tab bar, recursive horizontal/vertical `container.Split` tree driven by `session.snapshot` (preserving layout ratios and pane focus), block list panel with sanitized single-line commands, status bar displaying `notification.posted` and `reconnecting`/`reconnected` banner across `umbrald --takeover` (`Bridge` + `client.Redial`).
- **REQ:** REQ-DSK-001, REQ-DSK-004, REQ-HND-001, REQ-NTF-001
- **Files:** `cmd/umbral-desktop/ui/workspace.go`, `cmd/umbral-desktop/ui/blocks.go`, `cmd/umbral-desktop/ui/status.go`, `cmd/umbral-desktop/ui/workspace_test.go`
- **Depends on:** T-FYN-02
- **Done:** Headless `fyne/v2/test` suite verifies workspace switching, recursive split rendering, block sanitization (no control/bidi escapes), foreground notification display, and re-attach after `reconnecting` → `reconnected` (`TestWorkspaceSplitsAndReconnect_REQ_DSK_001`).

### [x] 2026-12-02 T-FYN-04 · Threads, approvals (per-hunk), and sandbox confinement disclosure
- **What:** Implement the Threads & Approvals view over `Bridge.Threads` (`REQ-ORC-003`): workspace-scoped thread list with `attention_state`, `queued` count, worktree indicator, message stream, prompt input, cancel button, sandbox confinement/degraded notice (`REQ-SBX-003`/`006`), and approval cards with per-hunk checkboxes sending selected hunk IDs on approve-once (`approval.respond`) while requiring all hunks on approve-for-thread.
- **REQ:** REQ-DSK-001, REQ-DSK-002, REQ-ORC-003, REQ-SBX-003, REQ-SBX-006
- **Files:** `cmd/umbral-desktop/ui/threads.go`, `cmd/umbral-desktop/ui/approvals.go`, `cmd/umbral-desktop/ui/threads_test.go`
- **Depends on:** T-FYN-03
- **Done:** Headless `fyne/v2/test` suite verifies thread focus/unfocus lifecycle, partial hunk approval payload (`hunks` field), approve-for-thread all-hunks invariant, and confinement disclosure text (`TestApprovalHunkSelection_REQ_DSK_002`, `TestThreadsViewTracksWorkspaceAttention_REQ_ORC_003`).

### [x] 2026-12-03 T-FYN-05 · Worktree per-hunk review, landing hook/`fsmonitor` warnings, and file tree editor
- **What:** Implement the Worktrees review view (`REQ-DSK-002`, `REQ-WT-003`, `T-HRD-41`) and Files view (`REQ-DSK-003`):
  - Worktrees: unified diff grouped by file and hunk with checkboxes, `"Reject unchecked"` (`worktree.reject_hunks` with `revision`), landing warning banner + offending file markers when `warnings` is present, Merge confirmation dialog repeating every warned path, and Discard confirmation.
  - Files: `widget.Tree` over `worktree.files` with changed-file badges, file viewer/editor backed by `worktree.read_file` (read-only unless `editable`), and `"Save"` sending `worktree.write_file` with optimistic-lock `sha256` and conflict feedback.
- **REQ:** REQ-DSK-002, REQ-DSK-003, REQ-WT-003, REQ-WT-004
- **Files:** `cmd/umbral-desktop/ui/worktrees.go`, `cmd/umbral-desktop/ui/files.go`, `cmd/umbral-desktop/ui/worktrees_test.go`, `cmd/umbral-desktop/ui/files_test.go`
- **Depends on:** T-FYN-04
- **Done:** Headless `fyne/v2/test` suite verifies hunk rejection, landing warning banner + merge dialog warning list (clearing after rejecting the offending hunk), read-only vs. editable file open, and `sha256` save/conflict handling (`TestWorktreeReviewLandingWarnings_REQ_WT_003`, `TestFileTreeReadAndSaveLock_REQ_DSK_003`).

### [x] 2026-12-03 T-FYN-06 · MCP servers tab with digest-pinned trust
- **What:** Implement the MCP tab over `Bridge.McpTools` and `Bridge.TrustMcp` (`REQ-SEC-006`, parity with `T-HRD-40`): tab badge counting held servers from start, per-server status rows, `"Show tools"` clearing prior tools and displaying sanitized wrapped tool name/description/schema + `sha256:` digest, `"Trust these tools"` positioned after the last tool and submitting the exact rendered digest, and automatic clear + re-read requirement on `CONFLICT` or error.
- **REQ:** REQ-DSK-001, REQ-DSK-004, REQ-SEC-006
- **Files:** `cmd/umbral-desktop/ui/mcp.go`, `cmd/umbral-desktop/ui/mcp_test.go`
- **Depends on:** T-FYN-03
- **Done:** Headless `fyne/v2/test` suite verifies held badge count, sanitized rendering, digest-pinned trust success, and clearing/refusal on `CONFLICT` or stale digest (`TestFyneMcpTabTrustsDisplayedDigest_REQ_SEC_006`).

### [x] 2026-12-03 T-FYN-07 · End-to-end `xvfb` + Mesa smoke test, Windows `.exe` build check, and macOS build check
- **What:** Port the smoke-test driver hook (`--smoke-marker`, `--smoke-mcp` or env vars) into the Fyne client and update `scripts/desktop_smoke.sh`, `Taskfile.yml`, and `.github/workflows/ci.yml`:
  - Run `go test -race ./...` inside `cmd/umbral-desktop` (headless Fyne UI tests).
  - Run `scripts/desktop_smoke.sh` under `xvfb-run` with `LIBGL_ALWAYS_SOFTWARE=1` against a real `umbrald`, verifying `WM_CLASS = io.github.ecrespo.Umbral`, live shell roundtrip (`echo smoke-$((marker+1))`), and trusting `scripts/fake_mcp_server.py` from the MCP tab.
  - Verify `windows-latest` CI compiles `umbral-desktop.exe` with `rsrc_windows_amd64.syso` (`REQ-PKG-005`) and `macos-latest` CI compiles `umbral-desktop` cleanly.
- **REQ:** REQ-DSK-001, REQ-DSK-004, REQ-PKG-004, REQ-PKG-005, REQ-SEC-006
- **Files:** `cmd/umbral-desktop/smoke.go`, `scripts/desktop_smoke.sh`, `Taskfile.yml`, `.github/workflows/ci.yml`
- **Depends on:** T-FYN-05, T-FYN-06
- **Done:** All desktop CI jobs (`desktop` on Linux, `windows`, `macos`) pass green with both headless Fyne tests and the live-daemon `xvfb` smoke test.

### [x] 2026-12-03 T-FYN-08 · Remove Wails v3 remnants, update specs, QA walk, and documentation
- **What:** Remove `cmd/umbral-desktop/frontend/` (`index.html`, `style.css`, `app.js`) and all `github.com/wailsapp/wails/v3` references; fold ratified delta `2026-12-desktop-fyne` into `specs/prd/umbral-f2.md`, `specs/prd/umbral-mvp.md`, and `specs/technical/umbral-architecture.md` §5.3h/§9.3; update `docs/qa/f2-desktop.md`, `docs/user/installation.md`, `docs/user/tui-and-desktop.md`, and `docs/index.md` (linking `ADR-0003`); archive `changes/2026-12-desktop-fyne/`.
- **REQ:** REQ-DSK-001, REQ-DSK-004, REQ-PKG-015
- **Files:** `cmd/umbral-desktop/**`, `specs/prd/umbral-f2.md`, `specs/prd/umbral-mvp.md`, `specs/technical/umbral-architecture.md`, `docs/qa/f2-desktop.md`, `docs/user/installation.md`, `docs/user/tui-and-desktop.md`, `docs/index.md`
- **Depends on:** T-FYN-07
- **Done:** Zero references to Wails v3 or WebKitGTK/WebView2 remain in code or active docs; `task specs`, `task arch`, `task lint`, `task desktop`, `task desktop:smoke`, and `lat check` all pass.

## Traceability matrix

| REQ | Tasks | Verification |
|---|---|---|
| REQ-DSK-001 | T-FYN-01, T-FYN-02, T-FYN-03, T-FYN-04, T-FYN-06, T-FYN-07, T-FYN-08 | `TestWorkspaceSplitsAndReconnect_REQ_DSK_001` (headless Fyne) + `scripts/desktop_smoke.sh` (live daemon under `xvfb` + Mesa) |
| REQ-DSK-002 | T-FYN-04, T-FYN-05 | `TestApprovalHunkSelection_REQ_DSK_002` + `TestWorktreeReviewLandingWarnings_REQ_WT_003` (headless Fyne) |
| REQ-DSK-003 | T-FYN-05 | `TestFileTreeReadAndSaveLock_REQ_DSK_003` (headless Fyne) |
| REQ-DSK-004 | T-FYN-01, T-FYN-02, T-FYN-03, T-FYN-06, T-FYN-07, T-FYN-08 | `TestTerminalWidgetRendersVTFrame_REQ_DSK_004`, `TestTerminalWidgetEncodesKeysAndResize_REQ_DSK_004`, `TestFyneMcpTabTrustsDisplayedDigest_REQ_SEC_006`, plus `scripts/desktop_smoke.sh` and zero-WebView build check |
| REQ-PKG-015 | T-FYN-07, T-FYN-08 | `windows-latest` CI build of `umbral-desktop.exe` (`REQ-PKG-005` icon check) + `T-PKG-14` `.exe` installer without WebView2 |
