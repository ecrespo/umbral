# Checkpoint — Fyne v2 Desktop Migration (`T-FYN-01` … `T-FYN-04` Complete)

- **Date:** 2026-12-02
- **Branch:** `feat/T-FYN-01-fyne-bootstrap` (branched from `develop` at `1bbcf97`)
- **Delta & ADR:** `changes/2026-12-desktop-fyne/` (`APPROVED 2026-12-02`), `docs/adr/ADR-0003-desktop-toolkit-fyne.md` (`Accepted`)
- **Working tree:** clean (only pre-existing untracked `skills/` directory, untouched)

## Merged into `develop` earlier this session

- **PR #111** (`3605486`): `T-HRD-41` — worktree landing warnings for `core.hooksPath` and `core.fsmonitor`.
- **PR #112** (`e979ead`): `T-REL-03` closed (`v0.1.0-rc.2` verified), Addendum J ratified and `changes/_archive/2026-11-security-audit/` archived, `T-HRD-01` negative verification + `scripts/verify_rule_signing.sh`.
- **PR #113** (`546d940`): Full website-ready documentation under `docs/` (`docs/index.md`, `docs/user/*`, `docs/reference/*`, `README.md`) + ratified and archived delta `2026-12-distribution-packages` (`REQ-PKG-010` … `REQ-PKG-016`, `T-PKG-09` … `T-PKG-15` for release 0.1.0 with headless `umbral` vs. `umbral-desktop` split on Linux and macOS).
- **PR #114** (`1bbcf97`): Approved SDD artifacts for migrating `umbral-desktop` from Wails v3 to pure-Go **Fyne v2** (`T-FYN-01` … `T-FYN-08` execute before `T-PKG-09` … `T-PKG-15`; dark theme default).

## Completed on `feat/T-FYN-01-fyne-bootstrap` (unpushed local commits)

All 4 tasks were implemented strictly TDD-first (red tests → implementation → green under `go test -race` → mutation teeth checks → `gofumpt` + `golangci-lint` with `gosec` 0 issues → `task specs` + `task arch` + `lat check`).

| Commit | Task | What was built & verified |
|---|---|---|
| `cb44ba6` | `[x] T-FYN-01` | Pinned `fyne.io/fyne/v2 v2.8.3` in isolated module `cmd/umbral-desktop` (`govulncheck` clean, Art. 9). Added pure-Go `cmd/umbral-desktop/fyneapp` (zero OpenGL/X11/libghostty cgo in headless tests): dark-default `UmbralTheme` (`#100d2e`/`#16123d`/`#ffb443`), embedded 256px kit icon verified against `CHECKSUMS.sha256` (`REQ-PKG-006`), `fyne.Do` thread-safe `Dispatcher`, and `Shell`. Added `cmd/umbral-desktop/fyne/` entrypoint with X11 `WM_CLASS` hook (`driver.NativeWindow` → `XSetClassHint`; Wayland `app_id` set natively by Fyne GLFW 3.4). Added Debian 12 OpenGL `packaging/desktop/Dockerfile.fyne` (zero GTK 4 / WebKitGTK 6.0), `build_fyne.sh`, and `scripts/fyne_wmclass_smoke.sh` (verified `WM_CLASS = ("io.github.ecrespo.Umbral" "io.github.ecrespo.Umbral")` under `xvfb` + Mesa `llvmpipe`). **4/4 mutations killed.** |
| `dc2c967` | `[x] T-FYN-02` | Native Fyne VT terminal pane widget (`fyneapp/terminal.go`, `terminal_keys.go`, `terminal_test.go`) painting `internal/desktop/ports.Frame` rows (styled runs, RGB/default colors, run backgrounds, underline/strike/faint, cursor, coalesced `fyne.Do` refresh safe under `-race`), `CalcGridSize` + `OnResize` deduplication, full VT key encoder (special keys, F1–F12, Ctrl/Alt chords, UTF-8 `TypedRune`, Copy/Paste, and `Ctrl+]` take-over `REQ-FTU-002`). Allowed `internal/desktop/ports` in `scripts/desktop_imports.sh` (selftest green). **6/6 mutations killed.** |
| `ff78d67` | `[x] T-FYN-03` | Narrow `BridgeClient` interface (`bridge_iface.go`), control/bidi sanitization (`sanitize.go`, `REQ-TUI-001` / `T-HRD-38` parity), `StatusBar` (`status.go`, `notification.posted` + live-handoff reconnect states), `WorkspaceView` (`workspace.go`: sidebar attention rollups, closed filtering, tab switch + `Detach`, recursive `HSplit`/`VSplit` with clamped ratios, live frame routing, snapshot refresh + re-attach on `EventReconnected`), `BlocksView` (`blocks.go`: `block.list` + `block.get` plain output), wired into `Shell.MountWorkspace` and `cmd/umbral-desktop/fyne/main.go` (rebuilt cleanly in Debian 12 container). **6/6 mutations killed.** |
| `7b4c8d3` | `[x] T-FYN-04` | Reusable `HunkPicker` (`hunks.go` — shared with `T-FYN-05` Worktrees), `ThreadsView` (`threads.go`: workspace-scoped `Bridge.Threads` / `REQ-ORC-003`, paginated `thread.get`, `thread.focus`/`LeaveThread`, 26-char ULID `client_msg_id` on `thread.send`, `thread.cancel`, `thread.delta`, exact `REQ-SBX-003`/`006` confinement notices), and `ApprovalsView` (`approvals.go`: pending badge, per-hunk `ApproveOnce`, whole-call guard on `ApproveForThread`, zero-hunk refusal, `Deny`). **6/6 mutations killed.** |

## Remaining Fyne tasks (`changes/2026-12-desktop-fyne/tasks.md`)

1. **`[ ] T-FYN-05` — Worktree per-hunk review, landing hook/`fsmonitor` warnings, and file tree editor** (`REQ-DSK-002`, `REQ-DSK-003`, `REQ-WT-003`, `REQ-WT-004`):
   - `cmd/umbral-desktop/fyneapp/worktrees.go` + `worktrees_test.go`: list workspace worktrees (`worktree.list`), load `worktree.diff` using existing `HunkPicker` (with `warnings` banner + per-file warning markers from `T-HRD-41`), `"Reject unchecked"` calling `worktree.reject_hunks` with `revision` (clearing warnings when offending hunks are rejected), Merge confirmation dialog repeating every warned path, and Discard confirmation.
   - `cmd/umbral-desktop/fyneapp/files.go` + `files_test.go`: `widget.Tree` over `worktree.files` marking changed paths, read-only vs. editable `worktree.read_file`, and `"Save"` sending `worktree.write_file` with optimistic-lock `expected_sha256` and conflict handling.
   - Mount `Worktrees` and `Files` tabs into `Shell.MountWorkspace`.
2. **`[ ] T-FYN-06` — MCP servers tab with digest-pinned trust** (`REQ-DSK-001`, `REQ-DSK-004`, `REQ-SEC-006`):
   - Extend `BridgeClient` with `McpTools(name string) (desktop.McpListing, error)` and `TrustMcp(name, digest string) (json.RawMessage, error)`.
   - `cmd/umbral-desktop/fyneapp/mcp.go` + `mcp_test.go`: held-server badge count, per-server status rows, `"Show tools"` clearing prior tools and displaying sanitized wrapped name/description/schema + `sha256:` digest, `"Trust these tools"` below the last tool sending the exact displayed digest, automatic clear + re-read required on `CONFLICT` or error (parity with `T-HRD-40`).
   - Mount `MCP` tab into `Shell.MountWorkspace` and forward `mcp.server_state` notifications (without wiping open tools of a different server).
3. **`[ ] T-FYN-07` — Live `xvfb` + Mesa smoke test, Windows `.exe` and macOS CI checks** (`REQ-DSK-001`, `REQ-DSK-004`, `REQ-PKG-004`, `REQ-PKG-005`, `REQ-SEC-006`):
   - Port smoke driver (`UMBRAL_DESKTOP_SMOKE`, `UMBRAL_DESKTOP_SMOKE_MCP`) into Fyne client (`cmd/umbral-desktop/fyne/smoke.go` or `fyneapp/smoke.go`).
   - Prove live shell roundtrip (`echo smoke-$((marker+1))`), `WM_CLASS = io.github.ecrespo.Umbral`, and trusting `scripts/fake_mcp_server.py` from the Fyne MCP tab against a real `umbrald` under `xvfb-run` + `LIBGL_ALWAYS_SOFTWARE=1`.
   - Verify Linux, Windows (`rsrc_windows_amd64.syso`), and macOS builds in CI.
4. **`[ ] T-FYN-08` — Remove Wails v3 remnants, fold delta into `specs/`, update QA & docs, archive delta** (`REQ-DSK-001`, `REQ-DSK-004`, `REQ-PKG-015`):
   - Move Fyne entrypoint to `cmd/umbral-desktop/main.go`, delete `cmd/umbral-desktop/frontend/` and Wails v3 from `go.mod`/`go.sum`, replace `packaging/desktop/Dockerfile` with `Dockerfile.fyne` (removing GTK 4 / WebKitGTK 6.0 from `ci.yml` and `Taskfile.yml`).
   - Fold `changes/2026-12-desktop-fyne/` into `specs/prd/umbral-f2.md`, `specs/prd/umbral-mvp.md`, `specs/technical/umbral-architecture.md` §5.3h/§9.3, and archive under `changes/_archive/2026-12-desktop-fyne/`.
   - Update `docs/user/installation.md`, `docs/user/tui-and-desktop.md`, `docs/qa/f2-desktop.md`, and `docs/index.md`.

## After `T-FYN-08` (Release 0.1.0 roadmap)

1. Implement **`T-PKG-09` … `T-PKG-15`** (Debian/Ubuntu `.deb` split, Fedora `.rpm` split, Flatpak, Snap classic, AppImage, Windows `.exe` without WebView2, macOS `.dmg` + headless `.tar.gz`).
2. Complete remaining manual release 0.1.0 gates: **`T-HRD-01`** positive check (offline USB signing key with `./scripts/verify_rule_signing.sh`), **`T-REL-02`** (`docs/qa/f1-tui.md`), and **`T-REL-01`** (7-day TUI daily driver).

## Quick resume command for next session

```bash
git status                              # should be on feat/T-FYN-01-fyne-bootstrap
cd cmd/umbral-desktop && go test -race ./fyneapp/...
# Next task: T-FYN-05 (Worktrees + Files views, TDD-first)
```
