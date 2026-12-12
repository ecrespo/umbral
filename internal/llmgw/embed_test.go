package llmgw

import (
	"context"
	"errors"
	"iter"
	"strings"
	"testing"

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

	localEmbed := &fakeEmbedProvider{
		id: "ollama", local: true,
		models: []domain.Model{{ID: "ollama/nomic-embed-text", Provider: "ollama", Local: true, Health: domain.HealthOK}},
		vecs:   [][]float32{{0.6, 0.8}, {1.0, 0.0}},
	}
	remoteEmbed := &fakeEmbedProvider{
		id: "remote", local: false,
		models: []domain.Model{{ID: "remote/text-embed", Provider: "remote", Local: false, Health: domain.HealthOK}},
		vecs:   [][]float32{{0.1, 0.9}},
	}
	ms := newMemStore()
	cat := NewCatalog(ms, nil)
	cat.Configure(false, []Entry{
		{ID: "ollama", Provider: localEmbed, Health: domain.HealthOK},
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

	// LocalOnly = true MUST skip remote/text-embed and use ollama/nomic-embed-text with redaction.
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
	if len(localEmbed.gotInputs) != 1 || len(localEmbed.gotInputs[0]) != 2 ||
		strings.Contains(localEmbed.gotInputs[0][0], "sk-secret-123") ||
		!strings.Contains(localEmbed.gotInputs[0][0], "[REDACTED]") {
		t.Fatalf("redaction failed before embed: %+v", localEmbed.gotInputs)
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
