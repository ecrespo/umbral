// Package sqlstore persists declarative hooks and SHA-256 trust pins in SQLite
// (`hooks` and `hook_trust` tables, migration 0020_agents_and_hooks.sql, DD-039).
package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/ecrespo/umbral/internal/hooks/domain"
	"github.com/ecrespo/umbral/internal/hooks/ports"
)

// Store implements ports.Store over Umbral's SQLite database.
type Store struct {
	db *sql.DB
}

var _ ports.Store = (*Store)(nil)

// New returns a SQLite-backed hook and trust store.
func New(db *sql.DB) *Store { return &Store{db: db} }

const hookColumns = `id, name, scope, repo_root, agent_name, file_path, event, matcher,
	handler_type, command, prompt_template, model, model_class, local_only, wasm_plugin,
	timeout_ms, fail_mode, sha256, enabled, created_at, updated_at`

type scanner interface{ Scan(dest ...any) error }

func scanHook(row scanner) (domain.Hook, error) {
	var h domain.Hook
	var scope, ev, ht, fm string
	err := row.Scan(
		&h.ID, &h.Name, &scope, &h.RepoRoot, &h.AgentName, &h.FilePath, &ev, &h.Matcher,
		&ht, &h.Command, &h.PromptTemplate, &h.Model, &h.ModelClass, &h.LocalOnly, &h.WasmPlugin,
		&h.TimeoutMs, &fm, &h.SHA256, &h.Enabled, &h.CreatedAt, &h.UpdatedAt,
	)
	if err != nil {
		return domain.Hook{}, err
	}
	h.Scope = domain.Scope(scope)
	h.Event = domain.Event(ev)
	h.HandlerType = domain.HandlerType(ht)
	h.FailMode = domain.FailMode(fm)
	return h, nil
}

// Upsert inserts or updates a hook by its unique (scope, repo_root, agent_name, name) key.
func (s *Store) Upsert(ctx context.Context, h domain.Hook) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO hooks (
			id, name, scope, repo_root, agent_name, file_path, event, matcher,
			handler_type, command, prompt_template, model, model_class, local_only, wasm_plugin,
			timeout_ms, fail_mode, sha256, enabled, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(scope, repo_root, agent_name, name) DO UPDATE SET
			file_path = excluded.file_path,
			event = excluded.event,
			matcher = excluded.matcher,
			handler_type = excluded.handler_type,
			command = excluded.command,
			prompt_template = excluded.prompt_template,
			model = excluded.model,
			model_class = excluded.model_class,
			local_only = excluded.local_only,
			wasm_plugin = excluded.wasm_plugin,
			timeout_ms = excluded.timeout_ms,
			fail_mode = excluded.fail_mode,
			sha256 = excluded.sha256,
			enabled = excluded.enabled,
			updated_at = excluded.updated_at`,
		h.ID, h.Name, string(h.Scope), h.RepoRoot, h.AgentName, h.FilePath, string(h.Event), h.Matcher,
		string(h.HandlerType), h.Command, h.PromptTemplate, h.Model, h.ModelClass, h.LocalOnly, h.WasmPlugin,
		h.TimeoutMs, string(h.FailMode), h.SHA256, h.Enabled, h.CreatedAt, h.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("hooks sqlstore: upsert: %w", err)
	}
	return nil
}

// GetByID fetches a hook by ID.
func (s *Store) GetByID(ctx context.Context, id string) (domain.Hook, error) {
	h, err := scanHook(s.db.QueryRowContext(ctx, `SELECT `+hookColumns+` FROM hooks WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Hook{}, fmt.Errorf("%w: %s", domain.ErrNotFound, id)
	}
	if err != nil {
		return domain.Hook{}, fmt.Errorf("hooks sqlstore: get by id: %w", err)
	}
	return h, nil
}

// GetByKey fetches a hook by its unique (scope, repo_root, agent_name, name) key.
func (s *Store) GetByKey(ctx context.Context, scope domain.Scope, repoRoot, agentName, name string) (domain.Hook, error) {
	h, err := scanHook(s.db.QueryRowContext(ctx, `
		SELECT `+hookColumns+` FROM hooks
		WHERE scope = ? AND repo_root = ? AND agent_name = ? AND name = ?`,
		string(scope), repoRoot, agentName, name,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Hook{}, fmt.Errorf("%w: %s/%s", domain.ErrNotFound, scope, name)
	}
	if err != nil {
		return domain.Hook{}, fmt.Errorf("hooks sqlstore: get by key: %w", err)
	}
	return h, nil
}

// List returns all persisted hooks ordered by scope, event, name.
func (s *Store) List(ctx context.Context) ([]domain.Hook, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+hookColumns+` FROM hooks ORDER BY scope ASC, event ASC, name ASC`)
	if err != nil {
		return nil, fmt.Errorf("hooks sqlstore: list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []domain.Hook
	for rows.Next() {
		h, err := scanHook(rows)
		if err != nil {
			return nil, fmt.Errorf("hooks sqlstore: scan: %w", err)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// SetEnabled toggles a hook's enabled flag.
func (s *Store) SetEnabled(ctx context.Context, id string, enabled bool, now int64) (domain.Hook, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE hooks SET enabled = ?, updated_at = ? WHERE id = ?`, enabled, now, id)
	if err != nil {
		return domain.Hook{}, fmt.Errorf("hooks sqlstore: set enabled: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.Hook{}, fmt.Errorf("%w: %s", domain.ErrNotFound, id)
	}
	return s.GetByID(ctx, id)
}

// Delete removes a hook (and cascades its hook_trust row).
func (s *Store) Delete(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM hooks WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("hooks sqlstore: delete: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: %s", domain.ErrNotFound, id)
	}
	return nil
}

// GetTrust reads the pinned SHA-256 trust record for hookID.
func (s *Store) GetTrust(ctx context.Context, hookID string) (ports.TrustRecord, bool, error) {
	var rec ports.TrustRecord
	err := s.db.QueryRowContext(ctx, `SELECT hook_id, trusted_sha256, trusted_at FROM hook_trust WHERE hook_id = ?`, hookID).
		Scan(&rec.HookID, &rec.TrustedSHA256, &rec.TrustedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ports.TrustRecord{}, false, nil
	}
	if err != nil {
		return ports.TrustRecord{}, false, fmt.Errorf("hooks sqlstore: get trust: %w", err)
	}
	return rec, true, nil
}

// SetTrust inserts or updates a SHA-256 trust pin for hookID.
func (s *Store) SetTrust(ctx context.Context, rec ports.TrustRecord) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO hook_trust (hook_id, trusted_sha256, trusted_at)
		VALUES (?, ?, ?)
		ON CONFLICT(hook_id) DO UPDATE SET
			trusted_sha256 = excluded.trusted_sha256,
			trusted_at = excluded.trusted_at`,
		rec.HookID, rec.TrustedSHA256, rec.TrustedAt,
	)
	if err != nil {
		return fmt.Errorf("hooks sqlstore: set trust: %w", err)
	}
	return nil
}

// DeleteTrust removes a hook's trust pin.
func (s *Store) DeleteTrust(ctx context.Context, hookID string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM hook_trust WHERE hook_id = ?`, hookID); err != nil {
		return fmt.Errorf("hooks sqlstore: delete trust: %w", err)
	}
	return nil
}
