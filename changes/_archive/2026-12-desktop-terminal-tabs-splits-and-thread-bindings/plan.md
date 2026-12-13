# Implementation Plan — `2026-12-desktop-terminal-tabs-splits-and-thread-bindings`

> **Delta:** `changes/2026-12-desktop-terminal-tabs-splits-and-thread-bindings/delta-spec.md` (`DD-042`)
> **Delivery Strategy:** 3 independent PRs into `develop` (one per phase), one commit per task (`T-MTB-01` … `T-MTB-10`), full CI green before each merge.

---

## Phase 1 — Daemon Foundation: `pane.resize`, `thread_panes` 1:N Schema, JSON-RPC v1.83, `read_pane` Tool & CLI (`T-MTB-01` … `T-MTB-04`)

1. **`T-MTB-01` (`REQ-WS-012`):**
   - Add `ResizePane(ctx, paneID, ratio)` to `internal/workspaces` (`domain`, `service.go`, `adapters/sqlstore` if needed) validating `0.1 <= ratio <= 0.9`, locating the nearest enclosing split containing `paneID` in `tab.layout_json`, persisting the updated layout, and emitting `layout.updated`.
   - Expose `pane.resize` in `internal/api/workspaces.go`, `schema.go`, and `specs/api/umbral-daemon-api-v1.md` (v1.83 §5.6).
2. **`T-MTB-02` (`REQ-ORC-006`):**
   - Add migration `internal/store/migrations/0022_thread_panes.sql` (`thread_panes`) and register it in `specs/data-model/umbral-schema.md` (v1.36).
   - Extend `internal/agents/{domain,ports,adapters/sqlstore,service.go}` with `BoundPane`, `AttachPanes`, `DetachPanes`, `ListBoundPanes`, `ListThreads` filters (`PaneID`, `TabID`), `CreateThread` `PaneIDs`, and `RebindMovedPane(oldID, newID)` hooked from `workspaces.MovePane`.
   - Add `KindThreadPanesChanged` bus event and expose `thread.panes.list`, `thread.panes.attach` (`userOnly`), and `thread.panes.detach` (`userOnly`) in `internal/api/` + `cmd/umbrald/`.
3. **`T-MTB-03` (`REQ-AGT-019`):**
   - Add narrow `PaneReader` port in `internal/tools/ports/` (implemented in `cmd/umbrald/` over `agents` + `workspaces` + `sessions` + `blocks`).
   - Implement built-in `RiskReadOnly` tool `read_pane` in `internal/tools/adapters/builtin/readpane.go`: verifies `pane_id` is in `thread_panes`, fetches bounded VT screen snapshot (`<= 16 KiB`) + last N command blocks (`<= 5`), scrubs via `security.Redactor`, and returns `Tainted: true`.
   - Inject compact bound-pane header (`pane_id`, `label`, `cwd`, `role`) into `internal/context` prompt manifest when a thread has bound panes.
4. **`T-MTB-04` (`REQ-CLI-013`):**
   - Add `umb pane resize <pane_id> --ratio <float>`, `umb thread create --pane <id>...`, `umb thread list --pane <id> | --tab <id>`, and `umb thread panes list|attach|detach <thread_id> [pane_id...]` in `cmd/umb/` with `--json` and `REQ-SEC-035` sanitization.

**Phase 1 Exit Gate:** `go test -race ./internal/workspaces/... ./internal/agents/... ./internal/tools/... ./internal/api/... ./cmd/umb/...`, `task schema`, `go-arch-lint check`, `golangci-lint`, PR #1 CI 25/25 green → merge to `develop`.

---

## Phase 2 — Umbral Desktop Terminal Tab Bar & Enhanced Horizontal/Vertical Splits (`T-MTB-05` … `T-MTB-07`)

5. **`T-MTB-05` (`REQ-WS-012`, `REQ-ORC-006`):**
   - Add typed methods to `internal/desktop/` (`ResizePane`, `CreateTab`, `RenameTab`, `CloseTab`, `ThreadPanesList`, `ThreadPanesAttach`, `ThreadPanesDetach`, `ThreadsFiltered`, `CreateThreadWithPanes`) and expose them on `fyneapp.BridgeClient` + `fakeBridge`.
6. **`T-MTB-06` (`REQ-DSK-018`):**
   - Build `cmd/umbral-desktop/fyneapp/tabbar.go` (`TerminalTabBar`): horizontal scrollable tab strip rendered directly above `panesHost` in the center column (always visible even when the left sidebar is collapsed).
   - Each tab displays sanitized title, attention/progress indicator (`●` working, `⚠` blocked, `✓` done, `OSC 9;4`), active highlight, right-click/inline Rename dialog, and Close `×` button (respecting `REQ-DSK-014` safe-close prompt if any pane in the tab is busy).
   - Right-pinned `+` New Tab button + compact Split H / Split V quick buttons on the tab bar.
   - Wire Desktop shortcuts: `Ctrl+Shift+T` (new tab), `Ctrl+Tab` / `Ctrl+Shift+Tab` (cycle tabs), `Alt+1..9` (jump to tab N), `Ctrl+Shift+W` (close focused pane or tab with safe-close).
7. **`T-MTB-07` (`REQ-DSK-019`):**
   - Upgrade pane headers in `cmd/umbral-desktop/fyneapp/workspace.go`:
     - Clear labeled/icon buttons `Split H` (right) and `Split V` (down) + `Close` (`×`), with EN/ES tooltips/labels (`i18n.go`).
     - Distinct accent border / top highlight bar on the currently focused split pane (updated immediately on click/focus without rebuilding terminals).
     - Persist split divider ratio changes via a debounced (250 ms) `ResizePane` call so dragged dividers stay where the user put them across refreshes and restarts.
   - Wire split shortcuts: `Ctrl+Shift+D` (split right), `Ctrl+Shift+E` (split down), `Ctrl+Alt+Left/Right/Up/Down` (spatial focus navigation across split panes), plus Command Palette entries (`New Terminal Tab`, `Split Pane Horizontally`, `Split Pane Vertically`, `Close Active Pane`).

**Phase 2 Exit Gate:** `cd cmd/umbral-desktop && go test -race ./fyneapp/... && golangci-lint run ./...`, `./scripts/desktop_imports.sh`, `desktop:smoke` (`xvfb`), PR #2 CI 25/25 green → merge to `develop`.

---

## Phase 3 — Umbral Desktop 1:N Thread ↔ Terminal(s) Binding UX, E2E Verification, Docs & Spec Fold (`T-MTB-08` … `T-MTB-10`)

8. **`T-MTB-08` (`REQ-DSK-020`):**
   - Add scope filter selector at top of `ThreadsView` list: `All Workspace` | `Current Tab` | `Focused Terminal (wX:pY)`.
   - When clicking `New thread`, automatically bind the focused terminal pane as `primary` (with an inline checkbox/chip to toggle `Link focused terminal` before creating).
   - Inside thread detail header, render a **Bound Terminals** chip strip (`[w3:p1 ★ ×] [w3:p2 ×] [+ Link Terminal]`):
     - Clicking a chip focuses that terminal pane immediately (switching tabs automatically if needed).
     - Clicking `+ Link Terminal` opens a clean multi-select picker listing all open panes across all tabs of the workspace (showing tab name, pane ID, CWD, and linked state) so one chat can be bound to **1 or N terminals**.
     - Clicking `×` detaches that pane (`thread.panes.detach`); clicking `★` promotes a pane to primary.
   - Add a `Link` / `Linked` toggle button on each terminal pane header to bind/unbind that pane to the currently open thread in 1 click, plus `/terminals` slash command in chat.
   - Refresh bound chips live on `thread.panes_changed`, `pane.closed`, and `pane.moved` daemon notifications.
9. **`T-MTB-09` (`REQ-ORC-006`, `REQ-AGT-019`, `REQ-DSK-018`…`020`):**
   - Write real-daemon integration test verifying: create 2 tabs → split pane H & V → `pane.resize` persistence → bind 2 panes across tabs to 1 thread → `read_pane` succeeds with redaction + taint on bound panes and refuses an unbound 3rd pane with `PERMISSION_DENIED` → `pane.move` preserves binding → `pane.close` cascades cleanup.
10. **`T-MTB-10` (`Art. 1`, `Art. 2`, `Art. 9`):**
    - Update `docs/user/tui-and-desktop.md`, `docs/reference/cli.md`, and `assets/skills/umbral-core-guide/{SKILL.md,references/cli-cheatsheet.md,references/shortcuts.md}`.
    - Fold `DD-042`, PRD §6.26 (`REQ-WS-012`, `REQ-ORC-006`, `REQ-AGT-019`, `REQ-DSK-018`…`020`, `REQ-CLI-013`), Schema v1.36, and `T-MTB-01`…`10` into ratified `specs/`.
    - Archive delta to `changes/_archive/2026-12-desktop-terminal-tabs-splits-and-thread-bindings/`, rebuild local binaries, verify all CI gates 25/25 green.
