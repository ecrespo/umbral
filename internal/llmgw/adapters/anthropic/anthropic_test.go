package anthropic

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

func TestAnthropicAdapterStreamsWithAPIKeyAndOAuth_REQ_LLM_010(t *testing.T) {
	t.Parallel()

	var gotKeyHeader, gotAuthHeader, gotVersion string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKeyHeader = r.Header.Get("x-api-key")
		gotAuthHeader = r.Header.Get("Authorization")
		gotVersion = r.Header.Get("anthropic-version")
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": "claude-sonnet-4-20250514"}},
			})
		case "/v1/messages":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w,
				"event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"model\":\"claude-sonnet-4-20250514\",\"usage\":{\"input_tokens\":5,\"output_tokens\":0}}}\n\n"+
					"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n"+
					"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"hello claude\"}}\n\n"+
					"event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n"+
					"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":3}}\n\n"+
					"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n",
			)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// 1. Static API key sends x-api-key + anthropic-version.
	pKey, err := New(Config{
		ID:         "anthropic",
		BaseURL:    srv.URL,
		APIKey:     domain.NewAPIKey("sk-ant-test-12345"),
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("New(APIKey): %v", err)
	}
	if strings.Contains(fmt.Sprintf("%+v", pKey), "sk-ant-test") {
		t.Fatal("Format leaked API key")
	}
	models, err := pKey.Models(t.Context())
	if err != nil || len(models) != 1 || models[0].ID != "anthropic/claude-sonnet-4-20250514" {
		t.Fatalf("Models = %+v, err=%v", models, err)
	}
	if gotKeyHeader != "sk-ant-test-12345" || gotVersion != "2023-06-01" {
		t.Fatalf("API key discovery headers: x-api-key=%q version=%q", gotKeyHeader, gotVersion)
	}

	// 2. OAuth TokenSource sends Authorization: Bearer and streams text cleanly.
	pOAuth, err := New(Config{
		ID:      "anthropic",
		BaseURL: srv.URL,
		TokenSource: func(context.Context) (string, error) {
			return "oauth-bearer-anthropic-99", nil
		},
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("New(OAuth): %v", err)
	}
	seq, err := pOAuth.Stream(t.Context(), domain.Request{
		Model:    "claude-sonnet-4-20250514",
		Messages: []domain.Message{{Role: domain.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	var text strings.Builder
	for chunk, err := range seq {
		if err != nil {
			t.Fatalf("stream chunk error: %v", err)
		}
		text.WriteString(chunk.Text)
	}
	if text.String() != "hello claude" {
		t.Fatalf("stream text = %q, want %q", text.String(), "hello claude")
	}
	if gotAuthHeader != "Bearer oauth-bearer-anthropic-99" || gotKeyHeader != "" {
		t.Fatalf("OAuth stream headers: Authorization=%q x-api-key=%q", gotAuthHeader, gotKeyHeader)
	}
}
