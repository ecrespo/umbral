package acpserver

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/acpserver/domain"
	"github.com/ecrespo/umbral/internal/acpserver/ports"
)

type fakeSessionBackend struct {
	created   []ports.NewSessionParams
	cancelled []string
}

func (f *fakeSessionBackend) NewSession(_ context.Context, p ports.NewSessionParams) (domain.SessionInfo, error) {
	f.created = append(f.created, p)
	return domain.SessionInfo{
		SessionID:  "thr_acp_1",
		ThreadID:   "thr_acp_1",
		Mode:       p.Mode,
		WorktreeID: "wtr_acp_1",
	}, nil
}

func (f *fakeSessionBackend) Prompt(_ context.Context, sessionID, text string, onUpdate func(domain.PromptUpdate)) (domain.PromptResult, error) {
	if onUpdate != nil {
		onUpdate(domain.PromptUpdate{SessionID: sessionID, Kind: "plan", Plan: []domain.PlanItem{{ID: "s1", Title: "Analyze", Status: "done"}}})
		onUpdate(domain.PromptUpdate{SessionID: sessionID, Kind: "tool_call", Tool: "read_file", Status: "ok"})
		onUpdate(domain.PromptUpdate{SessionID: sessionID, Kind: "agent_message_chunk", Text: "answer with TEST_REDACT_SENTINEL"})
	}
	return domain.PromptResult{
		StopReason: "end_turn",
		Output:     "final for " + text + " TEST_REDACT_SENTINEL",
		Plan:       []domain.PlanItem{{ID: "s1", Title: "Analyze", Status: "done"}},
	}, nil
}

func (f *fakeSessionBackend) Cancel(_ context.Context, sessionID string) error {
	f.cancelled = append(f.cancelled, sessionID)
	return nil
}

// TestACPServerStreamsSessionsAndEnforcesPolicyAndTraceMediation_REQ_ACPS_001 verifies
// REQ-ACPS-001 and REQ-ACPS-002:
//  1. Stdio initialize, session/new (refusing full-auto escalation), session/prompt with streaming
//     session/update notifications (plan, tool_call, agent_message_chunk) & redaction, and session/cancel.
//  2. Non-loopback HTTP bind refused; loopback HTTP enforces constant-time Bearer token auth.
func TestACPServerStreamsSessionsAndEnforcesPolicyAndTraceMediation_REQ_ACPS_001(t *testing.T) {
	ctx := t.Context()
	backend := &fakeSessionBackend{}
	redact := func(s string) string { return strings.ReplaceAll(s, "TEST_REDACT_SENTINEL", "[REDACTED]") }

	srv, err := NewServer(Config{Backend: backend, Redact: redact})
	if err != nil {
		t.Fatal(err)
	}

	repoDir := t.TempDir()
	quotedRepo := strconv.Quote(repoDir)
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"session/new","params":{"cwd":` + quotedRepo + `,"mode":"full-auto"}}`,
		`{"jsonrpc":"2.0","id":3,"method":"session/new","params":{"cwd":` + quotedRepo + `,"mode":"normal","worktree":true}}`,
		`{"jsonrpc":"2.0","id":4,"method":"session/prompt","params":{"sessionId":"thr_acp_1","prompt":[{"type":"text","text":"explain main.go"}]}}`,
		`{"jsonrpc":"2.0","id":5,"method":"session/cancel","params":{"sessionId":"thr_acp_1"}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := srv.ServeStdio(ctx, strings.NewReader(input), &out); err != nil {
		t.Fatalf("ServeStdio: %v", err)
	}
	got := out.String()
	if strings.Contains(got, "TEST_REDACT_SENTINEL") {
		t.Fatalf("unredacted secret leaked through ACP server:\n%s", got)
	}
	if !strings.Contains(got, `"method":"session/update"`) || !strings.Contains(got, `"kind":"plan"`) || !strings.Contains(got, `"kind":"tool_call"`) {
		t.Fatalf("expected streaming session/update notifications:\n%s", got)
	}
	if !strings.Contains(got, "cannot request mode") {
		t.Fatalf("expected full-auto escalation refusal:\n%s", got)
	}
	if len(backend.created) != 1 || !backend.created[0].Worktree || len(backend.cancelled) != 1 {
		t.Fatalf("unexpected backend state: created=%+v cancelled=%+v", backend.created, backend.cancelled)
	}

	// Non-loopback HTTP bind refusal.
	if err := srv.ServeHTTP(ctx, "0.0.0.0:9900", "tok", nil); !errors.Is(err, domain.ErrNonLoopback) {
		t.Fatalf("expected ErrNonLoopback for 0.0.0.0, got %v", err)
	}

	// Loopback HTTP Bearer auth check.
	tok, err := domain.GenerateBearerToken()
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.HTTPHandler(tok))
	defer ts.Close()

	reqNoAuth, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`))
	respNoAuth, err := http.DefaultClient.Do(reqNoAuth)
	if err != nil {
		t.Fatal(err)
	}
	_ = respNoAuth.Body.Close()
	if respNoAuth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without bearer, got %d", respNoAuth.StatusCode)
	}

	reqOK, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`))
	reqOK.Header.Set("Authorization", "Bearer "+tok)
	respOK, err := http.DefaultClient.Do(reqOK)
	if err != nil {
		t.Fatal(err)
	}
	_ = respOK.Body.Close()
	if respOK.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with valid bearer, got %d", respOK.StatusCode)
	}
}
