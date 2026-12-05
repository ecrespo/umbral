# Implementation Plan — `umbral-desktop` Migration to Fyne v2

- **Delta:** `changes/2026-12-desktop-fyne/delta-spec.md`
- **ADR:** `docs/adr/ADR-0003-desktop-toolkit-fyne.md`
- **Tasks:** `changes/2026-12-desktop-fyne/tasks.md` (`T-FYN-01` … `T-FYN-08`)
- **Date:** 2026-12-02

## 1. Execution order and PR slicing

Following `AGENTS.md` (one task per branch and PR, tests first, mutation-checked):

```mermaid
flowchart LR
  P1["Phase 1: Bootstrap & VT Widget (T-FYN-01, T-FYN-02)"] --> P2["Phase 2: Core Workspace & MCP Views (T-FYN-03, T-FYN-06)"]
  P2 --> P3["Phase 3: Agent, Hunks & Files Views (T-FYN-04, T-FYN-05)"]
  P3 --> P4["Phase 4: Live Smoke, Cross-OS CI & Cutover (T-FYN-07, T-FYN-08)"]
  P4 --> PKG["Release 0.1.0 Packaging (T-PKG-09 .. T-PKG-15)"]
```

### Phase 1 — Bootstrap, Theme, Identity, and Terminal Widget (`T-FYN-01`, `T-FYN-02`)
1. **Art. 9 dependency audit:** Inspect `fyne.io/fyne/v2` (BSD-3-Clause, compatible with Apache-2.0) and its transitive `go.sum` with `govulncheck` / license check inside `cmd/umbral-desktop`.
2. **Docker & CI baseline:** Replace GTK 4 / WebKitGTK 6.0 in `packaging/desktop/Dockerfile` with Debian 12 (`glibc 2.36`) + Go + Zig + OpenGL/X11/Wayland dev packages (`libgl1-mesa-dev`, `xorg-dev`, `libxkbcommon-dev`, `libwayland-dev`, `libgl1-mesa-dri`, `xvfb`, `x11-utils`).
3. **Window identity gate early (`REQ-PKG-004`):** Prove `WM_CLASS = io.github.ecrespo.Umbral` under `xvfb` (`xwininfo`) in `T-FYN-01` before building views, so any GLFW class-name quirk is solved up front.
4. **Custom VT widget (`T-FYN-02`):** Paint `vtframe.Frame` rows using Fyne's `canvas.Text` / `canvas.Rectangle` grid (or pooled cell renderers) capped at 60 fps (`16 ms`, matching `vtframe` cadence), reusing `internal/desktop/adapters/vtframe` unchanged.

### Phase 2 — Workspace Shell, Blocks, Reconnect, and MCP Trust (`T-FYN-03`, `T-FYN-06`)
1. Wire `desktop.Bridge` event callbacks through `fyne.Do(...)` into Fyne state controllers.
2. Build recursive `container.Split` panes, workspace attention sidebar, tab bar, block list, and `reconnecting`/`reconnected` banner.
3. Build the MCP tab (`T-FYN-06`) directly against `Bridge.McpTools` and `Bridge.TrustMcp`, preserving every single security invariant from `T-HRD-40` (held badge count, control-char stripping, `"Trust these tools"` below the last tool, digest-pinned submission, clear on `CONFLICT`).

### Phase 3 — Threads, Approvals, Worktree Hunk Review, and File Editor (`T-FYN-04`, `T-FYN-05`)
1. Build the Threads view (`Bridge.Threads`, `REQ-ORC-003`) and per-hunk Approvals UI (`REQ-DSK-002`).
2. Build the Worktrees diff review with per-hunk checkboxes, `"Reject unchecked"` (`worktree.reject_hunks`), landing hook/`fsmonitor` warning banner and Merge confirmation warning list (`T-HRD-41` / `REQ-WT-003`).
3. Build the Files view (`widget.Tree` + `worktree.read_file` / `worktree.write_file` with `sha256` lock, `REQ-DSK-003`).

### Phase 4 — Live Smoke, Cross-OS CI, and Wails Cutover (`T-FYN-07`, `T-FYN-08`)
1. Port the live-daemon smoke sequence (`echo smoke-$((marker+1))` + `fake_mcp_server.py` trust) into `cmd/umbral-desktop/smoke.go` and `scripts/desktop_smoke.sh` under `xvfb-run` with `LIBGL_ALWAYS_SOFTWARE=1`.
2. Verify all three OS runners in CI: Linux (`desktop` job), Windows (`windows` job + `REQ-PKG-005` `.syso` icon check), and macOS (`macos` job).
3. Delete `cmd/umbral-desktop/frontend/` and Wails v3 dependencies, fold the ratified delta into `specs/`, update `docs/`, and archive `changes/2026-12-desktop-fyne/`.
4. Proceed directly into `T-PKG-09` … `T-PKG-15` (packaging `umbral` headless + Fyne-based `umbral-desktop` for `.deb`, `.rpm`, Flatpak, Snap, AppImage, Windows `.exe`, and macOS `.dmg`).

## 2. Risk register and mitigations

| Risk | Likelihood | Impact | Mitigation |
|---|---|---|---|
| **GLFW X11 `WM_CLASS` / Wayland `app_id` mismatch (`REQ-PKG-004`)** | Medium | High | Test in `T-FYN-01` immediately with `xwininfo` under `xvfb` and `WAYLAND_DEBUG=client` on GNOME Wayland; set Fyne AppID (`io.github.ecrespo.Umbral`) and verify GLFW window hints / build tags before advancing to `T-FYN-02`. |
| **Terminal repaint CPU/latency on high-output commands** | Medium | Medium | `vtframe` already caps frame emission at 16 ms and groups adjacent identically styled cells into runs; reuse `canvas.Text`/`canvas.Rectangle` objects per row instead of reallocating widgets per frame; benchmark under `yes | head -n 50000`. |
| **OpenGL driver crashes under headless `xvfb` in CI** | Medium | Medium | Run `scripts/desktop_smoke.sh` with `LIBGL_ALWAYS_SOFTWARE=1` and `GALLIUM_DRIVER=llvmpipe` (Mesa software renderer), plus run all UI logic tests under pure-Go `fyne.io/fyne/v2/test` (zero OpenGL needed). |
| **Data races from async `desktop.Bridge` callbacks** | Low | High | Enforce `fyne.Do(...)` wrapper at the single bridge-to-UI adapter boundary and run `go test -race ./...` in `cmd/umbral-desktop` on every PR. |
| **Windows / macOS cgo toolchain differences** | Low | Medium | Windows CI already has MinGW/Zig/Go configured for `libghostty-vt`; macOS uses Xcode Command Line Tools (`Cocoa`/`OpenGL`). Keep `rsrc_windows_{amd64,arm64}.syso` (`REQ-PKG-005`) intact. |
| **Security regression during UI rewrite** | Low | High | `internal/desktop.Bridge` holds the allowlist (`desktop.Methods`) and digest-pinning logic unchanged; port every `T-HRD-40` and `T-HRD-41` security test case into `fyne/v2/test` before writing UI handlers. |

## 3. Verification gates before merge

Every PR in `T-FYN-01` … `T-FYN-08` must pass:
- `cd cmd/umbral-desktop && go test -race ./...` (headless Fyne UI & security tests)
- `task arch` (including `scripts/desktop_imports.sh` boundary check)
- `task specs` (SDD coverage + Mermaid check)
- `task lint` + `lat check`
- `task desktop` and `task desktop:smoke` (Docker build + live-daemon `xvfb` smoke test)
- GitHub CI green on Linux, macOS, and Windows runners.
