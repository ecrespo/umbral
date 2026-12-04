package openai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/llmgw/domain"
)

func TestOpenAIAdapterStreamsAndDiscovers_REQ_LLM_010(t *testing.T) {
	t.Parallel()

	var gotAuth, gotOrg string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotOrg = r.Header.Get("OpenAI-Organization")
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": "gpt-4o"}},
			})
		case "/v1/chat/completions":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w,
				"data: {\"id\":\"chatcmpl-1\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"gpt-4o\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"hello openai\"},\"finish_reason\":null}]}\n\n"+
					"data: {\"id\":\"chatcmpl-1\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"gpt-4o\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":4,\"completion_tokens\":2,\"total_tokens\":6}}\n\n"+
					"data: [DONE]\n\n",
			)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p, err := New(Config{
		ID:      "openai",
		BaseURL: srv.URL + "/v1",
		TokenSource: func(context.Context) (string, error) {
			return "oauth-openai-tok-7", nil
		},
		Options:    map[string]any{"organization": "org_umbral"},
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	models, err := p.Models(t.Context())
	if err != nil || len(models) != 1 || models[0].ID != "openai/gpt-4o" {
		t.Fatalf("Models = %+v, err=%v", models, err)
	}
	if gotAuth != "Bearer oauth-openai-tok-7" {
		t.Fatalf("discovery Authorization = %q", gotAuth)
	}

	seq, err := p.Stream(t.Context(), domain.Request{
		Model:    "gpt-4o",
		Messages: []domain.Message{{Role: domain.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	var text strings.Builder
	for chunk, err := range seq {
		if err != nil {
			t.Fatalf("stream error: %v", err)
		}
		text.WriteString(chunk.Text)
	}
	if text.String() != "hello openai" {
		t.Fatalf("stream text = %q, want %q", text.String(), "hello openai")
	}
	if gotOrg != "org_umbral" {
		t.Fatalf("OpenAI-Organization = %q, want org_umbral", gotOrg)
	}
}
