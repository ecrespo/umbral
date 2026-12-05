package main

import (
	"context"
	"iter"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ecrespo/umbral/internal/agents"
	"github.com/ecrespo/umbral/internal/agents/adapters/threadstore"
	agentsdomain "github.com/ecrespo/umbral/internal/agents/domain"
	agentsports "github.com/ecrespo/umbral/internal/agents/ports"
	"github.com/ecrespo/umbral/internal/bus"
	harnessdomain "github.com/ecrespo/umbral/internal/harness/domain"
	llmdomain "github.com/ecrespo/umbral/internal/llmgw/domain"
	"github.com/ecrespo/umbral/internal/obs"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/store"
	"github.com/ecrespo/umbral/internal/tools/adapters/builtin"
	"github.com/ecrespo/umbral/internal/tools/adapters/registry"
)

type scriptedModelPort struct {
	mu      sync.Mutex
	scripts [][]llmdomain.Event
	calls   []agentsports.ModelCall
}

func (m *scriptedModelPort) Stream(_ context.Context, call agentsports.ModelCall) (iter.Seq2[llmdomain.Event, error], error) {
	m.mu.Lock()
	m.calls = append(m.calls, call)
	idx := len(m.calls) - 1
	var script []llmdomain.Event
	if idx < len(m.scripts) {
		script = m.scripts[idx]
	} else {
		script = m.scripts[len(m.scripts)-1]
	}
	m.mu.Unlock()
	return func(yield func(llmdomain.Event, error) bool) {
		for _, ev := range script {
			if !yield(ev, nil) {
				return
			}
		}
	}, nil
}

func (*scriptedModelPort) Window(context.Context, string, string) int64   { return 32000 }
func (*scriptedModelPort) Available(context.Context, string, string) bool { return true }
func (*scriptedModelPort) Local(context.Context, string, string) bool     { return true }

func TestEndToEndHarnessSelfCorrectsBrokenBuildAndBreaksDoomLoop_REQ_HRN_005(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	tmp := t.TempDir()
	workDir := filepath.Join(tmp, "repo")
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "note.txt"), []byte("hello"), 0o600); err != nil {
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
	toolReg, err := registry.New(builtin.All(builtin.Config{})...)
	if err != nil {
		t.Fatal(err)
	}

	profile := harnessdomain.DefaultProfile()
	profile.DoomLoopThreshold = 2
	profile.DoomLoopWindow = 6
	profile.VerifyCommands = []string{"test -f fixed.ok"}
	profile.MaxVerifyRetries = 2
	pipe := newHarnessPipeline(profile, tmp, nil)

	// Scenario A: Loop 2 BeforeStop catches missing fixed.ok, feeds error back into Loop 1,
	// agent writes fixed.ok, and Loop 2 allows end_turn!
	modelsA := &scriptedModelPort{
		scripts: [][]llmdomain.Event{
			// Step 1: premature stop without writing fixed.ok
			{
				{Kind: llmdomain.EventTextDelta, Text: "I think everything is fixed."},
				{Kind: llmdomain.EventDone, FinishReason: "stop"},
			},
			// Step 2: after Loop 2 feedback, agent creates fixed.ok
			{
				{Kind: llmdomain.EventToolCall, ToolCall: llmdomain.ToolCall{ID: "tc_fix", Name: "write_file", Input: `{"path":"fixed.ok","content":"ok"}`}},
				{Kind: llmdomain.EventDone, FinishReason: "tool_calls"},
			},
			// Step 3: final answer passes Loop 2 verifier
			{
				{Kind: llmdomain.EventTextDelta, Text: "Created fixed.ok and verified."},
				{Kind: llmdomain.EventDone, FinishReason: "stop"},
			},
		},
	}

	finished := eventBus.Subscribe(agentsports.KindThreadTurnFinished)
	defer finished.Close()

	rtA, err := agents.New(ctx, agents.Config{
		Store:          thStore,
		Models:         modelsA,
		Tools:          toolReg,
		Bus:            eventBus,
		NewID:          store.NewID,
		Metrics:        metrics,
		Tracer:         agentTracer{t: telemetry, traces: traceSvc},
		Harness:        pipe,
		HarnessProfile: profile,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rtA.Close()

	thA, err := rtA.Create(ctx, agentsdomain.CreateParams{Cwd: workDir, Mode: secdomain.ModeAutoEdit})
	if err != nil {
		t.Fatal(err)
	}
	resA, err := rtA.Send(ctx, agentsports.SendParams{ThreadID: thA.ID, Text: "produce fixed.ok"})
	if err != nil {
		t.Fatal(err)
	}

	var endA agentsports.TurnFinished
	select {
	case ev := <-finished.C():
		endA = ev.(agentsports.TurnFinished)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for Scenario A turn_finished")
	}
	if endA.StopReason != agentsdomain.StopEndTurn {
		t.Fatalf("Scenario A stop = %s, want end_turn", endA.StopReason)
	}
	if _, err := os.Stat(filepath.Join(workDir, "fixed.ok")); err != nil {
		t.Fatalf("expected fixed.ok created after Loop 2 self-correction: %v", err)
	}
	if len(modelsA.calls) != 3 {
		t.Fatalf("expected 3 Loop 1 steps (premature stop -> verify fail -> fix -> verify pass), got %d", len(modelsA.calls))
	}
	detailA, err := traceSvc.Get(ctx, resA.TurnID)
	if err != nil {
		t.Fatalf("traceSvc.Get: %v", err)
	}
	verifySpans := 0
	for _, sp := range detailA.Spans {
		if sp.Kind == "verify" {
			verifySpans++
		}
	}
	if verifySpans < 2 {
		t.Fatalf("expected >= 2 verify spans recorded in local trace store, got %d", verifySpans)
	}

	// Scenario B: DoomLoopMiddleware nudges once then aborts repeating read_file with stop_reason = doom_loop.
	modelsB := &scriptedModelPort{
		scripts: [][]llmdomain.Event{
			{
				{Kind: llmdomain.EventToolCall, ToolCall: llmdomain.ToolCall{ID: "tc_loop", Name: "read_file", Input: `{"path":"note.txt"}`}},
				{Kind: llmdomain.EventDone, FinishReason: "tool_calls"},
			},
		},
	}
	rtB, err := agents.New(ctx, agents.Config{
		Store:          thStore,
		Models:         modelsB,
		Tools:          toolReg,
		Bus:            eventBus,
		NewID:          store.NewID,
		Metrics:        metrics,
		Tracer:         agentTracer{t: telemetry, traces: traceSvc},
		Harness:        pipe,
		HarnessProfile: profile,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rtB.Close()

	thB, err := rtB.Create(ctx, agentsdomain.CreateParams{Cwd: workDir, Mode: secdomain.ModeAutoEdit, MaxSteps: 15})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rtB.Send(ctx, agentsports.SendParams{ThreadID: thB.ID, Text: "read note"}); err != nil {
		t.Fatal(err)
	}
	var endB agentsports.TurnFinished
	select {
	case ev := <-finished.C():
		endB = ev.(agentsports.TurnFinished)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for Scenario B turn_finished")
	}
	if endB.StopReason != agentsdomain.StopDoomLoop {
		t.Fatalf("Scenario B stop = %s, want doom_loop", endB.StopReason)
	}
	if len(modelsB.calls) >= 10 {
		t.Fatalf("expected doom_loop breaker to stop well before max_steps, ran %d calls", len(modelsB.calls))
	}
	// Confirm corrective nudge was injected into model history before abort.
	sawNudge := false
	for _, call := range modelsB.calls {
		for _, m := range call.Request.Messages {
			if strings.Contains(m.Text, "Doom-loop guard") {
				sawNudge = true
			}
		}
	}
	if !sawNudge {
		t.Fatal("expected DoomLoopMiddleware nudge in model history before abort")
	}
}
