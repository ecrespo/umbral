// Package ports defines the hexagonal interfaces for Umbral's local-first agentevals engine
// (DD-019, REQ-EVL-001…004).
package ports

import (
	"context"

	"github.com/ecrespo/umbral/internal/evals/domain"
	trcdomain "github.com/ecrespo/umbral/internal/traces/domain"
)

// Store persists eval datasets, cases, runs, and results in SQLite (Migration 0014).
type Store interface {
	CreateDataset(ctx context.Context, ds domain.Dataset) (domain.Dataset, error)
	ListDatasets(ctx context.Context) ([]domain.Dataset, error)
	GetDataset(ctx context.Context, idOrName string) (domain.Dataset, error)
	AddCase(ctx context.Context, datasetID string, c domain.Case) (domain.Case, error)
	ListCases(ctx context.Context, datasetID string) ([]domain.Case, error)
	CreateRun(ctx context.Context, run domain.Run) (domain.Run, error)
	FinishRun(ctx context.Context, run domain.Run) error
	AddResult(ctx context.Context, res domain.Result) (domain.Result, error)
	GetRun(ctx context.Context, runID string) (domain.RunDetail, error)
	ListRuns(ctx context.Context, datasetID string, limit int) ([]domain.Run, error)
}

// JudgeGateway routes opt-in LLM-as-a-judge prompts strictly through Umbral's llmgw.Router
// so offline mode, redaction, cost caps, and egress_log are always enforced (REQ-EVL-003).
type JudgeGateway interface {
	Complete(ctx context.Context, model, system, prompt string, responseSchema map[string]any) (text string, costMicroUSD int64, err error)
}

// EgressReader checks egress_log counts for zero-egress deterministic assertions (Art. 4).
type EgressReader interface {
	CountEgress(ctx context.Context, threadID string, sinceMS int64) (int, error)
}

// AttemptObservation holds the actual trajectory, tool calls, workspace directory, and
// egress telemetry produced by one attempt of an EvalCase.
type AttemptObservation struct {
	TraceID      string
	ThreadID     string
	StartedAtMS  int64
	WorkDir      string
	FinalOutput  string
	Trajectory   []trcdomain.TrajectoryMessage
	ToolCalls    []trcdomain.ToolCallRecord
	ExitCodes    map[string]int
	EgressCount  int
	DurationMS   int64
	CostMicroUSD int64
}

// CaseRunner optionally executes a Case against a live or mocked agent harness. When nil,
// the eval service grades the case's recorded/observed trajectory deterministically offline.
type CaseRunner interface {
	RunCase(ctx context.Context, c domain.Case, model, harnessProfile string, attempt int) (AttemptObservation, error)
}

// RunParams configures an eval.run execution.
type RunParams struct {
	Dataset        string
	Model          string
	HarnessProfile string
	JudgeModel     string
	GitSHA         string
	K              int
	BaselineRunID  string
	FailUnder      *float64
}

// RunOutcome returns the completed RunDetail and optional baseline Comparison.
type RunOutcome struct {
	Detail     domain.RunDetail   `json:"detail"`
	Comparison *domain.Comparison `json:"comparison,omitempty"`
	GatePassed bool               `json:"gate_passed"`
	GateReason string             `json:"gate_reason,omitempty"`
}

// Service is the inbound port exposed to internal/api (eval.* RPCs).
type Service interface {
	CreateDataset(ctx context.Context, name, description string) (domain.Dataset, error)
	ListDatasets(ctx context.Context) ([]domain.Dataset, error)
	AddCase(ctx context.Context, datasetIDOrName string, c domain.Case) (domain.Case, error)
	CaseFromTrace(ctx context.Context, datasetIDOrName, traceOrTurnID, caseName string, matchMode domain.TrajectoryMatchMode, tags []string) (domain.Case, error)
	Run(ctx context.Context, params RunParams) (RunOutcome, error)
	Results(ctx context.Context, runID string) (domain.RunDetail, error)
	ListRuns(ctx context.Context, datasetIDOrName string, limit int) ([]domain.Run, error)
	Compare(ctx context.Context, baselineRunID, candidateRunID string) (domain.Comparison, error)
}
