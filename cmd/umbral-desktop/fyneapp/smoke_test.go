package fyneapp_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	"github.com/ecrespo/umbral/internal/desktop"
	deskports "github.com/ecrespo/umbral/internal/desktop/ports"
)

func TestSmokeDriverRunsShellAndMCPTrust_REQ_DSK_001(t *testing.T) {
	if _, err := fyneapp.ValidateSmokeMarker("12abc"); err == nil {
		t.Fatal("ValidateSmokeMarker accepted non-digit marker")
	}
	if _, err := fyneapp.ValidateSmokeMarker(""); err == nil {
		t.Fatal("ValidateSmokeMarker accepted empty marker")
	}

	a := test.NewApp()
	defer a.Quit()
	fyneapp.ConfigureApp(a)
	w, shell := fyneapp.NewShellWindow(a, "0.1.0-test")

	var mu sync.Mutex
	createdWS := false
	mcpTrusted := false
	var typedInputs []string
	var trustCalls []string

	fb := newFakeBridge()
	fb.handlers["session.snapshot"] = func(json.RawMessage) (json.RawMessage, error) {
		mu.Lock()
		hasWS := createdWS
		mu.Unlock()
		if !hasWS {
			return json.RawMessage(`{"seq":1,"focused":{},"workspaces":[],"tabs":[],"panes":[],"layouts":[]}`), nil
		}
		return json.RawMessage(`{
			"seq":2,
			"focused":{"workspace_id":"w1","tab_id":"w1:t1","pane_id":"w1:p1"},
			"workspaces":[{"id":"w1","label":"main","attention_state":"idle"}],
			"tabs":[{"id":"w1:t1","workspace_id":"w1","label":"shell"}],
			"panes":[{"id":"w1:p1","tab_id":"w1:t1","session_id":"s1","label":"sh","cwd":"/tmp"}],
			"layouts":[{"tab_id":"w1:t1","focused_pane_id":"w1:p1","root":{"type":"pane","pane_id":"w1:p1"}}]
		}`), nil
	}
	fb.handlers["workspace.create"] = func(json.RawMessage) (json.RawMessage, error) {
		mu.Lock()
		createdWS = true
		mu.Unlock()
		return json.RawMessage(`{"id":"w1"}`), nil
	}
	fb.handlers["mcp.server.list"] = func(json.RawMessage) (json.RawMessage, error) {
		mu.Lock()
		trusted := mcpTrusted
		mu.Unlock()
		if trusted {
			return json.RawMessage(`{"items":[{"name":"smokemcp","state":"connected","trust":"trusted","held":[]}]}`), nil
		}
		return json.RawMessage(`{"items":[{"name":"smokemcp","state":"connected","trust":"untrusted","held":["smoke_echo"]}]}`), nil
	}
	fb.mcpToolsFn = func(name string) (desktop.McpListing, error) {
		return desktop.McpListing{
			Name:   name,
			Digest: "sha256:smoke123",
			Tools: []desktop.McpTool{
				{Name: "smoke_echo", Description: "Echo smoke text", InputSchema: `{"type":"object"}`},
			},
		}, nil
	}
	fb.trustMcpFn = func(name, digest string) (json.RawMessage, error) {
		mu.Lock()
		trustCalls = append(trustCalls, name+":"+digest)
		mcpTrusted = true
		mu.Unlock()
		return json.RawMessage(`{"name":"smokemcp","trust":"trusted"}`), nil
	}

	shell.MountWorkspace(w, fb, "/tmp")

	// Simulate the shell answering the arithmetic smoke command once input arrives.
	fb.onInput = func(sid, data string) {
		mu.Lock()
		typedInputs = append(typedInputs, sid+":"+data)
		mu.Unlock()
		if strings.Contains(data, "echo smoke-$((12345+1))") {
			shell.WorkspaceView().HandleEvent(fyneapp.Event{
				Name: desktop.EventFrame,
				Data: desktop.Frame{
					SessionID: sid,
					Frame: deskports.Frame{
						Cols: 80,
						Rows: [][]deskports.Run{{{Text: "smoke-12346"}}},
					},
				},
			})
		}
	}

	if err := shell.WorkspaceView().EnsureInitialWorkspace(); err != nil {
		t.Fatalf("EnsureInitialWorkspace() error: %v", err)
	}
	if fb.callCount("workspace.create") != 1 {
		t.Fatalf("expected 1 workspace.create call, got %d", fb.callCount("workspace.create"))
	}

	var logs []string
	err := fyneapp.RunSmoke(context.Background(), shell, fb, fyneapp.SmokeConfig{
		Marker:  "12345",
		MCPName: "smokemcp",
		Timeout: 2 * time.Second,
		OnLog: func(msg string) {
			logs = append(logs, msg)
		},
	})
	if err != nil {
		t.Fatalf("RunSmoke() error: %v", err)
	}

	joined := strings.Join(logs, "\n")
	if !strings.Contains(joined, "smoke: drawn") {
		t.Fatalf("logs = %q, want 'smoke: drawn'", joined)
	}
	if !strings.Contains(joined, "smoke: mcp trusted") {
		t.Fatalf("logs = %q, want 'smoke: mcp trusted'", joined)
	}
	if len(trustCalls) != 1 || trustCalls[0] != "smokemcp:sha256:smoke123" {
		t.Fatalf("trustCalls = %v, want [smokemcp:sha256:smoke123]", trustCalls)
	}
	if len(typedInputs) == 0 || !strings.Contains(typedInputs[0], "echo smoke-$((12345+1))\r") {
		t.Fatalf("typedInputs = %v, want arithmetic smoke command", typedInputs)
	}

	// Verify RunSmoke fails (never prints "smoke: drawn") when the expected answer is never rendered.
	logs = nil
	fb.onInput = nil
	err = fyneapp.RunSmoke(context.Background(), shell, fb, fyneapp.SmokeConfig{
		Marker:  "99999",
		Timeout: 150 * time.Millisecond,
		OnLog: func(msg string) {
			logs = append(logs, msg)
		},
	})
	if err == nil {
		t.Fatal("expected timeout error when expected smoke answer is never drawn")
	}
	if strings.Contains(strings.Join(logs, "\n"), "smoke: drawn") {
		t.Fatalf("unexpected 'smoke: drawn' on failed smoke: %v", logs)
	}
}
