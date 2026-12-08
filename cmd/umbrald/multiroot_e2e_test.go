package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ecrespo/umbral/internal/agents"
	"github.com/ecrespo/umbral/internal/agents/adapters/threadstore"
	agentsdomain "github.com/ecrespo/umbral/internal/agents/domain"
	agentsports "github.com/ecrespo/umbral/internal/agents/ports"
	"github.com/ecrespo/umbral/internal/api"
	"github.com/ecrespo/umbral/internal/bus"
	"github.com/ecrespo/umbral/internal/context/adapters/local"
	llmdomain "github.com/ecrespo/umbral/internal/llmgw/domain"
	"github.com/ecrespo/umbral/internal/obs"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/store"
	"github.com/ecrespo/umbral/internal/tools/adapters/builtin"
	"github.com/ecrespo/umbral/internal/tools/adapters/registry"
)

// TestMultiRepoWorkspaceEndToEnd_REQ_WS_011 exercises a single auto-edit thread across
// three independent repositories attached to one workspace (two individually write-approved,
// one kept read-only) plus a multimodal PNG attachment against a real SQLite store,
// real workspaceContextAPI, real local gatherer, real builtin tools, and real agents.Runtime
// (T-MW-09, REQ-WS-011, REQ-CTX-006, REQ-CTX-007, REQ-LLM-011).
func TestMultiRepoWorkspaceEndToEnd_REQ_WS_011(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	tmp := t.TempDir()
	repoGo := filepath.Join(tmp, "repo-go")
	repoNode := filepath.Join(tmp, "repo-node")
	repoPy := filepath.Join(tmp, "repo-py")
	for _, d := range []string{repoGo, repoNode, repoPy} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	if err := os.WriteFile(filepath.Join(repoGo, "go.mod"), []byte("module example.com/a\n\ngo 1.25\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoNode, "package.json"), []byte(`{"name":"repo-node"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoPy, "pyproject.toml"), []byte("[project]\nname='repo-py'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13, 'I', 'H', 'D', 'R'}
	imgPath := filepath.Join(tmp, "architecture.png")
	if err := os.WriteFile(imgPath, pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(tmp, "data", "umbral.db")
	settingsPath := filepath.Join(tmp, "config", "config.toml")
	socketPath := filepath.Join(tmp, "run", "umbral.sock")
	for _, d := range []string{filepath.Dir(dbPath), filepath.Dir(settingsPath), filepath.Dir(socketPath)} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	db, err := store.Open(ctx, store.Options{Path: dbPath})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	// Seed workspace w1.
	if _, err := db.DB().ExecContext(ctx,
		`INSERT INTO workspaces(id, label, cwd, order_index, created_at) VALUES ('w1', 'multi', ?, 0, 1757592000000)`, repoGo); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}

	// Attach all 3 repos via real workspaceContextAPI; approve repo-go and repo-node 1-by-1, leave repo-py read-only.
	wctx := &workspaceContextAPI{
		db:            db,
		protectedDirs: protectedWriteDirs(settingsPath, dbPath, socketPath, filepath.Join(tmp, "home")),
	}
	itGo, err := wctx.Add(ctx, api.WorkspaceContextAddParams{WorkspaceID: "w1", Kind: "folder", Path: repoGo, Label: "repo-go"})
	if err != nil {
		t.Fatalf("attach repo-go: %v", err)
	}
	itNode, err := wctx.Add(ctx, api.WorkspaceContextAddParams{WorkspaceID: "w1", Kind: "folder", Path: repoNode, Label: "repo-node"})
	if err != nil {
		t.Fatalf("attach repo-node: %v", err)
	}
	itPy, err := wctx.Add(ctx, api.WorkspaceContextAddParams{WorkspaceID: "w1", Kind: "folder", Path: repoPy, Label: "repo-py"})
	if err != nil {
		t.Fatalf("attach repo-py: %v", err)
	}
	if itGo.WriteApproved || itNode.WriteApproved || itPy.WriteApproved {
		t.Fatal("all newly attached folders must start read-only")
	}
	if _, err := wctx.SetWriteApproved(ctx, "w1", itGo.ID, true); err != nil {
		t.Fatalf("approve repo-go: %v", err)
	}
	if _, err := wctx.SetWriteApproved(ctx, "w1", itNode.ID, true); err != nil {
		t.Fatalf("approve repo-node: %v", err)
	}

	goFile := filepath.Join(repoGo, "updated.txt")
	nodeFile := filepath.Join(repoNode, "updated.txt")
	pyFile := filepath.Join(repoPy, "blocked.txt")
	mustJSONArgs := func(m map[string]string) string {
		b, _ := json.Marshal(m)
		return string(b)
	}

	models := &scriptedModelPort{
		scripts: [][]llmdomain.Event{
			{
				{Kind: llmdomain.EventToolCall, ToolCall: llmdomain.ToolCall{
					ID: "tc_go", Name: "write_file", Input: mustJSONArgs(map[string]string{"path": goFile, "content": "go-v2\n"}),
				}},
				{Kind: llmdomain.EventToolCall, ToolCall: llmdomain.ToolCall{
					ID: "tc_node", Name: "write_file", Input: mustJSONArgs(map[string]string{"path": nodeFile, "content": "node-v2\n"}),
				}},
				{Kind: llmdomain.EventToolCall, ToolCall: llmdomain.ToolCall{
					ID: "tc_py", Name: "write_file", Input: mustJSONArgs(map[string]string{"path": pyFile, "content": "py-blocked\n"}),
				}},
				{Kind: llmdomain.EventDone, FinishReason: "tool_calls"},
			},
			{
				{Kind: llmdomain.EventTextDelta, Text: "Updated repo-go and repo-node; repo-py write was denied."},
				{Kind: llmdomain.EventDone, FinishReason: "end_turn"},
			},
		},
	}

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

	rt, err := agents.New(ctx, agents.Config{
		Store:            thStore,
		Models:           models,
		Tools:            toolReg,
		Bus:              eventBus,
		Context:          local.New(local.Config{}),
		WorkspaceContext: storeWorkspaceContextReader{db: db},
		NewID:            store.NewID,
		Metrics:          metrics,
		Tracer:           agentTracer{t: telemetry},
		IsRepo:           func(string) bool { return false },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	th, err := rt.Create(ctx, agentsdomain.CreateParams{
		Title:     "Multi-repo upgrade",
		Workspace: "w1",
		Cwd:       repoGo,
		Mode:      secdomain.ModeAutoEdit,
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := rt.Send(ctx, agentsports.SendParams{
		ThreadID: th.ID,
		Text:     "Update packages in all attached repos based on this diagram",
		Attachments: []agentsports.AttachmentRef{
			{Kind: "image", Ref: imgPath},
		},
	}); err != nil {
		t.Fatalf("Send: %v", err)
	}

	// Wait until the unapproved repo-py write pauses for approval with outside_write_root.
	deadline := time.Now().Add(10 * time.Second)
	var pending []agentsdomain.Approval
	for time.Now().Before(deadline) {
		pending, err = rt.Approvals(ctx, th.ID, false)
		if err == nil && len(pending) > 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if len(pending) != 1 {
		t.Fatalf("expected 1 pending approval for unapproved repo-py, got %+v", pending)
	}
	if pending[0].Reason != secdomain.ReasonOutsideWriteRoot {
		t.Fatalf("pending approval reason = %q, want %q", pending[0].Reason, secdomain.ReasonOutsideWriteRoot)
	}

	// Deny the unapproved repo-py write so the turn finishes cleanly.
	if _, err := rt.Respond(ctx, agentsdomain.Response{
		ApprovalID: pending[0].ID,
		Approve:    false,
		Scope:      agentsdomain.ScopeOnce,
	}); err != nil {
		t.Fatalf("Respond(deny): %v", err)
	}

	// Wait for the turn to settle idle.
	for time.Now().Before(deadline) {
		st, err := rt.Status(ctx, th.ID)
		if err == nil && st.State == agentsdomain.StateIdle {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	// Verify model received Vision=true, PNG bytes, and <workspace_roots> manifest for all 3 repos.
	models.mu.Lock()
	firstCall := models.calls[0]
	models.mu.Unlock()
	if !firstCall.Request.Vision {
		t.Fatal("first model call did not set Request.Vision = true")
	}
	var foundPNG bool
	for _, m := range firstCall.Request.Messages {
		for _, img := range m.Images {
			if img.MediaType == "image/png" && bytes.Equal(img.Data, pngBytes) {
				foundPNG = true
			}
		}
	}
	if !foundPNG {
		t.Fatal("PNG image part was not forwarded to model request")
	}
	for _, want := range []string{
		"<workspace_roots>",
		"repo-go (write-approved)",
		"ecosystems=go",
		"repo-node (write-approved)",
		"ecosystems=node",
		"repo-py (read-only)",
		"ecosystems=python",
	} {
		if !strings.Contains(firstCall.Request.System, want) {
			t.Errorf("system prompt missing %q:\n%s", want, firstCall.Request.System)
		}
	}

	// Verify both approved repos were written automatically, while unapproved repo-py was untouched.
	if got, err := os.ReadFile(goFile); err != nil || string(got) != "go-v2\n" {
		t.Fatalf("repo-go/updated.txt = (%q, %v), want %q", string(got), err, "go-v2\n")
	}
	if got, err := os.ReadFile(nodeFile); err != nil || string(got) != "node-v2\n" {
		t.Fatalf("repo-node/updated.txt = (%q, %v), want %q", string(got), err, "node-v2\n")
	}
	if _, err := os.Stat(pyFile); !os.IsNotExist(err) {
		t.Fatalf("unapproved repo-py/blocked.txt should not exist, stat err = %v", err)
	}
}
