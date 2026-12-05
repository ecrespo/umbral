// Package mcpserver exposes Umbral's terminal, workspace, worktree, trace, eval, thread, and
// background-agent capabilities as a Model Context Protocol (MCP) server over stdio (default,
// zero open ports) or opt-in loopback Streamable HTTP with bearer auth (DD-021, REQ-MCPS-001..003).
package mcpserver

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/ecrespo/umbral/internal/mcpserver/domain"
	"github.com/ecrespo/umbral/internal/mcpserver/ports"
)

const (
	jsonrpcV2   = "2.0"
	contentText = "text"
	mimeJSON    = "application/json"
	kType       = "type"
	pLimit      = "limit"
	pThreadID   = "thread_id"
)

// Config wires the MCP server to the Umbral daemon backend and secret redactor.
type Config struct {
	Backend       ports.DaemonCaller
	Redact        func(string) string
	ServerName    string
	ServerVersion string
}

// Server serves JSON-RPC 2.0 MCP requests over stdio or loopback Streamable HTTP.
type Server struct {
	cfg Config
}

// NewServer constructs an MCP server over cfg.
func NewServer(cfg Config) (*Server, error) {
	if cfg.Backend == nil {
		return nil, errors.New("mcpserver: Backend is required")
	}
	if cfg.ServerName == "" {
		cfg.ServerName = "umbral"
	}
	if cfg.ServerVersion == "" {
		cfg.ServerVersion = "0.1.0"
	}
	if cfg.Redact == nil {
		cfg.Redact = func(s string) string { return s }
	}
	return &Server{cfg: cfg}, nil
}

// ServeStdio reads newline-delimited JSON-RPC 2.0 MCP requests from r and writes responses to w.
func (s *Server) ServeStdio(ctx context.Context, r io.Reader, w io.Writer) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(w)
	for sc.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		resp, hasResp := s.HandleRaw(ctx, []byte(line))
		if hasResp {
			if err := enc.Encode(resp); err != nil {
				return err
			}
		}
	}
	return sc.Err()
}

// HandleRaw parses and dispatches one JSON-RPC 2.0 MCP request frame.
// Returns (resp, false) for notifications with no id.
func (s *Server) HandleRaw(ctx context.Context, raw []byte) (domain.Response, bool) {
	var req domain.Request
	if err := json.Unmarshal(raw, &req); err != nil {
		return domain.Response{
			JSONRPC: jsonrpcV2,
			ID:      json.RawMessage("null"),
			Error:   &domain.RPCError{Code: -32700, Message: "parse error"},
		}, true
	}
	if len(req.ID) == 0 && strings.HasPrefix(req.Method, "notifications/") {
		return domain.Response{}, false
	}
	id := req.ID
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	res, rpcErr := s.dispatch(ctx, req)
	if rpcErr != nil {
		return domain.Response{JSONRPC: jsonrpcV2, ID: id, Error: rpcErr}, true
	}
	return domain.Response{JSONRPC: jsonrpcV2, ID: id, Result: res}, true
}

func (s *Server) dispatch(ctx context.Context, req domain.Request) (any, *domain.RPCError) {
	switch req.Method {
	case "initialize":
		return map[string]any{
			"protocolVersion": domain.ProtocolVersion,
			"capabilities": map[string]any{
				"tools":     map[string]any{"listChanged": false},
				"resources": map[string]any{"subscribe": false, "listChanged": false},
			},
			"serverInfo": map[string]any{
				"name":    s.cfg.ServerName,
				"version": s.cfg.ServerVersion,
			},
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": toolCatalog()}, nil
	case "tools/call":
		return s.handleToolCall(ctx, req.Params)
	case "resources/list":
		return map[string]any{"resources": resourceCatalog()}, nil
	case "resources/read":
		return s.handleResourceRead(ctx, req.Params)
	default:
		return nil, &domain.RPCError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)}
	}
}

func (s *Server) handleToolCall(ctx context.Context, raw json.RawMessage) (any, *domain.RPCError) {
	var p struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || strings.TrimSpace(p.Name) == "" {
		return nil, &domain.RPCError{Code: -32602, Message: "invalid tools/call params"}
	}
	if p.Arguments == nil {
		p.Arguments = map[string]any{}
	}

	rpcMethod, rpcParams, valErr := mapMCPToolToDaemon(p.Name, p.Arguments)
	if valErr != nil {
		return domain.CallToolResult{
			IsError: true,
			Content: []domain.ContentItem{{Type: contentText, Text: s.cfg.Redact(valErr.Error())}},
		}, nil
	}

	out, err := s.cfg.Backend.Call(ctx, rpcMethod, rpcParams)
	if err != nil {
		return domain.CallToolResult{
			IsError: true,
			Content: []domain.ContentItem{{Type: contentText, Text: s.cfg.Redact(err.Error())}},
		}, nil
	}
	// REQ-MCPS-003: redact secrets on every response leaving the MCP server.
	redacted := s.cfg.Redact(string(out))
	return domain.CallToolResult{
		Content: []domain.ContentItem{{Type: contentText, Text: redacted}},
	}, nil
}

func (s *Server) handleResourceRead(ctx context.Context, raw json.RawMessage) (any, *domain.RPCError) {
	var p struct {
		URI string `json:"uri"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || strings.TrimSpace(p.URI) == "" {
		return nil, &domain.RPCError{Code: -32602, Message: "invalid resources/read params"}
	}
	var method string
	params := map[string]any{}
	switch p.URI {
	case "umbral://status":
		method = "system.status"
	case "umbral://workspaces":
		method = "workspace.list"
	case "umbral://traces/recent":
		method = "trace.list"
		params[pLimit] = 20
	default:
		return nil, &domain.RPCError{Code: -32602, Message: fmt.Sprintf("unknown resource URI: %s", p.URI)}
	}
	out, err := s.cfg.Backend.Call(ctx, method, params)
	if err != nil {
		return nil, &domain.RPCError{Code: -32000, Message: s.cfg.Redact(err.Error())}
	}
	return map[string]any{
		"contents": []map[string]any{{
			"uri":       p.URI,
			"mimeType":  mimeJSON,
			contentText: s.cfg.Redact(string(out)),
		}},
	}, nil
}

func mapMCPToolToDaemon(name string, args map[string]any) (string, map[string]any, error) {
	switch name {
	// Read surfaces (REQ-MCPS-002).
	case "umbral_status":
		return "system.status", map[string]any{}, nil
	case "umbral_blocks_list":
		return "block.list", args, nil
	case "umbral_blocks_search":
		return "block.search", args, nil
	case "umbral_workspaces_list":
		return "workspace.list", map[string]any{}, nil
	case "umbral_threads_get":
		return "thread.get", args, nil
	case "umbral_worktrees_list":
		return "worktree.list", args, nil
	case "umbral_worktrees_diff":
		return "worktree.diff", args, nil
	case "umbral_traces_list":
		return "trace.list", args, nil
	case "umbral_traces_get":
		return "trace.get", args, nil
	case "umbral_evals_runs":
		return "eval.runs", args, nil

	// Policy-mediated mutating tools (REQ-MCPS-002, REQ-MCPS-003).
	case "umbral_thread_create":
		if mode, _ := args["mode"].(string); strings.TrimSpace(mode) == "full-auto" {
			return "", nil, fmt.Errorf("%w: MCP clients cannot create full-auto threads directly", domain.ErrValidation)
		}
		return "thread.create", args, nil
	case "umbral_thread_send":
		return "thread.send", args, nil
	case "umbral_thread_wait":
		return "thread.wait", args, nil
	case "umbral_background_submit":
		return "background.submit", args, nil
	case "umbral_pane_split":
		return "pane.split", args, nil
	default:
		return "", nil, fmt.Errorf("%w: unknown MCP tool %q", domain.ErrValidation, name)
	}
}

func objSchema(props map[string]any, required ...string) map[string]any {
	s := map[string]any{kType: "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func toolCatalog() []domain.ToolDef {
	strProp := func(desc string) map[string]any { return map[string]any{kType: "string", "description": desc} }
	intProp := func(desc string) map[string]any { return map[string]any{kType: "integer", "description": desc} }
	return []domain.ToolDef{
		{Name: "umbral_status", Description: "Read Umbral daemon status, sandbox confinement, providers, and MCP servers.", InputSchema: objSchema(map[string]any{})},
		{Name: "umbral_blocks_list", Description: "List recent terminal command blocks.", InputSchema: objSchema(map[string]any{"session_id": strProp("Optional session ID"), pLimit: intProp("Max rows")})},
		{Name: "umbral_blocks_search", Description: "Full-text search across terminal command history and outputs.", InputSchema: objSchema(map[string]any{"query": strProp("FTS5 search query"), pLimit: intProp("Max rows")}, "query")},
		{Name: "umbral_workspaces_list", Description: "List Umbral workspaces, tabs, and panes.", InputSchema: objSchema(map[string]any{})},
		{Name: "umbral_threads_get", Description: "Inspect an Umbral agent thread, its plan, and messages.", InputSchema: objSchema(map[string]any{pThreadID: strProp("Thread ID"), "include_messages": map[string]any{kType: "boolean"}}, pThreadID)},
		{Name: "umbral_worktrees_list", Description: "List active and historical git worktrees owned by agent threads.", InputSchema: objSchema(map[string]any{"workspace_id": strProp("Optional workspace ID")})},
		{Name: "umbral_worktrees_diff", Description: "Inspect the unified diff of a thread's isolated git worktree.", InputSchema: objSchema(map[string]any{"worktree_id": strProp("Worktree ID")}, "worktree_id")},
		{Name: "umbral_traces_list", Description: "List local persisted agent trajectory turns.", InputSchema: objSchema(map[string]any{pLimit: intProp("Max rows")})},
		{Name: "umbral_traces_get", Description: "Get redacted spans, tool calls, and annotations for a trace.", InputSchema: objSchema(map[string]any{"trace_id": strProp("Trace or turn ID")}, "trace_id")},
		{Name: "umbral_evals_runs", Description: "List local-first agentevals evaluation runs and pass rates.", InputSchema: objSchema(map[string]any{"dataset": strProp("Optional dataset name"), pLimit: intProp("Max rows")})},
		{Name: "umbral_thread_create", Description: "Create a permissioned Umbral agent thread (policy-mediated; full-auto forbidden).", InputSchema: objSchema(map[string]any{"cwd": strProp("Absolute working directory"), "mode": strProp("ask|normal|auto-edit"), "title": strProp("Optional title"), "worktree": map[string]any{kType: "boolean"}}, "cwd")},
		{Name: "umbral_thread_send", Description: "Send a prompt to an Umbral thread (all tool actions mediated by security.Decide()).", InputSchema: objSchema(map[string]any{pThreadID: strProp("Thread ID"), contentText: strProp("Prompt text")}, pThreadID, contentText)},
		{Name: "umbral_thread_wait", Description: "Wait without polling until a thread reaches idle, done, blocked, or stopped.", InputSchema: objSchema(map[string]any{pThreadID: strProp("Thread ID"), "until": map[string]any{kType: "array", "items": map[string]any{kType: "string"}}}, pThreadID, "until")},
		{Name: "umbral_background_submit", Description: "Submit a worktree-isolated background agent job to Umbral's persistent queue.", InputSchema: objSchema(map[string]any{"cwd": strProp("Git repo directory"), "prompt": strProp("Task prompt"), "mode": strProp("ask|normal|auto-edit"), "title": strProp("Optional title")}, "cwd", "prompt")},
		{Name: "umbral_pane_split", Description: "Split a workspace pane (policy-mediated via umbrald).", InputSchema: objSchema(map[string]any{"pane_id": strProp("Target pane ID"), "direction": strProp("horizontal|vertical")}, "pane_id", "direction")},
	}
}

func resourceCatalog() []domain.ResourceDef {
	return []domain.ResourceDef{
		{URI: "umbral://status", Name: "Daemon Status", Description: "Live Umbral daemon health, sandbox state, and capabilities", MimeType: mimeJSON},
		{URI: "umbral://workspaces", Name: "Workspaces", Description: "Current workspace tree of tabs and panes", MimeType: mimeJSON},
		{URI: "umbral://traces/recent", Name: "Recent Traces", Description: "Recent redacted local agent traces", MimeType: mimeJSON},
	}
}
