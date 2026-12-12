// Package ports defines the hexagonal interfaces and bus events for Umbral's local semantic index.
package ports

import (
	"context"

	"github.com/ecrespo/umbral/internal/bus"
	"github.com/ecrespo/umbral/internal/semindex/domain"
)

// KindIndexUpdated is the bus event kind emitted when an index root changes state.
const KindIndexUpdated bus.Kind = "index.updated"

// IndexUpdated is the bus event published when an index root changes state.
type IndexUpdated struct {
	Event domain.UpdatedEvent
}

// EventKind implements bus.Event.
func (IndexUpdated) EventKind() bus.Kind { return KindIndexUpdated }

// WalkedFile is one regular UTF-8 source file discovered by a Walker.
type WalkedFile struct {
	RelPath string
	SHA256  string
	Content []byte
}

// Walker enumerates indexable files under a repository/workspace root while enforcing
// `.gitignore` and security exclusions (REQ-IDX-001).
type Walker interface {
	Walk(ctx context.Context, rootPath string, maxFileBytes int, protectedDirs []string) ([]WalkedFile, error)
}

// Chunker splits one source file into structural or windowed chunks (REQ-IDX-001).
type Chunker interface {
	Chunk(relPath string, content []byte, chunkLines, overlapLines int) []domain.Chunk
}

// Embedder vectorizes redacted text batches via `[classes] embed` (REQ-IDX-002).
type Embedder interface {
	Embed(ctx context.Context, inputs []string, localOnly bool) (model string, vectors [][]float32, err error)
}

// Redactor scrubs secrets from chunk text prior to persistence or embedding (Art. 4).
type Redactor interface {
	RedactText(s string) string
}

// StoredVector pairs a chunk row ID with its unit-normalized float32 vector.
type StoredVector struct {
	ID        int64
	Embedding []float32
}

// Store persists index roots, chunks, FTS5 entries, and vectors in SQLite.
type Store interface {
	UpsertRoot(ctx context.Context, r domain.RootStatus) (domain.RootStatus, error)
	GetRootByPath(ctx context.Context, rootPath string) (domain.RootStatus, bool, error)
	ListRoots(ctx context.Context) ([]domain.RootStatus, error)
	ListFileHashes(ctx context.Context, rootID string) (map[string]string, error)
	ReplaceFileChunks(ctx context.Context, rootID, relPath string, chunks []domain.Chunk) error
	DeleteFileChunks(ctx context.Context, rootID, relPath string) error
	CountRootStats(ctx context.Context, rootID string) (files, chunks int, err error)
	DeleteRoot(ctx context.Context, rootPath string) (bool, error)
	SearchFTS(ctx context.Context, rootID, query, pathPrefix, kind string, limit int) ([]int64, error)
	ListVectors(ctx context.Context, rootID, pathPrefix, kind string) ([]StoredVector, error)
	GetChunksByIDs(ctx context.Context, ids []int64) (map[int64]domain.Chunk, error)
}

// Service is the inbound port consumed by `internal/api` and the `semantic_search` tool.
type Service interface {
	Status(ctx context.Context, rootPath string) ([]domain.RootStatus, error)
	Build(ctx context.Context, rootPath string, force bool) (domain.BuildStats, error)
	Search(ctx context.Context, opts domain.SearchOptions) (domain.SearchResult, error)
	Clear(ctx context.Context, rootPath string) (bool, error)
}
