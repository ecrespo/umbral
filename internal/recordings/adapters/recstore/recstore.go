// Package recstore implements ports.Store over Umbral's SQLite WAL database
// (`recordings` table, migration 0018, DD-031).
package recstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/ecrespo/umbral/internal/recordings/domain"
	"github.com/ecrespo/umbral/internal/recordings/ports"
	"github.com/ecrespo/umbral/internal/store"
)

const cols = `id, kind, session_id, thread_id, workspace_id, title, state, cast_path, agent_path, cols, rows, capture_input, started_at, ended_at, duration_ms, bytes_written, event_count, redaction_count`

// Store persists recordings in SQLite.
type Store struct {
	db *store.Store
}

var _ ports.Store = (*Store)(nil)

// New returns a Store backed by db.
func New(db *store.Store) (*Store, error) {
	if db == nil {
		return nil, errors.New("recstore: database is required")
	}
	return &Store{db: db}, nil
}

// Insert writes a new recording row.
func (s *Store) Insert(ctx context.Context, r domain.Recording) error {
	_, err := s.db.DB().ExecContext(ctx,
		`INSERT INTO recordings (`+cols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, string(r.Kind), r.SessionID, r.ThreadID, r.WorkspaceID, r.Title,
		string(r.State), r.CastPath, r.AgentPath, r.Cols, r.Rows, boolToInt(r.CaptureInput),
		r.StartedAt, nullableInt64(r.EndedAt), r.DurationMS, r.BytesWritten, r.EventCount, r.RedactionCount,
	)
	if err != nil {
		return fmt.Errorf("recstore: insert %s: %w", r.ID, err)
	}
	return nil
}

// Get reads one recording by ID.
func (s *Store) Get(ctx context.Context, id string) (domain.Recording, error) {
	rec, err := scanRow(s.db.DB().QueryRowContext(ctx, `SELECT `+cols+` FROM recordings WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Recording{}, fmt.Errorf("%w: %s", domain.ErrNotFound, id)
	}
	return rec, err
}

// List returns recordings ordered newest first.
func (s *Store) List(ctx context.Context, f domain.ListFilter) ([]domain.Recording, error) {
	var where []string
	var args []any
	if f.State != "" {
		where = append(where, "state = ?")
		args = append(args, string(f.State))
	}
	if f.SessionID != "" {
		where = append(where, "session_id = ?")
		args = append(args, f.SessionID)
	}
	if f.ThreadID != "" {
		where = append(where, "thread_id = ?")
		args = append(args, f.ThreadID)
	}
	q := `SELECT ` + cols + ` FROM recordings`
	if len(where) > 0 {
		q += ` WHERE ` + strings.Join(where, " AND ")
	}
	q += ` ORDER BY started_at DESC, id DESC`
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q += ` LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.DB().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("recstore: list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.Recording, 0)
	for rows.Next() {
		rec, scanErr := scanRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("recstore: list rows: %w", err)
	}
	return out, nil
}

// Update saves mutable recording counters and lifecycle state.
func (s *Store) Update(ctx context.Context, r domain.Recording) error {
	res, err := s.db.DB().ExecContext(ctx,
		`UPDATE recordings
		 SET state = ?, cols = ?, rows = ?, ended_at = ?, duration_ms = ?, bytes_written = ?, event_count = ?, redaction_count = ?
		 WHERE id = ?`,
		string(r.State), r.Cols, r.Rows, nullableInt64(r.EndedAt), r.DurationMS,
		r.BytesWritten, r.EventCount, r.RedactionCount, r.ID,
	)
	if err != nil {
		return fmt.Errorf("recstore: update %s: %w", r.ID, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("%w: %s", domain.ErrNotFound, r.ID)
	}
	return nil
}

// Delete removes a recording row by ID.
func (s *Store) Delete(ctx context.Context, id string) error {
	res, err := s.db.DB().ExecContext(ctx, `DELETE FROM recordings WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("recstore: delete %s: %w", id, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("%w: %s", domain.ErrNotFound, id)
	}
	return nil
}

// FinalizeOrphans cleanly stops any recording left active/paused by a crashed daemon (REQ-REC-005).
func (s *Store) FinalizeOrphans(ctx context.Context, nowMs int64) (int, error) {
	res, err := s.db.DB().ExecContext(ctx,
		`UPDATE recordings
		 SET state = 'stopped',
		     ended_at = ?,
		     duration_ms = CASE WHEN ? > started_at THEN ? - started_at ELSE duration_ms END
		 WHERE state IN ('recording', 'paused')`,
		nowMs, nowMs, nowMs,
	)
	if err != nil {
		return 0, fmt.Errorf("recstore: finalize orphans: %w", err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

type scanner interface{ Scan(dest ...any) error }

func scanRow(s scanner) (domain.Recording, error) {
	var r domain.Recording
	var kind, state string
	var captureInput int
	var endedAt sql.NullInt64
	if err := s.Scan(
		&r.ID, &kind, &r.SessionID, &r.ThreadID, &r.WorkspaceID, &r.Title,
		&state, &r.CastPath, &r.AgentPath, &r.Cols, &r.Rows, &captureInput,
		&r.StartedAt, &endedAt, &r.DurationMS, &r.BytesWritten, &r.EventCount, &r.RedactionCount,
	); err != nil {
		return domain.Recording{}, err
	}
	r.Kind = domain.Kind(kind)
	r.State = domain.State(state)
	r.CaptureInput = captureInput != 0
	if endedAt.Valid {
		v := endedAt.Int64
		r.EndedAt = &v
	}
	return r, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nullableInt64(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}
