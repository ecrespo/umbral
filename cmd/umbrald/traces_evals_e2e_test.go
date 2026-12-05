package main

import (
	"context"
	"encoding/json"
	"iter"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	agentsdomain "github.com/ecrespo/umbral/internal/agents/domain"
	agentsports "github.com/ecrespo/umbral/internal/agents/ports"
	"github.com/ecrespo/umbral/internal/api"
	"github.com/ecrespo/umbral/internal/client"
	evaldomain "github.com/ecrespo/umbral/internal/evals/domain"
	evalports "github.com/ecrespo/umbral/internal/evals/ports"
	"github.com/ecrespo/umbral/internal/llmgw"
	"github.com/ecrespo/umbral/internal/llmgw/adapters/modelstore"
	"github.com/ecrespo/umbral/internal/llmgw/adapters/usagelog"
	llmdomain "github.com/ecrespo/umbral/internal/llmgw/domain"
	"github.com/ecrespo/umbral/internal/obs"
	"github.com/ecrespo/umbral/internal/store"
	trcdomain "github.com/ecrespo/umbral/internal/traces/domain"
)

type localJudgeProvider struct{}

func (localJudgeProvider) ID() string  { return "ollama" }
func (localJudgeProvider) Local() bool { return true }
func (localJudgeProvider) Models(context.Context) ([]llmdomain.Model, error) {
	return []llmdomain.Model{{
		ID:       "ollama/judge-local",
		Provider: "ollama",
		Local:    true,
		Health:   llmdomain.HealthOK,
		Caps:     llmdomain.Capabilities{JSONSchema: true, ContextWindow: 8192},
	}}, nil
}

func (localJudgeProvider) Stream(_ context.Context, _ llmdomain.Request) (iter.Seq2[llmdomain.Event, error], error) {
	return func(yield func(llmdomain.Event, error) bool) {
		if !yield(llmdomain.Event{Kind: llmdomain.EventTextDelta, Text: `{"score":true,"rating":1.0,"comment":"trajectory accurate and verified"}`}, nil) {
			return
		}
		if !yield(llmdomain.Event{Kind: llmdomain.EventUsage, Usage: llmdomain.Usage{InputTokens: 120, OutputTokens: 25, CacheReadTokens: 40, ReasoningTokens: 10}}, nil) {
			return
		}
		yield(llmdomain.Event{Kind: llmdomain.EventDone, FinishReason: "stop"}, nil)
	}, nil
}

func TestEndToEndTraceToEvalRegressionFlywheel_REQ_EVL_004(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	tmp, err := os.MkdirTemp("/tmp", "TestFlywheel")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(tmp) })
	if err := os.Chmod(tmp, 0o700); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(tmp, "umbral.db")
	db, err := store.Open(ctx, store.Options{Path: dbPath})
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = db.Close() }()

	secret := "TEST_REDACT_SENTINEL"
	redact := func(s string) string { return strings.ReplaceAll(s, secret, "[REDACTED]") }

	metrics := obs.NewMetrics()
	telemetry, err := obs.NewTelemetry(ctx, obs.TelemetryConfig{Version: "test", Metrics: metrics})
	if err != nil {
		t.Fatalf("obs.NewTelemetry: %v", err)
	}
	defer func() { _ = telemetry.Shutdown(ctx) }()

	traceSvc, err := newTracesService(db, redact)
	if err != nil {
		t.Fatalf("newTracesService: %v", err)
	}
	mStore, err := modelstore.New(db)
	if err != nil {
		t.Fatal(err)
	}
	uLog, err := usagelog.New(db)
	if err != nil {
		t.Fatal(err)
	}
	catalog := llmgw.NewCatalog(mStore, nil)
	catalog.Configure(true, []llmgw.Entry{{ID: "ollama", Provider: localJudgeProvider{}}})
	if err := catalog.Refresh(ctx); err != nil {
		t.Fatalf("catalog.Refresh: %v", err)
	}
	router, err := llmgw.NewRouter(catalog, llmgw.RouterConfig{
		Redact: redact,
		Usage:  traceUsageLog{inner: uLog},
		Tracer: modelTracer{t: telemetry, traces: traceSvc},
		Policy: llmgw.Policy{Order: llmgw.PolicyLocalFirst},
	})
	if err != nil {
		t.Fatalf("llmgw.NewRouter: %v", err)
	}
	evalSvc, err := newEvalsService(db, traceSvc, router)
	if err != nil {
		t.Fatalf("newEvalsService: %v", err)
	}

	// 1. Capture a real traced turn + step/llm/tool/policy spans via agentTracer & modelTracer.
	threadID := store.NewID(store.PrefixThread)
	turnID := store.NewID(store.PrefixTurn)
	msgU := store.NewID(store.PrefixMessage)
	msgA := store.NewID(store.PrefixMessage)
	tcID := store.NewID(store.PrefixToolCall)

	if _, err := db.DB().ExecContext(ctx,
		`INSERT INTO threads (id, title, mode, model_class, cwd, created_at, updated_at)
		 VALUES (?, 'flywheel e2e', 'ask', 'code', '/tmp', 1000, 1000)`, threadID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB().ExecContext(ctx,
		`INSERT INTO messages (id, thread_id, turn_id, role, content, step_index, created_at)
		 VALUES (?, ?, ?, 'user', ?, 0, 1001), (?, ?, ?, 'assistant', 'reading sum.go', 1, 1002)`,
		msgU, threadID, turnID, "fix sum.go with key "+secret, msgA, threadID, turnID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB().ExecContext(ctx,
		`INSERT INTO tool_calls (id, thread_id, message_id, tool, risk, args_json, status, decision, result_json, started_at, ended_at)
		 VALUES (?, ?, ?, 'read_file', 'ReadOnly', '{"path":"sum.go"}', 'ok', 'allow', '{"text":"package sum"}', 1003, 1004)`,
		tcID, threadID, msgA); err != nil {
		t.Fatal(err)
	}

	tracer := agentTracer{t: telemetry, traces: traceSvc}
	turnCtx, endTurn := tracer.Turn(ctx, threadID, turnID)
	stepCtx, endStep := tracer.Span(turnCtx, "step", "step.1", 1, nil)
	_, endPolicy := tracer.Span(stepCtx, "policy", "security.decide", 1, map[string]any{"tool": "read_file"})
	endPolicy("ok", map[string]any{"verdict": "allow"})
	_, endTool := tracer.Tool(stepCtx, tcID, "read_file")
	endTool(agentsports.ToolTrace{Status: agentsdomain.ToolOK, Risk: "ReadOnly"})
	modelTracer{t: telemetry, traces: traceSvc}.ModelCall(stepCtx, llmdomain.UsageRecord{
		ThreadID: threadID, TurnID: turnID, StepIndex: 1, ModelID: "ollama/judge-local", Provider: "ollama",
		Status: llmdomain.UsageOK, InTokens: 200, OutTokens: 50, CacheReadTokens: 80, ReasoningTokens: 12, DurationMS: 45,
	}, time.Now().Add(-45*time.Millisecond), time.Now())
	endStep("ok", map[string]any{"tool_calls": 1})
	endTurn(agentsports.TurnTrace{
		StopReason: agentsdomain.StopEndTurn,
		Model:      "ollama/judge-local",
		Steps:      1,
		Usage:      agentsdomain.Usage{InTokens: 200, OutTokens: 50, CacheReadTokens: 80, ReasoningTokens: 12, CostMicroUSD: 0},
	})

	// 2. Serve API and drive the full Loop 4 flywheel over JSON-RPC.
	sock := filepath.Join(tmp, "umbral.sock")
	srv, err := api.Listen(ctx, api.Config{
		SocketPath:    sock,
		TokenPath:     filepath.Join(tmp, "token"),
		DaemonVersion: "test",
		Traces:        traceSvc,
		Evals:         evalSvc,
	})
	if err != nil {
		t.Fatalf("api.Listen: %v", err)
	}
	go func() { _ = srv.Serve(ctx) }()
	defer func() { _ = srv.Close() }()

	c, err := client.Dial(ctx, sock)
	if err != nil {
		t.Fatalf("client.Dial: %v", err)
	}
	defer func() { _ = c.Close() }()

	var listed struct {
		Traces []trcdomain.Turn `json:"traces"`
	}
	if err := c.Call(ctx, "trace.list", map[string]any{"thread_id": threadID}, &listed); err != nil {
		t.Fatalf("trace.list: %v", err)
	}
	if len(listed.Traces) != 1 || listed.Traces[0].CacheReadTokens != 80 || listed.Traces[0].ReasoningTokens != 12 {
		t.Fatalf("unexpected listed trace: %+v", listed.Traces)
	}
	traceID := listed.Traces[0].TraceID

	// Export redacted agentevals JSON
	var exp struct {
		Content string `json:"content"`
	}
	if err := c.Call(ctx, "trace.export", map[string]any{"trace_id": traceID, "format": "agentevals_json"}, &exp); err != nil {
		t.Fatalf("trace.export: %v", err)
	}
	if strings.Contains(exp.Content, secret) {
		t.Fatalf("trace.export leaked secret")
	}

	// Annotate trace
	var annResp struct {
		Annotation trcdomain.Annotation `json:"annotation"`
	}
	if err := c.Call(ctx, "trace.annotate", map[string]any{"trace_id": traceID, "label": "golden", "score": 1.0, "comment": "curated"}, &annResp); err != nil {
		t.Fatalf("trace.annotate: %v", err)
	}

	// Create dataset & convert trace -> eval case
	if err := c.Call(ctx, "eval.dataset.create", map[string]any{"name": "flywheel-ds"}, nil); err != nil {
		t.Fatalf("eval.dataset.create: %v", err)
	}
	if err := c.Call(ctx, "eval.dataset.from_trace", map[string]any{"dataset": "flywheel-ds", "trace_id": traceID, "name": "sum-case"}, nil); err != nil {
		t.Fatalf("eval.dataset.from_trace: %v", err)
	}

	// Run offline deterministic baseline (k=2, zero LLM cost)
	var baseOutcome evalports.RunOutcome
	if err := c.Call(ctx, "eval.run", map[string]any{"dataset": "flywheel-ds", "k": 2}, &baseOutcome); err != nil {
		t.Fatalf("eval.run baseline: %v", err)
	}
	if !baseOutcome.GatePassed || baseOutcome.Detail.Run.PassRate != 1.0 || baseOutcome.Detail.Run.PassAtK != 1.0 {
		t.Fatalf("unexpected baseline run: %+v", baseOutcome)
	}

	// Run again with opt-in local Ollama judge routed through llmgw.Router (while router.Offline == true!)
	var judgedOutcome evalports.RunOutcome
	if err := c.Call(ctx, "eval.run", map[string]any{
		"dataset":         "flywheel-ds",
		"k":               1,
		"judge_model":     "ollama/judge-local",
		"baseline_run_id": baseOutcome.Detail.Run.ID,
	}, &judgedOutcome); err != nil {
		t.Fatalf("eval.run with local judge: %v", err)
	}
	if !judgedOutcome.GatePassed || judgedOutcome.Comparison == nil || judgedOutcome.Comparison.HasRegression {
		t.Fatalf("unexpected judged run outcome: %+v", judgedOutcome)
	}
	// Verify the judge grader actually ran and passed.
	foundJudge := false
	for _, r := range judgedOutcome.Detail.Results {
		for _, g := range r.GraderResults {
			if g.Kind == string(evaldomain.GraderLLMJudge) && g.Passed {
				foundJudge = true
			}
		}
	}
	if !foundJudge {
		b, _ := json.Marshal(judgedOutcome)
		t.Fatalf("expected llm_judge grader result, got: %s", string(b))
	}
}
