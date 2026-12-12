package main

import (
	"context"

	"github.com/ecrespo/umbral/internal/bus"
	"github.com/ecrespo/umbral/internal/config"
	"github.com/ecrespo/umbral/internal/llmgw"
	"github.com/ecrespo/umbral/internal/semindex"
	"github.com/ecrespo/umbral/internal/semindex/adapters/chunker"
	"github.com/ecrespo/umbral/internal/semindex/adapters/sqlstore"
	"github.com/ecrespo/umbral/internal/semindex/adapters/walker"
	semindexdomain "github.com/ecrespo/umbral/internal/semindex/domain"
	"github.com/ecrespo/umbral/internal/store"
	toolsports "github.com/ecrespo/umbral/internal/tools/ports"
)

type routerEmbedAdapter struct {
	router *llmgw.Router
}

func (a routerEmbedAdapter) Embed(ctx context.Context, inputs []string, localOnly bool) (string, [][]float32, error) {
	if a.router == nil {
		return "", nil, nil
	}
	resp, err := a.router.Embed(ctx, llmgw.EmbedCall{
		Inputs:    inputs,
		LocalOnly: localOnly,
	})
	if err != nil {
		return "", nil, err
	}
	return resp.Model, resp.Vectors, nil
}

type funcRedactor func(string) string

func (f funcRedactor) RedactText(s string) string {
	if f == nil {
		return s
	}
	return f(s)
}

func newSemIndexService(
	db *store.Store,
	eventBus *bus.Bus,
	router *llmgw.Router,
	cfg config.SemanticIndex,
	protected []string,
	redact func(string) string,
) (*semindex.Service, error) {
	return semindex.NewService(semindex.Config{
		Enabled:               cfg.Enabled,
		AllowRemoteEmbeddings: cfg.AllowRemoteEmbeddings,
		MaxFileBytes:          cfg.MaxFileBytes,
		MaxChunksPerRoot:      cfg.MaxChunksPerRoot,
		ChunkLines:            cfg.ChunkLines,
		ChunkOverlapLines:     cfg.ChunkOverlapLines,
		ProtectedDirs:         protected,
		Store:                 sqlstore.New(db.DB()),
		Walker:                walker.New(),
		Chunker:               chunker.New(),
		Embedder:              routerEmbedAdapter{router: router},
		Redactor:              funcRedactor(redact),
		Bus:                   eventBus,
	})
}

type toolSemanticSearchAdapter struct {
	svc *semindex.Service
}

func (a toolSemanticSearchAdapter) Search(ctx context.Context, opts toolsports.SemanticSearchOptions) (toolsports.SemanticSearchResult, error) {
	res, err := a.svc.Search(ctx, semindexdomain.SearchOptions{
		RootPath:   opts.RootPath,
		Query:      opts.Query,
		TopK:       opts.TopK,
		PathPrefix: opts.PathPrefix,
		Kind:       opts.Kind,
	})
	if err != nil {
		return toolsports.SemanticSearchResult{}, err
	}
	hits := make([]toolsports.SemanticSearchHit, len(res.Hits))
	for i, h := range res.Hits {
		hits[i] = toolsports.SemanticSearchHit{
			Path:      h.Path,
			Symbol:    h.Symbol,
			Kind:      h.Kind,
			StartLine: h.StartLine,
			EndLine:   h.EndLine,
			Score:     h.Score,
			Snippet:   h.Snippet,
		}
	}
	return toolsports.SemanticSearchResult{
		Mode:       res.Mode,
		EmbedModel: res.EmbedModel,
		Hits:       hits,
	}, nil
}
