# ADR-0003: Desktop UI Toolkit — Migrating `umbral-desktop` from Wails v3 to Fyne v2

- **Status**: Accepted (ratified by Tech Lead on 2026-12-02; executes `T-FYN-01` … `T-FYN-08` before `T-PKG-09` … `T-PKG-15`, with Umbral dark theme as default)
- **Date**: 2026-12-02
- **Deciders**: Ernesto Crespo (Tech Lead)
- **Scope**: `cmd/umbral-desktop` (separate Go module), `packaging/desktop/`, `scripts/desktop_smoke.sh`, and desktop distribution packages (`REQ-PKG-010` … `REQ-PKG-016`)
- **Supersedes**: Wails v3 toolkit choice in delta `2026-10-desktop-client` (preserves DD-001 thin-client contract and `internal/desktop.Bridge`)

## Context

Umbral's desktop client (`cmd/umbral-desktop`) was initially built in F2c (`T-F2-30` … `T-F2-31`, `T-PKG-04`, `T-HRD-40`, `T-HRD-41`) using **Wails v3**, which wraps a Go backend around the operating system's native webview (GTK 4 + WebKitGTK 6.0 on Linux, WKWebView on macOS, WebView2 on Windows) and renders a vanilla HTML/CSS/JS frontend (`cmd/umbral-desktop/frontend/`).

While `internal/desktop` cleanly isolates all protocol logic, screen-frame generation (`vtframe` over `libghostty-vt`), MCP digest-pinned trust, worktree per-hunk review, and live-handoff reconnection, relying on a WebView runtime introduces recurring friction for a local-first Go project:

1. **Heavy OS webview dependencies on Linux and Windows:** Wails v3 requires **GTK 4 + WebKitGTK 6.0** on Linux (which varies sharply across Debian 12, Ubuntu 24.04/26.04, Fedora, Flatpak, Snap, and AppImage, forcing a dedicated Ubuntu 26.04 Docker container just to compile `bin/umbral-desktop`) and **Microsoft Edge WebView2 Runtime** on Windows.
2. **Two-language UI boundary:** Maintaining UI state and DOM security sanitization across Go + JavaScript (e.g., `textContent`, CSP, Node DOM mocks for testing landing warnings) adds complexity where Go alone is cleaner and safer.
3. **Distribution footprint:** Packaging a WebKitGTK-dependent desktop client cleanly across `.deb`, `.rpm`, Flatpak, Snap, and AppImage is significantly harder than packaging a pure-Go GPU-rendered binary using standard OpenGL/X11/Wayland libraries.

The Tech Lead asked for a pure-Go, ergonomic desktop toolkit comparable to Python's Flet (write UI directly in Go, GPU-rendered, no HTML/JS/WebView) and decided on **Fyne v2**.

## Decision

Migrate `cmd/umbral-desktop` from **Wails v3** to **Fyne v2** (`fyne.io/fyne/v2`), keeping `internal/desktop` and the thin-client JSON-RPC 2.0 architecture intact:

```mermaid
flowchart LR
  subgraph Daemon["umbrald"]
    API["JSON-RPC 2.0 Socket / Named Pipe"]
  end
  subgraph Core["internal/desktop (unchanged module boundary)"]
    BR["Bridge (Call, Threads, McpTools, TrustMcp, Redial)"]
    VT["vtframe (libghostty-vt -> styled frames)"]
  end
  subgraph GUI["cmd/umbral-desktop (separate Go module · Fyne v2)"]
    APP["Fyne App (io.github.ecrespo.Umbral)"]
    TERM["Custom Terminal Pane Widget"]
    VIEWS["Workspaces / Blocks / Threads / Worktrees / Files / MCP"]
    TEST["fyne/v2/test Headless UI Suite"]
  end

  API <--> BR
  BR --> VT
  BR <--> APP
  VT --> TERM
  APP --> TERM
  APP --> VIEWS
  TEST -.-> APP
```

Key architectural invariants preserved:

1. **Separate Go module (`cmd/umbral-desktop/go.mod`):** Fyne's OpenGL/GLFW cgo dependencies stay strictly isolated from the root module (`umbrald`, `umb`, `umbral-tui`), preserving `task arch`, `scripts/desktop_imports.sh`, and headless builds.
2. **Reuse `internal/desktop.Bridge` and `vtframe`:** Zero daemon protocol changes. Fyne consumes the exact same `desktop.Bridge` API, `desktop.Methods` allowlist, `vtframe.Frame` styled rows, `Bridge.McpTools`/`TrustMcp` digest pinning, `worktree.*` hunk review and landing warnings, and `client.Redial` reconnection.
3. **Pure-Go UI & native headless tests:** All views are written in Go using Fyne widgets and a custom monospace VT canvas widget; UI flows (including MCP digest pinning and worktree landing warnings) are tested directly under `go test -race` using `fyne.io/fyne/v2/test`, supplemented by a real-window `xvfb` + Mesa software OpenGL smoke test (`scripts/desktop_smoke.sh`).
4. **Thread safety (`fyne.Do`):** Every daemon notification and `vtframe` update arriving on a background goroutine is marshaled onto Fyne's main UI thread via `fyne.Do(...)`.
5. **No icon regeneration (`REQ-PKG-006`):** Fyne embeds the verified kit PNG (`assets/branding/umbral-icons/...`) via `//go:embed` for runtime window icons, while Windows keeps `rsrc_windows_{amd64,arm64}.syso` (`REQ-PKG-005`) and macOS keeps `umbral.icns` / `Assets.car` (`REQ-PKG-007`). `fyne package` is never allowed to regenerate `.ico` or `.icns`.

## Alternatives Considered

| Alternative | In favor | Against | Why not |
|---|---|---|---|
| **Keep Wails v3** | Already built and smoke-tested in CI | Requires GTK 4 + WebKitGTK 6.0 (Linux) and WebView2 (Windows); HTML/JS UI split; harder cross-distro packaging | Tech Lead decided to move to a pure-Go, zero-WebView stack |
| **Gio (`gioui.org`)** | Smallest binary, GPU immediate-mode ideal for custom VT rendering | Higher implementation effort for standard IDE chrome (file tree, tabs, dialogs, diff review) | Slower path to full feature parity than Fyne's widget suite |
| **Cogent Core** | Rich Material 3 + IDE widgets in pure Go | Smaller community, heavier opinionated framework | Fyne has broader maturity, packaging support, and testing utilities |
| **Flutter (Dart) over JSON-RPC 2.0** | Exact rendering engine behind Python Flet (Impeller/Skia) | Introduces Dart/Flutter SDK to a Go-only repo and CI | Violates single-language Go maintainability goal |

## Consequences

**Positive**
- Single language (Go) across daemon, CLI, TUI, and desktop client; zero HTML/CSS/JS frontend code or WebView runtime.
- Eliminates WebKitGTK 6.0 on Linux and WebView2 Runtime on Windows, simplifying `.deb`, `.rpm`, Flatpak, Snap, AppImage, `.exe`, and `.dmg` packaging (`REQ-PKG-010` … `REQ-PKG-016`).
- Real Go unit and UI-flow tests with `fyne.io/fyne/v2/test` replace brittle DOM mocks.
- Lower idle memory footprint than spinning up a WebKit/WebView2 renderer process.

**Negative & Risks (mitigated in `changes/2026-12-desktop-fyne/plan.md`)**
- Custom VT terminal canvas widget must be built and benchmarked on top of `vtframe.Frame` (keyboard handling, selection/copy-paste, cursor, colors, resize, 60 fps cap).
- Linux X11 `WM_CLASS` and Wayland `app_id` (`REQ-PKG-004`) depend on GLFW's window hints and must be explicitly verified under both X11 (`xwininfo`) and Wayland (`WAYLAND_DEBUG=client`).
- Fyne still requires OpenGL/X11/Wayland development headers at build time on Linux (handled cleanly in `packaging/desktop/Dockerfile` and CI, while staying isolated from headless `umbral`).
- Fyne's look-and-feel is custom Material-styled rather than native Cocoa/GTK/WinUI chrome (mitigated with a custom Umbral dark/light `fyne.Theme`).
