package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// WorkspaceContextKind identifies a persistent workspace context item (REQ-WS-009).
const (
	WorkspaceContextKindFolder = "folder"
	WorkspaceContextKindFile   = "file"
	WorkspaceContextKindImage  = "image"
)

// Sentinel errors for workspace_context operations.
var (
	ErrWorkspaceContextInvalidKind = errors.New("store: workspace context kind must be folder, file, or image")
	ErrWorkspaceContextDuplicate   = errors.New("store: workspace context item already attached")
	ErrWorkspaceContextNotFound    = errors.New("store: workspace context item not found")
	ErrWorkspaceContextNotFolder   = errors.New("store: write approval only applies to folder context items")
)

// WorkspaceContextItem is one persistent folder, file, or image attached to a workspace
// (migration 0017, REQ-WS-009).
type WorkspaceContextItem struct {
	ID            string
	WorkspaceID   string
	Kind          string
	Path          string
	Label         string
	MimeType      string
	Bytes         int64
	WriteApproved bool
	CreatedAt     int64
}

func validWorkspaceContextKind(kind string) bool {
	switch kind {
	case WorkspaceContextKindFolder, WorkspaceContextKindFile, WorkspaceContextKindImage:
		return true
	default:
		return false
	}
}

// AddWorkspaceContext persists a new workspace context item. Folders default to
// WriteApproved=false unless explicitly authorized by the caller.
func (s *Store) AddWorkspaceContext(ctx context.Context, item WorkspaceContextItem) (WorkspaceContextItem, error) {
	if !validWorkspaceContextKind(item.Kind) {
		return WorkspaceContextItem{}, fmt.Errorf("%w: %q", ErrWorkspaceContextInvalidKind, item.Kind)
	}
	if item.WorkspaceID == "" || item.Path == "" {
		return WorkspaceContextItem{}, fmt.Errorf("store: workspace_id and path are required")
	}
	if item.Kind != WorkspaceContextKindFolder {
		item.WriteApproved = false
	}
	if item.ID == "" {
		item.ID = NewID(PrefixWorkspaceContext)
	}
	if item.CreatedAt == 0 {
		item.CreatedAt = nowMillis(time.Now())
	}
	if item.Bytes < 0 {
		item.Bytes = 0
	}
	writeInt := 0
	if item.WriteApproved {
		writeInt = 1
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO workspace_context(
			id, workspace_id, kind, path, label, mime_type, bytes, write_approved, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.ID, item.WorkspaceID, item.Kind, item.Path, item.Label,
		item.MimeType, item.Bytes, writeInt, item.CreatedAt,
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return WorkspaceContextItem{}, fmt.Errorf("%w: %s %s", ErrWorkspaceContextDuplicate, item.Kind, item.Path)
		}
		return WorkspaceContextItem{}, fmt.Errorf("store: insert workspace_context: %w", err)
	}
	return item, nil
}

// ListWorkspaceContext returns all persistent context items for workspaceID in
// chronological insertion order (created_at ASC, rowid ASC).
func (s *Store) ListWorkspaceContext(ctx context.Context, workspaceID string) ([]WorkspaceContextItem, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, workspace_id, kind, path, label, mime_type, bytes, write_approved, created_at
		FROM workspace_context
		WHERE workspace_id = ?
		ORDER BY created_at ASC, rowid ASC`,
		workspaceID,
	)
	if err != nil {
		return nil, fmt.Errorf("store: list workspace_context: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := []WorkspaceContextItem{}
	for rows.Next() {
		var it WorkspaceContextItem
		var writeInt int
		if err := rows.Scan(
			&it.ID, &it.WorkspaceID, &it.Kind, &it.Path, &it.Label,
			&it.MimeType, &it.Bytes, &writeInt, &it.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("store: scan workspace_context: %w", err)
		}
		it.WriteApproved = writeInt != 0
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate workspace_context: %w", err)
	}
	return items, nil
}

// ListApprovedWorkspaceFolders returns the canonical paths of all folders attached to
// workspaceID that have been explicitly approved for write access (write_approved = 1).
func (s *Store) ListApprovedWorkspaceFolders(ctx context.Context, workspaceID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT path
		FROM workspace_context
		WHERE workspace_id = ? AND kind = 'folder' AND write_approved = 1
		ORDER BY created_at ASC, rowid ASC`,
		workspaceID,
	)
	if err != nil {
		return nil, fmt.Errorf("store: list approved workspace folders: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var paths []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, fmt.Errorf("store: scan approved workspace folder: %w", err)
		}
		paths = append(paths, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate approved workspace folders: %w", err)
	}
	return paths, nil
}

// SetWorkspaceContextWriteApproved updates the explicit 1-by-1 write_approved flag for a
// folder item attached to workspaceID. Non-folder items are rejected.
func (s *Store) SetWorkspaceContextWriteApproved(ctx context.Context, workspaceID, id string, approved bool) (WorkspaceContextItem, error) {
	var it WorkspaceContextItem
	var writeInt int
	err := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, kind, path, label, mime_type, bytes, write_approved, created_at
		FROM workspace_context
		WHERE workspace_id = ? AND id = ?`,
		workspaceID, id,
	).Scan(
		&it.ID, &it.WorkspaceID, &it.Kind, &it.Path, &it.Label,
		&it.MimeType, &it.Bytes, &writeInt, &it.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkspaceContextItem{}, fmt.Errorf("%w: %s", ErrWorkspaceContextNotFound, id)
	}
	if err != nil {
		return WorkspaceContextItem{}, fmt.Errorf("store: get workspace_context %s: %w", id, err)
	}
	if it.Kind != WorkspaceContextKindFolder {
		return WorkspaceContextItem{}, fmt.Errorf("%w: %s is %s", ErrWorkspaceContextNotFolder, id, it.Kind)
	}

	nextInt := 0
	if approved {
		nextInt = 1
	}
	if _, err := s.db.ExecContext(ctx, `
		UPDATE workspace_context
		SET write_approved = ?
		WHERE workspace_id = ? AND id = ?`,
		nextInt, workspaceID, id,
	); err != nil {
		return WorkspaceContextItem{}, fmt.Errorf("store: update workspace_context %s: %w", id, err)
	}
	it.WriteApproved = approved
	return it, nil
}

// RemoveWorkspaceContext deletes a single context item from workspaceID and reports
// whether a row was removed.
func (s *Store) RemoveWorkspaceContext(ctx context.Context, workspaceID, id string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `
		DELETE FROM workspace_context
		WHERE workspace_id = ? AND id = ?`,
		workspaceID, id,
	)
	if err != nil {
		return false, fmt.Errorf("store: remove workspace_context %s: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: remove workspace_context rows affected: %w", err)
	}
	return n > 0, nil
}

// ClearWorkspaceContext deletes all context items of workspaceID, or only those matching
// kind when kind is non-empty, returning the number of removed rows.
func (s *Store) ClearWorkspaceContext(ctx context.Context, workspaceID, kind string) (int, error) {
	var (
		res sql.Result
		err error
	)
	if kind == "" {
		res, err = s.db.ExecContext(ctx, `DELETE FROM workspace_context WHERE workspace_id = ?`, workspaceID)
	} else {
		if !validWorkspaceContextKind(kind) {
			return 0, fmt.Errorf("%w: %q", ErrWorkspaceContextInvalidKind, kind)
		}
		res, err = s.db.ExecContext(ctx, `DELETE FROM workspace_context WHERE workspace_id = ? AND kind = ?`, workspaceID, kind)
	}
	if err != nil {
		return 0, fmt.Errorf("store: clear workspace_context: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("store: clear workspace_context rows affected: %w", err)
	}
	return int(n), nil
}
