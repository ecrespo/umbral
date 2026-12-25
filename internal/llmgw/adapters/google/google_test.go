package google

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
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

func TestGoogleGeminiEchoesThoughtSignatureOnToolCalls_REQ_LLM_010(t *testing.T) {
	t.Parallel()

	realSig := "sig-real-123"
	realSigB64 := base64.StdEncoding.EncodeToString([]byte(realSig))
	skipSigB64 := base64.StdEncoding.EncodeToString([]byte("skip_thought_signature_validator"))

	var reqBodies []string
	callNum := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, ":streamGenerateContent") {
			http.NotFound(w, r)
			return
		}
		body, _ := io.ReadAll(r.Body)
		reqBodies = append(reqBodies, string(body))
		callNum++
		w.Header().Set("Content-Type", "text/event-stream")
		if callNum == 1 {
			_, _ = fmt.Fprintf(w,
				"data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"functionCall\":{\"id\":\"fc_1\",\"name\":\"list_dir\",\"args\":{\"path\":\".\"}},\"thoughtSignature\":%q}]},\"finishReason\":\"STOP\"}]}\n\n",
				realSigB64,
			)
			return
		}
		_, _ = fmt.Fprint(w,
			"data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"empty dir\"}]},\"finishReason\":\"STOP\"}]}\n\n",
		)
	}))
	defer srv.Close()

	p, err := New(Config{
		ID:         "gemini",
		BaseURL:    srv.URL,
		APIKey:     domain.NewAPIKey("AIzaSyTestKey1234567890123456789012345"),
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// Step 1: capture thought_signature emitted with Gemini 3.x functionCall.
	seq, err := p.Stream(t.Context(), domain.Request{
		Model:    "gemini-3.5-flash-lite",
		Messages: []domain.Message{{Role: domain.RoleUser, Text: "what files are here?"}},
	})
	if err != nil {
		t.Fatalf("Stream step 1: %v", err)
	}
	var gotCall domain.ToolCall
	for ev, err := range seq {
		if err != nil {
			t.Fatalf("step 1 err: %v", err)
		}
		if ev.Kind == domain.EventToolCall {
			gotCall = ev.ToolCall
		}
	}
	if gotCall.Name != "list_dir" || gotCall.ThoughtSignature != realSigB64 {
		t.Fatalf("got tool call = %+v, want ThoughtSignature=%q", gotCall, realSigB64)
	}

	// Step 2: echo captured thought_signature on the follow-up request.
	seq2, err := p.Stream(t.Context(), domain.Request{
		Model: "gemini-3.5-flash-lite",
		Messages: []domain.Message{
			{Role: domain.RoleUser, Text: "what files are here?"},
			{Role: domain.RoleAssistant, ToolCalls: []domain.ToolCall{gotCall}},
			{Role: domain.RoleTool, ToolCallID: gotCall.ID, ToolName: gotCall.Name, Text: "[]"},
		},
	})
	if err != nil {
		t.Fatalf("Stream step 2: %v", err)
	}
	for _, err := range seq2 {
		if err != nil {
			t.Fatalf("step 2 err: %v", err)
		}
	}
	if len(reqBodies) < 2 || !strings.Contains(reqBodies[1], realSigB64) {
		t.Fatalf("step 2 request body missing echoed thoughtSignature %q:\n%s", realSigB64, reqBodies[1])
	}

	// Step 3: replayed assistant tool call without a stored signature gets Google's sentinel.
	seq3, err := p.Stream(t.Context(), domain.Request{
		Model: "gemini-3.5-flash-lite",
		Messages: []domain.Message{
			{Role: domain.RoleUser, Text: "earlier turn"},
			{Role: domain.RoleAssistant, ToolCalls: []domain.ToolCall{{ID: "old_1", Name: "list_dir", Input: "{}"}}},
			{Role: domain.RoleTool, ToolCallID: "old_1", ToolName: "list_dir", Text: "[]"},
			{Role: domain.RoleUser, Text: "now summarize"},
		},
	})
	if err != nil {
		t.Fatalf("Stream step 3: %v", err)
	}
	for _, err := range seq3 {
		if err != nil {
			t.Fatalf("step 3 err: %v", err)
		}
	}
	if len(reqBodies) < 3 || !strings.Contains(reqBodies[2], skipSigB64) {
		t.Fatalf("step 3 request body missing fallback thoughtSignature %q:\n%s", skipSigB64, reqBodies[2])
	}
}

func TestGoogleGeminiReasoningModelsRequestIncludeThoughts_REQ_LLM_010(t *testing.T) {
	t.Parallel()

	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1beta/models":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"models": []map[string]any{
					{"name": "models/gemini-4-hydrogen", "supportedGenerationMethods": []string{"generateContent"}},
					{"name": "models/gemini-2.0-flash", "supportedGenerationMethods": []string{"generateContent"}},
					{"name": "models/gemma-3-27b-it", "supportedGenerationMethods": []string{"generateContent"}},
				},
			})
		case strings.Contains(r.URL.Path, ":streamGenerateContent"):
			raw, _ := io.ReadAll(r.Body)
			bodies = append(bodies, string(raw))
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"ok\"}]},\"finishReason\":\"STOP\"}]}\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p, err := New(Config{
		ID:         "gemini",
		BaseURL:    srv.URL,
		APIKey:     domain.NewAPIKey("AIzaSyTestKey1234567890123456789012345"),
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	models, err := p.Models(t.Context())
	if err != nil || len(models) != 3 {
		t.Fatalf("Models = %+v, err=%v", models, err)
	}
	byID := map[string]domain.Model{}
	for _, m := range models {
		byID[m.ID] = m
	}
	if !byID["gemini/gemini-4-hydrogen"].Caps.Reasoning {
		t.Errorf("expected gemini-4-hydrogen Caps.Reasoning=true")
	}
	if byID["gemini/gemini-2.0-flash"].Caps.Reasoning {
		t.Errorf("expected gemini-2.0-flash Caps.Reasoning=false")
	}
	if byID["gemini/gemma-3-27b-it"].Caps.Reasoning {
		t.Errorf("expected gemma-3-27b-it Caps.Reasoning=false")
	}

	// Reasoning Gemini model requests includeThoughts:true so thinking deltas stream immediately.
	seq1, err := p.Stream(t.Context(), domain.Request{
		Model:    "gemini-4-hydrogen",
		Messages: []domain.Message{{Role: domain.RoleUser, Text: "build slides"}},
	})
	if err != nil {
		t.Fatalf("Stream reasoning: %v", err)
	}
	for _, err := range seq1 {
		if err != nil {
			t.Fatalf("stream1 err: %v", err)
		}
	}
	// Non-reasoning Gemma model must NOT send thinkingConfig.
	seq2, err := p.Stream(t.Context(), domain.Request{
		Model:    "gemma-3-27b-it",
		Messages: []domain.Message{{Role: domain.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("Stream gemma: %v", err)
	}
	for _, err := range seq2 {
		if err != nil {
			t.Fatalf("stream2 err: %v", err)
		}
	}
	if len(bodies) != 2 {
		t.Fatalf("got %d request bodies, want 2", len(bodies))
	}
	if !strings.Contains(bodies[0], `"includeThoughts":true`) {
		t.Fatalf("gemini-4-hydrogen request missing includeThoughts:true:\n%s", bodies[0])
	}
	if strings.Contains(bodies[1], `"thinkingConfig"`) {
		t.Fatalf("gemma-3-27b-it request unexpectedly carried thinkingConfig:\n%s", bodies[1])
	}
}
