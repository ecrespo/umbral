package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/mcpserver/domain"
)

type fakeBackend struct {
	calls []string
	reply map[string]json.RawMessage
}

func (f *fakeBackend) Call(_ context.Context, method string, _ any) (json.RawMessage, error) {
	f.calls = append(f.calls, method)
	if raw, ok := f.reply[method]; ok {
		return raw, nil
	}
	return json.RawMessage(`{"ok":true}`), nil
}

// TestMCPServerStdioLoopbackAuthRedactionAndPolicyMediation_REQ_MCPS_001 verifies REQ-MCPS-001,
// REQ-MCPS-002, and REQ-MCPS-003:
// 1. Stdio serves initialize, tools/list, tools/call (read & policy-mediated mutating), and resources/read.
// 2. Secret redaction scrubs every tool and resource response.
// 3. full-auto thread creation is refused for MCP clients.
// 4. Non-loopback HTTP addresses (0.0.0.0) are strictly rejected.
// 5. Loopback HTTP enforces constant-time Bearer token auth.
func TestMCPServerStdioLoopbackAuthRedactionAndPolicyMediation_REQ_MCPS_001(t *testing.T) {
	ctx := t.Context()
	backend := &fakeBackend{
		reply: map[string]json.RawMessage{
			"system.status": json.RawMessage(`{"version":"0.1","token":"TEST_REDACT_SENTINEL"}`),
			"thread.create": json.RawMessage(`{"id":"thr_1","mode":"normal"}`),
		},
	}
	redact := func(s string) string {
		return strings.ReplaceAll(s, "TEST_REDACT_SENTINEL", "[REDACTED]")
	}
	srv, err := NewServer(Config{Backend: backend, Redact: redact})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Stdio pipeline: initialize, tools/list, redacted status call, blocked full-auto, allowed thread_create, resource read.
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"umbral_status","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"umbral_thread_create","arguments":{"cwd":"/repo","mode":"full-auto"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"umbral_thread_create","arguments":{"cwd":"/repo","mode":"normal"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"resources/read","params":{"uri":"umbral://status"}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := srv.ServeStdio(ctx, strings.NewReader(input), &out); err != nil {
		t.Fatalf("ServeStdio: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 6 {
		t.Fatalf("expected 6 JSON-RPC responses (notification omitted), got %d:\n%s", len(lines), out.String())
	}
	// Redaction check on status response & resource read:
	if strings.Contains(out.String(), "TEST_REDACT_SENTINEL") {
		t.Fatalf("unredacted secret leaked through MCP server:\n%s", out.String())
	}
	if !strings.Contains(lines[2], "[REDACTED]") || !strings.Contains(lines[5], "[REDACTED]") {
		t.Fatalf("expected redacted marker in tool & resource responses:\n%s", out.String())
	}
	// full-auto refusal check:
	if !strings.Contains(lines[3], `"isError":true`) || !strings.Contains(lines[3], "full-auto") {
		t.Fatalf("expected full-auto refusal in response 4: %s", lines[3])
	}
	// Allowed thread_create check:
	if !strings.Contains(lines[4], "thr_1") {
		t.Fatalf("expected thr_1 in response 5: %s", lines[4])
	}

	// 2. Non-loopback bind refusal (REQ-MCPS-001).
	if err := srv.ServeHTTP(ctx, "0.0.0.0:9876", "tok", nil); !errors.Is(err, domain.ErrNonLoopback) {
		t.Fatalf("expected ErrNonLoopback for 0.0.0.0, got %v", err)
	}
	if err := srv.ServeHTTP(ctx, "192.168.1.10:9876", "tok", nil); !errors.Is(err, domain.ErrNonLoopback) {
		t.Fatalf("expected ErrNonLoopback for LAN IP, got %v", err)
	}

	// 3. Loopback HTTP bearer token enforcement.
	tok, err := domain.GenerateBearerToken()
	if err != nil || len(tok) != 64 {
		t.Fatalf("GenerateBearerToken: len=%d err=%v", len(tok), err)
	}
	ts := httptest.NewServer(srv.HTTPHandler(tok))
	defer ts.Close()

	// Missing token -> 401.
	reqBad, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	respBad, err := http.DefaultClient.Do(reqBad)
	if err != nil {
		t.Fatal(err)
	}
	_ = respBad.Body.Close()
	if respBad.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without bearer token, got %d", respBad.StatusCode)
	}

	// Valid bearer -> 200.
	reqOK, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	reqOK.Header.Set("Authorization", "Bearer "+tok)
	respOK, err := http.DefaultClient.Do(reqOK)
	if err != nil {
		t.Fatal(err)
	}
	_ = respOK.Body.Close()
	if respOK.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with valid bearer token, got %d", respOK.StatusCode)
	}
}
