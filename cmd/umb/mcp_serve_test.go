package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/api"
)

// TestUmbMCPServeEnforcesLoopbackAndRedactsDaemonResponses_REQ_MCPS_003 verifies REQ-MCPS-001
// and REQ-MCPS-003 through `umb mcp serve`:
// 1. Non-loopback --http address is rejected immediately before connecting.
// 2. Stdio bridge forwards MCP calls to a real api.Server and applies Umbral secret redaction.
func TestUmbMCPServeEnforcesLoopbackAndRedactsDaemonResponses_REQ_MCPS_003(t *testing.T) {
	ctx := t.Context()

	// 1. Non-loopback --http MUST fail immediately.
	var out, errBuf bytes.Buffer
	code := cmdMcp(ctx, []string{"serve", "--http", "0.0.0.0:9999"}, strings.NewReader(""), &printer{w: &out}, &printer{w: &errBuf})
	if code == exitOK || !strings.Contains(errBuf.String(), "loopback") {
		t.Fatalf("expected loopback refusal, got code=%d stderr=%q", code, errBuf.String())
	}

	// 2. Real api.Server over Unix socket + stdio MCP bridge.
	dir := socketDir(t)
	sock := filepath.Join(dir, "umbral.sock")
	tokPath := filepath.Join(dir, "token")
	srv, err := api.Listen(ctx, api.Config{
		SocketPath:    sock,
		TokenPath:     tokPath,
		DaemonVersion: "0.1.0-test",
		Status: func(context.Context) (api.StatusResult, error) {
			// Build a synthetic GitHub-style PAT at runtime so static secret scanners stay clean while secdomain.Redact catches it.
			fakePAT := "ghp_" + strings.Repeat("a", 36)
			return api.StatusResult{
				SessionsAlive: 1,
				Providers:     []api.ProviderStatus{{ID: "demo", Health: "down", Reason: "err " + fakePAT}},
			}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	serveCtx, cancelServe := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.Serve(serveCtx)
	}()
	defer func() {
		cancelServe()
		<-done
	}()

	stdin := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"umbral_status","arguments":{}}}`,
	}, "\n") + "\n"

	out.Reset()
	errBuf.Reset()
	code = cmdMcp(ctx, []string{"serve", "--socket", sock, "--no-autostart"}, strings.NewReader(stdin), &printer{w: &out}, &printer{w: &errBuf})
	if code != exitOK {
		t.Fatalf("umb mcp serve stdio failed code=%d stderr=%q", code, errBuf.String())
	}
	if strings.Contains(out.String(), strings.Repeat("a", 20)) {
		t.Fatalf("secret leaked unredacted through umb mcp serve:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "REDACTED") || !strings.Contains(out.String(), "protocolVersion") {
		t.Fatalf("unexpected MCP stdio output:\n%s", out.String())
	}
}
