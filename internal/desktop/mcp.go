package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode"

	"github.com/ecrespo/umbral/internal/client"
)

// Trusting an MCP server from the window (REQ-SEC-006, delta `2026-12-mcp-trust-pin`
// decision 7, T-HRD-40). The page lists the servers with `mcp.server.list`. McpTools reads a
// server's tools and records the digest it handed the page; TrustMcp takes back the digest the
// page drew and trusts it only when it is the one last handed, once. The page therefore cannot
// trust a digest the bridge did not hand it, nor tools read again after the ones on screen,
// and its generic Call reaches neither `mcp.server.tools` nor `mcp.server.trust`.

// ErrNotShown is TrustMcp's error when the digest the page drew is not the one last handed
// for that server since the last trust attempt: none was, or the tools were read again.
var ErrNotShown = errors.New("desktop: show the server's tools again before trusting it")

// ErrMcpToolsChanged is TrustMcp's error when the daemon answered CONFLICT: the tools are no
// longer the ones shown, or the server is no longer connected. Nothing was trusted.
var ErrMcpToolsChanged = errors.New("desktop: the server's tools changed since they were shown; read them again")

// McpListing is what the page is handed of `mcp.server.tools`: the digest is shown, not sent
// back.
type McpListing struct {
	Name   string    `json:"name"`
	Digest string    `json:"digest"`
	Tools  []McpTool `json:"tools"`
}

// McpTool is one tool, its schema as JSON text. Every string has its control and format
// characters taken out, as the TUI's panel does: the page places them as text, and an
// invisible character must not change what the user reads.
type McpTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	InputSchema string `json:"input_schema"`
}

// caller is the part of the daemon's stream the trust step uses.
type caller interface {
	Call(ctx context.Context, method string, params, out any) error
}

// trustBook holds the digest last handed to the page per server.
type trustBook struct {
	mu    sync.Mutex
	shown map[string]string
}

func (t *trustBook) tools(ctx context.Context, c caller, name string) (McpListing, error) {
	var out struct {
		Name   string `json:"name"`
		Digest string `json:"digest"`
		Tools  []struct {
			Name        string          `json:"name"`
			Description string          `json:"description"`
			InputSchema json.RawMessage `json:"input_schema"`
		} `json:"tools"`
	}
	if err := c.Call(ctx, "mcp.server.tools", map[string]any{paramName: name}, &out); err != nil {
		return McpListing{}, err
	}
	l := McpListing{Name: printable(out.Name), Digest: printable(out.Digest), Tools: make([]McpTool, 0, len(out.Tools))}
	for _, tool := range out.Tools {
		l.Tools = append(l.Tools, McpTool{
			Name: printable(tool.Name), Description: printable(tool.Description), InputSchema: printable(string(tool.InputSchema)),
		})
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.shown == nil {
		t.shown = map[string]string{}
	}
	t.shown[name] = out.Digest
	return l, nil
}

// trust consumes the recorded digest whatever follows — a trust, a CONFLICT, any error — so
// every attempt needs the tools shown afresh.
func (t *trustBook) trust(ctx context.Context, c caller, name, drawn string) (json.RawMessage, error) {
	t.mu.Lock()
	digest, ok := t.shown[name]
	delete(t.shown, name)
	t.mu.Unlock()
	if !ok || digest == "" || printable(digest) != drawn {
		return nil, ErrNotShown
	}
	var out json.RawMessage
	err := c.Call(ctx, "mcp.server.trust", map[string]any{"name": name, "digest": digest}, &out)
	if client.DomainCode(err) == "CONFLICT" {
		return nil, fmt.Errorf("%w: %w", ErrMcpToolsChanged, err)
	}
	return out, err
}

// printable takes out every control and format character but the newline and the tab.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
}

// McpTools hands the page a server's tools and records their digest for TrustMcp.
func (b *Bridge) McpTools(name string) (McpListing, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return b.trust.tools(ctx, b.current(), name)
}

// TrustMcp trusts a server pinned to digest, the one the page drew, when it is the digest
// McpTools last handed the page, and answers the trusted McpServer.
func (b *Bridge) TrustMcp(name, digest string) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return b.trust.trust(ctx, b.current(), name, digest)
}
