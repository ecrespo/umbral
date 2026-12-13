# Tasks — `2026-12-desktop-terminal-tabs-splits-and-thread-bindings`

> **Delta:** `changes/2026-12-desktop-terminal-tabs-splits-and-thread-bindings/delta-spec.md` (`DD-042`)
> **Status:** Approved 2026-12-13 — implementing Phases 1–3

---

## Phase 1 — Daemon Foundation: `pane.resize`, `thread_panes` 1:N Schema, JSON-RPC v1.83, `read_pane` & CLI

### [x] 2026-12-13 T-MTB-01 · `pane.resize` layout ratio persistence & JSON-RPC v1.83 §5.6
- **What:** Implement `ResizePane(ctx, paneID, ratio)` in `internal/workspaces` (validating `0.1 <= ratio <= 0.9`, updating enclosing split node in `tabs.layout_json`, emitting `layout.updated`), wire `pane.resize` in `internal/api/workspaces.go` & `schema.go`, and update `specs/api/umbral-daemon-api-v1.md` to v1.83.
- **REQ:** REQ-WS-012
- **Files:** `internal/workspaces/{domain/layout.go,service.go,service_test.go}`, `internal/api/{workspaces.go,schema.go}`, `specs/api/umbral-daemon-api-v1.md`
- **Depends on:** Delta `2026-12-desktop-terminal-tabs-splits-and-thread-bindings` approval
- **Done:** `TestPaneResizePersistsRatioAndRejectsOutOfRange_REQ_WS_012` passes under `-race`.

### [x] 2026-12-13 T-MTB-02 · Migration `0022_thread_panes.sql`, 1:N `thread_panes`, `pinned`, dynamic auto-title & `thread.delete` (API v1.83 §5.65)
- **What:** Add `0022_thread_panes.sql` (`threads.pinned` + `thread_panes`), implement 1:N `thread_panes` CRUD (`primary`/`attached`), `thread.create` `pane_ids`, `thread.list` `pane_id`/`tab_id` filters + `pinned`/`bound_pane_ids`, `thread.update` (`title`, `pinned`), dynamic auto-titling on first `thread.send`, `thread.delete` (`userOnly`, `CONFLICT` when `running`), `pane.move` rebind hook (`REQ-WS-007`), `ON DELETE CASCADE`, `thread.panes_changed` & `thread.deleted` events, and `thread.panes.list|attach|detach` (`userOnly` on `attach`/`detach`).
- **REQ:** REQ-ORC-006, REQ-ORC-007
- **Files:** `internal/store/migrations/0022_thread_panes.sql`, `specs/data-model/umbral-schema.md`, `internal/agents/{domain/thread.go,ports/store.go,adapters/threadstore/,service.go}`, `internal/api/{threads.go,notify.go,schema.go,agentpeer_wire_test.go}`, `cmd/umbrald/`
- **Depends on:** T-MTB-01
- **Done:** `TestThreadPaneBindingsMultiTerminalUserOnlyMoveAndCascade_REQ_ORC_006` and `TestThreadDynamicAutoTitlePinRenameAndDelete_REQ_ORC_007` pass under `-race`; `task schema` green.

### [x] 2026-12-13 T-MTB-03 · Confined `read_pane` built-in agent tool & bound-pane context manifest
- **What:** Add `PaneReader` port in `internal/tools/ports`, implement `RiskReadOnly` tool `read_pane` in `internal/tools/adapters/builtin/readpane.go` (strictly confined to panes in `thread_panes`, redacted via `security.Redactor`, marks turn tainted per `REQ-SEC-034`), and include bound-pane metadata in thread system context.
- **REQ:** REQ-AGT-019
- **Files:** `internal/tools/ports/`, `internal/tools/adapters/builtin/{readpane.go,readpane_test.go,builtin.go}`, `internal/context/`, `cmd/umbrald/`
- **Depends on:** T-MTB-02
- **Done:** `TestReadPaneToolConfinedToBoundPanesRedactedAndTainted_REQ_AGT_019` passes under `-race`.

### [x] 2026-12-13 T-MTB-04 · CLI parity: `umb pane resize`, `umb thread panes` & `umb thread delete`
- **What:** Add `umb pane resize <pane_id> --ratio <0.1-0.9>`, `umb thread create --pane <id>...`, `umb thread panes list|attach|detach <thread_id> [pane_id...]`, and `umb thread delete <thread_id>` with `--json` and `REQ-SEC-035` sanitized output (`thread.list` stays `interactiveClients`-only per `REQ-AGT-001`).
- **REQ:** REQ-CLI-013
- **Files:** `cmd/umb/{workspace.go,thread.go,thread_panes_test.go,main.go}`
- **Depends on:** T-MTB-02
- **Done:** `TestUmbPaneResizeAndThreadPanesCLI_REQ_CLI_013` passes under `-race`.

---

## Phase 2 — Umbral Desktop Terminal Tab Bar & Enhanced Horizontal/Vertical Splits

### [x] 2026-12-13 T-MTB-05 · Typed Desktop Bridge methods for tabs, `pane.resize`, `thread.panes.*`, pin/rename & `thread.delete`
- **What:** Add `ResizePane`, `CreateTab`, `RenameTab`, `CloseTab`, `ThreadPanesList`, `ThreadPanesAttach`, `ThreadPanesDetach`, `ThreadsFiltered`, `CreateThreadWithPanes`, `RenameThread`, `SetThreadPinned`, and `DeleteThread` to `internal/desktop/` and `cmd/umbral-desktop/fyneapp/{bridge_iface.go,workspace_test.go}`.
- **REQ:** REQ-WS-012, REQ-ORC-006, REQ-ORC-007
- **Files:** `internal/desktop/panes.go`, `cmd/umbral-desktop/fyneapp/{bridge_iface.go,workspace_test.go}`
- **Depends on:** T-MTB-02
- **Done:** `go test -race ./internal/desktop/...` and `scripts/desktop_imports.sh` pass.

### [x] 2026-12-13 T-MTB-06 · Umbral Desktop Horizontal Terminal Tab Bar, Left Workspaces Rail UX & Tab Shortcuts
- **What:** Implement `cmd/umbral-desktop/fyneapp/tabbar.go` rendered above `panesHost` (always visible when sidebar is collapsed): live attention/progress badges, active highlight, `+` New Tab button, inline Rename & Close (with `REQ-DSK-014` safe-close), and shortcuts (`Ctrl+Shift+T`, `Ctrl+Tab`/`Ctrl+Shift+Tab`, `Alt+1..9`, `Ctrl+Shift+W`). Redesign the left `Workspaces` rail into compact workspace rows with readable name/CWD, tab count, active highlight, `⋮` Rename/Close menu, and clean `+ New Workspace` button (removing redundant inline tabs & fixed `cwd` field).
- **REQ:** REQ-DSK-018
- **Files:** `cmd/umbral-desktop/fyneapp/{tabbar.go,tabbar_test.go,workspace.go,app.go,i18n.go}`
- **Depends on:** T-MTB-05
- **Done:** `TestDesktopTerminalTabBarCreateSwitchRenameCloseAndShortcuts_REQ_DSK_018` passes under `-race`.

### [x] 2026-12-13 T-MTB-07 · Umbral Desktop Enhanced Horizontal/Vertical Splits, Focus Border & Divider Persistence
- **What:** Upgrade pane headers and toolbar with labeled Split Right (`Split H`) / Split Down (`Split V`) controls, distinct focused-pane accent highlight, debounced `pane.resize` persistence when dragging split dividers, spatial focus navigation (`Ctrl+Shift+D`, `Ctrl+Shift+E`, `Ctrl+Alt+Arrows`), and Command Palette split/tab entries.
- **REQ:** REQ-DSK-019
- **Files:** `cmd/umbral-desktop/fyneapp/{workspace.go,splits_test.go,app.go,i18n.go}`
- **Depends on:** T-MTB-06
- **Done:** `TestDesktopHorizontalVerticalSplitsFocusAndRatioPersistence_REQ_DSK_019` passes under `-race`.

---

## Phase 3 — Umbral Desktop 1:N Thread ↔ Terminal(s) Binding UX, E2E Tests, Docs & Spec Fold

### [x] 2026-12-13 T-MTB-08 · Umbral Desktop 1:N Thread ↔ Terminal(s) Binding UI, Live Agent Terminal Split, Chronological Thread Grouping, `⋮` Actions & Dynamic Titles
- **What:** Upgrade `ThreadsView` with: (a) **Pinned** top section (outside date grouping) + chronological execution-date groups (`Today`, `Yesterday`, `Previous 7 Days`, `Previous 30 Days`, `Older`, EN/ES); (b) prominent dynamic thread title alongside compact thread ID; (c) `⋮` (three vertical dots) menu button on every thread row with **Pin / Unpin**, **Rename**, and **Delete** (with confirmation); (d) `Workspace | Current Tab | Focused Terminal` filter + auto-bind on `New thread` + interactive **Bound Terminals** chip bar (`[w3:p1 ★ ×] [w3:p2 ×] [+ Link Terminal]`) + 1-click pane jump across tabs + pane-header `Link` toggle + `/terminals` slash command + live `thread.panes_changed`/`thread.deleted` updates; (e) **Live Agent Terminal** split viewer attached to `Thread.AgentSessionID` showing `run_command` execution live inside a `libghostty-vt` terminal with `Take Over` / `Hand Back` controls (`REQ-FTU-002`).
- **REQ:** REQ-DSK-020, REQ-DSK-021
- **Files:** `cmd/umbral-desktop/fyneapp/{threads.go,thread_panes.go,thread_panes_test.go,workspace.go,app.go,i18n.go}`
- **Depends on:** T-MTB-05, T-MTB-06
- **Done:** `TestDesktopThreadMultiTerminalBindingFilterAndJump_REQ_DSK_020` and `TestDesktopThreadDateGroupingPinRenameDeleteAndDynamicTitle_REQ_DSK_021` pass under `-race`.

### [x] 2026-12-13 T-MTB-09 · Real-daemon integration test for multi-tab, H/V splits, 1:N bindings & `read_pane`
- **What:** End-to-end integration test against real `umbrald` exercising multi-tab creation, H/V splits, `pane.resize` persistence across snapshot refresh, 1:N thread-to-panes binding across tabs, `read_pane` redaction/taint/refusal on unbound pane, `pane.move` binding preservation, and `pane.close` cascade cleanup.
- **REQ:** REQ-WS-012, REQ-ORC-006, REQ-AGT-019
- **Files:** `cmd/umbrald/thread_panes_e2e_test.go`
- **Depends on:** T-MTB-03, T-MTB-08
- **Done:** `TestMultiTabSplitsAndThreadPaneBindingsEndToEnd_REQ_ORC_006` passes under `-race`.

### [x] 2026-12-13 T-MTB-10 · User docs, `umbral-core-guide` skill, spec fold (`DD-042`), delta archive & CI verification
- **What:** Update `docs/user/tui-and-desktop.md`, `docs/reference/cli.md`, and `assets/skills/umbral-core-guide/`, fold `DD-042`, PRD §6.26 (`REQ-WS-012`, `REQ-ORC-006`, `REQ-AGT-019`, `REQ-DSK-018`…`020`, `REQ-CLI-013`), Schema v1.36, and `T-MTB-01`…`10` into ratified `specs/`, archive delta under `changes/_archive/2026-12-desktop-terminal-tabs-splits-and-thread-bindings/`, rebuild binaries, and verify full CI green.
- **REQ:** Art. 1, Art. 2, Art. 9
- **Files:** `docs/**`, `assets/skills/umbral-core-guide/*`, `specs/**`
- **Depends on:** T-MTB-01 … T-MTB-09
- **Done:** Full CI green across all gates.

---

## Traceability matrix

| REQ | Tasks | Verification |
|---|---|---|
| REQ-WS-012 | T-MTB-01, T-MTB-05, T-MTB-09 | `TestPaneResizePersistsRatioAndRejectsOutOfRange_REQ_WS_012` |
| REQ-ORC-006 | T-MTB-02, T-MTB-05, T-MTB-09 | `TestThreadPaneBindingsMultiTerminalUserOnlyMoveAndCascade_REQ_ORC_006`, `TestMultiTabSplitsAndThreadPaneBindingsEndToEnd_REQ_ORC_006` |
| REQ-AGT-019 | T-MTB-03, T-MTB-09 | `TestReadPaneToolConfinedToBoundPanesRedactedAndTainted_REQ_AGT_019` |
| REQ-DSK-018 | T-MTB-06 | `TestDesktopTerminalTabBarCreateSwitchRenameCloseAndShortcuts_REQ_DSK_018` |
| REQ-DSK-019 | T-MTB-07 | `TestDesktopHorizontalVerticalSplitsFocusAndRatioPersistence_REQ_DSK_019` |
| REQ-DSK-020 | T-MTB-08 | `TestDesktopThreadMultiTerminalBindingFilterAndJump_REQ_DSK_020` |
| REQ-CLI-013 | T-MTB-04 | `TestUmbPaneResizeAndThreadPanesCLI_REQ_CLI_013` |
| REQ-ORC-007 | T-MTB-02, T-MTB-05 | `TestThreadDynamicAutoTitlePinRenameAndDelete_REQ_ORC_007` |
| REQ-DSK-021 | T-MTB-08 | `TestDesktopThreadDateGroupingPinRenameDeleteAndDynamicTitle_REQ_DSK_021` |
