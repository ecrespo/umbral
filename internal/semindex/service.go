// Package semindex orchestrates Umbral's local-first hybrid semantic code index (DD-040).
package semindex

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ecrespo/umbral/internal/bus"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/semindex/domain"
	"github.com/ecrespo/umbral/internal/semindex/ports"
)

const (
	defaultMaxFileBytes      = 1 << 20
	defaultMaxChunksPerRoot  = 50_000
	defaultChunkLines        = 80
	defaultChunkOverlapLines = 12
	defaultTopK              = 10
	maxTopK                  = 50
	embedBatchSize           = 16
	candidatePoolSize        = 40
	maxSnippetBytes          = 1600
)

// Config configures the local-first hybrid semantic index Service (DD-040).
type Config struct {
	Enabled               bool
	AllowRemoteEmbeddings bool
	MaxFileBytes          int
	MaxChunksPerRoot      int
	ChunkLines            int
	ChunkOverlapLines     int
	ProtectedDirs         []string

	Store    ports.Store
	Walker   ports.Walker
	Chunker  ports.Chunker
	Embedder ports.Embedder // optional: nil or failing gracefully degrades to lexical_only
	Redactor ports.Redactor // optional: defaults to secdomain.NewRedactor()
	Bus      *bus.Bus
}

// Service implements ports.Service — incremental AST/structural indexing, mandatory secret
// redaction (Art. 4), local-first embeddings, and hybrid FTS5 + cosine RRF search.
type Service struct {
	cfg      Config
	redactor func(string) string
	mu       sync.Mutex
	building map[string]bool
}

// NewService constructs a semantic index service.
func NewService(cfg Config) (*Service, error) {
	if cfg.Store == nil || cfg.Walker == nil || cfg.Chunker == nil {
		return nil, errors.New("semindex: store, walker, and chunker are required")
	}
	if cfg.MaxFileBytes <= 0 {
		cfg.MaxFileBytes = defaultMaxFileBytes
	}
	if cfg.MaxChunksPerRoot <= 0 {
		cfg.MaxChunksPerRoot = defaultMaxChunksPerRoot
	}
	if cfg.ChunkLines <= 0 {
		cfg.ChunkLines = defaultChunkLines
	}
	if cfg.ChunkOverlapLines < 0 || cfg.ChunkOverlapLines >= cfg.ChunkLines {
		cfg.ChunkOverlapLines = defaultChunkOverlapLines
	}
	var redactFn func(string) string
	if cfg.Redactor != nil {
		redactFn = cfg.Redactor.RedactText
	} else {
		redactFn = func(s string) string { return secdomain.Redact(s).Text }
	}
	return &Service{
		cfg:      cfg,
		redactor: redactFn,
		building: map[string]bool{},
	}, nil
}

// Status returns index metadata for rootPath (or all indexed roots when rootPath == "").
func (s *Service) Status(ctx context.Context, rootPath string) ([]domain.RootStatus, error) {
	if strings.TrimSpace(rootPath) == "" {
		return s.cfg.Store.ListRoots(ctx)
	}
	canon, err := canonicalRoot(rootPath)
	if err != nil {
		return nil, err
	}
	r, ok, err := s.cfg.Store.GetRootByPath(ctx, canon)
	if err != nil {
		return nil, err
	}
	if !ok {
		return []domain.RootStatus{}, nil
	}
	return []domain.RootStatus{r}, nil
}

// Build incrementally indexes rootPath (or forces full re-chunk/re-embed when force == true).
func (s *Service) Build(ctx context.Context, rootPath string, force bool) (domain.BuildStats, error) {
	if !s.cfg.Enabled {
		return domain.BuildStats{}, errors.New("semantic index is disabled in config.toml ([index] enabled = false)")
	}
	canon, err := canonicalRoot(rootPath)
	if err != nil {
		return domain.BuildStats{}, err
	}
	if s.isProtectedRoot(canon) {
		return domain.BuildStats{}, fmt.Errorf("refused to index protected directory: %s", canon)
	}

	s.mu.Lock()
	if s.building[canon] {
		s.mu.Unlock()
		return domain.BuildStats{}, fmt.Errorf("index build already in progress for %s", canon)
	}
	s.building[canon] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.building, canon)
		s.mu.Unlock()
	}()

	start := time.Now()
	nowMs := start.UnixMilli()

	existing, found, err := s.cfg.Store.GetRootByPath(ctx, canon)
	if err != nil {
		return domain.BuildStats{}, err
	}
	root := existing
	if !found {
		root = domain.RootStatus{
			RootPath:  canon,
			State:     domain.StateIndexing,
			Mode:      domain.ModeLexicalOnly,
			CreatedAt: nowMs,
			UpdatedAt: nowMs,
		}
	} else {
		root.State = domain.StateIndexing
		root.LastError = ""
		root.UpdatedAt = nowMs
	}
	root, err = s.cfg.Store.UpsertRoot(ctx, root)
	if err != nil {
		return domain.BuildStats{}, err
	}
	s.emitUpdated(root)

	walked, err := s.cfg.Walker.Walk(ctx, canon, s.cfg.MaxFileBytes, s.cfg.ProtectedDirs)
	if err != nil {
		return s.failBuild(ctx, root, err)
	}

	storedHashes, err := s.cfg.Store.ListFileHashes(ctx, root.ID)
	if err != nil {
		return s.failBuild(ctx, root, err)
	}

	seen := make(map[string]bool, len(walked))
	stats := domain.BuildStats{}
	totalChunks := 0
	embedModel := root.EmbedModel
	embedDims := root.EmbedDims
	haveVectors := root.Mode == domain.ModeHybrid && !force
	embedFailed := false
	localOnly := !s.cfg.AllowRemoteEmbeddings

	for _, wf := range walked {
		if err := ctx.Err(); err != nil {
			return s.failBuild(ctx, root, err)
		}
		seen[wf.RelPath] = true
		oldSHA, existed := storedHashes[wf.RelPath]
		if !force && existed && oldSHA == wf.SHA256 {
			stats.FilesSkipped++
			continue
		}

		rawChunks := s.cfg.Chunker.Chunk(wf.RelPath, wf.Content, s.cfg.ChunkLines, s.cfg.ChunkOverlapLines)
		if len(rawChunks) == 0 {
			if existed {
				_ = s.cfg.Store.DeleteFileChunks(ctx, root.ID, wf.RelPath)
				stats.FilesRemoved++
			}
			continue
		}
		if totalChunks+len(rawChunks) > s.cfg.MaxChunksPerRoot {
			remain := s.cfg.MaxChunksPerRoot - totalChunks
			if remain <= 0 {
				break
			}
			rawChunks = rawChunks[:remain]
		}

		ts := time.Now().UnixMilli()
		for i := range rawChunks {
			rawChunks[i].RootID = root.ID
			rawChunks[i].FileSHA256 = wf.SHA256
			rawChunks[i].Content = s.redactor(rawChunks[i].Content)
			rawChunks[i].UpdatedAt = ts
		}

		if s.cfg.Embedder != nil && !embedFailed {
			model, dims, ok := s.embedChunks(ctx, rawChunks, localOnly)
			if ok {
				embedModel = model
				embedDims = dims
				haveVectors = true
			} else {
				// Gracefully degrade to lexical_only (REQ-IDX-002).
				embedFailed = true
			}
		}

		if err := s.cfg.Store.ReplaceFileChunks(ctx, root.ID, wf.RelPath, rawChunks); err != nil {
			return s.failBuild(ctx, root, err)
		}
		totalChunks += len(rawChunks)
		stats.ChunksIndexed += len(rawChunks)
		if existed {
			stats.FilesUpdated++
		} else {
			stats.FilesAdded++
		}
	}

	// Prune deleted or newly-ignored files.
	for oldPath := range storedHashes {
		if !seen[oldPath] {
			if err := s.cfg.Store.DeleteFileChunks(ctx, root.ID, oldPath); err != nil {
				return s.failBuild(ctx, root, err)
			}
			stats.FilesRemoved++
		}
	}

	filesCount, chunksCount, err := s.cfg.Store.CountRootStats(ctx, root.ID)
	if err != nil {
		return s.failBuild(ctx, root, err)
	}
	doneMs := time.Now().UnixMilli()
	root.State = domain.StateReady
	if haveVectors && embedModel != "" {
		root.Mode = domain.ModeHybrid
		root.EmbedModel = embedModel
		root.EmbedDims = embedDims
	} else {
		root.Mode = domain.ModeLexicalOnly
		root.EmbedModel = ""
		root.EmbedDims = 0
	}
	root.FileCount = filesCount
	root.ChunkCount = chunksCount
	root.LastError = ""
	root.LastIndexedAt = doneMs
	root.UpdatedAt = doneMs

	root, err = s.cfg.Store.UpsertRoot(ctx, root)
	if err != nil {
		return domain.BuildStats{}, err
	}
	s.emitUpdated(root)

	stats.Root = root
	stats.DurationMs = time.Since(start).Milliseconds()
	return stats, nil
}

// Search performs hybrid FTS5 BM25 + unit-cosine RRF search (or graceful lexical_only search).
func (s *Service) Search(ctx context.Context, opts domain.SearchOptions) (domain.SearchResult, error) {
	if !s.cfg.Enabled {
		return domain.SearchResult{}, errors.New("semantic index is disabled in config.toml")
	}
	query := strings.TrimSpace(opts.Query)
	if query == "" {
		return domain.SearchResult{}, errors.New("query is required")
	}
	canon, err := canonicalRoot(opts.RootPath)
	if err != nil {
		return domain.SearchResult{}, err
	}
	root, found, err := s.cfg.Store.GetRootByPath(ctx, canon)
	if err != nil {
		return domain.SearchResult{}, err
	}
	if !found || root.ChunkCount == 0 {
		return domain.SearchResult{Mode: domain.ModeLexicalOnly, Hits: []domain.SearchHit{}}, nil
	}

	topK := opts.TopK
	if topK <= 0 {
		topK = defaultTopK
	}
	if topK > maxTopK {
		topK = maxTopK
	}
	pool := max(topK*4, candidatePoolSize)

	lexIDs, err := s.cfg.Store.SearchFTS(ctx, root.ID, query, opts.PathPrefix, opts.Kind, pool)
	if err != nil {
		return domain.SearchResult{}, err
	}

	mode := domain.ModeLexicalOnly
	embedModel := ""
	var vecIDs []int64

	if root.Mode == domain.ModeHybrid && s.cfg.Embedder != nil {
		localOnly := !s.cfg.AllowRemoteEmbeddings
		model, vecs, eErr := s.cfg.Embedder.Embed(ctx, []string{s.redactor(query)}, localOnly)
		if eErr == nil && len(vecs) == 1 && len(vecs[0]) > 0 {
			qVec := domain.Normalize(vecs[0])
			storedVecs, vErr := s.cfg.Store.ListVectors(ctx, root.ID, opts.PathPrefix, opts.Kind)
			if vErr == nil && len(storedVecs) > 0 {
				vecIDs = topCosineIDs(qVec, storedVecs, pool)
				mode = domain.ModeHybrid
				embedModel = model
			}
		}
	}

	fused := domain.FuseRRF(lexIDs, vecIDs, domain.DefaultRRFK)
	if len(fused) > topK {
		fused = fused[:topK]
	}
	winIDs := make([]int64, len(fused))
	for i, r := range fused {
		winIDs[i] = r.ID
	}
	chunksByID, err := s.cfg.Store.GetChunksByIDs(ctx, winIDs)
	if err != nil {
		return domain.SearchResult{}, err
	}

	hits := make([]domain.SearchHit, 0, len(fused))
	for _, r := range fused {
		c, ok := chunksByID[r.ID]
		if !ok {
			continue
		}
		hits = append(hits, domain.SearchHit{
			Path:      c.RelPath,
			Symbol:    c.Symbol,
			Kind:      c.Kind,
			StartLine: c.StartLine,
			EndLine:   c.EndLine,
			Score:     r.Score,
			Snippet:   truncateSnippet(c.Content, maxSnippetBytes),
		})
	}
	return domain.SearchResult{
		Mode:       mode,
		EmbedModel: embedModel,
		Hits:       hits,
	}, nil
}

// Clear removes all indexed chunks and metadata for rootPath.
func (s *Service) Clear(ctx context.Context, rootPath string) (bool, error) {
	canon, err := canonicalRoot(rootPath)
	if err != nil {
		return false, err
	}
	existing, found, _ := s.cfg.Store.GetRootByPath(ctx, canon)
	deleted, err := s.cfg.Store.DeleteRoot(ctx, canon)
	if err != nil {
		return false, err
	}
	if deleted && found {
		s.emitUpdated(domain.RootStatus{
			ID:       existing.ID,
			RootPath: canon,
			State:    "cleared",
			Mode:     domain.ModeLexicalOnly,
		})
	}
	return deleted, nil
}

func (s *Service) embedChunks(ctx context.Context, chunks []domain.Chunk, localOnly bool) (model string, dims int, ok bool) {
	for start := 0; start < len(chunks); start += embedBatchSize {
		end := min(start+embedBatchSize, len(chunks))
		inputs := make([]string, end-start)
		for i := start; i < end; i++ {
			c := chunks[i]
			header := c.RelPath
			if c.Symbol != "" {
				header += " " + c.Symbol
			}
			inputs[i-start] = header + "\n" + c.Content
		}
		m, vecs, err := s.cfg.Embedder.Embed(ctx, inputs, localOnly)
		if err != nil || len(vecs) != len(inputs) {
			return "", 0, false
		}
		model = m
		for i := range vecs {
			if len(vecs[i]) == 0 {
				return "", 0, false
			}
			dims = len(vecs[i])
			chunks[start+i].Embedding = domain.Normalize(vecs[i])
		}
	}
	return model, dims, dims > 0
}

func (s *Service) failBuild(ctx context.Context, root domain.RootStatus, buildErr error) (domain.BuildStats, error) {
	root.State = domain.StateError
	root.LastError = buildErr.Error()
	root.UpdatedAt = time.Now().UnixMilli()
	_, _ = s.cfg.Store.UpsertRoot(ctx, root)
	s.emitUpdated(root)
	return domain.BuildStats{Root: root}, buildErr
}

func (s *Service) emitUpdated(r domain.RootStatus) {
	if s.cfg.Bus == nil {
		return
	}
	s.cfg.Bus.Publish(ports.IndexUpdated{
		Event: domain.UpdatedEvent{
			RootID:     r.ID,
			RootPath:   r.RootPath,
			State:      r.State,
			Mode:       r.Mode,
			FileCount:  r.FileCount,
			ChunkCount: r.ChunkCount,
		},
	})
}

func (s *Service) isProtectedRoot(canon string) bool {
	for _, p := range s.cfg.ProtectedDirs {
		if p == "" {
			continue
		}
		cp := filepath.Clean(p)
		if rp, err := filepath.EvalSymlinks(cp); err == nil {
			cp = filepath.Clean(rp)
		}
		if canon == cp {
			return true
		}
		if rel, err := filepath.Rel(cp, canon); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func canonicalRoot(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("root_path is required")
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("root_path %q is not a directory", abs)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(resolved), nil
	}
	return filepath.Clean(abs), nil
}

func topCosineIDs(qVec []float32, stored []ports.StoredVector, limit int) []int64 {
	type pair struct {
		id    int64
		score float64
	}
	scored := make([]pair, 0, len(stored))
	for _, sv := range stored {
		sim := domain.Cosine(qVec, sv.Embedding)
		if sim > 0 {
			scored = append(scored, pair{id: sv.ID, score: sim})
		}
	}
	sort.Slice(scored, func(i, j int) bool {
		if scored[i].score == scored[j].score {
			return scored[i].id < scored[j].id
		}
		return scored[i].score > scored[j].score
	})
	if len(scored) > limit {
		scored = scored[:limit]
	}
	ids := make([]int64, len(scored))
	for i, p := range scored {
		ids[i] = p.id
	}
	return ids
}

func truncateSnippet(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	return s[:maxBytes] + "\n…"
}
