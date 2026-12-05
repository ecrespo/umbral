// Package ports defines the hexagonal boundaries for internal/mcpserver (DD-021, REQ-MCPS-001..003).
package ports

import (
	"context"
	"encoding/json"
)

// DaemonCaller forwards MCP tool and resource calls to umbrald over its authenticated local IPC,
// ensuring every mutation passes through security.Decide(), userOnly checks, and offline guards.
type DaemonCaller interface {
	Call(ctx context.Context, method string, params any) (json.RawMessage, error)
}
