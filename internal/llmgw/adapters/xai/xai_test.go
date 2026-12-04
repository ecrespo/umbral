package xai

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/llmgw/domain"
)

func TestXAIAdapterStreamsGrokAndLogsEgress_REQ_LLM_010(t *testing.T) {
	t.Parallel()

	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": "grok-3"}},
			})
		case "/v1/chat/completions":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w,
				"data: {\"id\":\"chatcmpl-x1\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"grok-3\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"hello grok\"},\"finish_reason\":null}]}\n\n"+
					"data: {\"id\":\"chatcmpl-x1\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"grok-3\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n"+
					"data: [DONE]\n\n",
			)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p, err := New(Config{
		ID:         "grok",
		BaseURL:    srv.URL + "/v1",
		APIKey:     domain.NewAPIKey("xai-1234567890abcdefghijklmnop"),
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if strings.Contains(fmt.Sprintf("%+v", p), "xai-123456") {
		t.Fatal("Format leaked xAI API key")
	}

	models, err := p.Models(t.Context())
	if err != nil || len(models) != 1 || models[0].ID != "grok/grok-3" {
		t.Fatalf("Models = %+v, err=%v", models, err)
	}
	if gotAuth != "Bearer xai-1234567890abcdefghijklmnop" {
		t.Fatalf("Authorization = %q", gotAuth)
	}

	seq, err := p.Stream(t.Context(), domain.Request{
		Model:    "grok-3",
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
	if text.String() != "hello grok" {
		t.Fatalf("stream text = %q, want %q", text.String(), "hello grok")
	}
}
