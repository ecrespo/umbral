// Package acpserver exposes Umbral's own agent runtime as an Agent Client Protocol (ACP)
// server over stdio (default) and opt-in loopback Streamable HTTP with Bearer authentication,
// mediating every action through security.Decide(), worktrees, and local traces
// (DD-021, REQ-ACPS-001, REQ-ACPS-002).
package acpserver

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"

	"github.com/ecrespo/umbral/internal/acpserver/domain"
	"github.com/ecrespo/umbral/internal/acpserver/ports"
)

const jsonrpcV2 = "2.0"

// Config wires the ACP server to its Umbral session backend and redactor.
type Config struct {
	Backend      ports.SessionBackend
	Redact       func(string) string
	AgentName    string
	AgentVersion string
}

// Server speaks ACP JSON-RPC 2.0 over stdio or loopback Streamable HTTP.
type Server struct {
	cfg Config
}

// NewServer constructs an ACP server over cfg.
func NewServer(cfg Config) (*Server, error) {
	if cfg.Backend == nil {
		return nil, errors.New("acpserver: Backend is required")
	}
	if cfg.AgentName == "" {
		cfg.AgentName = "umbral"
	}
	if cfg.AgentVersion == "" {
		cfg.AgentVersion = "0.1.0"
	}
	if cfg.Redact == nil {
		cfg.Redact = func(s string) string { return s }
	}
	return &Server{cfg: cfg}, nil
}

// ServeStdio serves newline-delimited ACP JSON-RPC 2.0 requests and streaming `session/update`
// notifications over r and w (REQ-ACPS-001).
func (s *Server) ServeStdio(ctx context.Context, r io.Reader, w io.Writer) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	var writeMu sync.Mutex
	enc := json.NewEncoder(w)
	emit := func(v any) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return enc.Encode(v)
	}
	for sc.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		resp, hasResp := s.HandleRaw(ctx, []byte(line), func(u domain.PromptUpdate) {
			_ = emit(domain.Notification{
				JSONRPC: jsonrpcV2,
				Method:  "session/update",
				Params:  s.redactUpdate(u),
			})
		})
		if hasResp {
			if err := emit(resp); err != nil {
				return err
			}
		}
	}
	return sc.Err()
}

// HandleRaw dispatches one ACP JSON-RPC request frame.
func (s *Server) HandleRaw(ctx context.Context, raw []byte, onUpdate func(domain.PromptUpdate)) (domain.Response, bool) {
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
	res, rpcErr := s.dispatch(ctx, req, onUpdate)
	if rpcErr != nil {
		return domain.Response{JSONRPC: jsonrpcV2, ID: id, Error: rpcErr}, true
	}
	return domain.Response{JSONRPC: jsonrpcV2, ID: id, Result: res}, true
}

func (s *Server) dispatch(ctx context.Context, req domain.Request, onUpdate func(domain.PromptUpdate)) (any, *domain.RPCError) {
	switch req.Method {
	case "initialize":
		return map[string]any{
			"protocolVersion": domain.ProtocolVersion,
			"agentCapabilities": map[string]any{
				"loadSession": false,
				"promptCapabilities": map[string]any{
					"embeddedContext": true,
				},
			},
			"agentInfo": map[string]any{
				"name":    s.cfg.AgentName,
				"version": s.cfg.AgentVersion,
			},
		}, nil
	case "session/new":
		return s.handleSessionNew(ctx, req.Params)
	case "session/prompt":
		return s.handleSessionPrompt(ctx, req.Params, onUpdate)
	case "session/cancel":
		return s.handleSessionCancel(ctx, req.Params)
	default:
		return nil, &domain.RPCError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)}
	}
}

func (s *Server) handleSessionNew(ctx context.Context, raw json.RawMessage) (any, *domain.RPCError) {
	var p struct {
		CWD      string `json:"cwd"`
		Mode     string `json:"mode"`
		Title    string `json:"title"`
		Worktree bool   `json:"worktree"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, &domain.RPCError{Code: -32602, Message: "invalid session/new params"}
	}
	if !filepath.IsAbs(strings.TrimSpace(p.CWD)) {
		return nil, &domain.RPCError{Code: -32602, Message: "cwd must be an absolute path"}
	}
	mode, err := domain.ValidateSessionMode(p.Mode)
	if err != nil {
		return nil, &domain.RPCError{Code: -32602, Message: err.Error()}
	}
	info, err := s.cfg.Backend.NewSession(ctx, ports.NewSessionParams{
		CWD:      p.CWD,
		Mode:     mode,
		Title:    strings.TrimSpace(p.Title),
		Worktree: p.Worktree,
	})
	if err != nil {
		return nil, &domain.RPCError{Code: -32000, Message: s.cfg.Redact(err.Error())}
	}
	return info, nil
}

func (s *Server) handleSessionPrompt(ctx context.Context, raw json.RawMessage, onUpdate func(domain.PromptUpdate)) (any, *domain.RPCError) {
	var p struct {
		SessionID string          `json:"sessionId"`
		Prompt    json.RawMessage `json:"prompt"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || strings.TrimSpace(p.SessionID) == "" {
		return nil, &domain.RPCError{Code: -32602, Message: "invalid session/prompt params"}
	}
	text := extractPromptText(p.Prompt)
	if text == "" {
		return nil, &domain.RPCError{Code: -32602, Message: "prompt must not be empty"}
	}
	var collected []domain.PromptUpdate
	res, err := s.cfg.Backend.Prompt(ctx, strings.TrimSpace(p.SessionID), text, func(u domain.PromptUpdate) {
		ru := s.redactUpdate(u)
		collected = append(collected, ru)
		if onUpdate != nil {
			onUpdate(ru)
		}
	})
	if err != nil {
		return nil, &domain.RPCError{Code: -32000, Message: s.cfg.Redact(err.Error())}
	}
	res.Output = s.cfg.Redact(res.Output)
	if len(res.Updates) == 0 && len(collected) > 0 {
		res.Updates = collected
	}
	return res, nil
}

func (s *Server) handleSessionCancel(ctx context.Context, raw json.RawMessage) (any, *domain.RPCError) {
	var p struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || strings.TrimSpace(p.SessionID) == "" {
		return nil, &domain.RPCError{Code: -32602, Message: "invalid session/cancel params"}
	}
	if err := s.cfg.Backend.Cancel(ctx, strings.TrimSpace(p.SessionID)); err != nil {
		return nil, &domain.RPCError{Code: -32000, Message: s.cfg.Redact(err.Error())}
	}
	return map[string]any{"cancelled": true}, nil
}

func (s *Server) redactUpdate(u domain.PromptUpdate) domain.PromptUpdate {
	u.Text = s.cfg.Redact(u.Text)
	return u
}

func extractPromptText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var str string
	if err := json.Unmarshal(raw, &str); err == nil {
		return strings.TrimSpace(str)
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &blocks); err == nil {
		var parts []string
		for _, b := range blocks {
			if t := strings.TrimSpace(b.Text); t != "" {
				parts = append(parts, t)
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}
