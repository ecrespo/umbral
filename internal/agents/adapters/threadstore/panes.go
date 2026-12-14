package threadstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
)

var _ ports.ThreadPaneStore = (*Store)(nil)

func resolvePaneAlias(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, rawID string,
) string {
	id := strings.TrimSpace(rawID)
	if id == "" {
		return ""
	}
	var current string
	if err := q.QueryRowContext(ctx, `SELECT pane_id FROM pane_aliases WHERE alias_id = ?`, id).Scan(&current); err == nil && current != "" {
		return current
	}
	return id
}

func (s *Store) boundPaneIDsFor(ctx context.Context, threadIDs []string) (map[string][]string, error) {
	out := make(map[string][]string, len(threadIDs))
	if len(threadIDs) == 0 {
		return out, nil
	}
	placeholders := make([]string, len(threadIDs))
	args := make([]any, len(threadIDs))
	for i, id := range threadIDs {
		placeholders[i] = "?"
		args[i] = id
	}
	//nolint:gosec // placeholders are fixed '?' tokens
	query := `SELECT tp.thread_id, tp.pane_id
		FROM thread_panes tp
		JOIN panes p ON p.id = tp.pane_id
		WHERE p.closed_at IS NULL AND tp.thread_id IN (` + strings.Join(placeholders, ",") + `)
		ORDER BY CASE tp.role WHEN 'primary' THEN 0 ELSE 1 END, tp.created_at ASC, tp.pane_id ASC`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("threadstore: list bound pane ids: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var tid, pid string
		if err := rows.Scan(&tid, &pid); err != nil {
			return nil, fmt.Errorf("threadstore: scan bound pane id: %w", err)
		}
		out[tid] = append(out[tid], pid)
	}
	return out, rows.Err()
}

func (s *Store) hydrateBoundPaneIDs(ctx context.Context, threads []domain.Thread) {
	if len(threads) == 0 {
		return
	}
	ids := make([]string, len(threads))
	for i := range threads {
		ids[i] = threads[i].ID
	}
	byThread, err := s.boundPaneIDsFor(ctx, ids)
	if err != nil {
		return
	}
	for i := range threads {
		threads[i].BoundPaneIDs = byThread[threads[i].ID]
	}
}

// ListBoundPanes returns all open user terminal panes linked to threadID (DD-042, REQ-ORC-006).
func (s *Store) ListBoundPanes(ctx context.Context, threadID string) ([]domain.BoundPane, error) {
	if _, err := s.Thread(ctx, threadID); err != nil {
		return nil, err
	}
	return listBoundPanesQuery(ctx, s.db, threadID)
}

func listBoundPanesQuery(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, threadID string,
) ([]domain.BoundPane, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT tp.pane_id, p.tab_id, COALESCE(p.session_id, ''), COALESCE(p.label, ''), p.cwd, tp.role, tp.created_at
		FROM thread_panes tp
		JOIN panes p ON p.id = tp.pane_id
		WHERE tp.thread_id = ? AND p.closed_at IS NULL
		ORDER BY CASE tp.role WHEN 'primary' THEN 0 ELSE 1 END, tp.created_at ASC, tp.pane_id ASC`, threadID)
	if err != nil {
		return nil, fmt.Errorf("threadstore: list bound panes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []domain.BoundPane
	for rows.Next() {
		var bp domain.BoundPane
		if err := rows.Scan(&bp.PaneID, &bp.TabID, &bp.SessionID, &bp.Label, &bp.CWD, &bp.Role, &bp.CreatedAt); err != nil {
			return nil, fmt.Errorf("threadstore: scan bound pane: %w", err)
		}
		out = append(out, bp)
	}
	return out, rows.Err()
}

// AttachPanes links one or more open terminal panes to threadID inside a single transaction.
// Cross-workspace or unknown/closed panes are rejected with domain.ErrValidation (REQ-ORC-006).
func (s *Store) AttachPanes(ctx context.Context, threadID string, paneIDs []string, primaryPaneID string, now int64) ([]domain.BoundPane, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("threadstore: attach panes: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var threadWS sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT workspace_id FROM threads WHERE id = ?`, threadID).Scan(&threadWS); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: thread %s", domain.ErrNotFound, threadID)
		}
		return nil, fmt.Errorf("threadstore: attach panes read thread: %w", err)
	}

	resolvedPrimary := resolvePaneAlias(ctx, tx, primaryPaneID)
	var normalized []string
	seen := make(map[string]bool, len(paneIDs))
	for _, raw := range paneIDs {
		pid := resolvePaneAlias(ctx, tx, raw)
		if pid == "" || seen[pid] {
			continue
		}
		seen[pid] = true
		normalized = append(normalized, pid)
	}
	if resolvedPrimary != "" && !seen[resolvedPrimary] {
		seen[resolvedPrimary] = true
		normalized = append([]string{resolvedPrimary}, normalized...)
	}
	if len(normalized) == 0 {
		return nil, fmt.Errorf("%w: at least one pane_id is required", domain.ErrValidation)
	}

	// Validate every pane exists, is open, and belongs to the same workspace (when thread has one).
	for _, pid := range normalized {
		var paneWS string
		err := tx.QueryRowContext(ctx, `
			SELECT t.workspace_id
			FROM panes p
			JOIN tabs t ON t.id = p.tab_id
			WHERE p.id = ? AND p.closed_at IS NULL AND t.closed_at IS NULL`, pid).Scan(&paneWS)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: pane %q not found or closed", domain.ErrValidation, pid)
		}
		if err != nil {
			return nil, fmt.Errorf("threadstore: attach panes verify pane: %w", err)
		}
		if threadWS.Valid && threadWS.String != "" && paneWS != threadWS.String {
			return nil, fmt.Errorf("%w: pane %q belongs to workspace %s, not thread workspace %s",
				domain.ErrValidation, pid, paneWS, threadWS.String)
		}
	}

	if resolvedPrimary != "" {
		if _, err := tx.ExecContext(ctx,
			`UPDATE thread_panes SET role = 'attached' WHERE thread_id = ? AND role = 'primary'`, threadID); err != nil {
			return nil, fmt.Errorf("threadstore: demote primary pane: %w", err)
		}
	}

	for _, pid := range normalized {
		role := domain.PaneRoleAttached
		if pid == resolvedPrimary {
			role = domain.PaneRolePrimary
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO thread_panes(thread_id, pane_id, role, created_at)
			VALUES (?, ?, ?, ?)
			ON CONFLICT(thread_id, pane_id) DO UPDATE SET
				role = CASE WHEN excluded.role = 'primary' THEN 'primary' ELSE thread_panes.role END`,
			threadID, pid, role, now); err != nil {
			return nil, fmt.Errorf("threadstore: upsert thread_pane: %w", err)
		}
	}

	panes, err := listBoundPanesQuery(ctx, tx, threadID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("threadstore: attach panes commit: %w", err)
	}
	return panes, nil
}

// DetachPanes unlinks one or more terminal panes from threadID (REQ-ORC-006).
func (s *Store) DetachPanes(ctx context.Context, threadID string, paneIDs []string) ([]domain.BoundPane, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("threadstore: detach panes: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM threads WHERE id = ?`, threadID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: thread %s", domain.ErrNotFound, threadID)
		}
		return nil, fmt.Errorf("threadstore: detach panes verify thread: %w", err)
	}
	for _, raw := range paneIDs {
		pid := resolvePaneAlias(ctx, tx, raw)
		if pid == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM thread_panes WHERE thread_id = ? AND pane_id = ?`, threadID, pid); err != nil {
			return nil, fmt.Errorf("threadstore: detach pane %s: %w", pid, err)
		}
	}
	panes, err := listBoundPanesQuery(ctx, tx, threadID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("threadstore: detach panes commit: %w", err)
	}
	return panes, nil
}

func collectThreadIDsTx(ctx context.Context, tx *sql.Tx, query, paneID string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query, paneID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var tid string
		if err := rows.Scan(&tid); err != nil {
			return nil, err
		}
		out = append(out, tid)
	}
	return out, rows.Err()
}

// RebindPane updates `thread_panes` rows when a moved pane changes structural ID (REQ-WS-007, REQ-ORC-006)
// and returns the list of affected thread IDs.
func (s *Store) RebindPane(ctx context.Context, oldPaneID, newPaneID string) ([]string, error) {
	if oldPaneID == "" || newPaneID == "" || oldPaneID == newPaneID {
		return nil, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("threadstore: rebind pane: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	affected, err := collectThreadIDsTx(ctx, tx, `SELECT thread_id FROM thread_panes WHERE pane_id = ?`, oldPaneID)
	if err != nil {
		return nil, fmt.Errorf("threadstore: rebind pane query: %w", err)
	}
	if len(affected) == 0 {
		return nil, nil
	}

	// Remove duplicate bindings if newPaneID was already attached to the same thread.
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM thread_panes
		WHERE pane_id = ? AND thread_id IN (SELECT thread_id FROM thread_panes WHERE pane_id = ?)`,
		oldPaneID, newPaneID); err != nil {
		return nil, fmt.Errorf("threadstore: rebind dedupe: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE thread_panes SET pane_id = ? WHERE pane_id = ?`, newPaneID, oldPaneID); err != nil {
		return nil, fmt.Errorf("threadstore: rebind update: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("threadstore: rebind commit: %w", err)
	}
	return affected, nil
}

// PurgeClosedPane removes bindings to a soft-closed pane and returns the affected thread IDs.
func (s *Store) PurgeClosedPane(ctx context.Context, paneID string) ([]string, error) {
	if paneID == "" {
		return nil, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("threadstore: purge closed pane: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	affected, err := collectThreadIDsTx(ctx, tx, `SELECT thread_id FROM thread_panes WHERE pane_id = ?`, paneID)
	if err != nil {
		return nil, err
	}
	if len(affected) == 0 {
		return nil, nil
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM thread_panes WHERE pane_id = ?`, paneID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return affected, nil
}

// ThreadsFiltered lists non-ephemeral threads optionally filtered by workspace, tab, or bound pane,
// ordered with pinned threads first then most recently updated first (DD-042, REQ-ORC-006, REQ-ORC-007).
func (s *Store) ThreadsFiltered(ctx context.Context, workspaceID, tabID, paneID string) ([]domain.Thread, error) {
	where := []string{"t.ephemeral = 0"}
	var args []any
	if workspaceID = strings.TrimSpace(workspaceID); workspaceID != "" {
		where = append(where, "t.workspace_id = ?")
		args = append(args, workspaceID)
	}
	if paneID = strings.TrimSpace(paneID); paneID != "" {
		resolved := resolvePaneAlias(ctx, s.db, paneID)
		where = append(where, `EXISTS (
			SELECT 1 FROM thread_panes tp
			JOIN panes p ON p.id = tp.pane_id
			WHERE tp.thread_id = t.id AND tp.pane_id = ? AND p.closed_at IS NULL
		)`)
		args = append(args, resolved)
	}
	if tabID = strings.TrimSpace(tabID); tabID != "" {
		where = append(where, `EXISTS (
			SELECT 1 FROM thread_panes tp
			JOIN panes p ON p.id = tp.pane_id
			WHERE tp.thread_id = t.id AND p.tab_id = ? AND p.closed_at IS NULL
		)`)
		args = append(args, tabID)
	}
	cols := prefixedThreadColumns("t")
	//nolint:gosec // predicates are fixed SQL clauses
	q := `SELECT ` + cols + ` FROM threads t WHERE ` + strings.Join(where, " AND ") + ` ORDER BY t.pinned DESC, t.updated_at DESC, t.id DESC`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("threadstore: list filtered threads: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []domain.Thread
	for rows.Next() {
		th, err := scanThread(rows)
		if err != nil {
			return nil, fmt.Errorf("threadstore: scan filtered thread: %w", err)
		}
		out = append(out, th)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	s.hydrateBoundPaneIDs(ctx, out)
	return out, nil
}

func prefixedThreadColumns(alias string) string {
	return fmt.Sprintf(`%s.id, %s.title, %s.mode, COALESCE(%s.model, ''), %s.model_class, %s.cwd, %s.state, %s.attention_state,
	%s.ephemeral, %s.max_steps, %s.budget_tokens, %s.tokens_used, %s.cost_micro_usd, %s.created_at, %s.updated_at,
	COALESCE(%s.workspace_id, ''), COALESCE(%s.worktree_id, ''), %s.queued, %s.full_auto, COALESCE(%s.agent, ''), %s.egress_visibility, %s.network_profile,
	COALESCE(%s.parent_thread_id, ''), %s.plan_json, %s.harness_profile, %s.execution_target, %s.agent_profile, %s.isolation, %s.pinned`,
		alias, alias, alias, alias, alias, alias, alias, alias,
		alias, alias, alias, alias, alias, alias, alias,
		alias, alias, alias, alias, alias, alias, alias,
		alias, alias, alias, alias, alias, alias, alias)
}

// DeleteThreadCascade safely deletes a thread and cleans up non-cascading FK references
// (`sessions.owner_thread_id`, `blocks.thread_id`, inactive `worktrees`) inside one transaction.
// Refuses with domain.ErrConflict if the thread is running/awaiting_approval or holds an active worktree (REQ-ORC-007).
func (s *Store) DeleteThreadCascade(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("threadstore: delete thread cascade: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var state string
	err = tx.QueryRowContext(ctx, `SELECT state FROM threads WHERE id = ?`, id).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: thread %s", domain.ErrNotFound, id)
	}
	if err != nil {
		return fmt.Errorf("threadstore: delete thread read state: %w", err)
	}
	if state == string(domain.StateRunning) || state == string(domain.StateAwaitingApproval) {
		return fmt.Errorf("%w: cannot delete thread %s while %s", domain.ErrConflict, id, state)
	}

	var activeWT int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM worktrees WHERE thread_id = ? AND state = 'active'`, id).Scan(&activeWT); err != nil {
		return fmt.Errorf("threadstore: check active worktrees: %w", err)
	}
	if activeWT > 0 {
		return fmt.Errorf("%w: thread %s still has an active worktree; merge or discard it first", domain.ErrConflict, id)
	}

	// Delete child rows in strict child -> parent order because `approvals.tool_call_id`
	// and `tool_calls.message_id` do not declare ON DELETE CASCADE (migration 0005).
	if _, err := tx.ExecContext(ctx, `DELETE FROM approvals WHERE thread_id = ?`, id); err != nil {
		return fmt.Errorf("threadstore: delete approvals: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM tool_calls WHERE thread_id = ?`, id); err != nil {
		return fmt.Errorf("threadstore: delete tool_calls: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM messages WHERE thread_id = ?`, id); err != nil {
		return fmt.Errorf("threadstore: delete messages: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM thread_panes WHERE thread_id = ?`, id); err != nil {
		return fmt.Errorf("threadstore: delete thread_panes: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM thread_artifacts WHERE thread_id = ?`, id); err != nil {
		return fmt.Errorf("threadstore: delete thread_artifacts: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE sessions SET owner_thread_id = NULL WHERE owner_thread_id = ?`, id); err != nil {
		return fmt.Errorf("threadstore: detach sessions: %w", err)
	}
	// Agent-origin blocks carry CHECK (origin = 'user' OR thread_id IS NOT NULL) (migration 0001),
	// so they belong to this thread and must be deleted (cascading to block_chunks and blocks_fts),
	// while any user-origin blocks referencing the thread are safely detached.
	if _, err := tx.ExecContext(ctx, `UPDATE tool_calls SET block_id = NULL WHERE block_id IN (SELECT id FROM blocks WHERE thread_id = ? AND origin = 'agent')`, id); err != nil {
		return fmt.Errorf("threadstore: detach tool_call blocks: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM blocks WHERE thread_id = ? AND origin = 'agent'`, id); err != nil {
		return fmt.Errorf("threadstore: delete agent blocks: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE blocks SET thread_id = NULL WHERE thread_id = ?`, id); err != nil {
		return fmt.Errorf("threadstore: detach blocks: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM worktrees WHERE thread_id = ? AND state != 'active'`, id); err != nil {
		return fmt.Errorf("threadstore: cleanup inactive worktrees: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM threads WHERE id = ?`, id); err != nil {
		return fmt.Errorf("threadstore: delete thread: %w", err)
	}
	return tx.Commit()
}

// SetTitleIfEmpty sets a thread's dynamic auto-title only if its title is still blank (REQ-ORC-007).
func (s *Store) SetTitleIfEmpty(ctx context.Context, threadID, title string, now int64) (bool, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return false, nil
	}
	res, err := s.db.ExecContext(ctx, `UPDATE threads SET title = ?, updated_at = ? WHERE id = ? AND TRIM(title) = ''`, title, now, threadID)
	if err != nil {
		return false, fmt.Errorf("threadstore: set auto title: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}
