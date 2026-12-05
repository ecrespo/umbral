package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	evaldomain "github.com/ecrespo/umbral/internal/evals/domain"
	evalports "github.com/ecrespo/umbral/internal/evals/ports"
)

const capabilityEvals = "evals"

type evalDatasetCreateParams struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type evalDatasetResult struct {
	Dataset evaldomain.Dataset `json:"dataset"`
}

type evalDatasetListResult struct {
	Datasets []evaldomain.Dataset `json:"datasets"`
}

type evalDatasetAddCaseParams struct {
	Dataset string          `json:"dataset"`
	Case    evaldomain.Case `json:"case"`
}

type evalCaseResult struct {
	Case evaldomain.Case `json:"case"`
}

type evalDatasetFromTraceParams struct {
	Dataset   string   `json:"dataset"`
	TraceID   string   `json:"trace_id"`
	Name      string   `json:"name,omitempty"`
	MatchMode string   `json:"match_mode,omitempty"`
	Tags      []string `json:"tags,omitempty"`
}

type evalRunParams struct {
	Dataset        string   `json:"dataset"`
	Model          string   `json:"model,omitempty"`
	HarnessProfile string   `json:"harness_profile,omitempty"`
	JudgeModel     string   `json:"judge_model,omitempty"`
	GitSHA         string   `json:"git_sha,omitempty"`
	K              int      `json:"k,omitempty"`
	BaselineRunID  string   `json:"baseline_run_id,omitempty"`
	FailUnder      *float64 `json:"fail_under,omitempty"`
}

type evalRunsListParams struct {
	Dataset string `json:"dataset,omitempty"`
	Limit   int    `json:"limit,omitempty"`
}

type evalRunsListResult struct {
	Runs []evaldomain.Run `json:"runs"`
}

type evalResultsParams struct {
	RunID string `json:"run_id"`
}

type evalCompareParams struct {
	BaselineRunID  string `json:"baseline_run_id"`
	CandidateRunID string `json:"candidate_run_id"`
}

func hasEvals(cfg Config) bool { return cfg.Evals != nil }

func evalMethods() map[string]method {
	return map[string]method{
		"eval.dataset.create":     {handle: handleEvalDatasetCreate, userOnly: true, kinds: treeClients, params: evalDatasetCreateParams{}, result: evalDatasetResult{}},
		"eval.dataset.list":       {handle: handleEvalDatasetList, userOnly: true, kinds: treeClients, params: emptyResult{}, result: evalDatasetListResult{}},
		"eval.dataset.add_case":   {handle: handleEvalDatasetAddCase, userOnly: true, kinds: treeClients, params: evalDatasetAddCaseParams{}, result: evalCaseResult{}},
		"eval.dataset.from_trace": {handle: handleEvalDatasetFromTrace, userOnly: true, kinds: treeClients, params: evalDatasetFromTraceParams{}, result: evalCaseResult{}},
		"eval.run":                {handle: handleEvalRun, userOnly: true, kinds: treeClients, params: evalRunParams{}, result: evalports.RunOutcome{}},
		"eval.runs":               {handle: handleEvalRuns, userOnly: true, kinds: treeClients, params: evalRunsListParams{}, result: evalRunsListResult{}},
		"eval.results":            {handle: handleEvalResults, userOnly: true, kinds: treeClients, params: evalResultsParams{}, result: evaldomain.RunDetail{}},
		"eval.compare":            {handle: handleEvalCompare, userOnly: true, kinds: treeClients, params: evalCompareParams{}, result: evaldomain.Comparison{}},
	}
}

func mapEvalErr(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, evaldomain.ErrNotFound):
		return &apiError{err: ErrNotFound, message: err.Error()}
	case errors.Is(err, evaldomain.ErrConflict):
		return &apiError{err: ErrConflict, message: err.Error()}
	case errors.Is(err, evaldomain.ErrInvalidInput):
		return ValidationError(err.Error())
	default:
		return mapTraceErr(err)
	}
}

func handleEvalDatasetCreate(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Evals == nil {
		return nil, fmt.Errorf("%w: eval.dataset.create", ErrNotImplemented)
	}
	var p evalDatasetCreateParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, ValidationError("eval.dataset.create parameters are not an object")
	}
	if err := requireField("name", p.Name); err != nil {
		return nil, err
	}
	ds, err := c.server.cfg.Evals.CreateDataset(ctx, p.Name, p.Description)
	if err != nil {
		return nil, mapEvalErr(err)
	}
	return evalDatasetResult{Dataset: ds}, nil
}

func handleEvalDatasetList(ctx context.Context, c *conn, _ json.RawMessage) (any, error) {
	if c.server.cfg.Evals == nil {
		return nil, fmt.Errorf("%w: eval.dataset.list", ErrNotImplemented)
	}
	list, err := c.server.cfg.Evals.ListDatasets(ctx)
	if err != nil {
		return nil, mapEvalErr(err)
	}
	if list == nil {
		list = []evaldomain.Dataset{}
	}
	return evalDatasetListResult{Datasets: list}, nil
}

func handleEvalDatasetAddCase(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Evals == nil {
		return nil, fmt.Errorf("%w: eval.dataset.add_case", ErrNotImplemented)
	}
	var p evalDatasetAddCaseParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, ValidationError("eval.dataset.add_case parameters are not an object")
	}
	if err := requireField("dataset", p.Dataset); err != nil {
		return nil, err
	}
	added, err := c.server.cfg.Evals.AddCase(ctx, p.Dataset, p.Case)
	if err != nil {
		return nil, mapEvalErr(err)
	}
	return evalCaseResult{Case: added}, nil
}

func handleEvalDatasetFromTrace(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Evals == nil {
		return nil, fmt.Errorf("%w: eval.dataset.from_trace", ErrNotImplemented)
	}
	var p evalDatasetFromTraceParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, ValidationError("eval.dataset.from_trace parameters are not an object")
	}
	if err := requireField("dataset", p.Dataset); err != nil {
		return nil, err
	}
	if err := requireField("trace_id", p.TraceID); err != nil {
		return nil, err
	}
	added, err := c.server.cfg.Evals.CaseFromTrace(ctx, p.Dataset, p.TraceID, p.Name, evaldomain.TrajectoryMatchMode(strings.TrimSpace(p.MatchMode)), p.Tags)
	if err != nil {
		return nil, mapEvalErr(err)
	}
	return evalCaseResult{Case: added}, nil
}

func handleEvalRun(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Evals == nil {
		return nil, fmt.Errorf("%w: eval.run", ErrNotImplemented)
	}
	var p evalRunParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, ValidationError("eval.run parameters are not an object")
	}
	if err := requireField("dataset", p.Dataset); err != nil {
		return nil, err
	}
	outcome, err := c.server.cfg.Evals.Run(ctx, evalports.RunParams{
		Dataset:        p.Dataset,
		Model:          p.Model,
		HarnessProfile: p.HarnessProfile,
		JudgeModel:     p.JudgeModel,
		GitSHA:         p.GitSHA,
		K:              p.K,
		BaselineRunID:  p.BaselineRunID,
		FailUnder:      p.FailUnder,
	})
	if err != nil {
		return nil, mapEvalErr(err)
	}
	return outcome, nil
}

func handleEvalRuns(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Evals == nil {
		return nil, fmt.Errorf("%w: eval.runs", ErrNotImplemented)
	}
	var p evalRunsListParams
	if len(raw) > 0 && string(raw) != jsonNull {
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, ValidationError("eval.runs parameters are not an object")
		}
	}
	runs, err := c.server.cfg.Evals.ListRuns(ctx, p.Dataset, p.Limit)
	if err != nil {
		return nil, mapEvalErr(err)
	}
	if runs == nil {
		runs = []evaldomain.Run{}
	}
	return evalRunsListResult{Runs: runs}, nil
}

func handleEvalResults(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Evals == nil {
		return nil, fmt.Errorf("%w: eval.results", ErrNotImplemented)
	}
	var p evalResultsParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, ValidationError("eval.results parameters are not an object")
	}
	if err := requireField("run_id", p.RunID); err != nil {
		return nil, err
	}
	detail, err := c.server.cfg.Evals.Results(ctx, p.RunID)
	if err != nil {
		return nil, mapEvalErr(err)
	}
	return detail, nil
}

func handleEvalCompare(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Evals == nil {
		return nil, fmt.Errorf("%w: eval.compare", ErrNotImplemented)
	}
	var p evalCompareParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, ValidationError("eval.compare parameters are not an object")
	}
	if err := requireField("baseline_run_id", p.BaselineRunID); err != nil {
		return nil, err
	}
	if err := requireField("candidate_run_id", p.CandidateRunID); err != nil {
		return nil, err
	}
	cmp, err := c.server.cfg.Evals.Compare(ctx, p.BaselineRunID, p.CandidateRunID)
	if err != nil {
		return nil, mapEvalErr(err)
	}
	return cmp, nil
}
