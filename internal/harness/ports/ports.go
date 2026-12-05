// Package ports defines the composable middleware contracts for Umbral's Agent Harness
// (DD-018, REQ-HRN-001…005).
package ports

import (
	"context"

	"github.com/ecrespo/umbral/internal/harness/domain"
)

// Middleware intercepts turn, model, tool, and pre-stop lifecycle points in deterministic
// registration order. Every middleware is strictly subordinate to security.Decide() and
// OS sandbox confinement (Art. 5, REQ-HRN-001).
type Middleware interface {
	Name() string
	BeforeTurn(ctx context.Context, tc *domain.TurnContext) error
	BeforeModel(ctx context.Context, sc *domain.StepContext) error
	AfterModel(ctx context.Context, sc *domain.StepContext) error
	BeforeTool(ctx context.Context, ev *domain.ToolEvent) error
	AfterTool(ctx context.Context, ev *domain.ToolEvent) error
	BeforeStop(ctx context.Context, tc *domain.TurnContext, finalText string) (domain.StopVerdict, error)
	OnError(ctx context.Context, tc *domain.TurnContext, err error) error
}

// BaseMiddleware provides no-op defaults for every Middleware hook so concrete middlewares
// implement only the lifecycle points they need.
type BaseMiddleware struct{}

// BeforeTurn is a no-op default.
func (BaseMiddleware) BeforeTurn(context.Context, *domain.TurnContext) error { return nil }

// BeforeModel is a no-op default.
func (BaseMiddleware) BeforeModel(context.Context, *domain.StepContext) error { return nil }

// AfterModel is a no-op default.
func (BaseMiddleware) AfterModel(context.Context, *domain.StepContext) error { return nil }

// BeforeTool is a no-op default.
func (BaseMiddleware) BeforeTool(context.Context, *domain.ToolEvent) error { return nil }

// AfterTool is a no-op default.
func (BaseMiddleware) AfterTool(context.Context, *domain.ToolEvent) error { return nil }

// BeforeStop allows stop by default.
func (BaseMiddleware) BeforeStop(context.Context, *domain.TurnContext, string) (domain.StopVerdict, error) {
	return domain.StopVerdict{Allow: true}, nil
}

// OnError is a no-op default.
func (BaseMiddleware) OnError(context.Context, *domain.TurnContext, error) error { return nil }

// Runner is the inbound pipeline port consumed by internal/agents.
type Runner interface {
	BeforeTurn(ctx context.Context, tc *domain.TurnContext) error
	BeforeModel(ctx context.Context, sc *domain.StepContext) error
	AfterModel(ctx context.Context, sc *domain.StepContext) error
	BeforeTool(ctx context.Context, ev *domain.ToolEvent) error
	AfterTool(ctx context.Context, ev *domain.ToolEvent) error
	BeforeStop(ctx context.Context, tc *domain.TurnContext, finalText string) (domain.StopVerdict, error)
	OnError(ctx context.Context, tc *domain.TurnContext, err error) error
}

// CommandRunner executes a bounded verification command inside workDir for Loop 2
// VerificationMiddleware (REQ-HRN-005).
type CommandRunner interface {
	Run(ctx context.Context, workDir, command string) (exitCode int, output string, err error)
}

// RubricJudge runs an opt-in Loop 2 RubricMiddleware call strictly through llmgw.Router.
type RubricJudge interface {
	Grade(ctx context.Context, model, system, prompt string) (passed bool, feedback string, err error)
}

// OffloadStore persists large tool outputs as durable local artifacts for OffloadMiddleware
// (REQ-HRN-004).
type OffloadStore interface {
	Save(ctx context.Context, threadID, callID, content string) (ref string, err error)
}
