// Package bgstore implements internal/background/ports.Store over SQLite WAL (migration 0016).
package bgstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/ecrespo/umbral/internal/background/domain"
	"github.com/ecrespo/umbral/internal/background/ports"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/store"
)

// Store persists background jobs in SQLite (`background_jobs`).
type Store struct {
	db *sql.DB
}

var _ ports.Store = (*Store)(nil)

// New constructs a SQLite background job store.
func New(db *store.Store) (*Store, error) {
	if db == nil {
		return nil, errors.New("bgstore: store is required")
	}
	return &Store{db: db.DB()}, nil
}

// Create inserts a new background job row.
func (s *Store) Create(ctx context.Context, j domain.Job) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO background_jobs(
			id, title, prompt, cwd, workspace_id, thread_id, worktree_id, mode, status,
			max_steps, budget_tokens, max_cost_micro_usd, timeout_s, error,
			created_at, started_at, ended_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		j.ID, j.Title, j.Prompt, j.CWD, nullable(j.WorkspaceID), nullable(j.ThreadID),
		nullable(j.WorktreeID), string(j.Mode), string(j.Status),
		j.MaxSteps, j.BudgetTokens, j.MaxCostMicroUSD, j.TimeoutS, j.Error,
		j.CreatedAt, j.StartedAt, j.EndedAt, j.UpdatedAt)
	if err != nil {
		return fmt.Errorf("bgstore: create job: %w", err)
	}
	return nil
}

// Get loads one background job by ID.
func (s *Store) Get(ctx context.Context, id string) (domain.Job, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, title, prompt, cwd, COALESCE(workspace_id, ''), COALESCE(thread_id, ''),
		       COALESCE(worktree_id, ''), mode, status, max_steps, budget_tokens,
		       max_cost_micro_usd, timeout_s, error, created_at, started_at, ended_at, updated_at
		FROM background_jobs WHERE id = ?`, id)
	j, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Job{}, fmt.Errorf("%w: %s", domain.ErrNotFound, id)
	}
	if err != nil {
		return domain.Job{}, fmt.Errorf("bgstore: get job: %w", err)
	}
	return j, nil
}

// List returns jobs filtered by status (all statuses when empty), oldest queued first or newest first.
func (s *Store) List(ctx context.Context, status domain.Status, limit int) ([]domain.Job, error) {
	if limit <= 0 {
		limit = 50
	}
	var rows *sql.Rows
	var err error
	if status != "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, title, prompt, cwd, COALESCE(workspace_id, ''), COALESCE(thread_id, ''),
			       COALESCE(worktree_id, ''), mode, status, max_steps, budget_tokens,
			       max_cost_micro_usd, timeout_s, error, created_at, started_at, ended_at, updated_at
			FROM background_jobs WHERE status = ? ORDER BY created_at ASC, id ASC LIMIT ?`,
			string(status), limit)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, title, prompt, cwd, COALESCE(workspace_id, ''), COALESCE(thread_id, ''),
			       COALESCE(worktree_id, ''), mode, status, max_steps, budget_tokens,
			       max_cost_micro_usd, timeout_s, error, created_at, started_at, ended_at, updated_at
			FROM background_jobs ORDER BY created_at DESC, id DESC LIMIT ?`, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("bgstore: list jobs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []domain.Job{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, fmt.Errorf("bgstore: scan job: %w", err)
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// Update persists updated job state, links, timestamps, and error text.
func (s *Store) Update(ctx context.Context, j domain.Job) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE background_jobs
		SET thread_id = ?, worktree_id = ?, status = ?, error = ?,
		    started_at = ?, ended_at = ?, updated_at = ?
		WHERE id = ?`,
		nullable(j.ThreadID), nullable(j.WorktreeID), string(j.Status), j.Error,
		j.StartedAt, j.EndedAt, j.UpdatedAt, j.ID)
	if err != nil {
		return fmt.Errorf("bgstore: update job: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("%w: %s", domain.ErrNotFound, j.ID)
	}
	return nil
}

// RecoverInterrupted moves any jobs left `running` across a daemon restart to `paused`
// so nothing silently re-executes unapproved mutations (REQ-BKG-002).
func (s *Store) RecoverInterrupted(ctx context.Context, now int64) (int, error) {
	res, err := s.db.ExecContext(ctx, `
		UPDATE background_jobs
		SET status = 'paused', error = 'interrupted by daemon restart', updated_at = ?
		WHERE status = 'running'`, now)
	if err != nil {
		return 0, fmt.Errorf("bgstore: recover interrupted: %w", err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanJob(row scanner) (domain.Job, error) {
	var j domain.Job
	var mode, status string
	var startedAt, endedAt sql.NullInt64
	if err := row.Scan(
		&j.ID, &j.Title, &j.Prompt, &j.CWD, &j.WorkspaceID, &j.ThreadID,
		&j.WorktreeID, &mode, &status, &j.MaxSteps, &j.BudgetTokens,
		&j.MaxCostMicroUSD, &j.TimeoutS, &j.Error, &j.CreatedAt, &startedAt, &endedAt, &j.UpdatedAt,
	); err != nil {
		return domain.Job{}, err
	}
	j.Mode = secdomain.Mode(mode)
	j.Status = domain.Status(status)
	if startedAt.Valid {
		v := startedAt.Int64
		j.StartedAt = &v
	}
	if endedAt.Valid {
		v := endedAt.Int64
		j.EndedAt = &v
	}
	return j, nil
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}
