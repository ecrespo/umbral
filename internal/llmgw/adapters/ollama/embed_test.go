package ollama

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ecrespo/umbral/internal/llmgw/domain"
)

func TestProviderEmbedWireFormat_REQ_IDX_002(t *testing.T) {
	t.Parallel()
	var sawModel string
	var sawInput []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/embed" {
			http.NotFound(w, r)
			return
		}
		var body struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		sawModel = body.Model
		sawInput = body.Input
		_, _ = w.Write([]byte(`{"embeddings":[[0.6,0.8],[1.0,0.0]],"prompt_eval_count":9}`))
	}))
	defer srv.Close()

	p, err := New(Config{ID: "ollama", BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := p.Embed(context.Background(), domain.EmbedRequest{
		Model:  "nomic-embed-text",
		Inputs: []string{"alpha", "beta"},
	})
	if err != nil {
		t.Fatalf("Embed: %v", err)
	}
	if sawModel != "nomic-embed-text" || len(sawInput) != 2 || len(resp.Vectors) != 2 || resp.InputTokens != 9 {
		t.Fatalf("unexpected ollama embed result: model=%q input=%+v resp=%+v", sawModel, sawInput, resp)
	}
}
