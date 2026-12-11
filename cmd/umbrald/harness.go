package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"time"

	"github.com/ecrespo/umbral/internal/harness"
	harnessdomain "github.com/ecrespo/umbral/internal/harness/domain"
	harnessports "github.com/ecrespo/umbral/internal/harness/ports"
	"github.com/ecrespo/umbral/internal/llmgw"
)

// routerRubricJudge adapts routerJudgeGateway to harness/ports.RubricJudge so opt-in
// Loop 2 RubricMiddleware calls always flow through llmgw.Router (REQ-HRN-005).
type routerRubricJudge struct {
	gw routerJudgeGateway
}

const rubricSchemaTypeKey = "type"

func (j routerRubricJudge) Grade(ctx context.Context, model, system, prompt string) (bool, string, error) {
	raw, _, err := j.gw.Complete(ctx, model, system, prompt, map[string]any{
		rubricSchemaTypeKey: "object",
		"properties": map[string]any{
			"score":   map[string]any{rubricSchemaTypeKey: "boolean"},
			"comment": map[string]any{rubricSchemaTypeKey: "string"},
		},
		"required": []string{"score", "comment"},
	})
	if err != nil {
		return false, "", err
	}
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "```") {
		if idx := strings.Index(trimmed, "\n"); idx != -1 {
			trimmed = trimmed[idx+1:]
		}
		trimmed = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(trimmed), "```"))
	}
	var out struct {
		Score   bool   `json:"score"`
		Comment string `json:"comment"`
	}
	if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
		return true, "", nil //nolint:nilerr // malformed rubric JSON fails open rather than deadlocking the turn
	}
	return out.Score, out.Comment, nil
}

// newHarnessPipeline builds the ordered Loop 1 + Loop 2 middleware pipeline from [harness]
// settings plus optional extra middlewares such as HookMiddleware (REQ-HRN-001…005, REQ-HOK-004).
func newHarnessPipeline(profile harnessdomain.Profile, dataDir string, router *llmgw.Router, extra ...harnessports.Middleware) *harness.Pipeline {
	mws := make([]harnessports.Middleware, 0, 5+len(extra))
	if profile.OffloadThresholdBytes > 0 && dataDir != "" {
		offDir := filepath.Join(dataDir, "artifacts", "offload")
		mws = append(mws, harness.NewOffloadMiddleware(harness.NewFileOffloadStore(offDir), profile.OffloadThresholdBytes))
	}
	if profile.DoomLoopThreshold > 0 {
		mws = append(mws, harness.NewDoomLoopMiddleware(profile.DoomLoopThreshold, profile.DoomLoopWindow))
	}
	mws = append(mws, harness.NewToolRepairMiddleware(profile.ToolRepairConsecutive, profile.ToolRepairPerTurn))
	if len(profile.VerifyCommands) > 0 {
		mws = append(mws, harness.NewVerificationMiddleware(
			harness.LocalCommandRunner{Timeout: time.Duration(profile.VerifyTimeoutS) * time.Second},
			profile.VerifyCommands,
			profile.MaxVerifyRetries,
		))
	}
	if strings.TrimSpace(profile.RubricModel) != "" && router != nil {
		mws = append(mws, harness.NewRubricMiddleware(harness.RubricConfig{
			Judge:      routerRubricJudge{gw: routerJudgeGateway{router: router}},
			Model:      profile.RubricModel,
			Rubric:     profile.RubricPrompt,
			MaxRetries: profile.MaxVerifyRetries,
		}))
	}
	mws = append(mws, extra...)
	return harness.NewPipeline(mws...)
}
