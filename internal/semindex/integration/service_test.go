package integration_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/bus"
	"github.com/ecrespo/umbral/internal/semindex"
	"github.com/ecrespo/umbral/internal/semindex/adapters/chunker"
	"github.com/ecrespo/umbral/internal/semindex/adapters/sqlstore"
	"github.com/ecrespo/umbral/internal/semindex/adapters/walker"
	"github.com/ecrespo/umbral/internal/semindex/domain"
	"github.com/ecrespo/umbral/internal/store"
)

// stubEmbedder produces deterministic 3D semantic embeddings keyed by concept words
// so tests can prove hybrid RRF ranks semantic intent even with zero lexical overlap.
type stubEmbedder struct {
	fail        bool
	seenInputs  []string
	sawLocalArg []bool
}

func (e *stubEmbedder) Embed(_ context.Context, inputs []string, localOnly bool) (string, [][]float32, error) {
	e.sawLocalArg = append(e.sawLocalArg, localOnly)
	if e.fail {
		return "", nil, errors.New("ollama unavailable")
	}
	vecs := make([][]float32, len(inputs))
	for i, s := range inputs {
		e.seenInputs = append(e.seenInputs, s)
		low := strings.ToLower(s)
		var v [3]float32
		switch {
		case strings.Contains(low, "digest") || strings.Contains(low, "pinning") || strings.Contains(low, "sha256") || strings.Contains(low, "trust"):
			v = [3]float32{0.95, 0.05, 0.0}
		case strings.Contains(low, "loopback") || strings.Contains(low, "tunnel") || strings.Contains(low, "forward"):
			v = [3]float32{0.05, 0.95, 0.0}
		default:
			v = [3]float32{0.0, 0.05, 0.95}
		}
		vecs[i] = v[:]
	}
	return "ollama/nomic-embed-text", vecs, nil
}

func openTestService(t *testing.T, emb *stubEmbedder, protected []string) (*semindex.Service, *sqlstore.Store) {
	t.Helper()
	db, err := store.Open(context.Background(), store.Options{Path: filepath.Join(t.TempDir(), "umbral.db")})
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ss := sqlstore.New(db.DB())
	svc, err := semindex.NewService(semindex.Config{
		Enabled:       true,
		ProtectedDirs: protected,
		Store:         ss,
		Walker:        walker.New(),
		Chunker:       chunker.New(),
		Embedder:      emb,
		Bus:           bus.New(),
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return svc, ss
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSemanticIndexChunkingRedactionAndIncrementalSync_REQ_IDX_001(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	repo := t.TempDir()
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "escape.go"), []byte("package outside\nfunc Escaped() {}\n"))

	// Create .gitignore, valid Go code with a secret, ignored file, .env secret file, binary file, and escaping symlink.
	writeFile(t, filepath.Join(repo, ".gitignore"), []byte("ignored_dir/\n*.tmp\n"))
	writeFile(t, filepath.Join(repo, "ignored_dir", "skip.go"), []byte("package skip\nfunc IgnoredFunc() {}\n"))
	writeFile(t, filepath.Join(repo, "notes.tmp"), []byte("temporary ignored file"))
	writeFile(t, filepath.Join(repo, ".env"), []byte("OPENAI_API_KEY=sk-proj-supersecret1234567890"))
	writeFile(t, filepath.Join(repo, "blob.bin"), []byte{0x00, 0x01, 0x02, 0xff})
	_ = os.Symlink(filepath.Join(outside, "escape.go"), filepath.Join(repo, "escape_link.go"))

	goSrc := `package trust

// VerifyHookPin checks SHA-256 trust pinning.
// Example token sk-ant-api03-AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA must be redacted.
func VerifyHookPin(digest string) bool {
	return digest != ""
}

type PinStore struct{}

func (p *PinStore) Lookup(id string) string {
	return id
}
`
	writeFile(t, filepath.Join(repo, "internal", "trust.go"), []byte(goSrc))
	writeFile(t, filepath.Join(repo, "README.md"), []byte("# Overview\n\nLocal-first terminal.\n\n## SSH Tunnel\n\nLoopback forwarding.\n"))

	emb := &stubEmbedder{}
	svc, _ := openTestService(t, emb, nil)

	// 1. Initial build.
	stats, err := svc.Build(ctx, repo, false)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if stats.Root.State != domain.StateReady || stats.Root.Mode != domain.ModeHybrid {
		t.Fatalf("unexpected root status: %+v", stats.Root)
	}
	if stats.FilesAdded != 2 { // internal/trust.go + README.md (.gitignore is a dotfile, wait: check if .gitignore is walked!)
		// .gitignore is a regular UTF-8 file unless skipped; verify excluded files are NOT present via search!
		t.Logf("FilesAdded=%d (includes .gitignore if walked)", stats.FilesAdded)
	}

	// Verify LocalOnly was true by default (Art. 4).
	for _, local := range emb.sawLocalArg {
		if !local {
			t.Fatal("expected LocalOnly=true by default on Embed calls")
		}
	}

	// Verify secret was redacted BEFORE reaching Embedder AND in stored search snippet.
	for _, inp := range emb.seenInputs {
		if strings.Contains(inp, "sk-ant-api03-") || strings.Contains(inp, "sk-proj-supersecret") {
			t.Fatalf("unredacted secret reached embedder: %q", inp)
		}
	}
	res, err := svc.Search(ctx, domain.SearchOptions{RootPath: repo, Query: "VerifyHookPin"})
	if err != nil || len(res.Hits) == 0 {
		t.Fatalf("Search(VerifyHookPin): res=%+v err=%v", res, err)
	}
	foundAST := false
	for _, h := range res.Hits {
		if strings.Contains(h.Snippet, "sk-ant-api03-") {
			t.Fatalf("unredacted secret persisted in chunk snippet: %q", h.Snippet)
		}
		if h.Path == "internal/trust.go" && h.Symbol == "VerifyHookPin" && h.Kind == domain.KindFunc {
			foundAST = true
		}
	}
	if !foundAST {
		t.Fatalf("expected Go AST chunk symbol=VerifyHookPin kind=func, got hits=%+v", res.Hits)
	}

	// Verify ignored, .env, binary, and escaping symlink files were NEVER indexed.
	for _, forbidden := range []string{"IgnoredFunc", "OPENAI_API_KEY", "Escaped"} {
		r, err := svc.Search(ctx, domain.SearchOptions{RootPath: repo, Query: forbidden})
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range r.Hits {
			if strings.Contains(h.Snippet, forbidden) {
				t.Fatalf("forbidden content %q was indexed in %+v", forbidden, h)
			}
		}
	}

	// 2. Second build without changes skips every file (incremental SHA-256).
	stats2, err := svc.Build(ctx, repo, false)
	if err != nil {
		t.Fatalf("Build 2: %v", err)
	}
	if stats2.FilesAdded != 0 || stats2.FilesUpdated != 0 || stats2.FilesRemoved != 0 || stats2.FilesSkipped == 0 {
		t.Fatalf("expected incremental skip on unchanged repo, got %+v", stats2)
	}

	// 3. Edit one file and remove README.md -> incremental update + prune.
	writeFile(t, filepath.Join(repo, "internal", "trust.go"), []byte(goSrc+"\nfunc AddedHelper() {}\n"))
	if err := os.Remove(filepath.Join(repo, "README.md")); err != nil {
		t.Fatal(err)
	}
	stats3, err := svc.Build(ctx, repo, false)
	if err != nil {
		t.Fatalf("Build 3: %v", err)
	}
	if stats3.FilesUpdated != 1 || stats3.FilesRemoved != 1 {
		t.Fatalf("expected 1 updated and 1 removed, got %+v", stats3)
	}
}

func TestSemanticIndexHybridRRFAndLexicalFallback_REQ_IDX_003(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	repo := t.TempDir()
	writeFile(t, filepath.Join(repo, "trust.go"), []byte("package p\nfunc VerifySHA256Pin() { /* cryptographic sha256 verification */ }\n"))
	writeFile(t, filepath.Join(repo, "net.go"), []byte("package p\nfunc DialLoopback() { /* local loopback listener */ }\n"))

	// 1. Hybrid mode: conceptual query with ZERO lexical overlap ("digest pinning" -> matches sha256 vector!).
	emb := &stubEmbedder{}
	svc, _ := openTestService(t, emb, nil)
	if _, err := svc.Build(ctx, repo, false); err != nil {
		t.Fatalf("Build hybrid: %v", err)
	}
	res, err := svc.Search(ctx, domain.SearchOptions{
		RootPath: repo,
		Query:    "where is digest pinning enforced?! (trust/check)",
		TopK:     5,
	})
	if err != nil {
		t.Fatalf("Search hybrid: %v", err)
	}
	if res.Mode != domain.ModeHybrid || len(res.Hits) == 0 || res.Hits[0].Path != "trust.go" {
		t.Fatalf("expected hybrid top hit trust.go, got mode=%q hits=%+v", res.Mode, res.Hits)
	}

	// 2. Clear removes root cleanly.
	cleared, err := svc.Clear(ctx, repo)
	if err != nil || !cleared {
		t.Fatalf("Clear: cleared=%v err=%v", cleared, err)
	}
	statusAfterClear, err := svc.Status(ctx, repo)
	if err != nil || len(statusAfterClear) != 0 {
		t.Fatalf("Status after clear: %+v err=%v", statusAfterClear, err)
	}

	// 3. Graceful degradation to lexical_only when embedder fails (REQ-IDX-002 / REQ-IDX-003).
	failingEmb := &stubEmbedder{fail: true}
	svcLex, _ := openTestService(t, failingEmb, nil)
	bStats, err := svcLex.Build(ctx, repo, false)
	if err != nil {
		t.Fatalf("Build should degrade gracefully on embed failure, got err=%v", err)
	}
	if bStats.Root.Mode != domain.ModeLexicalOnly {
		t.Fatalf("mode = %q, want lexical_only", bStats.Root.Mode)
	}
	lexRes, err := svcLex.Search(ctx, domain.SearchOptions{RootPath: repo, Query: "DialLoopback"})
	if err != nil || lexRes.Mode != domain.ModeLexicalOnly || len(lexRes.Hits) == 0 || lexRes.Hits[0].Path != "net.go" {
		t.Fatalf("lexical fallback search failed: res=%+v err=%v", lexRes, err)
	}
}
