package desktop

import (
	"context"
	"errors"
	"strings"

	"github.com/ecrespo/umbral/internal/client"
)

const (
	paramTraceID     = "trace_id"
	paramName        = "name"
	paramDescription = "description"
)

// TraceTurnView is one durable turn summary displayed in Desktop's Traces & Evals tab.
type TraceTurnView struct {
	TurnID          string `json:"turn_id"`
	ThreadID        string `json:"thread_id"`
	TraceID         string `json:"trace_id"`
	Status          string `json:"status"`
	StopReason      string `json:"stop_reason,omitempty"`
	Steps           int    `json:"steps"`
	InTokens        int    `json:"in_tokens"`
	OutTokens       int    `json:"out_tokens"`
	CacheReadTokens int    `json:"cache_read_tokens"`
	ReasoningTokens int    `json:"reasoning_tokens"`
	CostMicroUSD    int64  `json:"cost_micro_usd"`
	HarnessProfile  string `json:"harness_profile"`
	StartedAt       int64  `json:"started_at"`
	EndedAt         int64  `json:"ended_at,omitempty"`
}

// TraceSpanView is one execution span inside a trace timeline.
type TraceSpanView struct {
	SpanID    string `json:"span_id"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	StepIndex int    `json:"step_index"`
	Status    string `json:"status"`
	StartedAt int64  `json:"started_at"`
	EndedAt   int64  `json:"ended_at,omitempty"`
}

// TraceAnnotationView is a human or automated annotation attached to a trace.
type TraceAnnotationView struct {
	ID        string   `json:"id"`
	TraceID   string   `json:"trace_id"`
	Label     string   `json:"label"`
	Score     *float64 `json:"score,omitempty"`
	Comment   string   `json:"comment,omitempty"`
	Author    string   `json:"author"`
	CreatedAt int64    `json:"created_at"`
}

// TraceDetailView is the sanitized desktop view of a single trace.
type TraceDetailView struct {
	Turn        TraceTurnView         `json:"turn"`
	Spans       []TraceSpanView       `json:"spans"`
	Annotations []TraceAnnotationView `json:"annotations"`
}

// EvalRunView summarizes one offline evaluation run.
type EvalRunView struct {
	ID                string  `json:"id"`
	DatasetID         string  `json:"dataset_id"`
	DatasetName       string  `json:"dataset_name,omitempty"`
	HarnessProfile    string  `json:"harness_profile"`
	Model             string  `json:"model"`
	JudgeModel        string  `json:"judge_model,omitempty"`
	K                 int     `json:"k"`
	PassRate          float64 `json:"pass_rate"`
	PassAtK           float64 `json:"pass_at_k"`
	PassPowK          float64 `json:"pass_pow_k"`
	TotalCostMicroUSD int64   `json:"total_cost_micro_usd"`
	StartedAt         int64   `json:"started_at"`
}

// EvalComparisonView compares two evaluation runs for regressions.
type EvalComparisonView struct {
	BaselineID     string  `json:"baseline_id"`
	CandidateID    string  `json:"candidate_id"`
	PassRateDelta  float64 `json:"pass_rate_delta"`
	PassAtKDelta   float64 `json:"pass_at_k_delta"`
	PassPowKDelta  float64 `json:"pass_pow_k_delta"`
	CostDeltaMicro int64   `json:"cost_delta_micro_usd"`
	Improved       int     `json:"improved"`
	Regressed      int     `json:"regressed"`
	Unchanged      int     `json:"unchanged"`
	HasRegression  bool    `json:"has_regression"`
}

// TraceList lists recent local traces via `trace.list` (REQ-TRC-002).
func (b *Bridge) TraceList(limit int) ([]TraceTurnView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var resp struct {
		Traces []TraceTurnView `json:"traces"`
	}
	if err := b.current().Call(ctx, "trace.list", map[string]any{"limit": limit}, &resp); err != nil {
		return nil, err
	}
	for i := range resp.Traces {
		resp.Traces[i].Status = printable(resp.Traces[i].Status)
		resp.Traces[i].StopReason = printable(resp.Traces[i].StopReason)
		resp.Traces[i].HarnessProfile = printable(resp.Traces[i].HarnessProfile)
	}
	return resp.Traces, nil
}

// TraceGet loads one redacted trace with its spans and annotations via `trace.get`.
func (b *Bridge) TraceGet(traceID string) (TraceDetailView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var detail TraceDetailView
	if err := b.current().Call(ctx, "trace.get", map[string]any{paramTraceID: strings.TrimSpace(traceID)}, &detail); err != nil {
		return TraceDetailView{}, err
	}
	detail.Turn.Status = printable(detail.Turn.Status)
	detail.Turn.StopReason = printable(detail.Turn.StopReason)
	for i := range detail.Spans {
		detail.Spans[i].Kind = printable(detail.Spans[i].Kind)
		detail.Spans[i].Name = printable(detail.Spans[i].Name)
		detail.Spans[i].Status = printable(detail.Spans[i].Status)
	}
	for i := range detail.Annotations {
		detail.Annotations[i].Label = printable(detail.Annotations[i].Label)
		detail.Annotations[i].Comment = printable(detail.Annotations[i].Comment)
		detail.Annotations[i].Author = printable(detail.Annotations[i].Author)
	}
	return detail, nil
}

// TraceAnnotate attaches a label/score/comment to a trace via `trace.annotate`.
func (b *Bridge) TraceAnnotate(traceID, label string, score *float64, comment string) (TraceAnnotationView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	params := map[string]any{
		paramTraceID: strings.TrimSpace(traceID),
		paramLabel:   strings.TrimSpace(label),
		"comment":    comment,
	}
	if score != nil {
		params["score"] = *score
	}
	var resp struct {
		Annotation TraceAnnotationView `json:"annotation"`
	}
	if err := b.current().Call(ctx, "trace.annotate", params, &resp); err != nil {
		return TraceAnnotationView{}, err
	}
	resp.Annotation.Label = printable(resp.Annotation.Label)
	resp.Annotation.Comment = printable(resp.Annotation.Comment)
	return resp.Annotation, nil
}

// EvalCaseFromTrace saves a trace as a regression case in dataset via `eval.dataset.from_trace`.
// If the target dataset does not exist yet (e.g. first 1-click "Save as Eval Case" into
// "regressions"), it creates the dataset once via `eval.dataset.create` and retries.
func (b *Bridge) EvalCaseFromTrace(dataset, traceID, caseName string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return evalCaseFromTrace(ctx, b.current(), dataset, traceID, caseName)
}

func evalCaseFromTrace(ctx context.Context, d caller, dataset, traceID, caseName string) (string, error) {
	ds := strings.TrimSpace(dataset)
	params := map[string]any{
		"dataset":    ds,
		paramTraceID: strings.TrimSpace(traceID),
		paramName:    strings.TrimSpace(caseName),
	}
	var resp struct {
		Case struct {
			ID string `json:"id"`
		} `json:"case"`
	}
	err := d.Call(ctx, "eval.dataset.from_trace", params, &resp)
	if err != nil && ds != "" && isMissingDatasetErr(err) {
		var created struct{}
		createErr := d.Call(ctx, "eval.dataset.create", map[string]any{
			paramName:        ds,
			paramDescription: "Regression cases saved from Umbral Desktop traces",
		}, &created)
		if createErr == nil || isConflictErr(createErr) {
			err = d.Call(ctx, "eval.dataset.from_trace", params, &resp)
		}
	}
	if err != nil {
		return "", err
	}
	return resp.Case.ID, nil
}

func isMissingDatasetErr(err error) bool {
	var ce *client.Error
	if !errors.As(err, &ce) {
		return false
	}
	return ce.DomainCode == "NOT_FOUND" && strings.Contains(strings.ToLower(ce.Message), "dataset")
}

func isConflictErr(err error) bool {
	var ce *client.Error
	return errors.As(err, &ce) && ce.DomainCode == "CONFLICT"
}

// EvalListRuns lists recent eval runs via `eval.runs`.
func (b *Bridge) EvalListRuns(dataset string, limit int) ([]EvalRunView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var resp struct {
		Runs []EvalRunView `json:"runs"`
	}
	if err := b.current().Call(ctx, "eval.runs", map[string]any{"dataset": strings.TrimSpace(dataset), "limit": limit}, &resp); err != nil {
		return nil, err
	}
	for i := range resp.Runs {
		resp.Runs[i].DatasetName = printable(resp.Runs[i].DatasetName)
		resp.Runs[i].Model = printable(resp.Runs[i].Model)
		resp.Runs[i].HarnessProfile = printable(resp.Runs[i].HarnessProfile)
	}
	return resp.Runs, nil
}

// EvalCompare compares a candidate run against a baseline run via `eval.compare`.
func (b *Bridge) EvalCompare(baselineRunID, candidateRunID string) (EvalComparisonView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var cmp EvalComparisonView
	err := b.current().Call(ctx, "eval.compare", map[string]any{
		"baseline_run_id":  strings.TrimSpace(baselineRunID),
		"candidate_run_id": strings.TrimSpace(candidateRunID),
	}, &cmp)
	return cmp, err
}
