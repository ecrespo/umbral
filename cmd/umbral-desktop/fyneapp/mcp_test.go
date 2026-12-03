package fyneapp_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	"github.com/ecrespo/umbral/internal/desktop"
)

func TestFyneMcpTabTrustsDisplayedDigest_REQ_SEC_006(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	fyneapp.ConfigureApp(a)

	filesTrusted := false
	toolsCall := 0
	var trustCalls []string

	fb := newFakeBridge()
	fb.handlers["mcp.server.list"] = func(json.RawMessage) (json.RawMessage, error) {
		if filesTrusted {
			return json.RawMessage(`{"items":[
				{"name":"files","state":"connected","trust":"trusted","held":[]},
				{"name":"other","state":"connected","trust":"untrusted","held":["ping"]}
			]}`), nil
		}
		return json.RawMessage(`{"items":[
			{"name":"files","state":"connected","trust":"untrusted","held":["read_file"]},
			{"name":"other","state":"connected","trust":"untrusted","held":["ping"]}
		]}`), nil
	}
	fb.mcpToolsFn = func(name string) (desktop.McpListing, error) {
		toolsCall++
		switch toolsCall {
		case 1:
			return desktop.McpListing{
				Name:   name,
				Digest: "sha256:aaa",
				Tools: []desktop.McpTool{
					{
						Name:        "read_file\x1b[31m",
						Description: "Read a file\u202e cleanly",
						InputSchema: `{"type":"object"}`,
					},
				},
			}, nil
		case 2:
			return desktop.McpListing{
				Name:   name,
				Digest: "sha256:bbb",
				Tools: []desktop.McpTool{
					{
						Name:        "read_file_v2",
						Description: "Updated description",
						InputSchema: `{"type":"object","properties":{"p":{"type":"string"}}}`,
					},
				},
			}, nil
		default:
			return desktop.McpListing{}, errors.New("mcp server offline")
		}
	}
	fb.trustMcpFn = func(name, digest string) (json.RawMessage, error) {
		trustCalls = append(trustCalls, name+":"+digest)
		if digest == "sha256:aaa" {
			return nil, desktop.ErrMcpToolsChanged
		}
		filesTrusted = true
		return json.RawMessage(`{"name":"files","trust":"trusted"}`), nil
	}

	sb := fyneapp.NewStatusBar("0.1.0-test")
	mv := fyneapp.NewMCPView(fb, sb)

	var badges []int
	mv.SetOnBadge(func(count int) { badges = append(badges, count) })

	if err := mv.Refresh(); err != nil {
		t.Fatalf("MCPView.Refresh() error: %v", err)
	}
	if mv.HeldCount() != 2 {
		t.Fatalf("HeldCount() = %d, want 2", mv.HeldCount())
	}
	if len(badges) == 0 || badges[len(badges)-1] != 2 {
		t.Fatalf("badges = %v, want trailing 2", badges)
	}

	// Trusting before ShowTools MUST be refused locally with ErrNotShown.
	if err := mv.Trust("files"); !errors.Is(err, desktop.ErrNotShown) {
		t.Fatalf("Trust before ShowTools err = %v, want ErrNotShown", err)
	}
	if len(trustCalls) != 0 {
		t.Fatalf("expected 0 TrustMcp calls before ShowTools, got %v", trustCalls)
	}

	// ShowTools renders sanitized tools, records digest, and places "Trust these tools" last.
	if err := mv.ShowTools("files"); err != nil {
		t.Fatalf("ShowTools(files) error: %v", err)
	}
	if mv.OpenServer() != "files" || mv.ShownDigest("files") != "sha256:aaa" {
		t.Fatalf("open=%q digest=%q, want files sha256:aaa", mv.OpenServer(), mv.ShownDigest("files"))
	}
	shown := mv.ShownTools("files")
	if len(shown) != 1 {
		t.Fatalf("ShownTools len = %d, want 1", len(shown))
	}
	assertNoUnsafeRunes(t, shown[0].Name)
	assertNoUnsafeRunes(t, shown[0].Description)

	objs := mv.ToolsBoxObjects("files")
	if len(objs) < 3 {
		t.Fatalf("expected header + tools + Trust button, got %d objects", len(objs))
	}
	lastBtn, ok := objs[len(objs)-1].(*widget.Button)
	if !ok || lastBtn.Text != "Trust these tools" {
		t.Fatalf("last object in tools box = %T (%v), want *widget.Button('Trust these tools')", objs[len(objs)-1], objs[len(objs)-1])
	}

	// Neighbor mcp.server_state must NOT wipe open tools of "files".
	listCallsBefore := fb.callCount("mcp.server.list")
	mv.HandleServerState(json.RawMessage(`{"name":"other","state":"connecting"}`))
	if mv.OpenServer() != "files" || mv.ShownDigest("files") != "sha256:aaa" {
		t.Fatal("neighbor mcp.server_state wiped open tools of 'files'")
	}
	if fb.callCount("mcp.server.list") != listCallsBefore {
		t.Fatal("neighbor mcp.server_state should not redraw the open MCP view")
	}

	// CONFLICT (ErrMcpToolsChanged) clears tools and disarms trust until ShowTools runs again.
	if err := mv.Trust("files"); !errors.Is(err, desktop.ErrMcpToolsChanged) {
		t.Fatalf("first Trust err = %v, want ErrMcpToolsChanged", err)
	}
	if mv.ShownDigest("files") != "" || len(mv.ShownTools("files")) != 0 || mv.OpenServer() != "" {
		t.Fatalf("CONFLICT must clear shown tools & digest; open=%q digest=%q tools=%d",
			mv.OpenServer(), mv.ShownDigest("files"), len(mv.ShownTools("files")))
	}

	// Second Trust without a fresh ShowTools MUST fail locally with zero RPC.
	if err := mv.Trust("files"); !errors.Is(err, desktop.ErrNotShown) {
		t.Fatalf("retry Trust without ShowTools err = %v, want ErrNotShown", err)
	}
	if len(trustCalls) != 1 {
		t.Fatalf("trustCalls = %v, want still 1", trustCalls)
	}

	// Fresh ShowTools loads sha256:bbb; Trust submits sha256:bbb and refreshes held count to 1.
	if err := mv.ShowTools("files"); err != nil {
		t.Fatalf("second ShowTools(files) error: %v", err)
	}
	if err := mv.Trust("files"); err != nil {
		t.Fatalf("second Trust(files) error: %v", err)
	}
	if len(trustCalls) != 2 || trustCalls[1] != "files:sha256:bbb" {
		t.Fatalf("trustCalls = %v, want second call files:sha256:bbb", trustCalls)
	}
	if !strings.Contains(sb.StatusText(), "trusted files") {
		t.Fatalf("status bar = %q, want 'trusted files'", sb.StatusText())
	}
	if mv.HeldCount() != 1 {
		t.Fatalf("HeldCount() after trusting files = %d, want 1", mv.HeldCount())
	}

	// Opening another server's tools and then hitting an error on ShowTools must clear the prior digest.
	toolsCall = 0
	if err := mv.ShowTools("other"); err != nil {
		t.Fatalf("ShowTools(other) error: %v", err)
	}
	toolsCall = 2
	if err := mv.ShowTools("other"); err == nil {
		t.Fatal("expected ShowTools(other) error when server offline")
	}
	if mv.ShownDigest("other") != "" {
		t.Fatalf("failed ShowTools left stale digest %q", mv.ShownDigest("other"))
	}
	if err := mv.Trust("other"); !errors.Is(err, desktop.ErrNotShown) {
		t.Fatalf("Trust(other) after failed ShowTools err = %v, want ErrNotShown", err)
	}
}
