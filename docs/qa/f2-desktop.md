# QA checklist — the desktop client (F2c)

The automated checks drive the window under xvfb, an X server with no window manager and no
dock. What they cannot cover is a real desktop session: whether GNOME or KDE on Wayland
matches the window to the installed `.desktop` file and shows the kit's icon. F2c's exit
criterion is this walk with no failing step (Plan §4). T-PKG-04 started it; the other F2c
tasks add their steps before the slice closes.

## Setup

1. Build: `task deps:ghostty` once, then `task build` and `task desktop` (Debian 12 OpenGL container, zero WebKitGTK; needs docker).
2. Install the kit's icons and a desktop entry whose `Exec=` resolves to your built `umbral-desktop`
   binary (GLib/GNOME Shell silently ignores `.desktop` files whose `Exec=` binary is not in
   `$PATH`, falling back to a generic gear icon):
   ```sh
   mkdir -p ~/.local/share/icons/hicolor ~/.local/share/applications
   cp -r assets/branding/umbral-icons/linux/share/icons/hicolor/* ~/.local/share/icons/hicolor/
   sed "s|^Exec=.*|Exec=$(pwd)/bin/umbral-desktop|" packaging/desktop/io.github.ecrespo.Umbral-desktop.desktop \
     > ~/.local/share/applications/io.github.ecrespo.Umbral.desktop
   gtk-update-icon-cache -f -t ~/.local/share/icons/hicolor
   update-desktop-database ~/.local/share/applications
   ```
3. Log in to a Wayland session (GNOME or KDE Plasma).

## Steps

### 1. The window carries the kit's id and icon (REQ-PKG-004)

1. Run `WAYLAND_DEBUG=client bin/umbral-desktop 2>&1 | grep set_app_id`.
   **Expect** `xdg_toplevel#N.set_app_id("io.github.ecrespo.Umbral")`.
2. Look at the dock or the task switcher while the window is open.
   **Expect** the kit's Umbral icon, not a generic one, and one entry, not two.
3. Save a screenshot of the dock as `docs/qa/f2-desktop-dock.png`.

On 2026-10-31, in a GNOME Wayland session on Ubuntu 26.04, step 1 printed
`set_app_id("io.github.ecrespo.Umbral")` (delta `2026-10-wails-icons`). After migrating to pure-Go
Fyne v2 (`ADR-0003`, `T-FYN-01` … `T-FYN-08`), `scripts/desktop_smoke.sh` verifies X11 `WM_CLASS`
(`io.github.ecrespo.Umbral`), live shell roundtrip, and MCP trust under `xvfb` + Mesa.

On **2026-12-05**, steps 1–3 were walked on the pure-Go Fyne v2 Wayland build (`-tags wayland`) in
GNOME Wayland:
- `WAYLAND_DEBUG=client ./bin/umbral-desktop` printed `xdg_toplevel#47.set_app_id("io.github.ecrespo.Umbral")`.
- Once `~/.local/share/applications/io.github.ecrespo.Umbral.desktop` pointed `Exec=` at the built
  `bin/umbral-desktop` binary (`Terminal=false`), both the GNOME dock (single entry) and `Alt+Tab`
  switcher displayed the Umbral branding kit icon.
- Dock screenshot saved as `docs/qa/f2-desktop-dock.png`. **Step 1: PASS.**

### 2. A held MCP server is trusted from the MCP tab (REQ-SEC-006, T-HRD-40)

1. Run `umb mcp add files -- npx -y @modelcontextprotocol/server-filesystem /tmp`, then open
   the window's MCP tab.
   **Expect** the tab's label counts `(1)`, and `files` reads `connected · untrusted (N held)`.
2. Press "Show tools".
   **Expect** every tool's name, description and schema, wrapped, the `sha256:` digest, and
   "Trust these tools" after the last tool.
3. Press "Trust these tools".
   **Expect** the status line says `trusted files`, and the row no longer says held.
4. Add a second held server, press "Show tools" on it, then, before trusting, from another
   terminal `umb mcp remove` it and add another MCP server under the same name, and press
   "Trust these tools".
   **Expect** a message that the tools changed and nothing was trusted, with the tools
   cleared; trusting needs "Show tools" again.

On **2026-12-05**, the live MCP flow was exercised in the pure-Go Fyne v2 build against a real
`umbrald`: adding `serverfilesystem` (`npx -y @modelcontextprotocol/server-filesystem /tmp`) via
the inline **Add MCP** bar updated the tab badge to `MCP (1)`, reported
`serverfilesystem · connected · untrusted (16 held)`, and **Show tools** rendered the pinned
`sha256:b02686e9…` digest, all 16 wrapped tool schemas (`read_file`, `read_text_file`, …), and the
**Trust these tools** control below them (the digest-change conflict path is also covered by
`TestFyneMcpTabTrustsDisplayedDigest_REQ_SEC_006`). **Step 2: PASS.**

### 3. Full Linux Desktop Dogfooding & `DD-041`–`DD-043` Verification (`UC-DSK-01`…`12`)

On **2026-12-25**, the full pure-Go Fyne v2 Linux Desktop suite was walked end-to-end on Ubuntu
26.04.1 LTS (GNOME Wayland) and every issue discovered during live usage was fixed with TDD
regression tests and merged across **PR #216 (`1641fba`)**, **PR #218 (`bfb9940`)**, and
**PR #220 (`78c859f`)**:

- **Rich Chat Media, Wayland DnD & Artifacts (`DD-043`, PR #216):** Verified Wayland/split-aware
  Drag & Drop (`ResolveDropTarget`), cross-OS voice recording & playable chat audio bubble,
  clipboard image paste & lightbox, `.mp4` poster/playback, `publish_artifact` downloadable HTML
  cards & tray, and Gemini stream liveness (`EventStreamProgress` + `IncludeThoughts`) during large
  deliverable generation.
- **Worktree Hunk Approvals & Terminal UX (`UC-DSK-03`, `UC-DSK-04`, PR #216 & #218):** Verified
  unclipped `HunkPicker` approval cards (340 px bounded height), `Worktree` toggle on *New thread*,
  live `⚠` pending-approval and `✎ [Draft]` thread-list badges, terminal VT scrollback, mouse
  drag/double-click text selection, middle-click paste, and right-click Copy/Paste/Clear menu.
- **Direct SSH Targets (`UC-DSK-06`, PR #218):** Verified remote SSH execution targets, `known_hosts`
  `HostKeyAlgorithms` negotiation, combined `IdentityFile` + `ssh-agent` auth, and `[SSH: host]`
  approval summaries.
- **Traces/Evals, Take Over, Workspaces, 1:N Bindings & i18n (`UC-DSK-08`, `UC-DSK-09`, PR #220):**
  Verified inline trace expansion with auto-refresh and 1-click *Save as Eval Case* (auto-creating
  missing datasets), `thread.take_over` / `thread.hand_back` PTY control, multi-workspace focus
  switching (`FocusWorkspace` + `syncFocusedPaneLocked`), bound terminal chips + scope filter
  (`All Workspace` / `Current Tab` / `Focused Terminal`), and live EN/ES UI language switching.
- **Declarative Agents & Lifecycle Hooks (`UC-DSK-12`, PR #220):** Verified Agents & Hooks CRUD
  forms (auto-collapse/reset on create) and explicit `[ON]` / `[OFF · DISABLED]` hook status badges.
- **Step 3: ALL PASS** — zero pending Linux Desktop QA items remain.
