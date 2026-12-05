// Package harness implements Umbral's composable Agent Harness middleware pipeline
// (Loop 1 execution + Loop 2 pre-stop verification, DD-018, REQ-HRN-001…005).
package harness

import (
	"context"

	"github.com/ecrespo/umbral/internal/harness/domain"
	"github.com/ecrespo/umbral/internal/harness/ports"
)

// Pipeline executes an ordered list of Middlewares across the turn lifecycle.
// PolicyDecision on ToolEvent is snapshotted and restored after each middleware call so no
// middleware can ever tamper with or widen a security.Decide() verdict (REQ-HRN-001, Art. 5).
type Pipeline struct {
	middlewares []ports.Middleware
}

// NewPipeline constructs a Pipeline preserving middleware registration order.
func NewPipeline(mws ...ports.Middleware) *Pipeline {
	filtered := make([]ports.Middleware, 0, len(mws))
	for _, mw := range mws {
		if mw != nil {
			filtered = append(filtered, mw)
		}
	}
	return &Pipeline{middlewares: filtered}
}

// Names returns the ordered list of registered middleware names.
func (p *Pipeline) Names() []string {
	out := make([]string, len(p.middlewares))
	for i, mw := range p.middlewares {
		out[i] = mw.Name()
	}
	return out
}

// BeforeTurn runs every middleware's BeforeTurn hook in forward order.
func (p *Pipeline) BeforeTurn(ctx context.Context, tc *domain.TurnContext) error {
	for _, mw := range p.middlewares {
		if err := mw.BeforeTurn(ctx, tc); err != nil {
			return err
		}
	}
	return nil
}

// BeforeModel runs every middleware's BeforeModel hook in forward order.
func (p *Pipeline) BeforeModel(ctx context.Context, sc *domain.StepContext) error {
	for _, mw := range p.middlewares {
		if err := mw.BeforeModel(ctx, sc); err != nil {
			return err
		}
		if sc.AbortStopReason != "" {
			return nil
		}
	}
	return nil
}

// AfterModel runs every middleware's AfterModel hook in reverse order (onion unwind).
func (p *Pipeline) AfterModel(ctx context.Context, sc *domain.StepContext) error {
	for i := len(p.middlewares) - 1; i >= 0; i-- {
		if err := p.middlewares[i].AfterModel(ctx, sc); err != nil {
			return err
		}
		if sc.AbortStopReason != "" {
			return nil
		}
	}
	return nil
}

// BeforeTool runs every middleware's BeforeTool hook in forward order while preserving the
// immutable PolicyDecision from security.Decide().
func (p *Pipeline) BeforeTool(ctx context.Context, ev *domain.ToolEvent) error {
	origDecision := ev.PolicyDecision
	for _, mw := range p.middlewares {
		err := mw.BeforeTool(ctx, ev)
		ev.PolicyDecision = origDecision
		if err != nil {
			return err
		}
		if ev.AbortStopReason != "" {
			return nil
		}
	}
	return nil
}

// AfterTool runs every middleware's AfterTool hook in reverse order while preserving the
// immutable PolicyDecision from security.Decide().
func (p *Pipeline) AfterTool(ctx context.Context, ev *domain.ToolEvent) error {
	origDecision := ev.PolicyDecision
	for i := len(p.middlewares) - 1; i >= 0; i-- {
		err := p.middlewares[i].AfterTool(ctx, ev)
		ev.PolicyDecision = origDecision
		if err != nil {
			return err
		}
		if ev.AbortStopReason != "" {
			return nil
		}
	}
	return nil
}

// BeforeStop runs every middleware's BeforeStop hook in forward order, short-circuiting on
// the first middleware that rejects completion (Allow == false).
func (p *Pipeline) BeforeStop(ctx context.Context, tc *domain.TurnContext, finalText string) (domain.StopVerdict, error) {
	for _, mw := range p.middlewares {
		verdict, err := mw.BeforeStop(ctx, tc, finalText)
		if err != nil {
			return domain.StopVerdict{Allow: false}, err
		}
		if !verdict.Allow {
			return verdict, nil
		}
	}
	return domain.StopVerdict{Allow: true}, nil
}

// OnError notifies every middleware in reverse order when a turn encounters an error.
func (p *Pipeline) OnError(ctx context.Context, tc *domain.TurnContext, err error) error {
	for i := len(p.middlewares) - 1; i >= 0; i-- {
		if hookErr := p.middlewares[i].OnError(ctx, tc, err); hookErr != nil {
			return hookErr
		}
	}
	return nil
}
