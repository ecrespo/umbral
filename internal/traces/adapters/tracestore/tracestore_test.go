package tracestore_test

import (
	"path/filepath"
	"testing"

	"github.com/ecrespo/umbral/internal/store"
	"github.com/ecrespo/umbral/internal/traces/adapters/tracestore"
	"github.com/ecrespo/umbral/internal/traces/domain"
)

func TestTraceStorePersistsTurnsSpansAndAnnotationsAcrossRestart_REQ_TRC_001(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "umbral.db")

	st, err := store.Open(ctx, store.Options{Path: dbPath})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}

	threadID := store.NewID(store.PrefixThread)
	turnID := store.NewID(store.PrefixTurn)
	msgUserID := store.NewID(store.PrefixMessage)
	msgAsstID := store.NewID(store.PrefixMessage)
	tcID := store.NewID(store.PrefixToolCall)
	traceID := "0123456789abcdef0123456789abcdef"

	if _, err := st.DB().ExecContext(ctx,
		`INSERT INTO threads (id, title, mode, model_class, cwd, created_at, updated_at)
		 VALUES (?, 'trace test', 'ask', 'code', '/tmp', 1000, 1000)`, threadID); err != nil {
		t.Fatalf("insert thread: %v", err)
	}
	if _, err := st.DB().ExecContext(ctx,
		`INSERT INTO messages (id, thread_id, turn_id, role, content, step_index, created_at)
		 VALUES (?, ?, ?, 'user', 'fix the bug', 0, 1001),
		        (?, ?, ?, 'assistant', 'reading file', 1, 1002)`,
		msgUserID, threadID, turnID, msgAsstID, threadID, turnID); err != nil {
		t.Fatalf("insert messages: %v", err)
	}
	if _, err := st.DB().ExecContext(ctx,
		`INSERT INTO tool_calls (id, thread_id, message_id, tool, risk, args_json, status, decision, result_summary, result_json, started_at, ended_at)
		 VALUES (?, ?, ?, 'read_file', 'ReadOnly', '{"path":"main.go"}', 'ok', 'allow', 'read 42 bytes', '{"text":"package main"}', 1003, 1004)`,
		tcID, threadID, msgAsstID); err != nil {
		t.Fatalf("insert tool_call: %v", err)
	}

	ts, err := tracestore.New(st)
	if err != nil {
		t.Fatalf("tracestore.New: %v", err)
	}

	if err := ts.StartTurn(ctx, domain.Turn{
		ID:             turnID,
		ThreadID:       threadID,
		TraceID:        traceID,
		Status:         domain.TurnRunning,
		HarnessProfile: "default",
		StartedAt:      1000,
	}); err != nil {
		t.Fatalf("StartTurn: %v", err)
	}

	spans := []domain.Span{
		{SpanID: "sp_turn", TraceID: traceID, ThreadID: threadID, TurnID: turnID, Kind: domain.SpanTurn, Name: "turn", StepIndex: 0, Status: domain.SpanOK, AttrsJSON: `{"mode":"ask"}`, StartedAt: 1000, EndedAt: 1020},
		{SpanID: "sp_step1", TraceID: traceID, ParentSpanID: "sp_turn", ThreadID: threadID, TurnID: turnID, Kind: domain.SpanStep, Name: "step.1", StepIndex: 1, Status: domain.SpanOK, AttrsJSON: `{}`, StartedAt: 1001, EndedAt: 1010},
		{SpanID: "sp_llm1", TraceID: traceID, ParentSpanID: "sp_step1", ThreadID: threadID, TurnID: turnID, Kind: domain.SpanLLM, Name: "anthropic/claude", StepIndex: 1, Status: domain.SpanOK, AttrsJSON: `{"cache_read_tokens":512,"reasoning_tokens":64}`, StartedAt: 1001, EndedAt: 1005},
		{SpanID: "sp_tool1", TraceID: traceID, ParentSpanID: "sp_step1", ThreadID: threadID, TurnID: turnID, Kind: domain.SpanTool, Name: "read_file", StepIndex: 1, Status: domain.SpanOK, AttrsJSON: `{"decision":"allow"}`, StartedAt: 1006, EndedAt: 1009},
	}
	for _, sp := range spans {
		if err := ts.RecordSpan(ctx, sp); err != nil {
			t.Fatalf("RecordSpan(%s): %v", sp.SpanID, err)
		}
	}

	if err := ts.FinishTurn(ctx, domain.Turn{
		ID:              turnID,
		ThreadID:        threadID,
		TraceID:         traceID,
		Status:          domain.TurnCompleted,
		StopReason:      "end_turn",
		Steps:           1,
		InTokens:        1000,
		OutTokens:       200,
		CacheReadTokens: 512,
		ReasoningTokens: 64,
		CostMicroUSD:    1500,
		HarnessProfile:  "default",
		StartedAt:       1000,
		EndedAt:         1020,
	}); err != nil {
		t.Fatalf("FinishTurn: %v", err)
	}

	score := 1.0
	ann, err := ts.AddAnnotation(ctx, domain.Annotation{
		TraceID: traceID,
		TurnID:  turnID,
		Label:   "pass",
		Score:   &score,
		Comment: "clean trajectory",
		Author:  "user",
	})
	if err != nil {
		t.Fatalf("AddAnnotation: %v", err)
	}
	if ann.ID == "" {
		t.Fatalf("expected generated ann_ id")
	}

	// Simulate full daemon restart: close SQLite and reopen from disk.
	if err := st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}
	reopened, err := store.Open(ctx, store.Options{Path: dbPath})
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer func() { _ = reopened.Close() }()

	ts2, err := tracestore.New(reopened)
	if err != nil {
		t.Fatalf("tracestore.New after restart: %v", err)
	}

	listed, err := ts2.ListTraces(ctx, domain.ListFilter{ThreadID: threadID, Status: "completed"})
	if err != nil {
		t.Fatalf("ListTraces: %v", err)
	}
	if len(listed) != 1 || listed[0].ID != turnID || listed[0].StopReason != "end_turn" || listed[0].CacheReadTokens != 512 || listed[0].ReasoningTokens != 64 {
		t.Fatalf("unexpected listed turns after restart: %+v", listed)
	}

	detail, err := ts2.GetTrace(ctx, traceID)
	if err != nil {
		t.Fatalf("GetTrace by trace_id: %v", err)
	}
	if detail.Turn.ID != turnID || len(detail.Spans) != 4 || len(detail.Messages) != 2 || len(detail.ToolCalls) != 1 || len(detail.Annotations) != 1 {
		t.Fatalf("unexpected detail after restart: turn=%+v spans=%d msgs=%d calls=%d anns=%d",
			detail.Turn, len(detail.Spans), len(detail.Messages), len(detail.ToolCalls), len(detail.Annotations))
	}
	if detail.Annotations[0].Label != "pass" || detail.Annotations[0].Score == nil || *detail.Annotations[0].Score != 1.0 {
		t.Fatalf("unexpected annotation after restart: %+v", detail.Annotations[0])
	}

	// Lookup by turn_id must return the same trace.
	byTurn, err := ts2.GetTrace(ctx, turnID)
	if err != nil {
		t.Fatalf("GetTrace by turn_id: %v", err)
	}
	if byTurn.Turn.TraceID != traceID {
		t.Fatalf("GetTrace by turn_id returned trace %q, want %q", byTurn.Turn.TraceID, traceID)
	}
}
