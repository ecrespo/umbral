// Package sqlstore persists declarative agent profiles in SQLite (`agent_profiles`,
// migration `0020_agents_and_hooks.sql`, DD-038, REQ-AGP-003).
package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/ecrespo/umbral/internal/agentdefs/domain"
	"github.com/ecrespo/umbral/internal/agentdefs/ports"
)

// Store implements ports.Store over a SQLite *sql.DB.
type Store struct {
	db *sql.DB
}

var _ ports.Store = (*Store)(nil)

// New creates a SQLite agent profile store.
func New(db *sql.DB) *Store { return &Store{db: db} }

// Upsert inserts or updates one agent profile row.
func (s *Store) Upsert(ctx context.Context, p domain.Profile) error {
	fbJSON, err := marshalStrings(p.FallbackModels)
	if err != nil {
		return err
	}
	toolsJSON, err := marshalStrings(p.Tools)
	if err != nil {
		return err
	}
	disallowedJSON, err := marshalStrings(p.DisallowedTools)
	if err != nil {
		return err
	}
	skillsJSON, err := marshalStrings(p.Skills)
	if err != nil {
		return err
	}
	mcpJSON, err := marshalStrings(p.MCPServers)
	if err != nil {
		return err
	}
	hooksJSON, err := marshalHooks(p.Hooks)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO agent_profiles (
			id, name, scope, workspace_id, repo_root, file_path,
			mode, runtime, acp_agent, description,
			model, model_class, fallback_json, local_only, reasoning_effort,
			permission_mode, isolation,
			tools_json, disallowed_json, skills_json, mcp_servers_json, hooks_json,
			max_steps, budget_tokens, system_prompt, sha256, enabled, created_at, updated_at
		) VALUES (
			?, ?, ?, ?, ?, ?,
			?, ?, ?, ?,
			?, ?, ?, ?, ?,
			?, ?,
			?, ?, ?, ?, ?,
			?, ?, ?, ?, ?, ?, ?
		)
		ON CONFLICT(scope, repo_root, name) DO UPDATE SET
			workspace_id     = excluded.workspace_id,
			file_path        = excluded.file_path,
			mode             = excluded.mode,
			runtime          = excluded.runtime,
			acp_agent        = excluded.acp_agent,
			description      = excluded.description,
			model            = excluded.model,
			model_class      = excluded.model_class,
			fallback_json    = excluded.fallback_json,
			local_only       = excluded.local_only,
			reasoning_effort = excluded.reasoning_effort,
			permission_mode  = excluded.permission_mode,
			isolation        = excluded.isolation,
			tools_json       = excluded.tools_json,
			disallowed_json  = excluded.disallowed_json,
			skills_json      = excluded.skills_json,
			mcp_servers_json = excluded.mcp_servers_json,
			hooks_json       = excluded.hooks_json,
			max_steps        = excluded.max_steps,
			budget_tokens    = excluded.budget_tokens,
			system_prompt    = excluded.system_prompt,
			sha256           = excluded.sha256,
			enabled          = excluded.enabled,
			updated_at       = excluded.updated_at`,
		p.ID, p.Name, string(p.Scope), p.WorkspaceID, p.RepoRoot, p.FilePath,
		string(p.Mode), string(p.Runtime), p.ACPAgent, p.Description,
		p.Model, p.ModelClass, fbJSON, boolInt(p.LocalOnly), p.ReasoningEffort,
		p.PermissionMode, string(p.Isolation),
		toolsJSON, disallowedJSON, skillsJSON, mcpJSON, hooksJSON,
		p.MaxSteps, p.BudgetTokens, p.SystemPrompt, p.SHA256, boolInt(p.Enabled), p.CreatedAt, p.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("agentdefs sqlstore upsert: %w", err)
	}
	return nil
}

// GetByID fetches one profile by its `agp_` ULID.
func (s *Store) GetByID(ctx context.Context, id string) (domain.Profile, error) {
	row := s.db.QueryRowContext(ctx, selectCols+` WHERE id = ?`, id)
	return scanProfile(row)
}

// GetByKey fetches one profile by (scope, repo_root, name).
func (s *Store) GetByKey(ctx context.Context, scope domain.Scope, repoRoot, name string) (domain.Profile, error) {
	row := s.db.QueryRowContext(ctx, selectCols+` WHERE scope = ? AND repo_root = ? AND name = ?`, string(scope), repoRoot, name)
	return scanProfile(row)
}

// List returns all persisted profiles ordered by name.
func (s *Store) List(ctx context.Context) ([]domain.Profile, error) {
	rows, err := s.db.QueryContext(ctx, selectCols+` ORDER BY name ASC, scope ASC`)
	if err != nil {
		return nil, fmt.Errorf("agentdefs sqlstore list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []domain.Profile
	for rows.Next() {
		p, err := scanProfile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("agentdefs sqlstore rows: %w", err)
	}
	return out, nil
}

// SetEnabled toggles a profile's enabled flag.
func (s *Store) SetEnabled(ctx context.Context, id string, enabled bool, now int64) (domain.Profile, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE agent_profiles SET enabled = ?, updated_at = ? WHERE id = ?`, boolInt(enabled), now, id)
	if err != nil {
		return domain.Profile{}, fmt.Errorf("agentdefs sqlstore set_enabled: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.Profile{}, fmt.Errorf("%w: %s", domain.ErrNotFound, id)
	}
	return s.GetByID(ctx, id)
}

// Delete removes a profile row by ID.
func (s *Store) Delete(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM agent_profiles WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("agentdefs sqlstore delete: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: %s", domain.ErrNotFound, id)
	}
	return nil
}

const selectCols = `
	SELECT id, name, scope, workspace_id, repo_root, file_path,
		mode, runtime, acp_agent, description,
		model, model_class, fallback_json, local_only, reasoning_effort,
		permission_mode, isolation,
		tools_json, disallowed_json, skills_json, mcp_servers_json, hooks_json,
		max_steps, budget_tokens, system_prompt, sha256, enabled, created_at, updated_at
	FROM agent_profiles`

type scanner interface {
	Scan(dest ...any) error
}

func scanProfile(row scanner) (domain.Profile, error) {
	var (
		p                                                domain.Profile
		scope, mode, rt, iso                             string
		fbJSON, toolsJSON, disJSON, skJSON, mJSON, hJSON string
		localOnly, enabled                               int
	)
	err := row.Scan(
		&p.ID, &p.Name, &scope, &p.WorkspaceID, &p.RepoRoot, &p.FilePath,
		&mode, &rt, &p.ACPAgent, &p.Description,
		&p.Model, &p.ModelClass, &fbJSON, &localOnly, &p.ReasoningEffort,
		&p.PermissionMode, &iso,
		&toolsJSON, &disJSON, &skJSON, &mJSON, &hJSON,
		&p.MaxSteps, &p.BudgetTokens, &p.SystemPrompt, &p.SHA256, &enabled, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Profile{}, domain.ErrNotFound
		}
		return domain.Profile{}, fmt.Errorf("agentdefs sqlstore scan: %w", err)
	}
	p.Scope = domain.Scope(scope)
	p.Mode = domain.Mode(mode)
	p.Runtime = domain.RuntimeKind(rt)
	p.Isolation = domain.Isolation(iso)
	p.LocalOnly = localOnly != 0
	p.Enabled = enabled != 0
	_ = json.Unmarshal([]byte(fbJSON), &p.FallbackModels)
	_ = json.Unmarshal([]byte(toolsJSON), &p.Tools)
	_ = json.Unmarshal([]byte(disJSON), &p.DisallowedTools)
	_ = json.Unmarshal([]byte(skJSON), &p.Skills)
	_ = json.Unmarshal([]byte(mJSON), &p.MCPServers)
	_ = json.Unmarshal([]byte(hJSON), &p.Hooks)
	return p, nil
}

func marshalStrings(in []string) (string, error) {
	if in == nil {
		return "[]", nil
	}
	raw, err := json.Marshal(in)
	return string(raw), err
}

func marshalHooks(in []domain.HookRef) (string, error) {
	if in == nil {
		return "[]", nil
	}
	raw, err := json.Marshal(in)
	return string(raw), err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
