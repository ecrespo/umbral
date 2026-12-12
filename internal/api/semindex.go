package api

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	semindexdomain "github.com/ecrespo/umbral/internal/semindex/domain"
	semindexports "github.com/ecrespo/umbral/internal/semindex/ports"
)

const (
	capabilityIndex = "index"
	fieldRootPath   = "root_path"
)

func hasIndex(cfg Config) bool { return cfg.SemIndex != nil }

func indexSvc(c *conn) (semindexports.Service, error) {
	if c.server.cfg.SemIndex == nil {
		return nil, fmt.Errorf("%w: index.*", ErrNotImplemented)
	}
	return c.server.cfg.SemIndex, nil
}

func indexMethods() map[string]method {
	return map[string]method{
		"index.status": {handle: handleIndexStatus, kinds: treeClients, params: indexStatusParams{}, result: indexStatusResult{}},
		"index.build":  {handle: handleIndexBuild, userOnly: true, kinds: treeClients, params: indexBuildParams{}, result: indexBuildResult{}},
		"index.search": {handle: handleIndexSearch, kinds: treeClients, params: indexSearchParams{}, result: indexSearchResult{}},
		"index.clear":  {handle: handleIndexClear, userOnly: true, kinds: treeClients, params: indexClearParams{}, result: indexClearResult{}},
	}
}

// IndexRootStatus is API Spec §5.63's view of one locally indexed workspace root.
type IndexRootStatus struct {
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

func toWireIndexRootStatus(r semindexdomain.RootStatus) IndexRootStatus {
	return IndexRootStatus{
		ID:            r.ID,
		RootPath:      r.RootPath,
		State:         r.State,
		Mode:          r.Mode,
		EmbedModel:    r.EmbedModel,
		EmbedDims:     r.EmbedDims,
		FileCount:     r.FileCount,
		ChunkCount:    r.ChunkCount,
		LastError:     r.LastError,
		LastIndexedAt: r.LastIndexedAt,
		CreatedAt:     r.CreatedAt,
		UpdatedAt:     r.UpdatedAt,
	}
}

// IndexSearchHit is one ranked snippet returned by `index.search` (§5.63).
type IndexSearchHit struct {
	Path      string  `json:"path"`
	Symbol    string  `json:"symbol,omitempty"`
	Kind      string  `json:"kind"`
	StartLine int     `json:"start_line"`
	EndLine   int     `json:"end_line"`
	Score     float64 `json:"score"`
	Snippet   string  `json:"snippet"`
}

type indexStatusParams struct {
	RootPath string `json:"root_path" api:"optional"`
}

type indexStatusResult struct {
	Roots []IndexRootStatus `json:"roots"`
}

func handleIndexStatus(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := indexSvc(c)
	if err != nil {
		return nil, err
	}
	var p indexStatusParams
	if len(raw) > 0 && string(raw) != jsonNull {
		if err := decode(raw, &p, "index.status"); err != nil {
			return nil, err
		}
	}
	roots, err := svc.Status(ctx, p.RootPath)
	if err != nil {
		return nil, mapIndexError(err)
	}
	out := make([]IndexRootStatus, 0, len(roots))
	for _, r := range roots {
		out = append(out, toWireIndexRootStatus(r))
	}
	return indexStatusResult{Roots: out}, nil
}

type indexBuildParams struct {
	RootPath string `json:"root_path"`
	Force    bool   `json:"force" api:"optional"`
}

type indexBuildResult struct {
	Root          IndexRootStatus `json:"root"`
	FilesAdded    int             `json:"files_added"`
	FilesUpdated  int             `json:"files_updated"`
	FilesRemoved  int             `json:"files_removed"`
	FilesSkipped  int             `json:"files_skipped"`
	ChunksIndexed int             `json:"chunks_indexed"`
	DurationMs    int64           `json:"duration_ms"`
}

func handleIndexBuild(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := indexSvc(c)
	if err != nil {
		return nil, err
	}
	var p indexBuildParams
	if err := decode(raw, &p, "index.build"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.RootPath) == "" {
		return nil, ValidationError("root_path is required", ErrorField{Field: fieldRootPath, Issue: requiredTag})
	}
	stats, err := svc.Build(ctx, p.RootPath, p.Force)
	if err != nil {
		return nil, mapIndexError(err)
	}
	return indexBuildResult{
		Root:          toWireIndexRootStatus(stats.Root),
		FilesAdded:    stats.FilesAdded,
		FilesUpdated:  stats.FilesUpdated,
		FilesRemoved:  stats.FilesRemoved,
		FilesSkipped:  stats.FilesSkipped,
		ChunksIndexed: stats.ChunksIndexed,
		DurationMs:    stats.DurationMs,
	}, nil
}

type indexSearchParams struct {
	RootPath   string `json:"root_path"`
	Query      string `json:"query"`
	TopK       int    `json:"top_k" api:"optional"`
	PathPrefix string `json:"path_prefix" api:"optional"`
	Kind       string `json:"kind" api:"optional"`
}

type indexSearchResult struct {
	Mode       string           `json:"mode"`
	EmbedModel string           `json:"embed_model,omitempty"`
	Hits       []IndexSearchHit `json:"hits"`
}

func handleIndexSearch(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := indexSvc(c)
	if err != nil {
		return nil, err
	}
	var p indexSearchParams
	if err := decode(raw, &p, "index.search"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.RootPath) == "" {
		return nil, ValidationError("root_path is required", ErrorField{Field: fieldRootPath, Issue: requiredTag})
	}
	if strings.TrimSpace(p.Query) == "" {
		return nil, ValidationError("query is required", ErrorField{Field: "query", Issue: requiredTag})
	}
	res, err := svc.Search(ctx, semindexdomain.SearchOptions{
		RootPath:   p.RootPath,
		Query:      p.Query,
		TopK:       p.TopK,
		PathPrefix: p.PathPrefix,
		Kind:       p.Kind,
	})
	if err != nil {
		return nil, mapIndexError(err)
	}
	hits := make([]IndexSearchHit, 0, len(res.Hits))
	for _, h := range res.Hits {
		hits = append(hits, IndexSearchHit{
			Path:      h.Path,
			Symbol:    h.Symbol,
			Kind:      h.Kind,
			StartLine: h.StartLine,
			EndLine:   h.EndLine,
			Score:     h.Score,
			Snippet:   h.Snippet,
		})
	}
	return indexSearchResult{
		Mode:       res.Mode,
		EmbedModel: res.EmbedModel,
		Hits:       hits,
	}, nil
}

type indexClearParams struct {
	RootPath string `json:"root_path"`
}

type indexClearResult struct {
	Deleted bool `json:"deleted"`
}

func handleIndexClear(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := indexSvc(c)
	if err != nil {
		return nil, err
	}
	var p indexClearParams
	if err := decode(raw, &p, "index.clear"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.RootPath) == "" {
		return nil, ValidationError("root_path is required", ErrorField{Field: fieldRootPath, Issue: requiredTag})
	}
	deleted, err := svc.Clear(ctx, p.RootPath)
	if err != nil {
		return nil, mapIndexError(err)
	}
	return indexClearResult{Deleted: deleted}, nil
}

type indexUpdatedPayload struct {
	RootID     string `json:"root_id"`
	RootPath   string `json:"root_path"`
	State      string `json:"state"`
	Mode       string `json:"mode"`
	FileCount  int    `json:"file_count"`
	ChunkCount int    `json:"chunk_count"`
}

func mapIndexError(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "already in progress"):
		return fmt.Errorf("%w: %s", ErrConflict, msg)
	case strings.Contains(msg, "refused to index protected"),
		strings.Contains(msg, "is not a directory"),
		strings.Contains(msg, "is required"),
		strings.Contains(msg, "disabled in config.toml"):
		return ValidationError(msg)
	default:
		return err
	}
}
