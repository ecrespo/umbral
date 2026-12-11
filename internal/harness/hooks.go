package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ecrespo/umbral/internal/harness/domain"
	"github.com/ecrespo/umbral/internal/harness/ports"
	hooksdomain "github.com/ecrespo/umbral/internal/hooks/domain"
	hooksports "github.com/ecrespo/umbral/internal/hooks/ports"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

// HookMiddleware bridges Umbral's declarative lifecycle hooks engine (`internal/hooks`) into
// the composable Agent Harness pipeline (DD-039, REQ-HOK-001..004).
//
// Security invariant (Art. 5, REQ-HOK-004): HookMiddleware is strictly subordinate to
// `security.Decide()`. Pipeline snapshots and restores `ToolEvent.PolicyDecision`, and
// HookMiddleware enforces `CombinePolicyAndHook` so a hook can tighten `allow -> ask/deny`
// or block execution, and can NEVER downgrade `deny`/`ask` to `allow`.
type HookMiddleware struct {
	ports.BaseMiddleware
	dispatcher hooksports.Dispatcher
}

var _ ports.Middleware = (*HookMiddleware)(nil)

// HookMiddlewareConfig wires HookMiddleware via its port.
type HookMiddlewareConfig struct {
	Dispatcher hooksports.Dispatcher
}

// NewHookMiddleware creates a HookMiddleware backed by cfg.Dispatcher. Returns nil if Dispatcher is nil.
func NewHookMiddleware(cfg HookMiddlewareConfig) *HookMiddleware {
	if cfg.Dispatcher == nil {
		return nil
	}
	return &HookMiddleware{dispatcher: cfg.Dispatcher}
}

// Name implements ports.Middleware.
func (*HookMiddleware) Name() string { return "hooks" }

// BeforeTurn dispatches `BeforeTurn` declarative hooks.
func (m *HookMiddleware) BeforeTurn(ctx context.Context, tc *domain.TurnContext) error {
	if m == nil || m.dispatcher == nil || tc == nil {
		return nil
	}
	res, err := m.dispatcher.Dispatch(ctx, hooksdomain.EventBeforeTurn, tc.WriteRoot, tc.AgentProfile, hooksdomain.Payload{
		ThreadID:     tc.ThreadID,
		AgentProfile: tc.AgentProfile,
		Model:        tc.Model,
		Cwd:          tc.CWD,
	})
	if err != nil {
		return nil //nolint:nilerr // dispatcher-level lookup failure must not wedge turns
	}
	if len(res.SystemMessages) > 0 {
		tc.SystemPrompt = strings.TrimSpace(tc.SystemPrompt) + "\n\n" + strings.Join(res.SystemMessages, "\n")
	}
	if res.Blocked {
		return fmt.Errorf("blocked by BeforeTurn hook: %s", res.Reason)
	}
	return nil
}

// BeforeTool dispatches `PreToolUse` declarative hooks strictly subordinate to PolicyDecision.
func (m *HookMiddleware) BeforeTool(ctx context.Context, ev *domain.ToolEvent) error {
	if m == nil || m.dispatcher == nil || ev == nil || ev.Turn == nil {
		return nil
	}
	policyVerdict := secdomain.Verdict(ev.PolicyDecision)
	// Never bypass an existing policy deny.
	if policyVerdict == secdomain.VerdictDeny {
		ev.HookBlocked = true
		return nil
	}
	var toolIn json.RawMessage
	if json.Valid([]byte(ev.ArgsJSON)) {
		toolIn = json.RawMessage(ev.ArgsJSON)
	}
	res, err := m.dispatcher.Dispatch(ctx, hooksdomain.EventPreToolUse, ev.Turn.WriteRoot, ev.Tool, hooksdomain.Payload{
		ThreadID:     ev.Turn.ThreadID,
		AgentProfile: ev.Turn.AgentProfile,
		Model:        ev.Turn.Model,
		Cwd:          ev.Turn.CWD,
		Tool:         ev.Tool,
		ToolInput:    toolIn,
	})
	if err != nil {
		return nil //nolint:nilerr // fail_mode is already evaluated per hook inside Dispatch
	}
	effective, blocked := hooksdomain.CombinePolicyAndHook(policyVerdict, res.Decision)
	if blocked {
		ev.HookBlocked = true
		ev.HookDecision = string(hooksdomain.DecisionDeny)
		ev.HookReason = res.Reason
		return nil
	}
	if effective == secdomain.VerdictAsk && policyVerdict == secdomain.VerdictAllow {
		ev.HookDecision = string(hooksdomain.DecisionAsk)
		ev.HookReason = res.Reason
	}
	if len(res.UpdatedInput) > 0 && json.Valid(res.UpdatedInput) {
		ev.UpdatedArgsJSON = string(res.UpdatedInput)
	}
	if len(res.SystemMessages) > 0 {
		ev.InjectedDirective = appendDirective(ev.InjectedDirective, strings.Join(res.SystemMessages, "\n"))
	}
	return nil
}

// AfterTool dispatches `PostToolUse` (when status == ok) or `PostToolUseFailure`.
func (m *HookMiddleware) AfterTool(ctx context.Context, ev *domain.ToolEvent) error {
	if m == nil || m.dispatcher == nil || ev == nil || ev.Turn == nil {
		return nil
	}
	hookEvent := hooksdomain.EventPostToolUse
	if ev.Status != "ok" {
		hookEvent = hooksdomain.EventPostToolUseFailure
	}
	var toolIn json.RawMessage
	if json.Valid([]byte(ev.ArgsJSON)) {
		toolIn = json.RawMessage(ev.ArgsJSON)
	}
	res, err := m.dispatcher.Dispatch(ctx, hookEvent, ev.Turn.WriteRoot, ev.Tool, hooksdomain.Payload{
		ThreadID:     ev.Turn.ThreadID,
		AgentProfile: ev.Turn.AgentProfile,
		Model:        ev.Turn.Model,
		Cwd:          ev.Turn.CWD,
		Tool:         ev.Tool,
		ToolInput:    toolIn,
		ToolOutput:   ev.ResultText,
		Reason:       ev.Error,
	})
	if err != nil {
		return nil //nolint:nilerr // PostToolUse lookup error is non-fatal
	}
	if len(res.SystemMessages) > 0 {
		ev.InjectedDirective = appendDirective(ev.InjectedDirective, strings.Join(res.SystemMessages, "\n"))
	}
	if res.Blocked && res.Reason != "" {
		ev.InjectedDirective = appendDirective(ev.InjectedDirective, "Post-tool hook notice: "+res.Reason)
	}
	return nil
}

// BeforeStop dispatches `Stop` declarative hooks; a blocking hook prevents stop and feeds back its reason.
func (m *HookMiddleware) BeforeStop(ctx context.Context, tc *domain.TurnContext, finalText string) (domain.StopVerdict, error) {
	if m == nil || m.dispatcher == nil || tc == nil {
		return domain.StopVerdict{Allow: true}, nil
	}
	res, err := m.dispatcher.Dispatch(ctx, hooksdomain.EventStop, tc.WriteRoot, tc.AgentProfile, hooksdomain.Payload{
		ThreadID:     tc.ThreadID,
		AgentProfile: tc.AgentProfile,
		Model:        tc.Model,
		Cwd:          tc.CWD,
		ToolOutput:   finalText,
	})
	if err != nil {
		return domain.StopVerdict{Allow: true}, nil //nolint:nilerr // Stop dispatch lookup failure fails open
	}
	if res.Blocked {
		fb := res.Reason
		if fb == "" {
			fb = "Blocked by Stop hook; resolve remaining checks before finishing."
		}
		return domain.StopVerdict{
			Allow:    false,
			Feedback: fb,
			SpanAttrs: map[string]any{
				"hook_blocked": true,
				"hook_reason":  fb,
			},
		}, nil
	}
	return domain.StopVerdict{Allow: true}, nil
}

func appendDirective(existing, addition string) string {
	addition = strings.TrimSpace(addition)
	if addition == "" {
		return existing
	}
	if strings.TrimSpace(existing) == "" {
		return addition
	}
	return existing + "\n" + addition
}
