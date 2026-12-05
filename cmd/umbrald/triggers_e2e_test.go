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
	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	sessports "github.com/ecrespo/umbral/internal/sessions/ports"
	"github.com/ecrespo/umbral/internal/store"
	"github.com/ecrespo/umbral/internal/tools/adapters/builtin"
	"github.com/ecrespo/umbral/internal/tools/adapters/registry"
	"github.com/ecrespo/umbral/internal/triggers"
	"github.com/ecrespo/umbral/internal/triggers/adapters/sources"
	"github.com/ecrespo/umbral/internal/triggers/adapters/triggerstore"
	trgdomain "github.com/ecrespo/umbral/internal/triggers/domain"
)

type toggleOfflinePolicy struct {
	offline  atomic.Bool
	hasLocal atomic.Bool
}

func (p *toggleOfflinePolicy) IsOffline() bool     { return p.offline.Load() }
func (p *toggleOfflinePolicy) HasLocalModel() bool { return p.hasLocal.Load() }

// TestEndToEndTriggerRespectsPolicyRateLimitAndOffline_REQ_TRG_002 proves Loop 3 end-to-end
// over real SQLite, bus, agents.Runtime, and built-in tools:
//  1. A failed user command block fires an enabled trigger and launches a bounded thread whose
//     write_file action in normal mode MUST pause for explicit user approval (REQ-TRG-002).
//  2. A burst exceeding rate_limit_per_hr is recorded as `rate_limited` in SQLite `trigger_runs`.
//  3. When offline=true with no local model, events are recorded as `skipped_offline`.
func TestEndToEndTriggerRespectsPolicyRateLimitAndOffline_REQ_TRG_002(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	tmp := t.TempDir()
	workDir := filepath.Join(tmp, "repo")
	if err := os.MkdirAll(workDir, 0o700); err != nil {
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

	thStore, err := threadstore.New(db)
	if err != nil {
		t.Fatal(err)
	}
	toolReg, err := registry.New(builtin.All(builtin.Config{})...)
	if err != nil {
		t.Fatal(err)
	}

	models := &scriptedModelPort{
		scripts: [][]llmdomain.Event{
			// Triggered turn step 1: tries to write a file — in normal mode MUST ask approval!
			{
				{Kind: llmdomain.EventToolCall, ToolCall: llmdomain.ToolCall{
					ID: "tc_w1", Name: "write_file", Input: `{"path":"autofix.txt","content":"unapproved"}`,
				}},
				{Kind: llmdomain.EventDone, FinishReason: "tool_calls"},
			},
			// Step 2: after user denies approval, concludes cleanly.
			{
				{Kind: llmdomain.EventTextDelta, Text: "stopped after user denied write"},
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
		Tracer:  agentTracer{t: telemetry},
		IsRepo:  func(string) bool { return false },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	trgStore, err := triggerstore.New(db)
	if err != nil {
		t.Fatal(err)
	}
	offlinePol := &toggleOfflinePolicy{}
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	trgSvc, err := triggers.NewService(triggers.Config{
		Store:      trgStore,
		Launcher:   triggerRuntimeLauncher{rt: rt},
		Offline:    offlinePol,
		NewID:      store.NewID,
		Now:        func() time.Time { return now },
		DefaultCWD: workDir,
	})
	if err != nil {
		t.Fatal(err)
	}

	trig, err := trgSvc.Add(ctx, trgdomain.CreateParams{
		Name:           "go-test-autofix",
		Kind:           trgdomain.KindBlockFailed,
		Filter:         trgdomain.Filter{CommandRegex: `^go test`, DedupWindowS: 1, MaxSteps: 5},
		PromptTemplate: "Diagnose failed {{command}} (exit {{exit_code}})",
		Mode:           secdomain.ModeNormal,
		RateLimitPerHr: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := trgSvc.Enable(ctx, trig.ID); err != nil {
		t.Fatal(err)
	}

	// Subscribe to approval requests and turn completions before firing the block event.
	sub := eventBus.SubscribeBuffered(32, agentsports.KindApprovalRequested, agentsports.KindThreadTurnFinished)
	defer sub.Close()

	bsub := sources.NewBlockSubscriber(eventBus, trgSvc)
	exit1 := 1
	runs := bsub.HandleBlock(ctx, sessdomain.Block{
		ID: "blk_fail_1", Origin: sessdomain.OriginUser, Command: "go test ./...", CWD: workDir, ExitCode: &exit1,
	})
	if len(runs) != 1 || runs[0].Status != trgdomain.RunLaunched || runs[0].ThreadID == "" {
		t.Fatalf("expected 1 launched trigger run, got %+v", runs)
	}
	triggeredThreadID := runs[0].ThreadID

	// Verify the triggered turn pauses for user approval on write_file (policy floor intact).
	var sawApproval, sawFinished bool
	deadline := time.After(10 * time.Second)
	for !sawFinished {
		select {
		case raw := <-sub.C():
			switch ev := raw.(type) {
			case agentsports.ApprovalRequested:
				if ev.Approval.ThreadID == triggeredThreadID {
					sawApproval = true
					if _, err := rt.Respond(ctx, agentsdomain.Response{
						ApprovalID: ev.Approval.ID,
						Approve:    false,
						Scope:      agentsdomain.ScopeOnce,
					}); err != nil {
						t.Fatalf("Respond deny: %v", err)
					}
				}
			case agentsports.TurnFinished:
				if ev.ThreadID == triggeredThreadID {
					sawFinished = true
				}
			}
		case <-deadline:
			t.Fatal("timed out waiting for triggered turn approval and finish")
		}
	}
	if !sawApproval {
		t.Fatal("expected triggered thread in normal mode to pause for explicit user approval")
	}
	if _, err := os.Stat(filepath.Join(workDir, "autofix.txt")); !os.IsNotExist(err) {
		t.Fatal("unapproved autofix.txt should not exist on disk")
	}

	// 2. Second failed block within the same hour MUST be audited as rate_limited.
	now = now.Add(5 * time.Second)
	runs2 := bsub.HandleBlock(ctx, sessdomain.Block{
		ID: "blk_fail_2", Origin: sessdomain.OriginUser, Command: "go test ./pkg/...", CWD: workDir, ExitCode: &exit1,
	})
	if len(runs2) != 1 || runs2[0].Status != trgdomain.RunRateLimited {
		t.Fatalf("expected rate_limited on second burst within hour, got %+v", runs2)
	}

	// 3. Advance past 1h and set router.offline = true with no local model -> skipped_offline.
	now = now.Add(65 * time.Minute)
	offlinePol.offline.Store(true)
	offlinePol.hasLocal.Store(false)
	runs3 := bsub.HandleBlock(ctx, sessdomain.Block{
		ID: "blk_fail_3", Origin: sessdomain.OriginUser, Command: "go test ./cmd/...", CWD: workDir, ExitCode: &exit1,
	})
	if len(runs3) != 1 || runs3[0].Status != trgdomain.RunSkippedOffline {
		t.Fatalf("expected skipped_offline under offline policy, got %+v", runs3)
	}

	// Confirm all 3 audit rows persisted in SQLite `trigger_runs`.
	audit, err := trgSvc.Runs(ctx, trig.ID, 10)
	if err != nil || len(audit) != 3 {
		t.Fatalf("expected 3 persisted trigger_runs audit rows, got %d (%+v) err=%v", len(audit), audit, err)
	}
	_ = sessports.KindBlockClosed
}
