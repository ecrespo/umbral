package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/api"
)

// TestUmbACPServeBridgesSessionAndRefusesModeEscalation_REQ_ACPS_002 verifies REQ-ACPS-001 and
// REQ-ACPS-002 through `umb acp serve`:
// 1. Non-loopback --http address is rejected immediately before connecting.
// 2. Stdio ACP initialize succeeds and full-auto escalation in session/new is refused.
func TestUmbACPServeBridgesSessionAndRefusesModeEscalation_REQ_ACPS_002(t *testing.T) {
	ctx := t.Context()

	var out, errBuf bytes.Buffer
	code := cmdACP(ctx, []string{"serve", "--http", "0.0.0.0:9998"}, strings.NewReader(""), &printer{w: &out}, &printer{w: &errBuf})
	if code == exitOK || !strings.Contains(errBuf.String(), "loopback") {
		t.Fatalf("expected loopback refusal, got code=%d stderr=%q", code, errBuf.String())
	}

	dir := socketDir(t)
	sock := filepath.Join(dir, "umbral.sock")
	tokPath := filepath.Join(dir, "token")
	srv, err := api.Listen(ctx, api.Config{
		SocketPath:    sock,
		TokenPath:     tokPath,
		DaemonVersion: "0.1.0-test",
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

	repoDir := t.TempDir()
	stdin := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"session/new","params":{"cwd":` + strconv.Quote(repoDir) + `,"mode":"full-auto"}}`,
	}, "\n") + "\n"

	out.Reset()
	errBuf.Reset()
	code = cmdACP(ctx, []string{"serve", "--socket", sock, "--no-autostart"}, strings.NewReader(stdin), &printer{w: &out}, &printer{w: &errBuf})
	if code != exitOK {
		t.Fatalf("umb acp serve stdio failed code=%d stderr=%q", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"agentInfo"`) || !strings.Contains(out.String(), "cannot request mode") {
		t.Fatalf("unexpected ACP stdio output:\n%s", out.String())
	}
}
