// Package sqlstore persists semantic index roots, chunks, FTS5 entries, and float32 vectors in SQLite.
package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/ecrespo/umbral/internal/semindex/domain"
	"github.com/ecrespo/umbral/internal/semindex/ports"
	"github.com/ecrespo/umbral/internal/store"
)

// Store implements ports.Store over Umbral's SQLite WAL database (`0021_semantic_index.sql`).
type Store struct {
	db *sql.DB
}

// New constructs a SQLite semantic index store.
func New(db *sql.DB) *Store { return &Store{db: db} }

// UpsertRoot inserts or updates one root status row keyed by root_path.
func (s *Store) UpsertRoot(ctx context.Context, r domain.RootStatus) (domain.RootStatus, error) {
	if r.ID == "" {
		r.ID = store.NewID(store.PrefixIndexRoot)
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO index_roots
			(id, root_path, state, mode, embed_model, embed_dims, file_count, chunk_count, last_error, last_indexed_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(root_path) DO UPDATE SET
			state           = excluded.state,
			mode            = excluded.mode,
			embed_model     = excluded.embed_model,
			embed_dims      = excluded.embed_dims,
			file_count      = excluded.file_count,
			chunk_count     = excluded.chunk_count,
			last_error      = excluded.last_error,
			last_indexed_at = excluded.last_indexed_at,
			updated_at      = excluded.updated_at
	`, r.ID, r.RootPath, r.State, r.Mode, r.EmbedModel, r.EmbedDims, r.FileCount, r.ChunkCount, r.LastError, r.LastIndexedAt, r.CreatedAt, r.UpdatedAt)
	if err != nil {
		return domain.RootStatus{}, fmt.Errorf("semindex sqlstore upsert root: %w", err)
	}
	got, _, err := s.GetRootByPath(ctx, r.RootPath)
	return got, err
}

// GetRootByPath looks up an indexed root by its canonical path.
func (s *Store) GetRootByPath(ctx context.Context, rootPath string) (domain.RootStatus, bool, error) {
	var r domain.RootStatus
	err := s.db.QueryRowContext(ctx, `
		SELECT id, root_path, state, mode, embed_model, embed_dims, file_count, chunk_count,
		       last_error, last_indexed_at, created_at, updated_at
		FROM index_roots WHERE root_path = ?
	`, rootPath).Scan(
		&r.ID, &r.RootPath, &r.State, &r.Mode, &r.EmbedModel, &r.EmbedDims,
		&r.FileCount, &r.ChunkCount, &r.LastError, &r.LastIndexedAt, &r.CreatedAt, &r.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.RootStatus{}, false, nil
	}
	if err != nil {
		return domain.RootStatus{}, false, err
	}
	return r, true, nil
}

// ListRoots returns all indexed roots ordered by path.
func (s *Store) ListRoots(ctx context.Context) ([]domain.RootStatus, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, root_path, state, mode, embed_model, embed_dims, file_count, chunk_count,
		       last_error, last_indexed_at, created_at, updated_at
		FROM index_roots ORDER BY root_path ASC
	`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []domain.RootStatus
	for rows.Next() {
		var r domain.RootStatus
		if err := rows.Scan(
			&r.ID, &r.RootPath, &r.State, &r.Mode, &r.EmbedModel, &r.EmbedDims,
			&r.FileCount, &r.ChunkCount, &r.LastError, &r.LastIndexedAt, &r.CreatedAt, &r.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListFileHashes returns `rel_path -> file_sha256` for incremental sync.
func (s *Store) ListFileHashes(ctx context.Context, rootID string) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT DISTINCT rel_path, file_sha256 FROM index_chunks WHERE root_id = ?
	`, rootID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var rel, sha string
		if err := rows.Scan(&rel, &sha); err != nil {
			return nil, err
		}
		out[rel] = sha
	}
	return out, rows.Err()
}

// ReplaceFileChunks atomically replaces all chunks for (rootID, relPath).
func (s *Store) ReplaceFileChunks(ctx context.Context, rootID, relPath string, chunks []domain.Chunk) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM index_chunks WHERE root_id = ? AND rel_path = ?`, rootID, relPath); err != nil {
		return err
	}
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO index_chunks
			(root_id, rel_path, file_sha256, chunk_index, symbol, kind, start_line, end_line, content, embedding, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()

	for _, c := range chunks {
		var blob any
		if len(c.Embedding) > 0 {
			blob = domain.EncodeVector(domain.Normalize(c.Embedding))
		}
		if _, err := stmt.ExecContext(ctx,
			rootID, relPath, c.FileSHA256, c.ChunkIndex, c.Symbol, c.Kind,
			c.StartLine, c.EndLine, c.Content, blob, c.UpdatedAt,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteFileChunks removes all chunks belonging to a deleted or newly-ignored file.
func (s *Store) DeleteFileChunks(ctx context.Context, rootID, relPath string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM index_chunks WHERE root_id = ? AND rel_path = ?`, rootID, relPath)
	return err
}

// CountRootStats counts distinct files and total chunks currently indexed under rootID.
func (s *Store) CountRootStats(ctx context.Context, rootID string) (files, chunks int, err error) {
	err = s.db.QueryRowContext(ctx, `
		SELECT COUNT(DISTINCT rel_path), COUNT(*) FROM index_chunks WHERE root_id = ?
	`, rootID).Scan(&files, &chunks)
	return files, chunks, err
}

// DeleteRoot removes an indexed root and cascades deletion to all its chunks and FTS entries.
func (s *Store) DeleteRoot(ctx context.Context, rootPath string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM index_roots WHERE root_path = ?`, rootPath)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// SearchFTS executes a sanitized FTS5 BM25 query scoped to rootID and returns ordered chunk IDs.
func (s *Store) SearchFTS(ctx context.Context, rootID, query, pathPrefix, kind string, limit int) ([]int64, error) {
	ftsQ := sanitizeFTSQuery(query)
	if ftsQ == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 40
	}
	var args []any
	var sb strings.Builder
	sb.WriteString(`
		SELECT c.id
		FROM index_chunks_fts f
		JOIN index_chunks c ON c.id = f.rowid
		WHERE index_chunks_fts MATCH ? AND c.root_id = ?
	`)
	args = append(args, ftsQ, rootID)
	if pathPrefix != "" {
		sb.WriteString(` AND c.rel_path LIKE ?`)
		args = append(args, strings.TrimPrefix(pathPrefix, "/")+"%")
	}
	if kind != "" {
		sb.WriteString(` AND c.kind = ?`)
		args = append(args, kind)
	}
	sb.WriteString(` ORDER BY bm25(index_chunks_fts) ASC, c.id ASC LIMIT ?`)
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, sb.String(), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ListVectors loads stored embeddings for a root (optionally filtered by pathPrefix and kind).
func (s *Store) ListVectors(ctx context.Context, rootID, pathPrefix, kind string) ([]ports.StoredVector, error) {
	var args []any
	var sb strings.Builder
	sb.WriteString(`SELECT id, embedding FROM index_chunks WHERE root_id = ? AND embedding IS NOT NULL`)
	args = append(args, rootID)
	if pathPrefix != "" {
		sb.WriteString(` AND rel_path LIKE ?`)
		args = append(args, strings.TrimPrefix(pathPrefix, "/")+"%")
	}
	if kind != "" {
		sb.WriteString(` AND kind = ?`)
		args = append(args, kind)
	}
	rows, err := s.db.QueryContext(ctx, sb.String(), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []ports.StoredVector
	for rows.Next() {
		var id int64
		var blob []byte
		if err := rows.Scan(&id, &blob); err != nil {
			return nil, err
		}
		if vec := domain.DecodeVector(blob); len(vec) > 0 {
			out = append(out, ports.StoredVector{ID: id, Embedding: vec})
		}
	}
	return out, rows.Err()
}

// GetChunksByIDs hydrates full chunk records for the winning RRF IDs.
func (s *Store) GetChunksByIDs(ctx context.Context, ids []int64) (map[int64]domain.Chunk, error) {
	if len(ids) == 0 {
		return map[int64]domain.Chunk{}, nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}
	//nolint:gosec // placeholders are strictly literal "?" characters
	q := fmt.Sprintf(`
		SELECT id, root_id, rel_path, file_sha256, chunk_index, symbol, kind, start_line, end_line, content, updated_at
		FROM index_chunks WHERE id IN (%s)
	`, strings.Join(placeholders, ","))
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make(map[int64]domain.Chunk, len(ids))
	for rows.Next() {
		var c domain.Chunk
		if err := rows.Scan(
			&c.ID, &c.RootID, &c.RelPath, &c.FileSHA256, &c.ChunkIndex,
			&c.Symbol, &c.Kind, &c.StartLine, &c.EndLine, &c.Content, &c.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out[c.ID] = c
	}
	return out, rows.Err()
}

// sanitizeFTSQuery turns arbitrary natural-language or code queries into safe quoted FTS5
// OR-joined tokens so operators/punctuation (`hook.trust?`, `foo/bar:baz`) never cause syntax errors.
func sanitizeFTSQuery(raw string) string {
	var tokens []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			tok := strings.ToLower(cur.String())
			if len(tok) >= 2 {
				tokens = append(tokens, `"`+tok+`"`)
			}
			cur.Reset()
		}
	}
	for _, r := range raw {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	if len(tokens) == 0 {
		return ""
	}
	if len(tokens) > 16 {
		tokens = tokens[:16]
	}
	return strings.Join(tokens, " OR ")
}
