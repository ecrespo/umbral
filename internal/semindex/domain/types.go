// Package domain holds the pure data types, vector math, and RRF scoring for the local semantic index (DD-040).
package domain

// Root states persisted in `index_roots.state`.
const (
	StateIdle     = "idle"
	StateIndexing = "indexing"
	StateReady    = "ready"
	StateError    = "error"
)

// Retrieval modes persisted in `index_roots.mode` and returned by Search.
const (
	ModeLexicalOnly = "lexical_only"
	ModeHybrid      = "hybrid"
)

// Chunk kinds emitted by the pure-Go structural chunker.
const (
	KindFunc    = "func"
	KindMethod  = "method"
	KindType    = "type"
	KindSection = "section"
	KindBlock   = "block"
	KindText    = "text"
)

// RootStatus is the persisted state of one indexed workspace/repository root (DD-040).
type RootStatus struct {
	ID            string `json:"id"`
	RootPath      string `json:"root_path"`
	State         string `json:"state"`
	Mode          string `json:"mode"`
	EmbedModel    string `json:"embed_model,omitempty"`
	EmbedDims     int    `json:"embed_dims,omitempty"`
	FileCount     int    `json:"file_count"`
	ChunkCount    int    `json:"chunk_count"`
	LastError     string `json:"last_error,omitempty"`
	LastIndexedAt int64  `json:"last_indexed_at,omitempty"`
	CreatedAt     int64  `json:"created_at,omitempty"`
	UpdatedAt     int64  `json:"updated_at,omitempty"`
}

// Chunk is one structural or windowed slice of a source file.
type Chunk struct {
	ID         int64
	RootID     string
	RelPath    string
	FileSHA256 string
	ChunkIndex int
	Symbol     string
	Kind       string
	StartLine  int
	EndLine    int
	Content    string
	Embedding  []float32
	UpdatedAt  int64
}

// BuildStats summarizes one incremental index build (`index.build`, REQ-IDX-001).
type BuildStats struct {
	Root          RootStatus `json:"root"`
	FilesAdded    int        `json:"files_added"`
	FilesUpdated  int        `json:"files_updated"`
	FilesRemoved  int        `json:"files_removed"`
	FilesSkipped  int        `json:"files_skipped"`
	ChunksIndexed int        `json:"chunks_indexed"`
	DurationMs    int64      `json:"duration_ms"`
}

// SearchOptions configures one hybrid or lexical search query (`index.search`, REQ-IDX-003).
type SearchOptions struct {
	RootPath   string
	Query      string
	TopK       int
	PathPrefix string
	Kind       string
}

// SearchHit is one ranked result returned by hybrid BM25 + cosine RRF retrieval.
type SearchHit struct {
	Path      string  `json:"path"`
	Symbol    string  `json:"symbol,omitempty"`
	Kind      string  `json:"kind"`
	StartLine int     `json:"start_line"`
	EndLine   int     `json:"end_line"`
	Score     float64 `json:"score"`
	Snippet   string  `json:"snippet"`
}

// SearchResult is the answer to `index.search` and `semantic_search`.
type SearchResult struct {
	Mode       string      `json:"mode"`
	EmbedModel string      `json:"embed_model,omitempty"`
	Hits       []SearchHit `json:"hits"`
}

// UpdatedEvent is published on the daemon bus whenever an index root changes state (`index.updated`).
type UpdatedEvent struct {
	RootID     string `json:"root_id"`
	RootPath   string `json:"root_path"`
	State      string `json:"state"`
	Mode       string `json:"mode"`
	FileCount  int    `json:"file_count"`
	ChunkCount int    `json:"chunk_count"`
}
