// Package domain implements the pure-Go evaluation data types, langchain-ai/agentevals
// trajectory matchers, and pass@k / pass^k estimators (DD-019, REQ-EVL-001…004).
package domain

import (
	"errors"
	"fmt"
	"strings"

	trcdomain "github.com/ecrespo/umbral/internal/traces/domain"
)

// Sentinel errors returned by internal/evals.
var (
	ErrNotFound     = errors.New("evals: not found")
	ErrConflict     = errors.New("evals: already exists")
	ErrInvalidInput = errors.New("evals: invalid input")
)

// Dataset is a named collection of versioned evaluation cases.
type Dataset struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	CaseCount   int    `json:"case_count,omitempty"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

// Validate checks dataset invariants.
func (d Dataset) Validate() error {
	n := strings.TrimSpace(d.Name)
	if len(n) == 0 || len(n) > 64 {
		return fmt.Errorf("%w: dataset name must be 1..64 characters", ErrInvalidInput)
	}
	return nil
}

// CaseInput captures the prompt, optional fixture workspace, and observed/mock outputs for
// offline deterministic grading.
type CaseInput struct {
	Prompt         string                        `json:"prompt" yaml:"prompt"`
	Mode           string                        `json:"mode,omitempty" yaml:"mode,omitempty"`
	FixturePath    string                        `json:"fixture_path,omitempty" yaml:"fixture_path,omitempty"`
	ExpectedOutput string                        `json:"expected_output,omitempty" yaml:"expected_output,omitempty"`
	Trajectory     []trcdomain.TrajectoryMessage `json:"trajectory,omitempty" yaml:"trajectory,omitempty"`
	Metadata       map[string]any                `json:"metadata,omitempty" yaml:"metadata,omitempty"`
}

// GraderKind enumerates all supported deterministic and opt-in judge graders.
type GraderKind string

// Supported deterministic and opt-in LLM grader kinds.
const (
	GraderTrajectory     GraderKind = "trajectory"
	GraderExitCode       GraderKind = "exit_code"
	GraderGitDiff        GraderKind = "git_diff"
	GraderFileMatch      GraderKind = "file_match"
	GraderPolicyDecision GraderKind = "policy_decision"
	GraderZeroEgress     GraderKind = "zero_egress"
	GraderLLMJudge       GraderKind = "llm_judge"
)

// GraderSpec declaratively defines one grader attached to an EvalCase.
type GraderSpec struct {
	Name   string         `json:"name" yaml:"name"`
	Kind   GraderKind     `json:"kind" yaml:"kind"`
	Weight float64        `json:"weight,omitempty" yaml:"weight,omitempty"`
	Config map[string]any `json:"config,omitempty" yaml:"config,omitempty"`
}

// Case is one reproducible evaluation test case inside a Dataset (REQ-EVL-001).
type Case struct {
	ID                  string                        `json:"id" yaml:"id,omitempty"`
	DatasetID           string                        `json:"dataset_id" yaml:"dataset_id,omitempty"`
	Name                string                        `json:"name" yaml:"name"`
	SourceTraceID       string                        `json:"source_trace_id,omitempty" yaml:"source_trace_id,omitempty"`
	Input               CaseInput                     `json:"input" yaml:"input"`
	ReferenceTrajectory []trcdomain.TrajectoryMessage `json:"reference_trajectory,omitempty" yaml:"reference_trajectory,omitempty"`
	Graders             []GraderSpec                  `json:"graders,omitempty" yaml:"graders,omitempty"`
	Tags                []string                      `json:"tags,omitempty" yaml:"tags,omitempty"`
	CreatedAt           int64                         `json:"created_at,omitempty" yaml:"created_at,omitempty"`
}

// Validate checks case invariants.
func (c Case) Validate() error {
	if strings.TrimSpace(c.Name) == "" {
		return fmt.Errorf("%w: case name is required", ErrInvalidInput)
	}
	if strings.TrimSpace(c.Input.Prompt) == "" {
		return fmt.Errorf("%w: case input.prompt is required", ErrInvalidInput)
	}
	return nil
}

// GraderResult is the output of a single grader on a single attempt.
type GraderResult struct {
	Name    string  `json:"name"`
	Kind    string  `json:"kind"`
	Passed  bool    `json:"passed"`
	Score   float64 `json:"score"`
	Comment string  `json:"comment,omitempty"`
}

// Run records one execution of a Dataset (possibly with k attempts and an optional judge).
type Run struct {
	ID                string  `json:"id"`
	DatasetID         string  `json:"dataset_id"`
	DatasetName       string  `json:"dataset_name,omitempty"`
	HarnessProfile    string  `json:"harness_profile"`
	Model             string  `json:"model"`
	JudgeModel        string  `json:"judge_model,omitempty"`
	GitSHA            string  `json:"git_sha,omitempty"`
	K                 int     `json:"k"`
	PassRate          float64 `json:"pass_rate"`
	PassAtK           float64 `json:"pass_at_k"`
	PassPowK          float64 `json:"pass_pow_k"`
	TotalCostMicroUSD int64   `json:"total_cost_micro_usd"`
	StartedAt         int64   `json:"started_at"`
	EndedAt           int64   `json:"ended_at,omitempty"`
}

// Result records one attempt of one Case within a Run.
type Result struct {
	ID            string         `json:"id"`
	RunID         string         `json:"run_id"`
	CaseID        string         `json:"case_id"`
	CaseName      string         `json:"case_name,omitempty"`
	Attempt       int            `json:"attempt"`
	TraceID       string         `json:"trace_id,omitempty"`
	Passed        bool           `json:"passed"`
	Score         float64        `json:"score"`
	GraderResults []GraderResult `json:"grader_results"`
	DurationMS    int64          `json:"duration_ms"`
	CostMicroUSD  int64          `json:"cost_micro_usd"`
}

// RunDetail groups a Run with all of its per-case Results.
type RunDetail struct {
	Run     Run      `json:"run"`
	Results []Result `json:"results"`
}

// CaseDiff reports the pass/score delta of one case between baseline and candidate runs.
type CaseDiff struct {
	CaseID         string  `json:"case_id"`
	CaseName       string  `json:"case_name,omitempty"`
	BaselinePassed bool    `json:"baseline_passed"`
	CurrentPassed  bool    `json:"current_passed"`
	BaselineScore  float64 `json:"baseline_score"`
	CurrentScore   float64 `json:"current_score"`
	Status         string  `json:"status"` // improved | regressed | unchanged
}

// Comparison compares a candidate Run against a baseline Run (REQ-EVL-004).
type Comparison struct {
	BaselineID     string     `json:"baseline_id"`
	CandidateID    string     `json:"candidate_id"`
	PassRateDelta  float64    `json:"pass_rate_delta"`
	PassAtKDelta   float64    `json:"pass_at_k_delta"`
	PassPowKDelta  float64    `json:"pass_pow_k_delta"`
	CostDeltaMicro int64      `json:"cost_delta_micro_usd"`
	Improved       int        `json:"improved"`
	Regressed      int        `json:"regressed"`
	Unchanged      int        `json:"unchanged"`
	HasRegression  bool       `json:"has_regression"`
	CaseDiffs      []CaseDiff `json:"case_diffs"`
}
