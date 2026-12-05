package harness

import (
	"context"
	"fmt"
	"strings"

	"github.com/ecrespo/umbral/internal/harness/domain"
	"github.com/ecrespo/umbral/internal/harness/ports"
)

// DefaultRubricSystemPrompt guides the opt-in Loop 2 RubricMiddleware judge.
const DefaultRubricSystemPrompt = `You are a strict pre-stop reviewer for a coding agent.
Evaluate whether the agent's final response actually satisfies the user's request and rubric.
Return JSON: {"score": true|false, "comment": "concrete feedback if false"}.`

// RubricMiddleware is an optional opt-in Loop 2 pre-stop quality gate routed strictly
// through llmgw.Router (REQ-HRN-005). It is a no-op unless model != "" and judge != nil.
type RubricMiddleware struct {
	ports.BaseMiddleware
	judge      ports.RubricJudge
	model      string
	rubric     string
	maxRetries int
}

// RubricConfig configures an opt-in RubricMiddleware.
type RubricConfig struct {
	Judge      ports.RubricJudge
	Model      string
	Rubric     string
	MaxRetries int
}

// NewRubricMiddleware builds an opt-in RubricMiddleware.
func NewRubricMiddleware(cfg RubricConfig) *RubricMiddleware {
	maxRetries := max(cfg.MaxRetries, 0)
	return &RubricMiddleware{
		judge:      cfg.Judge,
		model:      strings.TrimSpace(cfg.Model),
		rubric:     strings.TrimSpace(cfg.Rubric),
		maxRetries: maxRetries,
	}
}

// Name implements ports.Middleware.
func (*RubricMiddleware) Name() string { return "rubric" }

// BeforeStop asks the opt-in rubric judge whether finalText satisfies the rubric.
func (m *RubricMiddleware) BeforeStop(ctx context.Context, tc *domain.TurnContext, finalText string) (domain.StopVerdict, error) {
	if m.judge == nil || m.model == "" || tc == nil {
		return domain.StopVerdict{Allow: true}, nil
	}
	prompt := fmt.Sprintf("## Rubric\n%s\n\n## Final Response\n%s", m.rubric, finalText)
	passed, feedback, err := m.judge.Grade(ctx, m.model, DefaultRubricSystemPrompt, prompt)
	if err != nil {
		return domain.StopVerdict{Allow: true, SpanAttrs: map[string]any{"rubric_error": err.Error()}}, nil //nolint:nilerr // judge transport/offline failure fails open to avoid deadlocking the turn
	}
	if passed {
		return domain.StopVerdict{Allow: true, SpanAttrs: map[string]any{"rubric_passed": true}}, nil
	}
	tc.VerifyTries++
	attrs := map[string]any{"rubric_passed": false, "attempt": tc.VerifyTries}
	if tc.VerifyTries > m.maxRetries {
		attrs["retries_exhausted"] = true
		return domain.StopVerdict{Allow: true, SpanAttrs: attrs}, nil
	}
	return domain.StopVerdict{
		Allow:     false,
		Feedback:  "Pre-stop rubric check failed: " + feedback,
		SpanAttrs: attrs,
	}, nil
}
