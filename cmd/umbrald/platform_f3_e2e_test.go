package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ecrespo/umbral/internal/acpserver"
	acpdomain "github.com/ecrespo/umbral/internal/acpserver/domain"
	acpports "github.com/ecrespo/umbral/internal/acpserver/ports"
	"github.com/ecrespo/umbral/internal/agents"
	"github.com/ecrespo/umbral/internal/agents/adapters/threadstore"
	agentsdomain "github.com/ecrespo/umbral/internal/agents/domain"
	agentsports "github.com/ecrespo/umbral/internal/agents/ports"
	"github.com/ecrespo/umbral/internal/api"
	"github.com/ecrespo/umbral/internal/bus"
	"github.com/ecrespo/umbral/internal/client"
	llmdomain "github.com/ecrespo/umbral/internal/llmgw/domain"
	"github.com/ecrespo/umbral/internal/mcpserver"
	"github.com/ecrespo/umbral/internal/obs"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/store"
	"github.com/ecrespo/umbral/internal/tools/adapters/builtin"
	"github.com/ecrespo/umbral/internal/tools/adapters/registry"
	"github.com/ecrespo/umbral/internal/tools/adapters/wasmtools"
	tracesdomain "github.com/ecrespo/umbral/internal/traces/domain"
	wazeroadapter "github.com/ecrespo/umbral/internal/wasm/adapters/wazero"
	wasmdomain "github.com/ecrespo/umbral/internal/wasm/domain"
)

type f3ClientCaller struct{ c *client.Client }

func (d f3ClientCaller) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := d.c.Call(ctx, method, params, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

type f3ACPBackend struct {
	rt  *agents.Runtime
	bus *bus.Bus
}

func (b f3ACPBackend) NewSession(ctx context.Context, p acpports.NewSessionParams) (acpdomain.SessionInfo, error) {
	th, err := b.rt.Create(ctx, agentsdomain.CreateParams{
		Title:    p.Title,
		Mode:     secdomain.Mode(p.Mode),
		Cwd:      p.CWD,
		Worktree: p.Worktree,
	})
	if err != nil {
		return acpdomain.SessionInfo{}, err
	}
	return acpdomain.SessionInfo{
		SessionID:  th.ID,
		ThreadID:   th.ID,
		Mode:       string(th.Mode),
		WorktreeID: th.WorktreeID,
	}, nil
}

func (b f3ACPBackend) Prompt(ctx context.Context, sessionID, text string, onUpdate func(acpdomain.PromptUpdate)) (acpdomain.PromptResult, error) {
	sub := b.bus.SubscribeBuffered(32, agentsports.KindThreadTurnFinished)
	defer sub.Close()
	if _, err := b.rt.Send(ctx, agentsports.SendParams{ThreadID: sessionID, Text: text}); err != nil {
		return acpdomain.PromptResult{}, err
	}
	var fin agentsports.TurnFinished
	deadline := time.After(10 * time.Second)
	for fin.ThreadID == "" {
		select {
		case raw := <-sub.C():
			if ev, ok := raw.(agentsports.TurnFinished); ok && ev.ThreadID == sessionID {
				fin = ev
			}
		case <-deadline:
			return acpdomain.PromptResult{}, context.DeadlineExceeded
		}
	}
	msgs, _ := b.rt.Messages(ctx, sessionID)
	answer := ""
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == agentsdomain.RoleAssistant {
			answer = msgs[i].Content
			break
		}
	}
	if onUpdate != nil && answer != "" {
		onUpdate(acpdomain.PromptUpdate{SessionID: sessionID, Kind: "agent_message_chunk", Text: answer})
	}
	return acpdomain.PromptResult{StopReason: string(fin.StopReason), Output: answer}, nil
}

func (b f3ACPBackend) Cancel(ctx context.Context, sessionID string) error {
	_, err := b.rt.Cancel(ctx, sessionID)
	return err
}

func initGitRepo(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.email", "test@umbral.local"},
		{"config", "user.name", "Umbral Test"},
		{"add", "README.md"},
		{"commit", "-m", "initial"},
	} {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, string(out))
		}
	}
}

// TestEndToEndF3PlatformBackgroundMCPACPWASM_REQ_MCPS_002 exercises all three Phase F3 Platform
// slices together against real SQLite WAL, a real git repo + worktree engine, real JSON-RPC API
// server, MCP server, ACP server, and pure-Go wazero WASM tool execution.
func TestEndToEndF3PlatformBackgroundMCPACPWASM_REQ_MCPS_002(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	// Use /tmp with explicit 0700 so socket/token creation satisfies strict 0700 checks.
	tmp, err := os.MkdirTemp("/tmp", "umbral-f3-e2e-*")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(tmp, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(tmp) })

	repoDir := filepath.Join(tmp, "repo")
	initGitRepo(t, repoDir)

	db, err := store.Open(ctx, store.Options{Path: filepath.Join(tmp, "umbral.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	eventBus := bus.New()
	logger := slog.New(slog.DiscardHandler)
	metrics := obs.NewMetrics()
	telemetry, err := obs.NewTelemetry(ctx, obs.TelemetryConfig{Version: "test", Metrics: metrics})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = telemetry.Shutdown(ctx) }()

	traceSvc, err := newTracesService(db, func(s string) string { return secdomain.Redact(s).Text })
	if err != nil {
		t.Fatal(err)
	}
	thStore, err := threadstore.New(db)
	if err != nil {
		t.Fatal(err)
	}
	wtEngine := newWorktrees(ctx, db, 10*time.Second, logger)

	// Register built-ins + pure-Go wazero WASM tool `wasm_demo_hello`.
	toolReg, err := registry.New(builtin.All(builtin.Config{})...)
	if err != nil {
		t.Fatal(err)
	}
	wasmTool, err := wasmtools.NewTool(wasmtools.ToolConfig{
		PluginName:     "demo",
		ToolName:       "hello",
		WASMBytes:      e2eHelloWASM,
		ExpectedSHA256: wasmdomain.Digest(e2eHelloWASM),
		Runtime:        wazeroadapter.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := toolReg.Register(wasmTool); err != nil {
		t.Fatal(err)
	}

	models := &scriptedModelPort{
		scripts: [][]llmdomain.Event{
			// 1. Background job turn: finish cleanly in worktree.
			{
				{Kind: llmdomain.EventTextDelta, Text: "background job done"},
				{Kind: llmdomain.EventDone, FinishReason: "stop"},
			},
			// 2. ACP session step 1: invoke pure-Go wazero tool `wasm_demo_hello`.
			{
				{Kind: llmdomain.EventToolCall, ToolCall: llmdomain.ToolCall{
					ID: "tc_wasm", Name: "wasm_demo_hello", Input: `{}`,
				}},
				{Kind: llmdomain.EventDone, FinishReason: "tool_calls"},
			},
			// 3. ACP session step 2: return answer incorporating WASM output.
			{
				{Kind: llmdomain.EventTextDelta, Text: "wasm returned hello-wasm"},
				{Kind: llmdomain.EventDone, FinishReason: "stop"},
			},
		},
	}

	rt, err := agents.New(ctx, agents.Config{
		Store:     thStore,
		Models:    models,
		Tools:     toolReg,
		Bus:       eventBus,
		Worktrees: runtimeWorktrees{svc: wtEngine},
		NewID:     store.NewID,
		Metrics:   metrics,
		Tracer:    agentTracer{t: telemetry, traces: traceSvc},
		IsRepo:    isRepo,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	bgSvc, err := newBackgroundService(ctx, db, eventBus, rt, func() bool { return false })
	if err != nil {
		t.Fatal(err)
	}

	// Start real JSON-RPC API server on Unix socket.
	sock := filepath.Join(tmp, "umbral.sock")
	tokPath := filepath.Join(tmp, "token")
	apiSrv, err := api.Listen(ctx, api.Config{
		SocketPath:      sock,
		TokenPath:       tokPath,
		DaemonVersion:   "0.1.0-f3-e2e",
		Traces:          traceSvc,
		Threads:         rt,
		Worktrees:       wtEngine,
		WorktreeThreads: rt,
		Background:      bgSvc,
		Bus:             eventBus,
	})
	if err != nil {
		t.Fatal(err)
	}
	apiDone := make(chan struct{})
	go func() {
		defer close(apiDone)
		_ = apiSrv.Serve(ctx)
	}()
	defer func() {
		cancel()
		<-apiDone
	}()

	cli, err := client.Connect(ctx, client.Options{
		SocketPath:  sock,
		ClientKind:  string(api.ClientCLI),
		NoAutostart: true,
	})
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	defer func() { _ = cli.Close() }()

	// --- 1. MCP Server over live daemon: submit worktree-isolated background job via policy-mediated tool ---
	mcpSrv, err := mcpserver.NewServer(mcpserver.Config{
		Backend: f3ClientCaller{c: cli},
		Redact:  func(s string) string { return secdomain.Redact(s).Text },
	})
	if err != nil {
		t.Fatal(err)
	}
	submitCall, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{
			"name": "umbral_background_submit",
			"arguments": map[string]any{
				"cwd": repoDir, "prompt": "verify repo", "mode": "auto-edit", "title": "f3-bg",
			},
		},
	})
	mcpResp, ok := mcpSrv.HandleRaw(ctx, submitCall)
	if !ok || mcpResp.Error != nil {
		t.Fatalf("MCP umbral_background_submit failed: %+v", mcpResp)
	}
	resJSON, _ := json.Marshal(mcpResp.Result)
	if !strings.Contains(string(resJSON), "bgj_") {
		t.Fatalf("expected bgj_ ID in MCP background submit result: %s", string(resJSON))
	}

	// Wait for background worker to create a real git worktree and complete the job.
	var completedJobID, wtID string
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		jobs, _ := bgSvc.List(ctx, "", 10)
		if len(jobs) == 1 && jobs[0].Status == "completed" {
			completedJobID = jobs[0].ID
			wtID = jobs[0].WorktreeID
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if completedJobID == "" || wtID == "" {
		jobs, _ := bgSvc.List(ctx, "", 10)
		t.Fatalf("expected completed background job with real worktree_id, got %+v", jobs)
	}

	// --- 2. ACP Server driving live agent runtime + pure-Go wazero WASM tool + local trace store ---
	acpSrv, err := acpserver.NewServer(acpserver.Config{
		Backend: f3ACPBackend{rt: rt, bus: eventBus},
		Redact:  func(s string) string { return secdomain.Redact(s).Text },
	})
	if err != nil {
		t.Fatal(err)
	}
	newSessReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 10, "method": "session/new",
		"params": map[string]any{"cwd": repoDir, "mode": "ask", "title": "acp-wasm"},
	})
	newSessResp, _ := acpSrv.HandleRaw(ctx, newSessReq, nil)
	if newSessResp.Error != nil {
		t.Fatalf("ACP session/new failed: %+v", newSessResp.Error)
	}
	sessInfo := newSessResp.Result.(acpdomain.SessionInfo)

	promptReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 11, "method": "session/prompt",
		"params": map[string]any{"sessionId": sessInfo.SessionID, "prompt": "run wasm hello"},
	})
	var updates []acpdomain.PromptUpdate
	promptResp, _ := acpSrv.HandleRaw(ctx, promptReq, func(u acpdomain.PromptUpdate) {
		updates = append(updates, u)
	})
	if promptResp.Error != nil {
		t.Fatalf("ACP session/prompt failed: %+v", promptResp.Error)
	}
	pr := promptResp.Result.(acpdomain.PromptResult)
	if pr.StopReason != "end_turn" || !strings.Contains(pr.Output, "hello-wasm") || len(updates) == 0 {
		t.Fatalf("unexpected ACP prompt result: %+v updates=%+v", pr, updates)
	}

	// Confirm the WASM tool call was recorded as Tainted=true in SQLite and traced in internal/traces!
	calls, err := thStore.ToolCalls(ctx, sessInfo.ThreadID)
	if err != nil || len(calls) != 1 || calls[0].Tool != "wasm_demo_hello" || !calls[0].Tainted {
		t.Fatalf("expected tainted wasm_demo_hello tool call persisted, got %+v err=%v", calls, err)
	}
	turns, err := traceSvc.List(ctx, tracesdomain.ListFilter{Limit: 10})
	if err != nil || len(turns) < 2 {
		t.Fatalf("expected >= 2 persisted local traces (background job + ACP WASM session), got %d err=%v", len(turns), err)
	}
}
