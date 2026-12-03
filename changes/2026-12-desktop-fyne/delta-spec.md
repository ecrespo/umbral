# Delta — Pure-Go Fyne v2 Desktop Client (`umbral-desktop`)

| Field | Value |
|---|---|
| **Status** | `APPROVED 2026-12-02 by the Tech Lead` ("Si ratifico ejecutar T-FYN-01 al T-FYN-08 antes de los T-PKG-09 al T-PKG-15. Con tema oscuro por defecto para umbral."); remains active in `changes/` during `T-FYN-01` … `T-FYN-08` and folds into `specs/` on `T-FYN-08` |
| **Date** | 2026-12-02 |
| **ADR** | `docs/adr/ADR-0003-desktop-toolkit-fyne.md` |
| **Tasks** | `T-FYN-01` … `T-FYN-08` (in `changes/2026-12-desktop-fyne/tasks.md`) |
| **REQs** | Amends `REQ-DSK-001`, `REQ-PKG-010`, `REQ-PKG-011`, `REQ-PKG-015`; adds `REQ-DSK-004`; preserves `REQ-DSK-002`, `REQ-DSK-003`, `REQ-PKG-004`, `REQ-PKG-005`, `REQ-PKG-006`, `REQ-PKG-007`, `REQ-SEC-006`, `REQ-WT-003`, `REQ-ORC-003`, `REQ-HND-001` |
| **Raised by** | Tech Lead decision ("Decido por Fyne. Prepara todo los artefactos SDD para hacer la implementación") |

## Motivation & Evidence

`specs/prd/umbral-f2.md` §6.8 (`REQ-DSK-001`) currently specifies a **Wails v3** desktop client, and `specs/technical/umbral-architecture.md` §5.3h binds `internal/desktop.Bridge` to an embedded HTML/CSS/JS page running inside GTK 4 + WebKitGTK 6.0 (Linux), WKWebView (macOS), or WebView2 (Windows).

With release `0.1.0` now targeting native multi-platform packages (`REQ-PKG-010` … `REQ-PKG-016`, split between headless `umbral` and `umbral-desktop`), replacing Wails v3 with **Fyne v2** (`fyne.io/fyne/v2`):
- removes the WebKitGTK 6.0 dependency on Linux and the WebView2 Runtime requirement on Windows;
- moves the entire desktop UI into type-safe, race-checked Go (`cmd/umbral-desktop`), reusing 100% of `internal/desktop.Bridge` and `internal/desktop/adapters/vtframe`;
- enables fast, deterministic headless UI tests in pure Go via `fyne.io/fyne/v2/test` alongside real-window `xvfb` + Mesa smoke testing.

## Requirement Changes (EARS)

### Amended requirements

- **REQ-DSK-001** · MUST · ubiquitous *(amends `specs/prd/umbral-f2.md` §6.8)* — THE SYSTEM SHALL provide a **Fyne v2 pure-Go** desktop client that is a thin client of `umbrald` (DD-001): workspaces, tabs, split panes rendered from the daemon's screen state (`vtframe`), blocks, threads, approvals, worktrees, and MCP server trust, using only the published protocol and requiring no embedded browser or OS WebView runtime.
- **REQ-PKG-015** · MUST · ubiquitous *(amends `specs/prd/umbral-mvp.md` §6.14)* — THE SYSTEM SHALL provide a Windows `x86_64` installer (`Umbral-<version>-windows-amd64-setup.exe`) bundling `umbrald.exe`, `umb.exe`, `umbral-tui.exe`, and `umbral-desktop.exe` (with the embedded multi-size `umbral.ico` of `REQ-PKG-005`), defaulting to per-user installation (`%LOCALAPPDATA%\Programs\Umbral`, no elevation required), updating user `PATH`, creating Start Menu shortcuts, and registering clean uninstallation — with **no WebView2 Runtime dependency**.

*(Note on `REQ-PKG-010` / `REQ-PKG-011`: the `umbral-desktop` `.deb` and `.rpm` packages declare standard OpenGL/X11/Wayland runtime libraries instead of GTK 4 / WebKitGTK 6.0, while keeping the headless `umbral` package strictly free of GUI libraries.)*

### New requirement

- **REQ-DSK-004** · MUST · ubiquitous — THE SYSTEM's desktop client SHALL render `vtframe.Frame` terminal screens (styled runs, 256/truecolor foreground and background, cursor position, selection/copy-paste, keyboard input, and resize) natively in Fyne without a WebView, SHALL marshal all asynchronous daemon and frame callbacks onto Fyne's main thread (`fyne.Do`), and SHALL verify every primary view and security flow (terminal roundtrip, per-hunk worktree review + landing warnings, file editor save conflict, and MCP digest-pinned trust) with automated headless Fyne UI tests (`fyne.io/fyne/v2/test`) in addition to the live-daemon `xvfb` window smoke test.

## Architecture & Security Decisions

1. **Module & boundary preservation (Art. 3):**
   - `cmd/umbral-desktop` remains an isolated Go module (`cmd/umbral-desktop/go.mod`) pinning `fyne.io/fyne/v2` (≥ v2.6.x for `fyne.Do` and Wayland/X11 fixes; exact version pinned and checked under Art. 9).
   - `scripts/desktop_imports.sh` continues enforcing that `cmd/umbral-desktop` imports only `internal/client`, `internal/desktop`, and `internal/desktop/adapters/vtframe` from Umbral — never daemon internals, store, or security packages directly.
   - `cmd/umbral-desktop/frontend/` (`index.html`, `style.css`, `app.js`) and Wails v3 dependencies are deleted once Fyne reaches full parity and passes CI smoke (`T-FYN-08`).
2. **Zero protocol changes, full `internal/desktop.Bridge` reuse:**
   - `internal/desktop` stays in the root module, tested by `go test -race ./internal/desktop/...` against real daemons.
   - `cmd/umbral-desktop` instantiates `desktop.Bridge` directly in Go (no JS serialization roundtrip for UI events; `Bridge.Call`, `Attach`, `Detach`, `Input`, `Resize`, `Threads`, `McpTools`, and `TrustMcp` keep their exact allowlist and digest-pinning semantics).
3. **Custom VT terminal pane widget (`REQ-DSK-001`, `REQ-DSK-004`):**
   - Renders `vtframe.Frame` (visible rows of styled runs, bold/italic/underline/inverse, RGB colors, cursor) in a custom Fyne `widget.BaseWidget` (`internal/ui/terminal.go` inside `cmd/umbral-desktop`).
   - Computes terminal cell geometry `(cols, rows)` from widget size and monospace font metrics, debouncing `Bridge.Resize` when dimensions change.
   - Captures focus, printable runes (`TypedRune`), special keys and Ctrl/Alt chords (`TypedKey` + `desktop.Keyable` modifiers), clipboard copy/paste, and `ctrl+]` terminal take-over (`thread.take_over` / `thread.hand_back`), forwarding encoded VT bytes to `Bridge.Input`.
4. **Full view & security parity (`REQ-DSK-002`, `REQ-DSK-003`, `REQ-SEC-006`, `REQ-WT-003`, `REQ-ORC-003`, `REQ-HND-001`):**
   - **Workspaces, Tabs & Splits:** Sidebar showing workspace rollups (`attention_state`), tab strip, recursive horizontal/vertical `container.Split` matching `session.snapshot` layout ratios, and status bar showing `notification.posted` and live-handoff `reconnecting`/`reconnected` state.
   - **Blocks & Threads:** Block list with sanitized one-line commands (`REQ-TUI-001` parity), workspace-scoped thread list (`Bridge.Threads`, `REQ-ORC-003`), message stream, approval cards with per-hunk checkboxes (`REQ-DSK-002`), and sandbox confinement disclosure (`REQ-SBX-003`/`006`).
   - **Worktree Review & Landing Warnings:** Per-file, per-hunk diff viewer with checkboxes, `"Reject unchecked"` calling `worktree.reject_hunks` with `revision`, prominent warning banner + flagged file headers when `warnings` is non-empty (`REQ-WT-003`, `T-HRD-41`), and Merge confirmation dialog repeating every warned hook/`fsmonitor` path.
   - **File Tree & Editor (`REQ-DSK-003`):** `widget.Tree` over `worktree.files` with modified indicators, monospace editor backed by `worktree.read_file` (read-only unless `editable`), and `"Save"` sending `worktree.write_file` with optimistic-lock `sha256`.
   - **MCP Digest-Pinned Trust (`REQ-SEC-006`, `T-HRD-40`):** Dedicated MCP tab whose badge counts held servers; `"Show tools"` clears previous tools, calls `Bridge.McpTools`, and displays sanitized wrapped tool name/description/schema plus the `sha256:` digest; `"Trust these tools"` sends the exact displayed digest to `Bridge.TrustMcp`; on `CONFLICT` or error, clears the tool list so trusting requires a fresh `"Show tools"`.
5. **Visual identity & window ID (`REQ-PKG-004`, `REQ-PKG-005`, `REQ-PKG-006`, `REQ-PKG-007`):**
   - Initialize Fyne with `app.NewWithID("io.github.ecrespo.Umbral")` and set the window icon from the verified kit PNG (`//go:embed` checked against `assets/branding/umbral-icons/CHECKSUMS.sha256`).
   - Verify X11 `WM_CLASS` (`xwininfo`) and Wayland `xdg_toplevel.set_app_id` (`WAYLAND_DEBUG=client`) both equal `io.github.ecrespo.Umbral`. If upstream GLFW sets a lowercase or binary-name class, configure the explicit class/app-id hook in `T-FYN-01` before proceeding.
   - Keep `cmd/umbral-desktop/rsrc_windows_{amd64,arm64}.syso` (`REQ-PKG-005`) and `packaging/desktop/syso.sh` unchanged.
6. **Build container, CI, and smoke (`scripts/desktop_smoke.sh`):**
   - Update `packaging/desktop/Dockerfile` from GTK 4 / WebKitGTK 6.0 to lightweight Debian/Ubuntu OpenGL + X11/Wayland dev packages (`libgl1-mesa-dev`, `xorg-dev`, `libxkbcommon-dev`, `libwayland-dev`, `mesa-utils`, `libgl1-mesa-dri`), matching the `glibc ≥ 2.36` baseline of `REQ-PKG-010`.
   - `scripts/desktop_smoke.sh` runs `umbral-desktop` under `xvfb-run` with `LIBGL_ALWAYS_SOFTWARE=1` against a real `umbrald`, verifying: (a) X11 `WM_CLASS` = `io.github.ecrespo.Umbral`, (b) typing `echo smoke-$((marker+1))` into the first pane and reading the shell's computed output from the rendered terminal widget, and (c) opening the MCP tab, showing tools, and trusting `scripts/fake_mcp_server.py` so `umb mcp list` reports it trusted.
   - Add headless Go tests (`go test -race ./...` inside `cmd/umbral-desktop`) using `fyne.io/fyne/v2/test` to CI's `desktop` job.

## Spec Changes on Ratification

- **`specs/prd/umbral-f2.md` §6.8:** update `REQ-DSK-001` from Wails v3 to Fyne v2 pure-Go; add `REQ-DSK-004`.
- **`specs/prd/umbral-mvp.md` §6.14:** update `REQ-PKG-015` (remove WebView2 dependency) and note OpenGL/X11/Wayland desktop runtime for `REQ-PKG-010`/`011`.
- **`specs/technical/umbral-architecture.md` §5.3h & §9.3:** replace Wails v3 description with Fyne v2 architecture, `fyne.Do` threading contract, custom VT widget, headless `fyne/v2/test` suite, and updated `packaging/desktop/Dockerfile`.
- **`specs/tasks/umbral-f2-tasks.md` (or `umbral-hardening-tasks.md`):** fold `T-FYN-01` … `T-FYN-08` and their traceability rows.
- **`docs/user/installation.md`, `docs/user/tui-and-desktop.md`, `docs/qa/f2-desktop.md`, `docs/index.md`:** update references from Wails v3 / WebKitGTK / WebView2 to Fyne v2.

## Ratified Tech Lead Decisions (2026-12-02)

1. **Cutover timing vs. 0.1.0:** Execute **`T-FYN-01` … `T-FYN-08` before `T-PKG-09` … `T-PKG-15`** so all release `0.1.0` `umbral-desktop` packages (`.deb`, `.rpm`, Flatpak, Snap, AppImage, Windows `.exe`, macOS `.dmg`) ship Fyne v2 directly with zero WebKitGTK 6.0 / WebView2 dependency.
2. **Minimum Fyne version & Art. 9 check:** Pin latest stable `fyne.io/fyne/v2` (≥ v2.6 with `fyne.Do`) inside `cmd/umbral-desktop/go.mod`, audited under Constitution Art. 9 in `T-FYN-01`.
3. **Theme defaults:** Ship Umbral's custom dark theme by default (matching `umbral-tui`'s palette, with an optional light toggle).
