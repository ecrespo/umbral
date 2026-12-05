package google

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

func TestGoogleGeminiAdapterSupportsAPIKeyAndOAuth_REQ_LLM_010(t *testing.T) {
	t.Parallel()

	var gotAPIKey, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAPIKey = r.Header.Get("x-goog-api-key")
		gotAuth = r.Header.Get("Authorization")
		switch {
		case r.URL.Path == "/v1beta/models":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"models": []map[string]any{
					{
						"name":                       "models/gemini-2.5-pro",
						"inputTokenLimit":            1048576,
						"supportedGenerationMethods": []string{"generateContent"},
					},
					{
						"name":                       "models/embedding-001",
						"supportedGenerationMethods": []string{"embedContent"},
					},
				},
			})
		case strings.Contains(r.URL.Path, ":streamGenerateContent"):
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w,
				"data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"hello gemini\"}]},\"finishReason\":\"STOP\"}],\"usageMetadata\":{\"promptTokenCount\":4,\"candidatesTokenCount\":2,\"totalTokenCount\":6}}\n\n",
			)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// 1. API key mode sends x-goog-api-key on discovery.
	pKey, err := New(Config{
		ID:         "gemini",
		BaseURL:    srv.URL,
		APIKey:     domain.NewAPIKey("AIzaSyTestKey1234567890123456789012345"),
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("New(APIKey): %v", err)
	}
	models, err := pKey.Models(t.Context())
	if err != nil || len(models) != 1 || models[0].ID != "gemini/gemini-2.5-pro" || models[0].Caps.ContextWindow != 1048576 {
		t.Fatalf("Models = %+v, err=%v", models, err)
	}
	if gotAPIKey != "AIzaSyTestKey1234567890123456789012345" {
		t.Fatalf("x-goog-api-key = %q", gotAPIKey)
	}

	// 2. OAuth TokenSource sends Authorization: Bearer and streams Gemini response.
	pOAuth, err := New(Config{
		ID:      "gemini",
		BaseURL: srv.URL,
		TokenSource: func(context.Context) (string, error) {
			return "ya29.google-oauth-tok", nil
		},
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("New(OAuth): %v", err)
	}
	seq, err := pOAuth.Stream(t.Context(), domain.Request{
		Model:    "gemini-2.5-pro",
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
	if text.String() != "hello gemini" {
		t.Fatalf("stream text = %q, want %q", text.String(), "hello gemini")
	}
	if gotAuth != "Bearer ya29.google-oauth-tok" || gotAPIKey != "" {
		t.Fatalf("OAuth headers: Authorization=%q x-goog-api-key=%q", gotAuth, gotAPIKey)
	}
}
