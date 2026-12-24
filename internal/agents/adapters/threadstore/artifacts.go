package threadstore

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/ecrespo/umbral/internal/agents/domain"
)

// InsertArtifact persists a published deliverable row in `thread_artifacts` (migration 0023,
// DD-043, REQ-AGT-020).
func (s *Store) InsertArtifact(ctx context.Context, a domain.Artifact) error {
	var msgID sql.NullString
	if a.MessageID != "" {
		msgID = sql.NullString{String: a.MessageID, Valid: true}
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO thread_artifacts
			(id, thread_id, message_id, title, kind, mime_type, filename, storage_path, source_path, bytes, sha256, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.ThreadID, msgID, a.Title, string(a.Kind), a.MimeType, a.Filename,
		a.StoragePath, a.SourcePath, a.Bytes, a.SHA256, a.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("threadstore: insert thread_artifact: %w", err)
	}
	return nil
}

// ListArtifacts returns all deliverables published on threadID ordered oldest first
// (DD-043, REQ-AGT-020).
func (s *Store) ListArtifacts(ctx context.Context, threadID string) ([]domain.Artifact, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, thread_id, message_id, title, kind, mime_type, filename,
		       storage_path, source_path, bytes, sha256, created_at
		FROM thread_artifacts
		WHERE thread_id = ?
		ORDER BY created_at ASC, id ASC`, threadID)
	if err != nil {
		return nil, fmt.Errorf("threadstore: list thread_artifacts: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.Artifact, 0)
	for rows.Next() {
		var a domain.Artifact
		var msgID sql.NullString
		var kind string
		if err := rows.Scan(
			&a.ID, &a.ThreadID, &msgID, &a.Title, &kind, &a.MimeType, &a.Filename,
			&a.StoragePath, &a.SourcePath, &a.Bytes, &a.SHA256, &a.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("threadstore: scan thread_artifact: %w", err)
		}
		if msgID.Valid {
			a.MessageID = msgID.String
		}
		a.Kind = domain.ArtifactKind(kind)
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("threadstore: iterate thread_artifacts: %w", err)
	}
	return out, nil
}
