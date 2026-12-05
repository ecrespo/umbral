// Package triggerstore implements internal/triggers/ports.Store over SQLite WAL (migration 0015).
package triggerstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/store"
	"github.com/ecrespo/umbral/internal/triggers/domain"
	"github.com/ecrespo/umbral/internal/triggers/ports"
)

// Store persists Loop 3 triggers and trigger_runs in SQLite.
type Store struct {
	db *sql.DB
}

var _ ports.Store = (*Store)(nil)

// New constructs a SQLite trigger store over db.
func New(db *store.Store) (*Store, error) {
	if db == nil {
		return nil, errors.New("triggerstore: store is required")
	}
	return &Store{db: db.DB()}, nil
}

// CreateTrigger inserts a new trigger row.
func (s *Store) CreateTrigger(ctx context.Context, t domain.Trigger) error {
	filterJSON, err := domain.MarshalFilter(t.Filter)
	if err != nil {
		return fmt.Errorf("triggerstore: marshal filter: %w", err)
	}
	enabled := 0
	if t.Enabled {
		enabled = 1
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO triggers(id, name, kind, filter_json, prompt_template, workspace_id, mode,
		                     max_cost_micro_usd, rate_limit_per_hr, enabled, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.Name, string(t.Kind), filterJSON, t.PromptTemplate, nullable(t.WorkspaceID),
		string(t.Mode), t.MaxCostMicroUSD, t.RateLimitPerHr, enabled, t.CreatedAt)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return fmt.Errorf("%w: trigger %q already exists", domain.ErrConflict, t.Name)
		}
		return fmt.Errorf("triggerstore: insert trigger: %w", err)
	}
	return nil
}

// GetTrigger finds one trigger by ID or unique name.
func (s *Store) GetTrigger(ctx context.Context, idOrName string) (domain.Trigger, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, name, kind, filter_json, prompt_template, COALESCE(workspace_id, ''),
		       mode, max_cost_micro_usd, rate_limit_per_hr, enabled, created_at
		FROM triggers WHERE id = ? OR name = ?`, idOrName, idOrName)
	t, err := scanTrigger(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Trigger{}, fmt.Errorf("%w: %s", domain.ErrNotFound, idOrName)
	}
	if err != nil {
		return domain.Trigger{}, fmt.Errorf("triggerstore: get trigger: %w", err)
	}
	return t, nil
}

// ListTriggers returns all configured triggers ordered by creation time.
func (s *Store) ListTriggers(ctx context.Context) ([]domain.Trigger, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, kind, filter_json, prompt_template, COALESCE(workspace_id, ''),
		       mode, max_cost_micro_usd, rate_limit_per_hr, enabled, created_at
		FROM triggers ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("triggerstore: list triggers: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []domain.Trigger{}
	for rows.Next() {
		t, err := scanTrigger(rows)
		if err != nil {
			return nil, fmt.Errorf("triggerstore: scan trigger: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// SetEnabled enables or disables a trigger by ID or name.
func (s *Store) SetEnabled(ctx context.Context, idOrName string, enabled bool) (domain.Trigger, error) {
	val := 0
	if enabled {
		val = 1
	}
	res, err := s.db.ExecContext(ctx, `UPDATE triggers SET enabled = ? WHERE id = ? OR name = ?`, val, idOrName, idOrName)
	if err != nil {
		return domain.Trigger{}, fmt.Errorf("triggerstore: set enabled: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.Trigger{}, fmt.Errorf("%w: %s", domain.ErrNotFound, idOrName)
	}
	return s.GetTrigger(ctx, idOrName)
}

// DeleteTrigger deletes a trigger (and its cascaded trigger_runs) by ID or name.
func (s *Store) DeleteTrigger(ctx context.Context, idOrName string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM triggers WHERE id = ? OR name = ?`, idOrName, idOrName)
	if err != nil {
		return fmt.Errorf("triggerstore: delete trigger: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("%w: %s", domain.ErrNotFound, idOrName)
	}
	return nil
}

// RecordRun inserts one trigger evaluation audit record in `trigger_runs`.
func (s *Store) RecordRun(ctx context.Context, run domain.TriggerRun) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO trigger_runs(id, trigger_id, thread_id, status, reason, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		run.ID, run.TriggerID, nullable(run.ThreadID), string(run.Status), run.Reason, run.CreatedAt)
	if err != nil {
		return fmt.Errorf("triggerstore: record run: %w", err)
	}
	return nil
}

// ListRuns lists recent trigger_runs ordered newest first.
func (s *Store) ListRuns(ctx context.Context, triggerID string, limit int) ([]domain.TriggerRun, error) {
	if limit <= 0 {
		limit = 50
	}
	var rows *sql.Rows
	var err error
	if triggerID != "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, trigger_id, COALESCE(thread_id, ''), status, reason, created_at
			FROM trigger_runs WHERE trigger_id = ? ORDER BY created_at DESC, id DESC LIMIT ?`,
			triggerID, limit)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, trigger_id, COALESCE(thread_id, ''), status, reason, created_at
			FROM trigger_runs ORDER BY created_at DESC, id DESC LIMIT ?`, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("triggerstore: list runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []domain.TriggerRun{}
	for rows.Next() {
		var r domain.TriggerRun
		var status string
		if err := rows.Scan(&r.ID, &r.TriggerID, &r.ThreadID, &status, &r.Reason, &r.CreatedAt); err != nil {
			return nil, fmt.Errorf("triggerstore: scan run: %w", err)
		}
		r.Status = domain.RunStatus(status)
		out = append(out, r)
	}
	return out, rows.Err()
}

// CountLaunchedSince counts `launched` runs for triggerID with created_at >= sinceMs.
func (s *Store) CountLaunchedSince(ctx context.Context, triggerID string, sinceMs int64) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM trigger_runs
		WHERE trigger_id = ? AND status = 'launched' AND created_at >= ?`,
		triggerID, sinceMs).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("triggerstore: count launched: %w", err)
	}
	return count, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanTrigger(row scanner) (domain.Trigger, error) {
	var t domain.Trigger
	var kind, filterJSON, mode string
	var enabled int
	if err := row.Scan(
		&t.ID, &t.Name, &kind, &filterJSON, &t.PromptTemplate, &t.WorkspaceID,
		&mode, &t.MaxCostMicroUSD, &t.RateLimitPerHr, &enabled, &t.CreatedAt,
	); err != nil {
		return domain.Trigger{}, err
	}
	t.Kind = domain.Kind(kind)
	t.Mode = secdomain.Mode(mode)
	t.Enabled = enabled == 1
	if err := json.Unmarshal([]byte(filterJSON), &t.Filter); err != nil {
		return domain.Trigger{}, fmt.Errorf("unmarshal filter: %w", err)
	}
	return t, nil
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}
