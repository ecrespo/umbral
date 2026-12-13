# Delta Specification — `2026-12-desktop-terminal-tabs-splits-and-thread-bindings`

| Field | Value |
|---|---|
| **Delta ID** | `2026-12-desktop-terminal-tabs-splits-and-thread-bindings` |
| **Design Decision** | `DD-042` — Desktop Terminal Tab Bar, Persistent Horizontal/Vertical Splits & 1:N Thread ↔ Terminal Pane Bindings |
| **Status** | `APPROVED` 2026-12-13 by the Tech Lead (including chronological thread grouping, `⋮` Pin/Rename/Delete menu, and dynamic auto-titling) — implementing Phases 1–3 |
| **Date** | 2026-12-13 |
| **Author** | Ernesto Crespo (Tech Lead) · assisted draft |
| **Target Specs** | `specs/prd/umbral-f2.md` (§6.26), `specs/technical/umbral-architecture.md` (`DD-042`), `specs/api/umbral-daemon-api-v1.md` (v1.83 §5.6, §5.12, §5.13, §5.65, §6), `specs/data-model/umbral-schema.md` (v1.36, Migration `0022_thread_panes.sql`), `specs/tasks/umbral-hardening-tasks.md` (`T-MTB-01` … `T-MTB-10`) |

---

## 1. Problem Statement & Technical Feasibility

### Observed UX Gaps in `umbral-desktop`
1. **No dedicated Terminal Tab Bar:** Although `umbrald` already supports multiple tabs per workspace (`tab.create`, `tab.focus`, `tab.rename`, `tab.close`), `umbral-desktop` renders tabs **only** inside the collapsible left sidebar. When the left rail is collapsed (the common coding layout), users have no visible tab strip, no `+` new-tab button, no tab switching or close controls, and no tab-level attention/progress indicators.
2. **Low-discoverability & non-persistent Horizontal/Vertical Splits:** `WorkspaceView.buildLayoutNode` already renders recursive `container.NewHSplit` (`right`) and `container.NewVSplit` (`down`), but:
   - split buttons use tiny unlabeled glyphs (`⇥`, `⇣`) with no toolbar labels or keyboard shortcuts (`Ctrl+Shift+D`, `Ctrl+Shift+E`, `Ctrl+Alt+Arrows`);
   - there is no strong visual focus highlight showing which split pane is currently active;
   - dragging a Fyne `container.Split` divider is lost on the next daemon `Refresh()` because `umbrald` lacks a `pane.resize` RPC to persist the split ratio.
3. **Weak Thread ↔ Terminal Relationship (1:1 and 1:N):** Today, `threads` carry only `workspace_id`. A chat thread cannot be explicitly linked to the active terminal pane **or** to **multiple terminal panes** (e.g., an API server pane + a test runner pane + a database log pane across splits/tabs). Users cannot filter the `Threads` list by focused terminal/tab, jump from a thread directly to its linked terminal(s), or let an agent read the live screen/recent blocks of its linked terminal(s) without manually copy-pasting or attaching `@block:<id>` one by one.

### Technical Feasibility Assessment (**HIGH — ~80% of Daemon Infrastructure Already Exists**)
| Area | Current State in Repo | Gap to Close | Risk |
|---|---|---|---|
| Multi-tab & recursive H/V split tree | `internal/workspaces` already implements `tab.*`, `pane.split("right"\|"down")`, `pane.move`, `pane.close`, `layout.export/apply`, and SQLite persistence (`0003_structure.sql`). | Add `pane.resize` (`ratio 0.1–0.9`) to persist divider drags + Desktop tab strip, focus border, and shortcuts. | **Low** |
| Fyne v2 UI & VT terminals | `cmd/umbral-desktop/fyneapp/workspace.go` already manages multiple `*Terminal` instances (`libghostty-vt`) inside nested `container.Split`, attaching visible sessions and detaching hidden tabs automatically. | Wrap `panesHost` in `container.NewBorder(tabBar, nil, nil, nil, panesHost)`, add focus border styling, debounced divider persistence, and desktop shortcuts (`TypedShortcut` / `CustomShortcut`). | **Low** |
| 1:N Thread ↔ Terminal(s) bindings | `threads` table has `workspace_id`; `panes` table has `id`, `tab_id`, `session_id`; `Pane.ThreadID` only marks the agent's own private PTY. | Add forward-only SQLite migration `0022_thread_panes.sql` (`thread_panes(thread_id, pane_id, role, created_at)` with `ON DELETE CASCADE`), `userOnly` RPCs `thread.panes.*`, `pane.move` alias update, and Desktop chip/filter UX. | **Low–Medium** |
| Agent access to bound terminals (`read_pane`) | `internal/tools/adapters/builtin` has `terminal_interact` (agent's own PTY) and `run_command`; `internal/security` has `Redactor` and `Tainted` turn tracking (`REQ-SEC-034`). | Add confined `RiskReadOnly` tool `read_pane` + bound-pane manifest in thread context; strictly limited to panes explicitly linked in `thread_panes`, always redacted (Art. 4) and tainted (Art. 5). | **Low** |

**Zero new third-party dependencies and zero CGo changes** are required. `scripts/desktop_imports.sh` (Art. 3 thin-client boundary) stays intact.

---

## 2. Architecture Overview (`DD-042`)

```mermaid
flowchart LR
  subgraph Desktop["umbral-desktop (Fyne v2 Thin Client)"]
    TB["Terminal Tab Bar (+, Switch, Rename, Close, Badges)"]
    SP["Recursive H/V Split Panes (Focus Border + Persisted Ratio)"]
    TH["Threads Panel (Filter: Workspace/Tab/Pane + 1:N Terminal Chips)"]
    BR["internal/desktop.Bridge (Typed RPCs)"]
  end
  subgraph Daemon["umbrald (JSON-RPC v1.83)"]
    WS["workspaces.Service (tab.*, pane.split/resize/move)"]
    AG["agents.Service (thread.panes.list/attach/detach userOnly)"]
    TL["builtin.read_pane (RiskReadOnly + Redactor + Taint)"]
    DB[("SQLite WAL: panes + layouts + 0022 thread_panes")]
  end

  TB --> BR
  SP --> BR
  TH --> BR
  BR --> WS
  BR --> AG
  WS --> DB
  AG --> DB
  TL --> AG
  TL --> WS
```

### Core Design Decisions
1. **Persistent Split Ratios (`pane.resize`):**
   - Adding `pane.resize` (`{pane_id, ratio: 0.1..0.9}`) updates the enclosing split node's `ratio` in the tab's layout JSON, persists it to `tabs.layout_json`, and emits `layout.updated`.
   - In `umbral-desktop`, Fyne `container.Split` drag changes are debounced (250 ms) before calling `pane.resize`, avoiding RPC floods while guaranteeing divider positions survive refreshes, tab switches, and daemon restarts.
2. **Explicit 1:N Thread ↔ Terminal(s) Join Table (`0022_thread_panes.sql`):**
   - A thread may have **0, 1, or N** linked terminal panes (across the same tab, different split panes, or different tabs within the same workspace).
   - One linked pane may optionally carry `role = "primary"` (e.g., the pane that was focused when the user clicked `New thread`); additional linked panes carry `role = "attached"`.
   - **Never conflated with the agent's private PTY:** `Pane.ThreadID` remains exclusively the agent's own managed shell (`REQ-INT-002`). User terminals linked via `thread_panes` stay owned by the user; the agent can **observe** them read-only via `read_pane` (and prompt context summaries), while any execution still runs through `security.Decide()` (`run_command` / approval gates).
   - **`pane.move` Continuity (`REQ-WS-007`):** When a bound pane is moved to another tab/workspace and receives a new structural ID (`w1:p2` → `w1:p5`), `thread_panes.pane_id` is updated atomically inside the daemon so the chat link never breaks.
   - **Cascade Cleanup:** Closing a pane deletes its `thread_panes` rows automatically (`ON DELETE CASCADE`) and emits `thread.panes_changed`.
3. **Security & Privacy Invariants (Art. 4, Art. 5):**
   - `thread.panes.attach` and `thread.panes.detach` are strictly **`userOnly`** (`PERMISSION_DENIED` to any `agent-terminal` peer). An agent can never attach itself to arbitrary user terminals.
   - `read_pane` (`RiskReadOnly`) verifies that the requested `pane_id` belongs to the calling thread's `thread_panes` set; any unlinked pane is refused with `PERMISSION_DENIED`.
   - All screen snapshots and recent block outputs returned by `read_pane` or injected as bound-pane metadata pass through `security.Redactor` (Art. 4) and mark the turn **tainted** (`REQ-SEC-034`, Art. 5) so untrusted terminal output cannot bypass policy or escalate write permissions.
   - Cross-workspace pane attachment is rejected with `VALIDATION_ERROR` unless the pane belongs to the thread's workspace (or the thread has no workspace restriction).

---

## 3. New Requirements (EARS) — `specs/prd/umbral-f2.md` §6.26

- **REQ-WS-012** · MUST · event — WHEN a client calls `pane.resize` (API v1.83 §5.6) with a valid `pane_id` and `ratio` within `[0.1, 0.9]`, THE SYSTEM SHALL update the enclosing split node's ratio in the tab layout, SHALL persist the updated layout to SQLite so it survives daemon refreshes and restarts, SHALL reject out-of-range ratios or root-only panes with `VALIDATION_ERROR`, and SHALL emit `layout.updated`.
- **REQ-ORC-006** · MUST · event — WHEN a user links zero, one, or multiple terminal panes to an agent thread via `thread.create` (`pane_ids`) or `thread.panes.attach` / `thread.panes.detach` (API v1.83 §5.65, persisted in `thread_panes`, migration `0022_thread_panes.sql`), THE SYSTEM SHALL enforce `userOnly` (`PERMISSION_DENIED` to `agent-terminal` peers) on `attach` and `detach`, SHALL support querying linked panes via `thread.panes.list` and filtering `thread.list` by `pane_id` or `tab_id`, SHALL preserve bindings when a pane is moved (`REQ-WS-007`) and cascade-delete them when a pane closes, and SHALL emit `thread.panes_changed`.
- **REQ-AGT-019** · MUST · event — WHEN an agent thread has one or more terminal panes linked in `thread_panes`, THE SYSTEM SHALL disclose the bound pane IDs, labels, and CWDs in the thread's system context manifest and SHALL expose a confined `RiskReadOnly` tool `read_pane` allowing the agent to read the bounded live VT screen snapshot and recent command blocks ONLY of panes linked to that thread (refusing any unlinked pane with `PERMISSION_DENIED`), SHALL scrub all returned text through `security.Redactor` (Art. 4), and SHALL mark the turn tainted (`REQ-SEC-034`, Art. 5).
- **REQ-DSK-018** · MUST · event — WHEN the user operates terminals in **Umbral Desktop** (`umbral-desktop`), THE SYSTEM SHALL render a dedicated **Horizontal Terminal Tab Bar** directly above the center terminal pane area (remaining visible even when the left workspace sidebar is collapsed), displaying every open tab of the active workspace with live attention/progress badges, active tab highlighting, a `+` new-tab button, inline Rename and Close actions (honoring `REQ-DSK-014` safe-close confirmation), and keyboard shortcuts (`Ctrl+Shift+T` new tab, `Ctrl+Tab`/`Ctrl+Shift+Tab` cycle tabs, `Alt+1..9` jump to tab, `Ctrl+Shift+W` close active pane/tab); AND SHALL render the left `Workspaces` rail as compact workspace rows showing readable name/path, tab count, active highlight, attention badge, a `⋮` menu (**Rename**, **Close Workspace** with confirmation), and a clean `+ New Workspace` action without a permanent `cwd` text input.
- **REQ-DSK-019** · MUST · event — WHEN the user splits terminals horizontally (`right`) or vertically (`down`) in **Umbral Desktop**, THE SYSTEM SHALL provide clearly labeled Split Right and Split Down actions on every pane header, the terminal toolbar, and the Command Palette alongside keyboard shortcuts (`Ctrl+Shift+D` split right, `Ctrl+Shift+E` split down, `Ctrl+Alt+Arrows` focus adjacent pane), SHALL render an unmistakable focus highlight on the active split pane, and SHALL persist split-divider drags via debounced `pane.resize` calls so ratios do not snap back on refresh.
- **REQ-DSK-020** · MUST · event — WHEN the user manages agent threads in **Umbral Desktop**, THE SYSTEM SHALL allow filtering the `Threads` list by **All Workspace**, **Current Tab**, or **Focused Terminal**, SHALL offer automatic primary binding of new threads to the currently focused terminal pane, SHALL display an interactive **Bound Terminals** chip bar inside the thread detail view supporting **1 or N linked terminals** (`[w3:p1 ★] [w3:p2 ×] [+ Link Terminal]`), SHALL switch tabs and focus the corresponding pane on 1-click of any bound terminal chip, SHALL provide a pane-header toggle to link/unlink that terminal to the active thread (plus `/terminals` slash command), AND SHALL expose a live **Agent Terminal** split viewer attached to the thread's `agent_session_id` (displaying `run_command` output streaming in real time inside a native `libghostty-vt` terminal with `Take Over` / `Hand Back` controls while preserving `agentPeer` and kernel sandbox isolation).
- **REQ-CLI-013** · MUST · event — WHEN the user runs `umb pane resize`, `umb thread create --pane <id>...`, `umb thread list --pane <id> | --tab <id>`, `umb thread panes list|attach|detach`, or `umb thread delete <id>`, THE SYSTEM SHALL invoke the corresponding v1.83 RPCs with `--json` support and `REQ-SEC-035` sanitized terminal output.
- **REQ-ORC-007** · MUST · event — WHEN a thread receives its first user message via `thread.send` while its `title` is empty, THE SYSTEM SHALL automatically derive and persist a concise, sanitized dynamic title (`<= 64` runes, single line) from the initial prompt context and emit `thread.updated`; WHEN a client calls `thread.update` with `title` or `pinned` (persisted in `threads.pinned`, migration `0022_thread_panes.sql`) or calls `thread.delete` (`userOnly`, API v1.83 §5.65), THE SYSTEM SHALL persist the change, SHALL refuse `thread.delete` with `CONFLICT` while the thread is `running`, and SHALL emit `thread.updated` / `thread.deleted`.
- **REQ-DSK-021** · MUST · event — WHEN **Umbral Desktop** renders the right-hand `Threads` list, THE SYSTEM SHALL display pinned threads first under a dedicated **Pinned** section outside date classification, SHALL classify all non-pinned threads chronologically by execution time (`Today`, `Yesterday`, `Previous 7 Days`, `Previous 30 Days`, `Older`, localized EN/ES), SHALL display each thread's dynamic title alongside its thread ID, and SHALL provide a `⋮` (three vertical dots) menu button on every thread row with **Pin / Unpin**, **Rename**, and **Delete** (with confirmation) actions.

---

## 4. Data Model & API Specification Delta

### Migration `0022_thread_panes.sql` (`specs/data-model/umbral-schema.md` v1.36)
```sql
-- migration 0022 (T-MTB-02): 1:N bindings between agent threads and user terminal panes,
-- plus persistent thread pinning for desktop/TUI thread lists (DD-042, REQ-ORC-006, REQ-ORC-007).
ALTER TABLE threads ADD COLUMN pinned INTEGER NOT NULL DEFAULT 0 CHECK (pinned IN (0, 1));

CREATE TABLE thread_panes (
  thread_id  TEXT NOT NULL REFERENCES threads(id) ON DELETE CASCADE,
  pane_id    TEXT NOT NULL REFERENCES panes(id) ON DELETE CASCADE,
  role       TEXT NOT NULL DEFAULT 'attached' CHECK (role IN ('primary', 'attached')),
  created_at INTEGER NOT NULL,
  PRIMARY KEY (thread_id, pane_id)
);
CREATE INDEX idx_thread_panes_pane ON thread_panes(pane_id, thread_id);
```

### JSON-RPC API v1.83 (`specs/api/umbral-daemon-api-v1.md`)
- **§2 Client kinds (`cli`):** allow `pane.resize`, `thread.panes.list`, `thread.panes.attach`, `thread.panes.detach`, `thread.delete`.
- **§2 An agent's terminal (`userOnly`):** add `thread.panes.attach`, `thread.panes.detach`, `thread.delete`.
- **§5.6 `pane.resize` — `REQ-WS-012`:** params `{pane_id, ratio}` (`0.1`–`0.9`) → result `{layout: Layout}`.
- **§5.12 `thread.create`:** optional `pane_ids?: string[]` (first pane stored with `role: "primary"`, remainder `"attached"`).
- **§5.13 `thread.list`:** optional filters `pane_id?: string`, `tab_id?: string`; each `Thread` summary includes `pinned: bool`, `bound_pane_ids?: string[]`, and `agent_session_id?: string` (the live PTY session ID running this thread's `run_command` calls when active, allowing thin clients to attach a live read-only viewer or `Take Over` via `REQ-FTU-002`).
- **§5.22 `thread.update`:** add optional `title?: string` and `pinned?: bool`.
- **§5.65 `thread.panes.list` / `thread.panes.attach` / `thread.panes.detach` / `thread.delete` — `REQ-ORC-006`, `REQ-ORC-007`:**
  - `thread.panes.list` params: `{thread_id}` → result `{thread_id, panes: [{pane_id, tab_id, session_id, label, cwd, role, attention_state, created_at}]}`.
  - `thread.panes.attach` (`userOnly`) params: `{thread_id, pane_ids: [string], primary_pane_id?: string}` → result `{thread_id, panes: [...]}`.
  - `thread.panes.detach` (`userOnly`) params: `{thread_id, pane_ids: [string]}` → result `{thread_id, panes: [...]}`.
  - `thread.delete` (`userOnly`) params: `{thread_id}` → result `{deleted: bool}` (`CONFLICT` if `running`).
- **§6 Notifications:** add `thread.panes_changed` (`{thread_id, pane_ids: [string]}`) and `thread.deleted` (`{thread_id}`).

---

## 5. Constitution Check

| Article | Compliance |
|---|---|
| **Art. 1 (Code Quality)** | Pure Go, zero new CGo, `gofumpt` + `golangci-lint` + `gosec` 0 issues. |
| **Art. 2 (TDD)** | Every new REQ (`REQ-WS-012`, `REQ-ORC-006`, `REQ-AGT-019`, `REQ-DSK-018`…`020`, `REQ-CLI-013`) has failing-first `-race` tests. |
| **Art. 3 (Hexagonal)** | `internal/desktop` bridge encapsulates all RPCs; `cmd/umbral-desktop` passes `scripts/desktop_imports.sh`; `go-arch-lint check` stays green. |
| **Art. 4 (Local-First & Zero Secrets)** | `read_pane` scrubs VT screen/block content through `security.Redactor` before any model call; no secrets in `thread_panes`. |
| **Art. 5 (Security Floor)** | `thread.panes.attach`/`detach` strictly `userOnly`; `read_pane` confined to explicitly bound panes and marks turns tainted (`REQ-SEC-034`); execution remains gated by `security.Decide()`. |
| **Art. 6 (Data Hygiene)** | Forward-only SQLite migration `0022_thread_panes.sql` with `ON DELETE CASCADE`; existing DBs upgrade seamlessly. |
| **Art. 9 (Specs Truth)** | Delta folded into PRD, Tech, API v1.83, Schema v1.36, Tasks, and archived upon completion. |
