package threadstore

import (
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/agents/domain"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

func seedWorkspacePane(t *testing.T, st *Store, wsID, tabID, paneID, cwd string) {
	t.Helper()
	_, err := st.db.ExecContext(t.Context(),
		`INSERT OR IGNORE INTO workspaces(id, label, cwd, created_at) VALUES (?, ?, ?, 100)`, wsID, wsID, cwd)
	if err != nil {
		t.Fatalf("seed workspace %s: %v", wsID, err)
	}
	_, err = st.db.ExecContext(t.Context(),
		`INSERT OR IGNORE INTO tabs(id, workspace_id, label, order_index, layout_json, created_at) VALUES (?, ?, ?, 0, '{}', 100)`,
		tabID, wsID, tabID)
	if err != nil {
		t.Fatalf("seed tab %s: %v", tabID, err)
	}
	_, err = st.db.ExecContext(t.Context(),
		`INSERT OR IGNORE INTO panes(id, tab_id, label, cwd, order_index, created_at) VALUES (?, ?, ?, ?, 0, 100)`,
		paneID, tabID, paneID, cwd)
	if err != nil {
		t.Fatalf("seed pane %s: %v", paneID, err)
	}
}

func TestThreadPaneBindingsMultiTerminalUserOnlyMoveAndCascade_REQ_ORC_006(t *testing.T) {
	t.Parallel()
	st := open(t)
	ctx := t.Context()

	seedWorkspacePane(t, st, "w1", "w1:t1", "w1:p1", "/repo")
	seedWorkspacePane(t, st, "w1", "w1:t2", "w1:p2", "/repo/sub")
	seedWorkspacePane(t, st, "w2", "w2:t1", "w2:p1", "/other")

	thr := domain.Thread{
		ID: "thr_multi_1", Title: "Multi-pane", Mode: secdomain.ModeNormal,
		ModelClass: "code", Cwd: "/repo", State: domain.StateIdle, AttentionState: "idle",
		MaxSteps: 10, BudgetTokens: 10000, WorkspaceID: "w1", HarnessProfile: "default",
		CreatedAt: 100, UpdatedAt: 100,
	}
	if err := st.CreateThread(ctx, thr); err != nil {
		t.Fatalf("CreateThread: %v", err)
	}

	// 1. Attach 2 panes across different tabs of w1 (primary + attached).
	panes, err := st.AttachPanes(ctx, thr.ID, []string{"w1:p1", "w1:p2"}, "w1:p1", 200)
	if err != nil {
		t.Fatalf("AttachPanes: %v", err)
	}
	if len(panes) != 2 || panes[0].PaneID != "w1:p1" || panes[0].Role != domain.PaneRolePrimary || panes[1].PaneID != "w1:p2" || panes[1].Role != domain.PaneRoleAttached {
		t.Fatalf("unexpected bound panes: %+v", panes)
	}

	// 2. Cross-workspace pane attachment must be rejected with ErrValidation.
	if _, err := st.AttachPanes(ctx, thr.ID, []string{"w2:p1"}, "", 210); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("cross-workspace attach = %v, want ErrValidation", err)
	}

	// 3. ThreadsFiltered by tab_id and pane_id finds thr_multi_1 and hydrates BoundPaneIDs.
	byTab, err := st.ThreadsFiltered(ctx, "w1", "w1:t2", "")
	if err != nil || len(byTab) != 1 || len(byTab[0].BoundPaneIDs) != 2 {
		t.Fatalf("ThreadsFiltered(tab w1:t2) = %+v, err=%v", byTab, err)
	}
	byPane, err := st.ThreadsFiltered(ctx, "", "", "w1:p2")
	if err != nil || len(byPane) != 1 || byPane[0].ID != thr.ID {
		t.Fatalf("ThreadsFiltered(pane w1:p2) = %+v, err=%v", byPane, err)
	}

	// 4. RebindPane preserves binding when a pane moves to a new structural ID (REQ-WS-007).
	seedWorkspacePane(t, st, "w1", "w1:t2", "w1:p9", "/repo/sub")
	affected, err := st.RebindPane(ctx, "w1:p2", "w1:p9")
	if err != nil || len(affected) != 1 || affected[0] != thr.ID {
		t.Fatalf("RebindPane = %v, err=%v", affected, err)
	}
	afterMove, err := st.ListBoundPanes(ctx, thr.ID)
	if err != nil || len(afterMove) != 2 || afterMove[1].PaneID != "w1:p9" {
		t.Fatalf("afterMove = %+v, err=%v", afterMove, err)
	}

	// 5. Detach one pane, then cascade-delete the remaining pane -> zero bindings left.
	rem, err := st.DetachPanes(ctx, thr.ID, []string{"w1:p9"})
	if err != nil || len(rem) != 1 || rem[0].PaneID != "w1:p1" {
		t.Fatalf("DetachPanes = %+v, err=%v", rem, err)
	}
	if _, err := st.db.ExecContext(ctx, `DELETE FROM panes WHERE id = 'w1:p1'`); err != nil {
		t.Fatalf("delete pane: %v", err)
	}
	empty, err := st.ListBoundPanes(ctx, thr.ID)
	if err != nil || len(empty) != 0 {
		t.Fatalf("expected ON DELETE CASCADE to clear bindings, got %+v, err=%v", empty, err)
	}
}

func TestThreadDynamicAutoTitlePinRenameAndDelete_REQ_ORC_007(t *testing.T) {
	t.Parallel()
	st := open(t)
	ctx := t.Context()

	// 1. Dynamic auto-title derivation strips markdown/control chars and caps at 64 runes.
	title := domain.DeriveAutoTitle("\n  ##   Classify all PDF books in /home/ernesto/books and update every markdown index safely \nsecond line")
	if title == "" || len([]rune(title)) > 64 || strings.Contains(title, "\n") || strings.HasPrefix(title, "#") {
		t.Fatalf("unexpected DeriveAutoTitle result: %q", title)
	}

	// 2. Create two threads (one older, one newer), auto-title the older, pin the older -> pinned sorts first!
	t1 := domain.Thread{
		ID: "thr_old", Title: "", Mode: secdomain.ModeNormal,
		ModelClass: "code", Cwd: "/tmp", State: domain.StateIdle, AttentionState: "idle",
		MaxSteps: 10, BudgetTokens: 10000, HarnessProfile: "default",
		CreatedAt: 100, UpdatedAt: 100,
	}
	t2 := domain.Thread{
		ID: "thr_new", Title: "Newer", Mode: secdomain.ModeNormal,
		ModelClass: "code", Cwd: "/tmp", State: domain.StateRunning, AttentionState: "working",
		MaxSteps: 10, BudgetTokens: 10000, HarnessProfile: "default",
		CreatedAt: 500, UpdatedAt: 500,
	}
	if err := st.CreateThread(ctx, t1); err != nil {
		t.Fatalf("CreateThread t1: %v", err)
	}
	if err := st.CreateThread(ctx, t2); err != nil {
		t.Fatalf("CreateThread t2: %v", err)
	}

	changed, err := st.SetTitleIfEmpty(ctx, t1.ID, title, 150)
	if err != nil || !changed {
		t.Fatalf("SetTitleIfEmpty first = (%v, %v), want (true, nil)", changed, err)
	}
	// Second call must NOT overwrite an existing title.
	changed2, err := st.SetTitleIfEmpty(ctx, t1.ID, "Should not overwrite", 160)
	if err != nil || changed2 {
		t.Fatalf("SetTitleIfEmpty second = (%v, %v), want (false, nil)", changed2, err)
	}

	pinTrue := true
	renamed := "Pinned Custom Title"
	updated, err := st.UpdateThread(ctx, t1.ID, domain.UpdateParams{Title: &renamed, Pinned: &pinTrue}, 200)
	if err != nil || !updated.Pinned || updated.Title != renamed {
		t.Fatalf("UpdateThread(pin+rename) = %+v, err=%v", updated, err)
	}

	list, err := st.Threads(ctx)
	if err != nil || len(list) != 2 || list[0].ID != t1.ID || !list[0].Pinned {
		t.Fatalf("expected pinned older thread first, got %+v, err=%v", list, err)
	}

	// 3. DeleteThreadCascade refuses running thread with ErrConflict, and cleanly deletes
	// an idle thread that has messages, tool_calls, and approvals (non-cascading FKs in migration 0005).
	if _, err := st.db.ExecContext(ctx,
		`INSERT INTO messages(id, thread_id, turn_id, role, content, created_at) VALUES ('msg_del_1', ?, 'trn_1', 'assistant', 'running', 210)`, t1.ID); err != nil {
		t.Fatalf("insert message: %v", err)
	}
	if _, err := st.db.ExecContext(ctx,
		`INSERT INTO tool_calls(id, thread_id, message_id, tool, risk, args_json, status, started_at) VALUES ('tc_del_1', ?, 'msg_del_1', 'run_command', 'Exec', '{}', 'ok', 211)`, t1.ID); err != nil {
		t.Fatalf("insert tool_call: %v", err)
	}
	if _, err := st.db.ExecContext(ctx,
		`INSERT INTO approvals(id, thread_id, tool_call_id, tool, risk, reason, summary, state, created_at) VALUES ('apr_del_1', ?, 'tc_del_1', 'run_command', 'Exec', 'policy', 'run ls', 'approved', 212)`, t1.ID); err != nil {
		t.Fatalf("insert approval: %v", err)
	}
	if _, err := st.db.ExecContext(ctx,
		`INSERT INTO sessions(id, shell, cwd, cols, rows, state, owner_thread_id, created_at) VALUES ('ses_del_1', '/bin/sh', '/tmp', 80, 24, 'alive', ?, 213)`, t1.ID); err != nil {
		t.Fatalf("insert session: %v", err)
	}
	if _, err := st.db.ExecContext(ctx,
		`INSERT INTO blocks(id, session_id, origin, thread_id, command, cwd, state, started_at) VALUES ('blk_del_agent', 'ses_del_1', 'agent', ?, 'ls', '/tmp', 'finished', 214)`, t1.ID); err != nil {
		t.Fatalf("insert agent block: %v", err)
	}
	if _, err := st.db.ExecContext(ctx,
		`INSERT INTO blocks(id, session_id, origin, thread_id, command, cwd, state, started_at) VALUES ('blk_del_user', 'ses_del_1', 'user', ?, 'pwd', '/tmp', 'finished', 215)`, t1.ID); err != nil {
		t.Fatalf("insert user block: %v", err)
	}
	if err := st.DeleteThreadCascade(ctx, t2.ID); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("DeleteThreadCascade(running) = %v, want ErrConflict", err)
	}
	if err := st.DeleteThreadCascade(ctx, t1.ID); err != nil {
		t.Fatalf("DeleteThreadCascade(idle with messages+tool_calls+approvals+blocks) = %v", err)
	}
	if _, err := st.Thread(ctx, t1.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("deleted thread lookup = %v, want ErrNotFound", err)
	}
	var agentBlocks int
	if err := st.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM blocks WHERE id = 'blk_del_agent'`).Scan(&agentBlocks); err != nil || agentBlocks != 0 {
		t.Fatalf("agent block should be deleted with its thread, count=%d err=%v", agentBlocks, err)
	}
	var userBlockThread sql.NullString
	if err := st.db.QueryRowContext(ctx, `SELECT thread_id FROM blocks WHERE id = 'blk_del_user'`).Scan(&userBlockThread); err != nil || userBlockThread.Valid {
		t.Fatalf("user block should remain detached (thread_id NULL), got %+v err=%v", userBlockThread, err)
	}
}
