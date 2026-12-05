// Package evalstore implements internal/evals/ports.Store and EgressReader over SQLite
// (Data Model §2.17, Migration 0014, REQ-EVL-001…004).
package evalstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ecrespo/umbral/internal/evals/domain"
	"github.com/ecrespo/umbral/internal/store"
)

// Store reads and writes eval_datasets, eval_cases, eval_runs, and eval_results in SQLite.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// New constructs an eval Store over an open database.
func New(st *store.Store) (*Store, error) {
	if st == nil {
		return nil, errors.New("evalstore: a Store is required")
	}
	return &Store{db: st.DB(), now: time.Now}, nil
}

// CreateDataset inserts a new eval_datasets row.
func (s *Store) CreateDataset(ctx context.Context, ds domain.Dataset) (domain.Dataset, error) {
	if err := ds.Validate(); err != nil {
		return domain.Dataset{}, err
	}
	nowMS := s.now().UTC().UnixMilli()
	if ds.ID == "" {
		ds.ID = store.NewID(store.PrefixEvalDataset)
	}
	if ds.CreatedAt == 0 {
		ds.CreatedAt = nowMS
	}
	if ds.UpdatedAt == 0 {
		ds.UpdatedAt = ds.CreatedAt
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO eval_datasets (id, name, description, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)`, ds.ID, ds.Name, ds.Description, ds.CreatedAt, ds.UpdatedAt)
	if err != nil {
		if isUniqueErr(err) {
			return domain.Dataset{}, fmt.Errorf("%w: dataset %q", domain.ErrConflict, ds.Name)
		}
		return domain.Dataset{}, fmt.Errorf("evalstore: create dataset: %w", err)
	}
	return ds, nil
}

// ListDatasets returns all datasets with their case counts.
func (s *Store) ListDatasets(ctx context.Context) ([]domain.Dataset, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT d.id, d.name, d.description, d.created_at, d.updated_at,
		(SELECT COUNT(*) FROM eval_cases c WHERE c.dataset_id = d.id) AS case_count
		FROM eval_datasets d
		ORDER BY d.updated_at DESC, d.name ASC`)
	if err != nil {
		return nil, fmt.Errorf("evalstore: list datasets: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.Dataset, 0)
	for rows.Next() {
		var d domain.Dataset
		if err := rows.Scan(&d.ID, &d.Name, &d.Description, &d.CreatedAt, &d.UpdatedAt, &d.CaseCount); err != nil {
			return nil, fmt.Errorf("evalstore: scan dataset: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// GetDataset resolves a dataset by id or name.
func (s *Store) GetDataset(ctx context.Context, idOrName string) (domain.Dataset, error) {
	var d domain.Dataset
	err := s.db.QueryRowContext(ctx, `SELECT d.id, d.name, d.description, d.created_at, d.updated_at,
		(SELECT COUNT(*) FROM eval_cases c WHERE c.dataset_id = d.id) AS case_count
		FROM eval_datasets d
		WHERE d.id = ? OR d.name = ?
		LIMIT 1`, idOrName, idOrName).Scan(&d.ID, &d.Name, &d.Description, &d.CreatedAt, &d.UpdatedAt, &d.CaseCount)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Dataset{}, fmt.Errorf("%w: dataset %q", domain.ErrNotFound, idOrName)
	}
	if err != nil {
		return domain.Dataset{}, fmt.Errorf("evalstore: get dataset: %w", err)
	}
	return d, nil
}

// AddCase inserts a versioned eval case into datasetID.
func (s *Store) AddCase(ctx context.Context, datasetID string, c domain.Case) (domain.Case, error) {
	if err := c.Validate(); err != nil {
		return domain.Case{}, err
	}
	if c.ID == "" {
		c.ID = store.NewID(store.PrefixEvalCase)
	}
	c.DatasetID = datasetID
	if c.CreatedAt == 0 {
		c.CreatedAt = s.now().UTC().UnixMilli()
	}
	inputJSON, err := json.Marshal(c.Input)
	if err != nil {
		return domain.Case{}, fmt.Errorf("evalstore: marshal input: %w", err)
	}
	refJSON := []byte("[]")
	if len(c.ReferenceTrajectory) > 0 {
		refJSON, err = json.Marshal(c.ReferenceTrajectory)
		if err != nil {
			return domain.Case{}, fmt.Errorf("evalstore: marshal reference_trajectory: %w", err)
		}
	}
	gradersJSON := []byte("[]")
	if len(c.Graders) > 0 {
		gradersJSON, err = json.Marshal(c.Graders)
		if err != nil {
			return domain.Case{}, fmt.Errorf("evalstore: marshal graders: %w", err)
		}
	}
	tagsJSON := []byte("[]")
	if len(c.Tags) > 0 {
		tagsJSON, err = json.Marshal(c.Tags)
		if err != nil {
			return domain.Case{}, fmt.Errorf("evalstore: marshal tags: %w", err)
		}
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO eval_cases
		(id, dataset_id, name, source_trace_id, input_json, reference_trajectory_json, graders_json, tags_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, datasetID, c.Name, nullableString(c.SourceTraceID), string(inputJSON), string(refJSON), string(gradersJSON), string(tagsJSON), c.CreatedAt)
	if err != nil {
		if isUniqueErr(err) {
			return domain.Case{}, fmt.Errorf("%w: case %q in dataset %s", domain.ErrConflict, c.Name, datasetID)
		}
		return domain.Case{}, fmt.Errorf("evalstore: add case: %w", err)
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE eval_datasets SET updated_at = ? WHERE id = ?`, c.CreatedAt, datasetID)
	return c, nil
}

// ListCases returns all cases belonging to datasetID ordered by creation time.
func (s *Store) ListCases(ctx context.Context, datasetID string) ([]domain.Case, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, dataset_id, name, source_trace_id,
		input_json, reference_trajectory_json, graders_json, tags_json, created_at
		FROM eval_cases
		WHERE dataset_id = ?
		ORDER BY created_at ASC, id ASC`, datasetID)
	if err != nil {
		return nil, fmt.Errorf("evalstore: list cases: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.Case, 0)
	for rows.Next() {
		var c domain.Case
		var srcTrace sql.NullString
		var inputRaw, refRaw, gradersRaw, tagsRaw string
		if err := rows.Scan(&c.ID, &c.DatasetID, &c.Name, &srcTrace, &inputRaw, &refRaw, &gradersRaw, &tagsRaw, &c.CreatedAt); err != nil {
			return nil, fmt.Errorf("evalstore: scan case: %w", err)
		}
		c.SourceTraceID = srcTrace.String
		if err := json.Unmarshal([]byte(inputRaw), &c.Input); err != nil {
			return nil, fmt.Errorf("evalstore: unmarshal case %s input: %w", c.ID, err)
		}
		_ = json.Unmarshal([]byte(refRaw), &c.ReferenceTrajectory)
		_ = json.Unmarshal([]byte(gradersRaw), &c.Graders)
		_ = json.Unmarshal([]byte(tagsRaw), &c.Tags)
		out = append(out, c)
	}
	return out, rows.Err()
}

// CreateRun inserts a new eval_runs row.
func (s *Store) CreateRun(ctx context.Context, run domain.Run) (domain.Run, error) {
	if run.ID == "" {
		run.ID = store.NewID(store.PrefixEvalRun)
	}
	if run.HarnessProfile == "" {
		run.HarnessProfile = "default"
	}
	if run.K <= 0 {
		run.K = 1
	}
	if run.StartedAt == 0 {
		run.StartedAt = s.now().UTC().UnixMilli()
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO eval_runs
		(id, dataset_id, harness_profile, model, judge_model, git_sha, k, pass_rate, pass_at_k, pass_pow_k, total_cost_micro_usd, started_at, ended_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		run.ID, run.DatasetID, run.HarnessProfile, run.Model, nullableString(run.JudgeModel), run.GitSHA,
		run.K, run.PassRate, run.PassAtK, run.PassPowK, run.TotalCostMicroUSD, run.StartedAt, nullableInt64(run.EndedAt))
	if err != nil {
		return domain.Run{}, fmt.Errorf("evalstore: create run: %w", err)
	}
	return run, nil
}

// FinishRun updates aggregate statistics and ended_at for an eval_runs row.
func (s *Store) FinishRun(ctx context.Context, run domain.Run) error {
	if run.EndedAt == 0 {
		run.EndedAt = s.now().UTC().UnixMilli()
	}
	_, err := s.db.ExecContext(ctx, `UPDATE eval_runs
		SET pass_rate = ?, pass_at_k = ?, pass_pow_k = ?, total_cost_micro_usd = ?, ended_at = ?
		WHERE id = ?`,
		run.PassRate, run.PassAtK, run.PassPowK, run.TotalCostMicroUSD, run.EndedAt, run.ID)
	if err != nil {
		return fmt.Errorf("evalstore: finish run %s: %w", run.ID, err)
	}
	return nil
}

// AddResult inserts one attempt result into eval_results.
func (s *Store) AddResult(ctx context.Context, res domain.Result) (domain.Result, error) {
	if res.ID == "" {
		res.ID = store.NewID(store.PrefixEvalResult)
	}
	if res.Attempt <= 0 {
		res.Attempt = 1
	}
	gradersJSON := []byte("[]")
	if len(res.GraderResults) > 0 {
		var err error
		gradersJSON, err = json.Marshal(res.GraderResults)
		if err != nil {
			return domain.Result{}, fmt.Errorf("evalstore: marshal grader_results: %w", err)
		}
	}
	passedInt := 0
	if res.Passed {
		passedInt = 1
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO eval_results
		(id, run_id, case_id, attempt, trace_id, passed, score, grader_results_json, duration_ms, cost_micro_usd)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		res.ID, res.RunID, res.CaseID, res.Attempt, nullableString(res.TraceID), passedInt, res.Score, string(gradersJSON), res.DurationMS, res.CostMicroUSD)
	if err != nil {
		return domain.Result{}, fmt.Errorf("evalstore: add result: %w", err)
	}
	return res, nil
}

// GetRun returns the run metadata and all per-attempt results.
func (s *Store) GetRun(ctx context.Context, runID string) (domain.RunDetail, error) {
	var run domain.Run
	var judgeModel sql.NullString
	var endedAt sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT r.id, r.dataset_id, d.name, r.harness_profile, r.model, r.judge_model,
		r.git_sha, r.k, r.pass_rate, r.pass_at_k, r.pass_pow_k, r.total_cost_micro_usd, r.started_at, r.ended_at
		FROM eval_runs r
		JOIN eval_datasets d ON d.id = r.dataset_id
		WHERE r.id = ?`, runID).Scan(
		&run.ID, &run.DatasetID, &run.DatasetName, &run.HarnessProfile, &run.Model, &judgeModel,
		&run.GitSHA, &run.K, &run.PassRate, &run.PassAtK, &run.PassPowK, &run.TotalCostMicroUSD, &run.StartedAt, &endedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.RunDetail{}, fmt.Errorf("%w: run %q", domain.ErrNotFound, runID)
	}
	if err != nil {
		return domain.RunDetail{}, fmt.Errorf("evalstore: get run %s: %w", runID, err)
	}
	run.JudgeModel = judgeModel.String
	if endedAt.Valid {
		run.EndedAt = endedAt.Int64
	}

	rows, err := s.db.QueryContext(ctx, `SELECT er.id, er.run_id, er.case_id, ec.name, er.attempt, er.trace_id,
		er.passed, er.score, er.grader_results_json, er.duration_ms, er.cost_micro_usd
		FROM eval_results er
		JOIN eval_cases ec ON ec.id = er.case_id
		WHERE er.run_id = ?
		ORDER BY ec.created_at ASC, er.attempt ASC`, runID)
	if err != nil {
		return domain.RunDetail{}, fmt.Errorf("evalstore: list results: %w", err)
	}
	defer func() { _ = rows.Close() }()

	results := make([]domain.Result, 0)
	for rows.Next() {
		var r domain.Result
		var traceID sql.NullString
		var passedInt int
		var gradersRaw string
		if err := rows.Scan(&r.ID, &r.RunID, &r.CaseID, &r.CaseName, &r.Attempt, &traceID,
			&passedInt, &r.Score, &gradersRaw, &r.DurationMS, &r.CostMicroUSD); err != nil {
			return domain.RunDetail{}, fmt.Errorf("evalstore: scan result: %w", err)
		}
		r.TraceID = traceID.String
		r.Passed = passedInt != 0
		_ = json.Unmarshal([]byte(gradersRaw), &r.GraderResults)
		results = append(results, r)
	}
	if err := rows.Err(); err != nil {
		return domain.RunDetail{}, err
	}
	return domain.RunDetail{Run: run, Results: results}, nil
}

// ListRuns returns recent runs, optionally scoped to datasetID.
func (s *Store) ListRuns(ctx context.Context, datasetID string, limit int) ([]domain.Run, error) {
	if limit <= 0 {
		limit = 25
	}
	if limit > 200 {
		limit = 200
	}
	var rows *sql.Rows
	var err error
	if datasetID != "" {
		rows, err = s.db.QueryContext(ctx, `SELECT r.id, r.dataset_id, d.name, r.harness_profile, r.model, r.judge_model,
			r.git_sha, r.k, r.pass_rate, r.pass_at_k, r.pass_pow_k, r.total_cost_micro_usd, r.started_at, r.ended_at
			FROM eval_runs r JOIN eval_datasets d ON d.id = r.dataset_id
			WHERE r.dataset_id = ?
			ORDER BY r.started_at DESC, r.id DESC LIMIT ?`, datasetID, limit)
	} else {
		rows, err = s.db.QueryContext(ctx, `SELECT r.id, r.dataset_id, d.name, r.harness_profile, r.model, r.judge_model,
			r.git_sha, r.k, r.pass_rate, r.pass_at_k, r.pass_pow_k, r.total_cost_micro_usd, r.started_at, r.ended_at
			FROM eval_runs r JOIN eval_datasets d ON d.id = r.dataset_id
			ORDER BY r.started_at DESC, r.id DESC LIMIT ?`, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("evalstore: list runs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.Run, 0)
	for rows.Next() {
		var r domain.Run
		var judgeModel sql.NullString
		var endedAt sql.NullInt64
		if err := rows.Scan(&r.ID, &r.DatasetID, &r.DatasetName, &r.HarnessProfile, &r.Model, &judgeModel,
			&r.GitSHA, &r.K, &r.PassRate, &r.PassAtK, &r.PassPowK, &r.TotalCostMicroUSD, &r.StartedAt, &endedAt); err != nil {
			return nil, fmt.Errorf("evalstore: scan run: %w", err)
		}
		r.JudgeModel = judgeModel.String
		if endedAt.Valid {
			r.EndedAt = endedAt.Int64
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CountEgress implements ports.EgressReader over egress_log (REQ-EVL-002, Art. 4).
func (s *Store) CountEgress(ctx context.Context, threadID string, sinceMS int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM egress_log WHERE thread_id = ? AND created_at >= ?`,
		threadID, sinceMS).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("evalstore: count egress: %w", err)
	}
	return n, nil
}

func isUniqueErr(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "unique")
}

func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullableInt64(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}
