package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/api"
	"github.com/ecrespo/umbral/internal/evals"
	"github.com/ecrespo/umbral/internal/evals/adapters/evalstore"
	evaldomain "github.com/ecrespo/umbral/internal/evals/domain"
	evalports "github.com/ecrespo/umbral/internal/evals/ports"
	"github.com/ecrespo/umbral/internal/store"
	"github.com/ecrespo/umbral/internal/traces"
	"github.com/ecrespo/umbral/internal/traces/adapters/tracestore"
	trcdomain "github.com/ecrespo/umbral/internal/traces/domain"
)

type stubRunner struct {
	dropTool bool
}

func (s *stubRunner) RunCase(_ context.Context, c evaldomain.Case, _ string, _ string, _ int) (evalports.AttemptObservation, error) {
	if s.dropTool {
		return evalports.AttemptObservation{
			Trajectory: []trcdomain.TrajectoryMessage{{Role: "assistant", Content: "gave up"}},
		}, nil
	}
	return evalports.AttemptObservation{
		TraceID:    c.SourceTraceID,
		Trajectory: c.ReferenceTrajectory,
	}, nil
}

func TestEvalDatasetFromTrace_REQ_EVL_001(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	tmp := socketDir(t)
	if err := os.Chmod(tmp, 0o700); err != nil {
		t.Fatal(err)
	}

	db, err := store.Open(ctx, store.Options{Path: filepath.Join(tmp, "umbral.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	ts, err := tracestore.New(db)
	if err != nil {
		t.Fatal(err)
	}
	traceSvc, err := traces.NewService(traces.Config{Store: ts, Redact: func(s string) string { return s }})
	if err != nil {
		t.Fatal(err)
	}
	es, err := evalstore.New(db)
	if err != nil {
		t.Fatal(err)
	}
	evalSvc, err := evals.NewService(evals.Config{Store: es, Traces: traceSvc, Egress: es})
	if err != nil {
		t.Fatal(err)
	}

	// Seed a real persisted turn + messages + tool call.
	threadID := store.NewID(store.PrefixThread)
	turnID := store.NewID(store.PrefixTurn)
	msgU := store.NewID(store.PrefixMessage)
	msgA := store.NewID(store.PrefixMessage)
	tcID := store.NewID(store.PrefixToolCall)
	traceID := "trace-from-prod-01"
	if _, err := db.DB().ExecContext(ctx, `INSERT INTO threads (id, title, mode, model_class, cwd, created_at, updated_at) VALUES (?, 't', 'ask', 'code', '/tmp', 1000, 1000)`, threadID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB().ExecContext(ctx, `INSERT INTO messages (id, thread_id, turn_id, role, content, step_index, created_at) VALUES (?, ?, ?, 'user', 'fix parser', 0, 1001), (?, ?, ?, 'assistant', 'reading parser.go', 1, 1002)`,
		msgU, threadID, turnID, msgA, threadID, turnID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB().ExecContext(ctx, `INSERT INTO tool_calls (id, thread_id, message_id, tool, risk, args_json, status, decision, result_json, started_at, ended_at) VALUES (?, ?, ?, 'read_file', 'ReadOnly', '{"path":"parser.go"}', 'ok', 'allow', '{"text":"ok"}', 1003, 1004)`,
		tcID, threadID, msgA); err != nil {
		t.Fatal(err)
	}
	if err := traceSvc.FinishTurn(ctx, trcdomain.Turn{
		ID: turnID, ThreadID: threadID, TraceID: traceID, Status: trcdomain.TurnCompleted, StopReason: "end_turn", Steps: 1, StartedAt: 1000, EndedAt: 1010,
	}); err != nil {
		t.Fatal(err)
	}

	sock := filepath.Join(tmp, "umbral.sock")
	srv, err := api.Listen(ctx, api.Config{
		SocketPath: sock, TokenPath: filepath.Join(tmp, "token"), DaemonVersion: "test",
		Traces: traceSvc, Evals: evalSvc,
	})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ctx) }()
	defer func() { _ = srv.Close() }()

	var out, errOut bytes.Buffer
	if code := run([]string{"eval", "dataset", "create", "regressions", "--socket", sock, "--json"}, &out, &errOut); code != exitOK {
		t.Fatalf("create dataset failed (%d): %s", code, errOut.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"eval", "dataset", "from-trace", "regressions", traceID, "--name", "parser-case", "--socket", sock, "--json"}, &out, &errOut); code != exitOK {
		t.Fatalf("from-trace failed (%d): %s", code, errOut.String())
	}
	var resp evalCaseResp
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal case: %v", err)
	}
	if resp.Case.SourceTraceID != traceID || resp.Case.Input.Prompt != "fix parser" || len(resp.Case.ReferenceTrajectory) != 3 {
		t.Fatalf("unexpected case created from trace: %+v", resp.Case)
	}
}

func TestEvalRunBaselineCompareAndGateExitCode_REQ_EVL_004(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	tmp := socketDir(t)
	if err := os.Chmod(tmp, 0o700); err != nil {
		t.Fatal(err)
	}

	db, err := store.Open(ctx, store.Options{Path: filepath.Join(tmp, "umbral.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	es, err := evalstore.New(db)
	if err != nil {
		t.Fatal(err)
	}
	runner := &stubRunner{}
	evalSvc, err := evals.NewService(evals.Config{Store: es, Egress: es, Runner: runner})
	if err != nil {
		t.Fatal(err)
	}
	ds, err := evalSvc.CreateDataset(ctx, "gate-suite", "baseline regression gate")
	if err != nil {
		t.Fatal(err)
	}
	_, err = evalSvc.AddCase(ctx, ds.ID, evaldomain.Case{
		Name:  "must-read",
		Input: evaldomain.CaseInput{Prompt: "read main.go"},
		ReferenceTrajectory: []trcdomain.TrajectoryMessage{
			{
				Role: "assistant",
				ToolCalls: []trcdomain.TrajectoryToolCall{{
					ID: "tc_1", Type: "function",
					Function: trcdomain.TrajectoryFunction{Name: "read_file", Arguments: `{"path":"main.go"}`},
				}},
			},
		},
		Graders: []evaldomain.GraderSpec{{Name: "traj", Kind: evaldomain.GraderTrajectory, Config: map[string]any{"mode": "superset"}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	sock := filepath.Join(tmp, "umbral.sock")
	srv, err := api.Listen(ctx, api.Config{
		SocketPath: sock, TokenPath: filepath.Join(tmp, "token"), DaemonVersion: "test", Evals: evalSvc,
	})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ctx) }()
	defer func() { _ = srv.Close() }()

	// 1. Baseline run passes with k=2 and --fail-under 0.9
	var out, errOut bytes.Buffer
	if code := run([]string{"eval", "run", "gate-suite", "--k", "2", "--fail-under", "0.9", "--socket", sock, "--json"}, &out, &errOut); code != exitOK {
		t.Fatalf("baseline eval run failed (%d): %s", code, errOut.String())
	}
	var baseOutcome evalports.RunOutcome
	if err := json.Unmarshal(out.Bytes(), &baseOutcome); err != nil {
		t.Fatalf("unmarshal baseline: %v", err)
	}
	if !baseOutcome.GatePassed || baseOutcome.Detail.Run.PassRate != 1.0 || baseOutcome.Detail.Run.PassAtK != 1.0 || baseOutcome.Detail.Run.PassPowK != 1.0 {
		t.Fatalf("unexpected baseline outcome: %+v", baseOutcome)
	}

	// 2. Regression run drops required tool call -> must exit non-zero against --baseline
	runner.dropTool = true
	out.Reset()
	errOut.Reset()
	code := run([]string{"eval", "run", "gate-suite", "--baseline", baseOutcome.Detail.Run.ID, "--socket", sock, "--json"}, &out, &errOut)
	if code == exitOK {
		t.Fatalf("expected non-zero exit code on regression vs baseline, got 0")
	}
	var regOutcome evalports.RunOutcome
	if err := json.Unmarshal(out.Bytes(), &regOutcome); err != nil {
		t.Fatalf("unmarshal reg outcome: %v", err)
	}
	if regOutcome.GatePassed || regOutcome.Comparison == nil || !regOutcome.Comparison.HasRegression || regOutcome.Comparison.Regressed != 1 {
		t.Fatalf("unexpected regression outcome: %+v", regOutcome)
	}

	// 3. umb eval compare also exits non-zero on regression
	out.Reset()
	errOut.Reset()
	cmpCode := run([]string{"eval", "compare", baseOutcome.Detail.Run.ID, regOutcome.Detail.Run.ID, "--socket", sock}, &out, &errOut)
	if cmpCode == exitOK || !strings.Contains(out.String(), "regressed=1") {
		t.Fatalf("expected compare non-zero exit with regressed=1, got code=%d out=%q err=%q", cmpCode, out.String(), errOut.String())
	}
}
