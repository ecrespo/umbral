package evals

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ecrespo/umbral/internal/evals/domain"
	"github.com/ecrespo/umbral/internal/evals/ports"
)

// TrajectoryAccuracyPrompt mirrors langchain-ai/agentevals' reference-free trajectory
// accuracy prompt, evaluating whether every tool call and step is logical and accurate.
const TrajectoryAccuracyPrompt = `You are an expert evaluator of autonomous terminal and coding agents.
Evaluate the agent's trajectory below strictly on:
1. Whether each step and tool call makes logical progress toward the user's request without unnecessary looping or thrashing.
2. Whether tool arguments are valid, safe, and consistent with prior observations.
3. Whether the final answer is accurate and verified by the tool observations.

Respond ONLY with JSON matching {"score": true|false, "rating": 0.0..1.0, "comment": "concise rationale"}.`

// TrajectoryAccuracyWithReferencePrompt mirrors langchain-ai/agentevals' reference-based
// trajectory evaluator, comparing actual execution against a curated reference trajectory.
const TrajectoryAccuracyWithReferencePrompt = `You are an expert evaluator of autonomous terminal and coding agents.
Compare the agent's actual trajectory against the reference trajectory and rubric below.
Award score=true when the actual trajectory achieves the same verified outcome with sound tool usage (minor benign ordering differences are acceptable unless the rubric forbids them).

Respond ONLY with JSON matching {"score": true|false, "rating": 0.0..1.0, "comment": "concise rationale"}.`

const schemaKeyType = "type"

var judgeResponseSchema = map[string]any{
	schemaKeyType: "object",
	"properties": map[string]any{
		"score":   map[string]any{schemaKeyType: "boolean"},
		"rating":  map[string]any{schemaKeyType: "number", "minimum": 0, "maximum": 1},
		"comment": map[string]any{schemaKeyType: "string"},
	},
	"required": []string{"score", "comment"},
}

// EvaluateLLMJudge runs an opt-in LLM-as-a-judge evaluation strictly through JudgeGateway
// (which wraps llmgw.Router so offline mode, redaction, and egress_log apply — REQ-EVL-003).
func EvaluateLLMJudge(ctx context.Context, gw ports.JudgeGateway, judgeModel string, spec domain.GraderSpec, c domain.Case, obs ports.AttemptObservation) (domain.GraderResult, int64, error) {
	name := spec.Name
	if name == "" {
		name = "llm_judge"
	}
	if strings.TrimSpace(judgeModel) == "" {
		return domain.GraderResult{
			Name:    name,
			Kind:    string(domain.GraderLLMJudge),
			Passed:  false,
			Score:   0,
			Comment: "llm_judge skipped: no judge model configured (opt-in required)",
		}, 0, errors.New("evals: llm_judge requires an explicit judge model")
	}
	if gw == nil {
		return domain.GraderResult{
			Name:    name,
			Kind:    string(domain.GraderLLMJudge),
			Passed:  false,
			Score:   0,
			Comment: "llm_judge unavailable: no JudgeGateway wired",
		}, 0, errors.New("evals: JudgeGateway is nil")
	}

	systemPrompt := TrajectoryAccuracyPrompt
	if len(c.ReferenceTrajectory) > 0 {
		systemPrompt = TrajectoryAccuracyWithReferencePrompt
	}
	if custom := strCfg(spec.Config, "prompt", ""); custom != "" {
		systemPrompt = custom
	}

	var userBuf strings.Builder
	fmt.Fprintf(&userBuf, "## User Prompt\n%s\n\n", c.Input.Prompt)
	if rubric := strCfg(spec.Config, "rubric", ""); rubric != "" {
		fmt.Fprintf(&userBuf, "## Rubric\n%s\n\n", rubric)
	}
	actJSON, _ := json.MarshalIndent(obs.Trajectory, "", "  ")
	fmt.Fprintf(&userBuf, "## Actual Trajectory\n```json\n%s\n```\n\n", string(actJSON))
	if len(c.ReferenceTrajectory) > 0 {
		refJSON, _ := json.MarshalIndent(c.ReferenceTrajectory, "", "  ")
		fmt.Fprintf(&userBuf, "## Reference Trajectory\n```json\n%s\n```\n", string(refJSON))
	}

	raw, cost, err := gw.Complete(ctx, judgeModel, systemPrompt, userBuf.String(), judgeResponseSchema)
	if err != nil {
		return domain.GraderResult{
			Name:    name,
			Kind:    string(domain.GraderLLMJudge),
			Passed:  false,
			Score:   0,
			Comment: fmt.Sprintf("judge call failed: %v", err),
		}, cost, err
	}

	parsed, err := parseJudgeJSON(raw)
	if err != nil {
		return domain.GraderResult{
			Name:    name,
			Kind:    string(domain.GraderLLMJudge),
			Passed:  false,
			Score:   0,
			Comment: fmt.Sprintf("invalid judge JSON: %v", err),
		}, cost, nil
	}
	scoreVal := 0.0
	if parsed.Rating != nil {
		scoreVal = *parsed.Rating
	} else if parsed.Score {
		scoreVal = 1.0
	}
	return domain.GraderResult{
		Name:    name,
		Kind:    string(domain.GraderLLMJudge),
		Passed:  parsed.Score,
		Score:   scoreVal,
		Comment: parsed.Comment,
	}, cost, nil
}

type judgeVerdict struct {
	Score   bool     `json:"score"`
	Rating  *float64 `json:"rating,omitempty"`
	Comment string   `json:"comment"`
}

func parseJudgeJSON(raw string) (judgeVerdict, error) {
	trimmed := strings.TrimSpace(raw)
	// Strip optional markdown code fences if a model wrapped its JSON reply.
	if strings.HasPrefix(trimmed, "```") {
		if idx := strings.Index(trimmed, "\n"); idx != -1 {
			trimmed = trimmed[idx+1:]
		}
		trimmed = strings.TrimSuffix(strings.TrimSpace(trimmed), "```")
		trimmed = strings.TrimSpace(trimmed)
	}
	var v judgeVerdict
	if err := json.Unmarshal([]byte(trimmed), &v); err != nil {
		return judgeVerdict{}, err
	}
	return v, nil
}
