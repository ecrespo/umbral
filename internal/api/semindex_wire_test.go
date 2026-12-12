package api

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/ecrespo/umbral/internal/bus"
	semindexdomain "github.com/ecrespo/umbral/internal/semindex/domain"
	semindexports "github.com/ecrespo/umbral/internal/semindex/ports"
)

type fakeSemIndexSvc struct {
	bus   *bus.Bus
	roots map[string]semindexdomain.RootStatus
}

func (f *fakeSemIndexSvc) Status(_ context.Context, rootPath string) ([]semindexdomain.RootStatus, error) {
	if rootPath != "" {
		if r, ok := f.roots[rootPath]; ok {
			return []semindexdomain.RootStatus{r}, nil
		}
		return []semindexdomain.RootStatus{}, nil
	}
	out := make([]semindexdomain.RootStatus, 0, len(f.roots))
	for _, r := range f.roots {
		out = append(out, r)
	}
	return out, nil
}

func (f *fakeSemIndexSvc) Build(_ context.Context, rootPath string, _ bool) (semindexdomain.BuildStats, error) {
	r := semindexdomain.RootStatus{
		ID:         "idx_01",
		RootPath:   rootPath,
		State:      semindexdomain.StateReady,
		Mode:       semindexdomain.ModeHybrid,
		EmbedModel: "ollama/nomic-embed-text",
		EmbedDims:  768,
		FileCount:  3,
		ChunkCount: 9,
	}
	f.roots[rootPath] = r
	if f.bus != nil {
		f.bus.Publish(semindexports.IndexUpdated{
			Event: semindexdomain.UpdatedEvent{
				RootID:     r.ID,
				RootPath:   r.RootPath,
				State:      r.State,
				Mode:       r.Mode,
				FileCount:  r.FileCount,
				ChunkCount: r.ChunkCount,
			},
		})
	}
	return semindexdomain.BuildStats{
		Root:          r,
		FilesAdded:    3,
		ChunksIndexed: 9,
		DurationMs:    42,
	}, nil
}

func (f *fakeSemIndexSvc) Search(_ context.Context, opts semindexdomain.SearchOptions) (semindexdomain.SearchResult, error) {
	return semindexdomain.SearchResult{
		Mode:       semindexdomain.ModeHybrid,
		EmbedModel: "ollama/nomic-embed-text",
		Hits: []semindexdomain.SearchHit{
			{
				Path:      "internal/trust.go",
				Symbol:    "VerifyPin",
				Kind:      semindexdomain.KindFunc,
				StartLine: 10,
				EndLine:   20,
				Score:     0.032,
				Snippet:   "func VerifyPin() {}",
			},
		},
	}, nil
}

func (f *fakeSemIndexSvc) Clear(_ context.Context, rootPath string) (bool, error) {
	_, ok := f.roots[rootPath]
	delete(f.roots, rootPath)
	return ok, nil
}

// TestIndexRPCUserOnlyAndEvents_REQ_IDX_005 verifies API §5.63 (`index.status`, `index.build`,
// `index.search`, `index.clear`), `userOnly` refusal for `index.build` and `index.clear` from an
// agent's terminal, and `index.updated` notification translation.
func TestIndexRPCUserOnlyAndEvents_REQ_IDX_005(t *testing.T) {
	t.Parallel()
	b := bus.New()
	t.Cleanup(b.Close)

	var insideAgent atomic.Bool
	svc := &fakeSemIndexSvc{bus: b, roots: map[string]semindexdomain.RootStatus{}}
	s := testServerWithConfig(t, Config{
		Bus:       b,
		SemIndex:  svc,
		AgentPeer: func(int) bool { return insideAgent.Load() },
	})

	repo := t.TempDir()
	user := dial(t, s)
	user.hello(s.Token(), ClientCLI)

	// 1. Build over wire.
	resp := user.call(1, "index.build", map[string]any{"root_path": repo})
	if resp.Error != nil {
		t.Fatalf("index.build: %+v", resp.Error)
	}
	var built indexBuildResult
	decodeAgentHookResult(t, resp.Result, &built)
	if built.Root.Mode != semindexdomain.ModeHybrid || built.FilesAdded != 3 || built.ChunksIndexed != 9 {
		t.Fatalf("unexpected build result: %+v", built)
	}

	// 2. Status and Search over wire.
	stResp := user.call(2, "index.status", map[string]any{"root_path": repo})
	if stResp.Error != nil {
		t.Fatalf("index.status: %+v", stResp.Error)
	}
	srResp := user.call(3, "index.search", map[string]any{"root_path": repo, "query": "VerifyPin", "top_k": 5})
	if srResp.Error != nil {
		t.Fatalf("index.search: %+v", srResp.Error)
	}
	var sr indexSearchResult
	decodeAgentHookResult(t, srResp.Result, &sr)
	if sr.Mode != semindexdomain.ModeHybrid || len(sr.Hits) != 1 || sr.Hits[0].Symbol != "VerifyPin" {
		t.Fatalf("unexpected search result: %+v", sr)
	}

	// 3. Agent-terminal peer is refused index.build and index.clear with PERMISSION_DENIED,
	// while read-only index.status and index.search remain open.
	insideAgent.Store(true)
	agentConn := dial(t, s)
	agentConn.hello(s.Token(), ClientCLI)
	for i, m := range []string{"index.build", "index.clear"} {
		if r := agentConn.call(10+i, m, map[string]any{"root_path": repo}); r.Error == nil || r.Error.Code != codePermissionDenied {
			t.Fatalf("%s from agent peer: got %+v, want PERMISSION_DENIED", m, r.Error)
		}
	}
	if r := agentConn.call(12, "index.status", map[string]any{"root_path": repo}); r.Error != nil {
		t.Fatalf("index.status from agent peer should succeed: %+v", r.Error)
	}
	if r := agentConn.call(13, "index.search", map[string]any{"root_path": repo, "query": "VerifyPin"}); r.Error != nil {
		t.Fatalf("index.search from agent peer should succeed: %+v", r.Error)
	}

	// 4. User clears index.
	insideAgent.Store(false)
	clResp := user.call(4, "index.clear", map[string]any{"root_path": repo})
	if clResp.Error != nil {
		t.Fatalf("index.clear: %+v", clResp.Error)
	}

	// 5. Verify notification translation produces `index.updated`.
	method, payload := toNotification(semindexports.IndexUpdated{
		Event: semindexdomain.UpdatedEvent{
			RootID: "idx_01", RootPath: repo, State: semindexdomain.StateReady,
			Mode: semindexdomain.ModeHybrid, FileCount: 3, ChunkCount: 9,
		},
	})
	if method != "index.updated" {
		t.Fatalf("method = %q, want index.updated", method)
	}
	up, ok := payload.(indexUpdatedPayload)
	if !ok || up.RootID != "idx_01" || up.ChunkCount != 9 {
		t.Fatalf("unexpected index.updated payload: %#v", payload)
	}
}
