package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

type fakeIndexDaemon struct {
	*fakeDaemon
	roots     []ports.IndexRootStatus
	built     int
	cleared   int
	lastQuery string
}

func (f *fakeIndexDaemon) IndexStatus(_ context.Context, _ string) ([]ports.IndexRootStatus, error) {
	out := make([]ports.IndexRootStatus, len(f.roots))
	copy(out, f.roots)
	return out, nil
}

func (f *fakeIndexDaemon) IndexBuild(_ context.Context, rootPath string, _ bool) (ports.IndexBuildStats, error) {
	f.built++
	r := ports.IndexRootStatus{
		ID:         "idx_01",
		RootPath:   rootPath,
		State:      "ready",
		Mode:       "hybrid",
		EmbedModel: "ollama/nomic-embed-text",
		FileCount:  5,
		ChunkCount: 18,
	}
	f.roots = []ports.IndexRootStatus{r}
	return ports.IndexBuildStats{
		Root:          r,
		FilesAdded:    5,
		ChunksIndexed: 18,
		DurationMs:    40,
	}, nil
}

func (f *fakeIndexDaemon) IndexSearch(_ context.Context, _, query string, _ int) (ports.IndexSearchResult, error) {
	f.lastQuery = query
	return ports.IndexSearchResult{
		Mode:       "hybrid",
		EmbedModel: "ollama/nomic-embed-text",
		Hits: []ports.IndexSearchHit{
			{
				Path:      "internal/trust.go",
				Symbol:    "VerifyPin",
				Kind:      "func",
				StartLine: 10,
				EndLine:   20,
				Score:     0.0328,
				Snippet:   "func VerifyPin() {}",
			},
		},
	}, nil
}

func (f *fakeIndexDaemon) IndexClear(_ context.Context, _ string) (bool, error) {
	f.cleared++
	f.roots = nil
	return true, nil
}

func TestUmbralCodeIndexOverlayAndSearch_REQ_IDX_006(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	fd := &fakeIndexDaemon{fakeDaemon: h.daemon}
	h.m.daemon = fd
	h.m.agent.threadID = "thr_main"
	h.m.agent.mode = true
	h.m.agent.open = true

	// 1. Open `/index` via slash command.
	h.m.agent.setInput("/index")
	if cmd := h.m.sendInput(); cmd != nil {
		h.step(cmd())
	}
	if !h.m.IndexOverlayOpen() {
		t.Fatal("/index did not open Semantic Index overlay")
	}

	// 2. Press [b] to build index.
	cmd := h.m.handleIndexViewKey(tea.KeyPressMsg{Code: 'b', Text: "b"})
	if cmd == nil {
		t.Fatal("expected build cmd on [b]")
	}
	h.step(cmd())
	if fd.built != 1 {
		t.Fatalf("built = %d, want 1", fd.built)
	}
	rendered := strings.Join(h.m.renderIndexViewLines(100, 28), "\n")
	if !strings.Contains(rendered, "hybrid") || !strings.Contains(rendered, "18 chunks") {
		t.Fatalf("missing build status in /index overlay:\n%s", rendered)
	}

	// 3. Press [/], type query, press Enter -> search renders ranked hit.
	_ = h.m.handleIndexViewKey(tea.KeyPressMsg{Code: '/', Text: "/"})
	for _, r := range "digest pin" {
		_ = h.m.handleIndexViewKey(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	searchCmd := h.m.handleIndexViewKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if searchCmd == nil {
		t.Fatal("expected search cmd on Enter")
	}
	h.step(searchCmd())
	if fd.lastQuery != "digest pin" {
		t.Fatalf("lastQuery = %q, want %q", fd.lastQuery, "digest pin")
	}
	rendered = strings.Join(h.m.renderIndexViewLines(100, 28), "\n")
	if !strings.Contains(rendered, "internal/trust.go:10-20 (VerifyPin, func)") {
		t.Fatalf("missing search hit in /index overlay:\n%s", rendered)
	}

	// 4. Press [c] to clear index, then [Esc] to close.
	clearCmd := h.m.handleIndexViewKey(tea.KeyPressMsg{Code: 'c', Text: "c"})
	if clearCmd == nil {
		t.Fatal("expected clear cmd on [c]")
	}
	h.step(clearCmd())
	if fd.cleared != 1 {
		t.Fatalf("cleared = %d, want 1", fd.cleared)
	}
	_ = h.m.handleIndexViewKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	if h.m.IndexOverlayOpen() {
		t.Fatal("Esc did not close /index overlay")
	}
}
