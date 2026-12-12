package openaicompat

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ecrespo/umbral/internal/llmgw/domain"
)

func TestProviderEmbedReordersIndices_REQ_IDX_002(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/embeddings" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"index":1,"embedding":[0.0,1.0]},{"index":0,"embedding":[1.0,0.0]}],"usage":{"prompt_tokens":7}}`))
	}))
	defer srv.Close()

	p, err := New(Config{ID: "llamacpp", BaseURL: srv.URL + "/v1"})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := p.Embed(context.Background(), domain.EmbedRequest{
		Model:  "bge-small",
		Inputs: []string{"first", "second"},
	})
	if err != nil {
		t.Fatalf("Embed: %v", err)
	}
	if len(resp.Vectors) != 2 || resp.Vectors[0][0] != 1.0 || resp.Vectors[1][1] != 1.0 || resp.InputTokens != 7 {
		t.Fatalf("unexpected openaicompat embed result: %+v", resp)
	}
}
