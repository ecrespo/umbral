package daemon

import (
	"context"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

const wireFieldRootPath = "root_path"

var _ ports.IndexClient = (*Daemon)(nil)

type wireIndexRootStatus struct {
	ID         string `json:"id"`
	RootPath   string `json:"root_path"`
	State      string `json:"state"`
	Mode       string `json:"mode"`
	EmbedModel string `json:"embed_model"`
	EmbedDims  int    `json:"embed_dims"`
	FileCount  int    `json:"file_count"`
	ChunkCount int    `json:"chunk_count"`
	LastError  string `json:"last_error"`
}

func (w wireIndexRootStatus) toPort() ports.IndexRootStatus {
	return ports.IndexRootStatus{
		ID:         w.ID,
		RootPath:   w.RootPath,
		State:      w.State,
		Mode:       w.Mode,
		EmbedModel: w.EmbedModel,
		EmbedDims:  w.EmbedDims,
		FileCount:  w.FileCount,
		ChunkCount: w.ChunkCount,
		LastError:  w.LastError,
	}
}

// IndexStatus calls `index.status` (API §5.63).
func (d *Daemon) IndexStatus(ctx context.Context, rootPath string) ([]ports.IndexRootStatus, error) {
	params := map[string]any{}
	if rootPath != "" {
		params[wireFieldRootPath] = rootPath
	}
	var res struct {
		Roots []wireIndexRootStatus `json:"roots"`
	}
	if err := d.current().Call(ctx, "index.status", params, &res); err != nil {
		return nil, err
	}
	out := make([]ports.IndexRootStatus, 0, len(res.Roots))
	for _, r := range res.Roots {
		out = append(out, r.toPort())
	}
	return out, nil
}

// IndexBuild calls `index.build` (API §5.63).
func (d *Daemon) IndexBuild(ctx context.Context, rootPath string, force bool) (ports.IndexBuildStats, error) {
	var res struct {
		Root          wireIndexRootStatus `json:"root"`
		FilesAdded    int                 `json:"files_added"`
		FilesUpdated  int                 `json:"files_updated"`
		FilesRemoved  int                 `json:"files_removed"`
		FilesSkipped  int                 `json:"files_skipped"`
		ChunksIndexed int                 `json:"chunks_indexed"`
		DurationMs    int64               `json:"duration_ms"`
	}
	if err := d.current().Call(ctx, "index.build", map[string]any{
		wireFieldRootPath: rootPath,
		"force":           force,
	}, &res); err != nil {
		return ports.IndexBuildStats{}, err
	}
	return ports.IndexBuildStats{
		Root:          res.Root.toPort(),
		FilesAdded:    res.FilesAdded,
		FilesUpdated:  res.FilesUpdated,
		FilesRemoved:  res.FilesRemoved,
		FilesSkipped:  res.FilesSkipped,
		ChunksIndexed: res.ChunksIndexed,
		DurationMs:    res.DurationMs,
	}, nil
}

// IndexSearch calls `index.search` (API §5.63).
func (d *Daemon) IndexSearch(ctx context.Context, rootPath, query string, topK int) (ports.IndexSearchResult, error) {
	var res struct {
		Mode       string `json:"mode"`
		EmbedModel string `json:"embed_model"`
		Hits       []struct {
			Path      string  `json:"path"`
			Symbol    string  `json:"symbol"`
			Kind      string  `json:"kind"`
			StartLine int     `json:"start_line"`
			EndLine   int     `json:"end_line"`
			Score     float64 `json:"score"`
			Snippet   string  `json:"snippet"`
		} `json:"hits"`
	}
	if err := d.current().Call(ctx, "index.search", map[string]any{
		wireFieldRootPath: rootPath,
		"query":           query,
		"top_k":           topK,
	}, &res); err != nil {
		return ports.IndexSearchResult{}, err
	}
	hits := make([]ports.IndexSearchHit, 0, len(res.Hits))
	for _, h := range res.Hits {
		hits = append(hits, ports.IndexSearchHit{
			Path:      h.Path,
			Symbol:    h.Symbol,
			Kind:      h.Kind,
			StartLine: h.StartLine,
			EndLine:   h.EndLine,
			Score:     h.Score,
			Snippet:   h.Snippet,
		})
	}
	return ports.IndexSearchResult{
		Mode:       res.Mode,
		EmbedModel: res.EmbedModel,
		Hits:       hits,
	}, nil
}

// IndexClear calls `index.clear` (API §5.63).
func (d *Daemon) IndexClear(ctx context.Context, rootPath string) (bool, error) {
	var res struct {
		Deleted bool `json:"deleted"`
	}
	if err := d.current().Call(ctx, "index.clear", map[string]any{wireFieldRootPath: rootPath}, &res); err != nil {
		return false, err
	}
	return res.Deleted, nil
}
