// Package domain holds the pure-Go MCP Server protocol types, loopback bind enforcement,
// and constant-time bearer authentication helpers (DD-021, REQ-MCPS-001..003).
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

// Sentinel errors returned by internal/mcpserver.
var (
	ErrNonLoopback  = errors.New("mcpserver: HTTP transport is strictly restricted to loopback (127.0.0.1 / ::1)")
	ErrUnauthorized = errors.New("mcpserver: missing or invalid bearer token")
	ErrValidation   = errors.New("mcpserver: validation error")
)

// ProtocolVersion is the MCP protocol revision advertised during initialize.
const ProtocolVersion = "2024-11-05"

// Request is a JSON-RPC 2.0 request frame.
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// Response is a JSON-RPC 2.0 response frame.
type Response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// RPCError is a JSON-RPC 2.0 error payload.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// ToolDef describes one MCP tool advertised by tools/list.
type ToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// ResourceDef describes one MCP resource advertised by resources/list.
type ResourceDef struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

// ContentItem is one text content block in tools/call results.
type ContentItem struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// CallToolResult is the MCP tools/call result payload.
type CallToolResult struct {
	Content []ContentItem `json:"content"`
	IsError bool          `json:"isError,omitempty"`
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
		return "", fmt.Errorf("mcpserver: generate bearer token: %w", err)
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
