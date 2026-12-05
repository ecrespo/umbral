// Package evals implements Umbral's local-first agentevals service: dataset curation from
// traces, offline deterministic trajectory & state grading, opt-in LLM-as-a-judge via
// llmgw.Router, pass@k/pass^k statistics, and baseline regression comparison (DD-019).
package evals

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ecrespo/umbral/internal/evals/domain"
	"github.com/ecrespo/umbral/internal/evals/ports"
	trcports "github.com/ecrespo/umbral/internal/traces/ports"
)

// Config wires the evals service through ports only (Art. 3).
type Config struct {
	Store  ports.Store
	Traces trcports.Service
	Judge  ports.JudgeGateway
	Egress ports.EgressReader
	Runner ports.CaseRunner
	Now    func() time.Time
}

// Service implements ports.Service.
type Service struct {
	cfg Config
}

// NewService constructs an evals Service.
func NewService(cfg Config) (*Service, error) {
	if cfg.Store == nil {
		return nil, errors.New("evals: a Store is required")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Service{cfg: cfg}, nil
}

// CreateDataset creates a named evaluation dataset.
func (s *Service) CreateDataset(ctx context.Context, name, description string) (domain.Dataset, error) {
	return s.cfg.Store.CreateDataset(ctx, domain.Dataset{
		Name:        strings.TrimSpace(name),
		Description: strings.TrimSpace(description),
	})
}

// ListDatasets returns all stored datasets.
func (s *Service) ListDatasets(ctx context.Context) ([]domain.Dataset, error) {
	return s.cfg.Store.ListDatasets(ctx)
}

// AddCase appends a case to an existing dataset (resolved by id or name).
func (s *Service) AddCase(ctx context.Context, datasetIDOrName string, c domain.Case) (domain.Case, error) {
	ds, err := s.cfg.Store.GetDataset(ctx, strings.TrimSpace(datasetIDOrName))
	if err != nil {
		return domain.Case{}, err
	}
	return s.cfg.Store.AddCase(ctx, ds.ID, c)
}

// CaseFromTrace converts any recorded redacted trace into a reproducible regression eval case
// in one command (REQ-EVL-001).
func (s *Service) CaseFromTrace(ctx context.Context, datasetIDOrName, traceOrTurnID, caseName string, matchMode domain.TrajectoryMatchMode, tags []string) (domain.Case, error) {
	if s.cfg.Traces == nil {
		return domain.Case{}, errors.New("evals: traces service is not wired")
	}
	ds, err := s.cfg.Store.GetDataset(ctx, strings.TrimSpace(datasetIDOrName))
	if err != nil {
		return domain.Case{}, err
	}
	detail, err := s.cfg.Traces.Get(ctx, strings.TrimSpace(traceOrTurnID))
	if err != nil {
		return domain.Case{}, err
	}
	prompt := ""
	for _, m := range detail.Messages {
		if m.Role == "user" && strings.TrimSpace(m.Content) != "" {
			prompt = m.Content
			break
		}
	}
	if prompt == "" {
		prompt = "Replay trace " + detail.Turn.TraceID
	}
	if strings.TrimSpace(caseName) == "" {
		caseName = "trace-" + detail.Turn.ID
	}
	if matchMode == "" {
		matchMode = domain.MatchSuperset
	}
	c := domain.Case{
		Name:          strings.TrimSpace(caseName),
		SourceTraceID: detail.Turn.TraceID,
		Input: domain.CaseInput{
			Prompt:     prompt,
			Trajectory: detail.Trajectory,
		},
		ReferenceTrajectory: detail.Trajectory,
		Graders: []domain.GraderSpec{
			{
				Name: "trajectory",
				Kind: domain.GraderTrajectory,
				Config: map[string]any{
					"mode":                 string(matchMode),
					"tool_args_match_mode": string(domain.ArgsSubset),
				},
			},
		},
		Tags: tags,
	}
	return s.cfg.Store.AddCase(ctx, ds.ID, c)
}

// Run executes all cases in a dataset for k attempts, grades deterministically (and optionally
// with an opt-in LLM judge), persists results, and compares against an optional baseline
// (REQ-EVL-002, REQ-EVL-003, REQ-EVL-004).
func (s *Service) Run(ctx context.Context, params ports.RunParams) (ports.RunOutcome, error) {
	ds, err := s.cfg.Store.GetDataset(ctx, strings.TrimSpace(params.Dataset))
	if err != nil {
		return ports.RunOutcome{}, err
	}
	cases, err := s.cfg.Store.ListCases(ctx, ds.ID)
	if err != nil {
		return ports.RunOutcome{}, err
	}
	if len(cases) == 0 {
		return ports.RunOutcome{}, fmt.Errorf("%w: dataset %q has no cases", domain.ErrInvalidInput, ds.Name)
	}
	k := params.K
	if k <= 0 {
		k = 1
	}
	profile := params.HarnessProfile
	if profile == "" {
		profile = "default"
	}
	model := params.Model
	if model == "" {
		model = "offline/deterministic"
	}

	run, err := s.cfg.Store.CreateRun(ctx, domain.Run{
		DatasetID:      ds.ID,
		DatasetName:    ds.Name,
		HarnessProfile: profile,
		Model:          model,
		JudgeModel:     strings.TrimSpace(params.JudgeModel),
		GitSHA:         params.GitSHA,
		K:              k,
		StartedAt:      s.cfg.Now().UTC().UnixMilli(),
	})
	if err != nil {
		return ports.RunOutcome{}, err
	}

	results := make([]domain.Result, 0, len(cases)*k)
	for _, c := range cases {
		for attempt := 1; attempt <= k; attempt++ {
			res, err := s.gradeAttempt(ctx, run, c, attempt)
			if err != nil {
				return ports.RunOutcome{}, err
			}
			saved, err := s.cfg.Store.AddResult(ctx, res)
			if err != nil {
				return ports.RunOutcome{}, err
			}
			saved.CaseName = c.Name
			results = append(results, saved)
		}
	}

	passRate, passAtK, passPowK, totalCost := domain.AggregateRun(results, k)
	run.PassRate = passRate
	run.PassAtK = passAtK
	run.PassPowK = passPowK
	run.TotalCostMicroUSD = totalCost
	run.EndedAt = s.cfg.Now().UTC().UnixMilli()
	if err := s.cfg.Store.FinishRun(ctx, run); err != nil {
		return ports.RunOutcome{}, err
	}

	detail := domain.RunDetail{Run: run, Results: results}
	outcome := ports.RunOutcome{
		Detail:     detail,
		GatePassed: true,
	}

	if params.FailUnder != nil && run.PassRate < *params.FailUnder {
		outcome.GatePassed = false
		outcome.GateReason = fmt.Sprintf("pass_rate %.3f < fail_under %.3f", run.PassRate, *params.FailUnder)
	}

	if strings.TrimSpace(params.BaselineRunID) != "" {
		cmp, err := s.Compare(ctx, strings.TrimSpace(params.BaselineRunID), run.ID)
		if err != nil {
			return ports.RunOutcome{}, err
		}
		outcome.Comparison = &cmp
		if cmp.HasRegression {
			outcome.GatePassed = false
			if outcome.GateReason == "" {
				outcome.GateReason = fmt.Sprintf("regression vs baseline %s (%d regressed cases, delta=%.3f)",
					cmp.BaselineID, cmp.Regressed, cmp.PassRateDelta)
			}
		}
	}

	return outcome, nil
}

func (s *Service) gradeAttempt(ctx context.Context, run domain.Run, c domain.Case, attempt int) (domain.Result, error) {
	started := s.cfg.Now()
	var obs ports.AttemptObservation
	if s.cfg.Runner != nil {
		var err error
		obs, err = s.cfg.Runner.RunCase(ctx, c, run.Model, run.HarnessProfile, attempt)
		if err != nil {
			return domain.Result{}, fmt.Errorf("evals: run case %s attempt %d: %w", c.Name, attempt, err)
		}
	} else {
		// Pure offline deterministic replay mode: grade the case's recorded trajectory/fixture.
		obs = ports.AttemptObservation{
			TraceID:     c.SourceTraceID,
			WorkDir:     c.Input.FixturePath,
			Trajectory:  c.Input.Trajectory,
			StartedAtMS: started.UTC().UnixMilli(),
		}
	}

	graders := c.Graders
	if len(graders) == 0 && len(c.ReferenceTrajectory) > 0 {
		graders = []domain.GraderSpec{{Name: "trajectory", Kind: domain.GraderTrajectory}}
	}

	graderResults := make([]domain.GraderResult, 0, len(graders)+1)
	totalCost := obs.CostMicroUSD
	allPassed := true
	var weightSum, scoreSum float64
	hasLLMGrader := false

	for _, g := range graders {
		w := g.Weight
		if w <= 0 {
			w = 1.0
		}
		var gr domain.GraderResult
		if g.Kind == domain.GraderLLMJudge {
			hasLLMGrader = true
			if run.JudgeModel == "" {
				// Opt-in policy: skip case llm_judge graders unless --judge was requested.
				continue
			}
			var judgeCost int64
			var err error
			gr, judgeCost, err = EvaluateLLMJudge(ctx, s.cfg.Judge, run.JudgeModel, g, c, obs)
			totalCost += judgeCost
			if err != nil {
				return domain.Result{}, err
			}
		} else {
			gr = EvaluateDeterministic(ctx, g, c, obs, s.cfg.Egress)
		}
		graderResults = append(graderResults, gr)
		if !gr.Passed {
			allPassed = false
		}
		weightSum += w
		scoreSum += gr.Score * w
	}

	// If --judge was explicitly supplied on the run and the case had no explicit llm_judge
	// grader, run the default agentevals trajectory accuracy judge too (REQ-EVL-003).
	if run.JudgeModel != "" && !hasLLMGrader {
		gr, judgeCost, err := EvaluateLLMJudge(ctx, s.cfg.Judge, run.JudgeModel, domain.GraderSpec{
			Name: "trajectory_accuracy",
			Kind: domain.GraderLLMJudge,
		}, c, obs)
		totalCost += judgeCost
		if err != nil {
			return domain.Result{}, err
		}
		graderResults = append(graderResults, gr)
		if !gr.Passed {
			allPassed = false
		}
		weightSum += 1.0
		scoreSum += gr.Score
	}

	finalScore := 1.0
	if weightSum > 0 {
		finalScore = scoreSum / weightSum
	}
	dur := obs.DurationMS
	if dur == 0 {
		dur = max(s.cfg.Now().Sub(started).Milliseconds(), 0)
	}
	return domain.Result{
		RunID:         run.ID,
		CaseID:        c.ID,
		CaseName:      c.Name,
		Attempt:       attempt,
		TraceID:       obs.TraceID,
		Passed:        allPassed,
		Score:         finalScore,
		GraderResults: graderResults,
		DurationMS:    dur,
		CostMicroUSD:  totalCost,
	}, nil
}

// Results fetches a completed run and its per-attempt results.
func (s *Service) Results(ctx context.Context, runID string) (domain.RunDetail, error) {
	return s.cfg.Store.GetRun(ctx, strings.TrimSpace(runID))
}

// ListRuns returns recent runs for a dataset (or all datasets when datasetIDOrName is empty).
func (s *Service) ListRuns(ctx context.Context, datasetIDOrName string, limit int) ([]domain.Run, error) {
	dsID := ""
	if strings.TrimSpace(datasetIDOrName) != "" {
		ds, err := s.cfg.Store.GetDataset(ctx, strings.TrimSpace(datasetIDOrName))
		if err != nil {
			return nil, err
		}
		dsID = ds.ID
	}
	return s.cfg.Store.ListRuns(ctx, dsID, limit)
}

// Compare diffs a candidate run against a baseline run (REQ-EVL-004).
func (s *Service) Compare(ctx context.Context, baselineRunID, candidateRunID string) (domain.Comparison, error) {
	base, err := s.cfg.Store.GetRun(ctx, strings.TrimSpace(baselineRunID))
	if err != nil {
		return domain.Comparison{}, err
	}
	cand, err := s.cfg.Store.GetRun(ctx, strings.TrimSpace(candidateRunID))
	if err != nil {
		return domain.Comparison{}, err
	}
	return domain.CompareRuns(base, cand), nil
}
