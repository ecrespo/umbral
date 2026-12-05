// Package ports defines the hexagonal boundaries for internal/acpserver (DD-021, REQ-ACPS-001, REQ-ACPS-002).
package ports

import (
	"context"

	"github.com/ecrespo/umbral/internal/acpserver/domain"
)

// NewSessionParams configures a thread-backed ACP session.
type NewSessionParams struct {
	CWD      string
	Mode     string
	Title    string
	Worktree bool
}

// SessionBackend bridges ACP sessions to Umbral's agent runtime (over local daemon IPC).
type SessionBackend interface {
	NewSession(ctx context.Context, p NewSessionParams) (domain.SessionInfo, error)
	Prompt(ctx context.Context, sessionID, text string, onUpdate func(domain.PromptUpdate)) (domain.PromptResult, error)
	Cancel(ctx context.Context, sessionID string) error
}
