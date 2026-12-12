package llmgw

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/llmgw/adapters/ollama"
	"github.com/ecrespo/umbral/internal/llmgw/adapters/openaicompat"
	"github.com/ecrespo/umbral/internal/llmgw/domain"
)

type fakeEmbedProvider struct {
	id        string
	local     bool
	models    []domain.Model
	gotInputs [][]string
	vecs      [][]float32
	err       error
}

func (f *fakeEmbedProvider) ID() string                                     { return f.id }
func (f *fakeEmbedProvider) Local() bool                                    { return f.local }
func (f *fakeEmbedProvider) Models(context.Context) ([]domain.Model, error) { return f.models, nil }

func (f *fakeEmbedProvider) Stream(context.Context, domain.Request) (iter.Seq2[domain.Event, error], error) {
	return nil, domain.ErrUnsupported
}

func (f *fakeEmbedProvider) Embed(_ context.Context, req domain.EmbedRequest) (domain.EmbedResponse, error) {
	f.gotInputs = append(f.gotInputs, append([]string(nil), req.Inputs...))
	if f.err != nil {
		return domain.EmbedResponse{}, f.err
	}
	return domain.EmbedResponse{
		Model:       req.Model,
		Provider:    f.id,
		Vectors:     f.vecs,
		InputTokens: 12,
	}, nil
}

func TestRouterEmbedLocalOnlyDefaultOfflineAndEgress_REQ_IDX_002(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	// 1. Ollama `/api/embed` adapter test.
	var ollamaSaw []string
	ollamaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			_, _ = w.Write([]byte(`{"models":[{"name":"nomic-embed-text","capabilities":["embedding"]}]}`))
		case "/api/embed":
			var body struct {
				Model string   `json:"model"`
				Input []string `json:"input"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			ollamaSaw = body.Input
			_, _ = w.Write([]byte(`{"embeddings":[[0.6,0.8],[1.0,0.0]],"prompt_eval_count":9}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ollamaSrv.Close()

	op, err := ollama.New(ollama.Config{ID: "ollama", BaseURL: ollamaSrv.URL})
	if err != nil {
		t.Fatal(err)
	}

	// 2. OpenAI-compatible `/v1/embeddings` adapter test (index re-ordering verified).
	compatSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"bge-small"}]}`))
		case "/v1/embeddings":
			_, _ = w.Write([]byte(`{"data":[{"index":1,"embedding":[0.0,1.0]},{"index":0,"embedding":[1.0,0.0]}],"usage":{"prompt_tokens":7}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer compatSrv.Close()

	cp, err := openaicompat.New(openaicompat.Config{ID: "llamacpp", BaseURL: compatSrv.URL + "/v1"})
	if err != nil {
		t.Fatal(err)
	}
	compatResp, err := cp.Embed(ctx, domain.EmbedRequest{Model: "bge-small", Inputs: []string{"first", "second"}})
	if err != nil {
		t.Fatalf("openaicompat.Embed: %v", err)
	}
	if len(compatResp.Vectors) != 2 || compatResp.Vectors[0][0] != 1.0 || compatResp.Vectors[1][1] != 1.0 {
		t.Fatalf("unexpected compat vectors: %+v", compatResp.Vectors)
	}

	// 3. Router with local ollama + remote fake embedder: verify LocalOnly, redaction, offline, and usage.
	remoteEmbed := &fakeEmbedProvider{
		id: "remote", local: false,
		models: []domain.Model{{ID: "remote/text-embed", Provider: "remote", Local: false, Health: domain.HealthOK}},
		vecs:   [][]float32{{0.1, 0.9}},
	}
	ms := newMemStore()
	cat := NewCatalog(ms, nil)
	cat.Configure(false, []Entry{
		{ID: "ollama", Provider: op, Health: domain.HealthOK},
		{ID: "remote", Provider: remoteEmbed, Health: domain.HealthOK},
	})
	if _, err := cat.List(ctx, true); err != nil {
		t.Fatal(err)
	}

	usage := &memUsage{}
	tracer := &memTracer{}
	router, err := NewRouter(cat, RouterConfig{
		Classes: map[string][]string{
			"embed": {"remote/text-embed", "ollama/nomic-embed-text"},
		},
		Redact: func(s string) string { return strings.ReplaceAll(s, "sk-secret-123", "[REDACTED]") },
		Usage:  usage,
		Tracer: tracer,
	})
	if err != nil {
		t.Fatal(err)
	}

	// LocalOnly = true MUST skip remote/text-embed and use ollama/nomic-embed-text with redaction!
	res, err := router.Embed(ctx, EmbedCall{
		Inputs:    []string{"key=sk-secret-123", "hello world"},
		LocalOnly: true,
	})
	if err != nil {
		t.Fatalf("Embed(LocalOnly=true): %v", err)
	}
	if res.Model != "ollama/nomic-embed-text" {
		t.Fatalf("model = %q, want ollama/nomic-embed-text", res.Model)
	}
	if len(remoteEmbed.gotInputs) != 0 {
		t.Fatalf("remote provider must NOT be called when LocalOnly=true")
	}
	if len(ollamaSaw) != 2 || strings.Contains(ollamaSaw[0], "sk-secret-123") || !strings.Contains(ollamaSaw[0], "[REDACTED]") {
		t.Fatalf("redaction failed before embed: %+v", ollamaSaw)
	}
	if got := usage.all(); len(got) != 1 || got[0].ModelID != "ollama/nomic-embed-text" {
		t.Fatalf("usage records = %+v", got)
	}

	// LocalOnly = true with ONLY remote candidate MUST fail with ErrNoCandidate.
	if _, err := router.Embed(ctx, EmbedCall{
		Model:     "remote/text-embed",
		Inputs:    []string{"hello"},
		LocalOnly: true,
	}); !errors.Is(err, domain.ErrNoCandidate) {
		t.Fatalf("LocalOnly=true on remote model: err = %v, want ErrNoCandidate", err)
	}

	// LocalOnly = false with offline = false allows remote embedder.
	res, err = router.Embed(ctx, EmbedCall{
		Model:     "remote/text-embed",
		Inputs:    []string{"hello"},
		LocalOnly: false,
	})
	if err != nil || res.Model != "remote/text-embed" {
		t.Fatalf("Embed(LocalOnly=false): res=%+v err=%v", res, err)
	}

	// offline = true blocks remote embedder even when LocalOnly = false.
	cat.Configure(true, []Entry{
		{ID: "remote", Provider: remoteEmbed, Health: domain.HealthOK},
	})
	if _, err := router.Embed(ctx, EmbedCall{
		Model:     "remote/text-embed",
		Inputs:    []string{"hello"},
		LocalOnly: false,
	}); !errors.Is(err, domain.ErrNoCandidate) {
		t.Fatalf("offline=true on remote model: err = %v, want ErrNoCandidate", err)
	}
}
