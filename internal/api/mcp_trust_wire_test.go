package api

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/ecrespo/umbral/internal/bus"
	mcpdomain "github.com/ecrespo/umbral/internal/mcp/domain"
)

// TestMcpTrustMethodsReachTheWire_REQ_SEC_006: `mcp.server.tools` shows what a server offers —
// every tool's name, description and schema, and their digest — and `mcp.server.trust` trusts it
// pinned to the digest the client was shown; another digest is CONFLICT and nothing is trusted. A
// server's held tools are listed (T-HRD-31).
func TestMcpTrustMethodsReachTheWire_REQ_SEC_006(t *testing.T) {
	t.Parallel()
	tools := []mcpdomain.ToolInfo{{Name: "get_issue", Description: "Read an issue", InputSchema: map[string]any{"type": "object"}}}
	svc := &fakeMCP{
		listing: mcpdomain.Listing{Digest: mcpdomain.ToolsDigest(tools), Tools: tools},
		servers: []mcpdomain.Server{{
			ID: "mcp_1", Name: "gitlab", Transport: mcpdomain.TransportStdio, Trust: mcpdomain.TrustUntrusted,
			State: mcpdomain.StateConnected, Held: []string{"get_issue"},
		}},
	}
	s := testServerWithConfig(t, Config{MCP: svc, Bus: bus.New()})
	c := dial(t, s)
	if resp := c.hello(s.Token(), ClientCLI); resp.Error != nil {
		t.Fatalf("handshake: %+v", resp.Error)
	}

	list := resultOf(t, c.call(2, "mcp.server.list", map[string]any{}))
	var items []map[string]any
	if err := json.Unmarshal(list["items"], &items); err != nil || len(items) != 1 {
		t.Fatalf("list = %s (%v)", list["items"], err)
	}
	if held, _ := items[0]["held"].([]any); len(held) != 1 || held[0] != "get_issue" {
		t.Errorf("the server's held tools are not listed: %v", items[0])
	}

	got := resultOf(t, c.call(3, "mcp.server.tools", map[string]any{"name": "gitlab"}))
	var digest string
	_ = json.Unmarshal(got["digest"], &digest)
	if digest != svc.listing.Digest {
		t.Errorf("digest = %q, want %q", digest, svc.listing.Digest)
	}
	var shown []map[string]any
	if err := json.Unmarshal(got["tools"], &shown); err != nil || len(shown) != 1 ||
		shown[0]["name"] != "get_issue" || shown[0]["description"] != "Read an issue" || shown[0]["input_schema"] == nil {
		t.Fatalf("tools = %s (%v), want each tool's name, description and input_schema", got["tools"], err)
	}

	if resp := c.call(4, "mcp.server.trust", map[string]any{"name": "gitlab", "digest": "sha256:00"}); resp.Error == nil || resp.Error.Code != codeConflict {
		t.Fatalf("trust with another digest: %+v, want CONFLICT", resp.Error)
	}
	if len(svc.trusted) != 0 {
		t.Fatalf("a refused trust reached the module: %v", svc.trusted)
	}
	trusted := resultOf(t, c.call(5, "mcp.server.trust", map[string]any{"name": "gitlab", "digest": digest}))
	var trust string
	_ = json.Unmarshal(trusted["trust"], &trust)
	if trust != "trusted" || !slices.Equal(svc.trusted, []string{"gitlab=" + digest}) {
		t.Fatalf("trust answered %v, module saw %v", trusted, svc.trusted)
	}
	if resp := c.call(6, "mcp.server.tools", map[string]any{"name": "nope"}); resp.Error == nil || resp.Error.Code != codeNotFound {
		t.Errorf("tools of an unknown server: %+v, want NOT_FOUND", resp.Error)
	}
	if resp := c.call(7, "mcp.server.trust", map[string]any{"name": "gitlab"}); resp.Error == nil || resp.Error.Code != codeValidationError {
		t.Errorf("trust without a digest: %+v, want VALIDATION_ERROR", resp.Error)
	}
}
