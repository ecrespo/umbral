package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/api"
	"github.com/ecrespo/umbral/internal/store"
	"github.com/ecrespo/umbral/internal/traces"
	"github.com/ecrespo/umbral/internal/traces/adapters/tracestore"
	trcdomain "github.com/ecrespo/umbral/internal/traces/domain"
)

func TestTraceRPCsAndCLIExportRedactedAgentevalsTrajectory_REQ_TRC_002(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	tmp := socketDir(t)
	if err := os.Chmod(tmp, 0o700); err != nil {
		t.Fatalf("chmod socket dir: %v", err)
	}

	db, err := store.Open(ctx, store.Options{Path: filepath.Join(tmp, "umbral.db")})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = db.Close() }()

	secret := "sk-live-secret-token-xyz"
	redact := func(s string) string { return strings.ReplaceAll(s, secret, "[REDACTED]") }

	ts, err := tracestore.New(db)
	if err != nil {
		t.Fatalf("tracestore.New: %v", err)
	}
	svc, err := traces.NewService(traces.Config{Store: ts, Redact: redact})
	if err != nil {
		t.Fatalf("traces.NewService: %v", err)
	}

	threadID := store.NewID(store.PrefixThread)
	turnID := store.NewID(store.PrefixTurn)
	msgU := store.NewID(store.PrefixMessage)
	msgA := store.NewID(store.PrefixMessage)
	tcID := store.NewID(store.PrefixToolCall)
	traceID := "abcdef0123456789abcdef0123456789"

	if _, err := db.DB().ExecContext(ctx,
		`INSERT INTO threads (id, title, mode, model_class, cwd, created_at, updated_at)
		 VALUES (?, 'cli trace test', 'ask', 'code', '/tmp', 1000, 1000)`, threadID); err != nil {
		t.Fatalf("insert thread: %v", err)
	}
	if _, err := db.DB().ExecContext(ctx,
		`INSERT INTO messages (id, thread_id, turn_id, role, content, step_index, created_at)
		 VALUES (?, ?, ?, 'user', ?, 0, 1001), (?, ?, ?, 'assistant', 'running check', 1, 1002)`,
		msgU, threadID, turnID, "check key "+secret, msgA, threadID, turnID); err != nil {
		t.Fatalf("insert messages: %v", err)
	}
	if _, err := db.DB().ExecContext(ctx,
		`INSERT INTO tool_calls (id, thread_id, message_id, tool, risk, args_json, status, decision, result_json, started_at, ended_at)
		 VALUES (?, ?, ?, 'read_file', 'ReadOnly', ?, 'ok', 'allow', ?, 1003, 1004)`,
		tcID, threadID, msgA, `{"path":"a.txt","key":"`+secret+`"}`, `{"text":"val=`+secret+`"}`); err != nil {
		t.Fatalf("insert tool_call: %v", err)
	}

	if err := svc.StartTurn(ctx, trcdomain.Turn{
		ID: turnID, ThreadID: threadID, TraceID: traceID, Status: trcdomain.TurnRunning, StartedAt: 1000,
	}); err != nil {
		t.Fatalf("StartTurn: %v", err)
	}
	if err := svc.FinishTurn(ctx, trcdomain.Turn{
		ID: turnID, ThreadID: threadID, TraceID: traceID, Status: trcdomain.TurnCompleted, StopReason: "end_turn", Steps: 1, StartedAt: 1000, EndedAt: 1010,
	}); err != nil {
		t.Fatalf("FinishTurn: %v", err)
	}

	sock := filepath.Join(tmp, "umbral.sock")
	tok := filepath.Join(tmp, "token")
	srv, err := api.Listen(ctx, api.Config{
		SocketPath:    sock,
		TokenPath:     tok,
		DaemonVersion: "test",
		Traces:        svc,
	})
	if err != nil {
		t.Fatalf("api.Listen: %v", err)
	}
	go func() { _ = srv.Serve(ctx) }()
	defer func() { _ = srv.Close() }()

	// 1. umb trace list --json
	var stdout, stderr bytes.Buffer
	code := run([]string{"trace", "list", "--socket", sock, "--json"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("umb trace list failed (%d): %s", code, stderr.String())
	}
	var listResp traceListResp
	if err := json.Unmarshal(stdout.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal list: %v", err)
	}
	if len(listResp.Traces) != 1 || listResp.Traces[0].ID != turnID {
		t.Fatalf("unexpected list response: %+v", listResp)
	}

	// 2. umb trace annotate
	stdout.Reset()
	stderr.Reset()
	code = run([]string{"trace", "annotate", turnID, "--socket", sock, "--label", "regression", "--score", "0.5", "--comment", "contains " + secret, "--json"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("umb trace annotate failed (%d): %s", code, stderr.String())
	}
	if strings.Contains(stdout.String(), secret) {
		t.Fatalf("annotate response leaked secret: %s", stdout.String())
	}

	// 3. umb trace export --format agentevals_json
	stdout.Reset()
	stderr.Reset()
	code = run([]string{"trace", "export", traceID, "--socket", sock, "--format", "agentevals_json"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("umb trace export failed (%d): %s", code, stderr.String())
	}
	if strings.Contains(stdout.String(), secret) {
		t.Fatalf("trace export leaked raw secret: %s", stdout.String())
	}
	var exp trcdomain.AgentevalsExport
	if err := json.Unmarshal(stdout.Bytes(), &exp); err != nil {
		t.Fatalf("unmarshal exported agentevals JSON: %v\n%s", err, stdout.String())
	}
	if exp.TraceID != traceID || len(exp.Outputs) != 3 || len(exp.Annotations) != 1 {
		t.Fatalf("unexpected export doc: %+v", exp)
	}

	// 4. userOnly enforcement: hosted agent peer must receive PERMISSION_DENIED on trace.*
	agentDir := socketDir(t)
	if err := os.Chmod(agentDir, 0o700); err != nil {
		t.Fatalf("chmod agent socket dir: %v", err)
	}
	agentSrv, err := api.Listen(ctx, api.Config{
		SocketPath:    filepath.Join(agentDir, "agent.sock"),
		TokenPath:     filepath.Join(agentDir, "token"),
		DaemonVersion: "test",
		Traces:        svc,
		AgentPeer:     func(int) bool { return true },
	})
	if err != nil {
		t.Fatalf("api.Listen agentPeer: %v", err)
	}
	go func() { _ = agentSrv.Serve(ctx) }()
	defer func() { _ = agentSrv.Close() }()

	stdout.Reset()
	stderr.Reset()
	code = run([]string{"trace", "list", "--socket", filepath.Join(agentDir, "agent.sock")}, &stdout, &stderr)
	if code == exitOK || !strings.Contains(stderr.String(), "PERMISSION_DENIED") {
		t.Fatalf("expected PERMISSION_DENIED for agent peer on trace.list, got code=%d stderr=%q", code, stderr.String())
	}
}
