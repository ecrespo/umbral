// Package domain holds the pure-Go ACP Server protocol types, mode escalation floor,
// loopback bind guard, and constant-time Bearer token helpers (DD-021, REQ-ACPS-001, REQ-ACPS-002).
package domain

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
)

// Sentinel errors returned by internal/acpserver.
var (
	ErrNonLoopback  = errors.New("acpserver: HTTP transport is strictly restricted to loopback (127.0.0.1 / ::1)")
	ErrUnauthorized = errors.New("acpserver: missing or invalid bearer token")
	ErrValidation   = errors.New("acpserver: validation error")
)

// ProtocolVersion is the ACP revision advertised during initialize.
const ProtocolVersion = 1

// Request is an ACP JSON-RPC 2.0 request frame.
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// Response is an ACP JSON-RPC 2.0 response frame.
type Response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// Notification is a server-initiated ACP JSON-RPC 2.0 notification (`session/update`).
type Notification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

// RPCError is a JSON-RPC 2.0 error payload.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// SessionInfo describes an ACP session backed by an Umbral thread.
type SessionInfo struct {
	SessionID  string `json:"sessionId"`
	ThreadID   string `json:"threadId"`
	Mode       string `json:"mode"`
	WorktreeID string `json:"worktreeId,omitempty"`
}

// PlanItem is one step streamed in ACP `plan` updates (aligned with REQ-HRN-006).
type PlanItem struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
}

// PromptUpdate is one streaming `session/update` notification payload.
type PromptUpdate struct {
	SessionID string     `json:"sessionId"`
	Kind      string     `json:"kind"` // agent_message_chunk | tool_call | plan
	Text      string     `json:"text,omitempty"`
	Tool      string     `json:"tool,omitempty"`
	Status    string     `json:"status,omitempty"`
	Plan      []PlanItem `json:"plan,omitempty"`
}

// PromptResult is the final response to `session/prompt`.
type PromptResult struct {
	StopReason string         `json:"stopReason"`
	Output     string         `json:"output"`
	Plan       []PlanItem     `json:"plan,omitempty"`
	Updates    []PromptUpdate `json:"updates,omitempty"`
}

// ValidateSessionMode enforces REQ-ACPS-002: external ACP clients may never escalate to full-auto.
func ValidateSessionMode(mode string) (string, error) {
	m := strings.TrimSpace(mode)
	if m == "" {
		return "normal", nil
	}
	switch m {
	case "ask", "normal", "auto-edit":
		return m, nil
	default:
		return "", fmt.Errorf("%w: ACP clients cannot request mode %q (allowed: ask, normal, auto-edit)", ErrValidation, m)
	}
}

// ValidateLoopbackAddr enforces Art. 4/5: opt-in HTTP transport MUST bind strictly to loopback.
func ValidateLoopbackAddr(addr string) error {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return fmt.Errorf("%w: invalid address %q: %w", ErrNonLoopback, addr, err)
	}
	if host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("%w: refused bind host %q", ErrNonLoopback, host)
	}
	return nil
}

// GenerateBearerToken creates a 32-byte cryptographically random hex bearer token.
func GenerateBearerToken() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("acpserver: generate bearer token: %w", err)
	}
	return hex.EncodeToString(buf[:]), nil
}

// VerifyBearer checks Authorization: Bearer <token> in constant time.
func VerifyBearer(authHeader, expected string) bool {
	if expected == "" {
		return false
	}
	tok, ok := strings.CutPrefix(strings.TrimSpace(authHeader), "Bearer ")
	if !ok {
		return false
	}
	tok = strings.TrimSpace(tok)
	if len(tok) != len(expected) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(tok), []byte(expected)) == 1
}
