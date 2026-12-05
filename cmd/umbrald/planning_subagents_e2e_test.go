package main

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ecrespo/umbral/internal/agents"
	"github.com/ecrespo/umbral/internal/agents/adapters/threadstore"
	agentsdomain "github.com/ecrespo/umbral/internal/agents/domain"
	agentsports "github.com/ecrespo/umbral/internal/agents/ports"
	"github.com/ecrespo/umbral/internal/bus"
	llmdomain "github.com/ecrespo/umbral/internal/llmgw/domain"
	"github.com/ecrespo/umbral/internal/obs"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/store"
	"github.com/ecrespo/umbral/internal/tools/adapters/builtin"
	"github.com/ecrespo/umbral/internal/tools/adapters/registry"
	tracesdomain "github.com/ecrespo/umbral/internal/traces/domain"
)

// TestEndToEndPlanSubagentAndForkTraceLinkage_REQ_HRN_007 exercises the full Phase H2 loop
// against real SQLite WAL storage, the local trace store, and built-in tools:
//  1. plan_update persists structured checklist in threads.plan_json and publishes thread.plan_updated.
//  2. delegate_subagent spawns a narrowed child thread, deducts usage from parent, and links a
//     subagent span in SQLite trace_spans.
//  3. thread.fork creates an isolated branch at step 1 without mutating the source thread.
func TestEndToEndPlanSubagentAndForkTraceLinkage_REQ_HRN_007(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	tmp := t.TempDir()
	workDir := filepath.Join(tmp, "repo")
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "readme.txt"), []byte("umbral-h2-e2e"), 0o600); err != nil {
		t.Fatal(err)
	}

	db, err := store.Open(ctx, store.Options{Path: filepath.Join(tmp, "umbral.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	eventBus := bus.New()
	metrics := obs.NewMetrics()
	telemetry, err := obs.NewTelemetry(ctx, obs.TelemetryConfig{Version: "test", Metrics: metrics})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = telemetry.Shutdown(ctx) }()

	traceSvc, err := newTracesService(db, func(s string) string { return s })
	if err != nil {
		t.Fatal(err)
	}
	thStore, err := threadstore.New(db)
	if err != nil {
		t.Fatal(err)
	}

	var rtRef atomic.Pointer[agents.Runtime]
	toolReg, err := registry.New(builtin.All(builtin.Config{
		Plans:     runtimePlanUpdater{rt: &rtRef},
		Subagents: runtimeSubagentRunner{rt: &rtRef},
	})...)
	if err != nil {
		t.Fatal(err)
	}

	models := &scriptedModelPort{
		scripts: [][]llmdomain.Event{
			// Parent step 1: persist structured plan via plan_update.
			{
				{Kind: llmdomain.EventToolCall, ToolCall: llmdomain.ToolCall{
					ID: "tc_plan", Name: "plan_update",
					Input: `{"steps":[{"title":"Inspect readme","status":"in_progress"},{"title":"Summarize","status":"pending"}]}`,
				}},
				{Kind: llmdomain.EventUsage, Usage: llmdomain.Usage{InputTokens: 40, OutputTokens: 20, CostMicroUSD: 10}},
				{Kind: llmdomain.EventDone, FinishReason: "tool_calls"},
			},
			// Parent step 2: delegate_subagent in narrowed ask mode.
			{
				{Kind: llmdomain.EventToolCall, ToolCall: llmdomain.ToolCall{
					ID: "tc_sub", Name: "delegate_subagent",
					Input: `{"title":"reader","prompt":"read readme.txt","mode":"ask","budget_tokens":500}`,
				}},
				{Kind: llmdomain.EventUsage, Usage: llmdomain.Usage{InputTokens: 50, OutputTokens: 25, CostMicroUSD: 12}},
				{Kind: llmdomain.EventDone, FinishReason: "tool_calls"},
			},
			// Child step 1: read_file readme.txt.
			{
				{Kind: llmdomain.EventToolCall, ToolCall: llmdomain.ToolCall{
					ID: "tc_read", Name: "read_file",
					Input: `{"path":"readme.txt"}`,
				}},
				{Kind: llmdomain.EventUsage, Usage: llmdomain.Usage{InputTokens: 30, OutputTokens: 15, CostMicroUSD: 5}},
				{Kind: llmdomain.EventDone, FinishReason: "tool_calls"},
			},
			// Child step 2: return distilled findings.
			{
				{Kind: llmdomain.EventTextDelta, Text: "found umbral-h2-e2e in readme.txt"},
				{Kind: llmdomain.EventUsage, Usage: llmdomain.Usage{InputTokens: 35, OutputTokens: 20, CostMicroUSD: 6}},
				{Kind: llmdomain.EventDone, FinishReason: "stop"},
			},
			// Parent step 3: final answer.
			{
				{Kind: llmdomain.EventTextDelta, Text: "done with plan and subagent"},
				{Kind: llmdomain.EventUsage, Usage: llmdomain.Usage{InputTokens: 60, OutputTokens: 15, CostMicroUSD: 15}},
				{Kind: llmdomain.EventDone, FinishReason: "stop"},
			},
		},
	}

	rt, err := agents.New(ctx, agents.Config{
		Store:   thStore,
		Models:  models,
		Tools:   toolReg,
		Bus:     eventBus,
		NewID:   store.NewID,
		Metrics: metrics,
		Tracer:  agentTracer{t: telemetry, traces: traceSvc},
		IsRepo:  func(string) bool { return false },
	})
	if err != nil {
		t.Fatal(err)
	}
	rtRef.Store(rt)
	defer rt.Close()

	parent, err := rt.Create(ctx, agentsdomain.CreateParams{
		Title:        "H2 parent",
		Mode:         agentsdomain.CreateParams{}.Mode, // defaults to normal
		Cwd:          workDir,
		MaxSteps:     10,
		BudgetTokens: 2000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if parent.Mode != secdomain.ModeNormal {
		t.Fatalf("expected normal mode, got %s", parent.Mode)
	}

	evSub := eventBus.Subscribe(agentsports.KindThreadPlanUpdated, agentsports.KindThreadTurnFinished)
	defer evSub.Close()

	if _, err := rt.Send(ctx, agentsports.SendParams{ThreadID: parent.ID, Text: "plan and delegate"}); err != nil {
		t.Fatal(err)
	}

	var sawPlanEvent bool
	var parentEnd agentsports.TurnFinished
	deadline := time.After(15 * time.Second)
	for parentEnd.ThreadID == "" {
		select {
		case ev := <-evSub.C():
			switch e := ev.(type) {
			case agentsports.ThreadPlanUpdated:
				if e.ThreadID == parent.ID && len(e.Steps) == 2 {
					sawPlanEvent = true
				}
			case agentsports.TurnFinished:
				if e.ThreadID == parent.ID {
					parentEnd = e
				}
			}
		case <-deadline:
			t.Fatal("timed out waiting for parent turn to finish")
		}
	}
	if !sawPlanEvent {
		t.Fatal("expected thread.plan_updated event on bus")
	}
	if parentEnd.StopReason != agentsdomain.StopEndTurn {
		t.Fatalf("expected StopEndTurn, got %s", parentEnd.StopReason)
	}

	// Verify plan persisted in SQLite.
	steps, err := rt.Plan(ctx, parent.ID)
	if err != nil || len(steps) != 2 || steps[0].Title != "Inspect readme" {
		t.Fatalf("expected persisted plan in SQLite, got %+v err=%v", steps, err)
	}

	// Verify parent tokens & cost include child deduction (parent 210 + child 100 = 310 tokens).
	gotParent, err := rt.Get(ctx, parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotParent.TokensUsed != 310 {
		t.Fatalf("expected parent TokensUsed=310 (including child deduction), got %d", gotParent.TokensUsed)
	}

	// Verify subagent span persisted in SQLite trace_spans linking parent -> child.
	turns, err := traceSvc.List(ctx, tracesdomain.ListFilter{Limit: 10})
	if err != nil || len(turns) < 2 {
		t.Fatalf("expected at least 2 persisted trace turns (parent + child), got %d err=%v", len(turns), err)
	}
	var sawSubagentSpan bool
	for _, tr := range turns {
		if tr.ThreadID != parent.ID {
			continue
		}
		detail, err := traceSvc.Get(ctx, tr.TraceID)
		if err != nil {
			t.Fatalf("traceSvc.Get: %v", err)
		}
		for _, sp := range detail.Spans {
			if sp.Kind == "subagent" && sp.Name == "delegate_subagent" {
				sawSubagentSpan = true
			}
		}
	}
	if !sawSubagentSpan {
		t.Fatalf("expected persisted subagent span in SQLite trace_spans for parent %s", parent.ID)
	}

	// Verify thread.fork at step 1 copies history + plan into SQLite without mutating parent.
	forked, err := rt.Fork(ctx, agentsports.ForkParams{ThreadID: parent.ID, Step: 1, Title: "step-1-branch"})
	if err != nil {
		t.Fatalf("Fork: %v", err)
	}
	if forked.ParentThreadID != parent.ID {
		t.Fatalf("expected forked.ParentThreadID=%s, got %q", parent.ID, forked.ParentThreadID)
	}
	forkMsgs, err := rt.Messages(ctx, forked.ID)
	if err != nil || len(forkMsgs) != 2 {
		t.Fatalf("expected 2 messages on step-1 fork (user + step 1 assistant), got %d err=%v", len(forkMsgs), err)
	}
	forkPlan, err := rt.Plan(ctx, forked.ID)
	if err != nil || len(forkPlan) != 2 {
		t.Fatalf("expected copied plan on fork, got %+v err=%v", forkPlan, err)
	}
	parentMsgs, _ := rt.Messages(ctx, parent.ID)
	if len(parentMsgs) != 4 {
		t.Fatalf("expected parent thread untouched with 4 messages, got %d", len(parentMsgs))
	}
}
