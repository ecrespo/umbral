package desktop

import (
	"context"
	"time"
)

const (
	indexBuildTimeout = 5 * time.Minute
	paramRootPath     = "root_path"
)

// IndexRootStatusView is API Spec §5.63's view of one locally indexed repository root.
type IndexRootStatusView struct {
	ID         string `json:"id"`
	RootPath   string `json:"root_path"`
	State      string `json:"state"`
	Mode       string `json:"mode"`
	EmbedModel string `json:"embed_model,omitempty"`
	EmbedDims  int    `json:"embed_dims,omitempty"`
	FileCount  int    `json:"file_count"`
	ChunkCount int    `json:"chunk_count"`
	LastError  string `json:"last_error,omitempty"`
}

// IndexBuildStatsView summarizes one `index.build` invocation.
type IndexBuildStatsView struct {
	Root          IndexRootStatusView `json:"root"`
	FilesAdded    int                 `json:"files_added"`
	FilesUpdated  int                 `json:"files_updated"`
	FilesRemoved  int                 `json:"files_removed"`
	FilesSkipped  int                 `json:"files_skipped"`
	ChunksIndexed int                 `json:"chunks_indexed"`
	DurationMs    int64               `json:"duration_ms"`
}

// IndexSearchHitView is one ranked hybrid search snippet returned by `index.search`.
type IndexSearchHitView struct {
	Path      string  `json:"path"`
	Symbol    string  `json:"symbol,omitempty"`
	Kind      string  `json:"kind"`
	StartLine int     `json:"start_line"`
	EndLine   int     `json:"end_line"`
	Score     float64 `json:"score"`
	Snippet   string  `json:"snippet"`
}

// IndexSearchResultView is `index.search`'s answer.
type IndexSearchResultView struct {
	Mode       string               `json:"mode"`
	EmbedModel string               `json:"embed_model,omitempty"`
	Hits       []IndexSearchHitView `json:"hits"`
}

func sanitizeIndexRoot(r *IndexRootStatusView) {
	r.RootPath = printable(r.RootPath)
	r.State = printable(r.State)
	r.Mode = printable(r.Mode)
	r.EmbedModel = printable(r.EmbedModel)
	r.LastError = printable(r.LastError)
}

// IndexStatus queries `index.status` (API §5.63, REQ-IDX-006).
func (b *Bridge) IndexStatus(rootPath string) ([]IndexRootStatusView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	params := map[string]any{}
	if rootPath != "" {
		params[paramRootPath] = rootPath
	}
	var out struct {
		Roots []IndexRootStatusView `json:"roots"`
	}
	if err := b.current().Call(ctx, "index.status", params, &out); err != nil {
		return nil, err
	}
	for i := range out.Roots {
		sanitizeIndexRoot(&out.Roots[i])
	}
	return out.Roots, nil
}

// IndexBuild triggers incremental indexing via `index.build` (API §5.63, REQ-IDX-006).
func (b *Bridge) IndexBuild(rootPath string, force bool) (IndexBuildStatsView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), indexBuildTimeout)
	defer cancel()
	var out IndexBuildStatsView
	if err := b.current().Call(ctx, "index.build", map[string]any{
		paramRootPath: rootPath,
		"force":       force,
	}, &out); err != nil {
		return IndexBuildStatsView{}, err
	}
	sanitizeIndexRoot(&out.Root)
	return out, nil
}

// IndexSearch queries `index.search` (API §5.63, REQ-IDX-006).
func (b *Bridge) IndexSearch(rootPath, query string, topK int) (IndexSearchResultView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out IndexSearchResultView
	if err := b.current().Call(ctx, "index.search", map[string]any{
		paramRootPath: rootPath,
		"query":       query,
		"top_k":       topK,
	}, &out); err != nil {
		return IndexSearchResultView{}, err
	}
	out.Mode = printable(out.Mode)
	out.EmbedModel = printable(out.EmbedModel)
	for i := range out.Hits {
		out.Hits[i].Path = printable(out.Hits[i].Path)
		out.Hits[i].Symbol = printable(out.Hits[i].Symbol)
		out.Hits[i].Kind = printable(out.Hits[i].Kind)
		out.Hits[i].Snippet = printable(out.Hits[i].Snippet)
	}
	return out, nil
}

// IndexClear deletes persisted index rows for rootPath via `index.clear` (API §5.63).
func (b *Bridge) IndexClear(rootPath string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out struct {
		Deleted bool `json:"deleted"`
	}
	if err := b.current().Call(ctx, "index.clear", map[string]any{paramRootPath: rootPath}, &out); err != nil {
		return false, err
	}
	return out.Deleted, nil
}
