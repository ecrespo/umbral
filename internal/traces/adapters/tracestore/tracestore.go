// Package tracestore implements internal/traces/ports.Store over Umbral's SQLite database
// (Data Model §2.16, Migration 0013, REQ-TRC-001).
package tracestore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ecrespo/umbral/internal/store"
	"github.com/ecrespo/umbral/internal/traces/domain"
)

// Store reads and writes turns, trace_spans, and trace_annotations in SQLite WAL.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// New constructs a SQLite trace store over an open Store.
func New(st *store.Store) (*Store, error) {
	if st == nil {
		return nil, errors.New("tracestore: a Store is required")
	}
	return &Store{db: st.DB(), now: time.Now}, nil
}

// StartTurn inserts a new running turn row (or updates it idempotently on retry).
func (s *Store) StartTurn(ctx context.Context, turn domain.Turn) error {
	if turn.Status == "" {
		turn.Status = domain.TurnRunning
	}
	if turn.HarnessProfile == "" {
		turn.HarnessProfile = "default"
	}
	if turn.StartedAt == 0 {
		turn.StartedAt = s.now().UTC().UnixMilli()
	}
	if err := turn.Validate(); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO turns
		(id, thread_id, trace_id, status, stop_reason, steps, in_tokens, out_tokens,
		 cache_read_tokens, reasoning_tokens, cost_micro_usd, harness_profile, started_at, ended_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
		  trace_id = excluded.trace_id,
		  status = excluded.status,
		  harness_profile = excluded.harness_profile`,
		turn.ID, turn.ThreadID, turn.TraceID, string(turn.Status), nullableString(turn.StopReason),
		turn.Steps, turn.InTokens, turn.OutTokens, turn.CacheReadTokens, turn.ReasoningTokens,
		turn.CostMicroUSD, turn.HarnessProfile, turn.StartedAt, nullableInt64(turn.EndedAt))
	if err != nil {
		return fmt.Errorf("tracestore: start turn %s: %w", turn.ID, err)
	}
	return nil
}

// FinishTurn updates the turn's terminal status, stop reason, steps, usage, and ended_at.
// If StartTurn was not called earlier (for example on an early cancel), it upserts the row.
func (s *Store) FinishTurn(ctx context.Context, turn domain.Turn) error {
	if turn.Status == "" {
		turn.Status = domain.TurnCompleted
	}
	if turn.HarnessProfile == "" {
		turn.HarnessProfile = "default"
	}
	nowMS := s.now().UTC().UnixMilli()
	if turn.EndedAt == 0 {
		turn.EndedAt = nowMS
	}
	if turn.StartedAt == 0 {
		turn.StartedAt = turn.EndedAt
	}
	if err := turn.Validate(); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO turns
		(id, thread_id, trace_id, status, stop_reason, steps, in_tokens, out_tokens,
		 cache_read_tokens, reasoning_tokens, cost_micro_usd, harness_profile, started_at, ended_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
		  status = excluded.status,
		  stop_reason = excluded.stop_reason,
		  steps = excluded.steps,
		  in_tokens = excluded.in_tokens,
		  out_tokens = excluded.out_tokens,
		  cache_read_tokens = excluded.cache_read_tokens,
		  reasoning_tokens = excluded.reasoning_tokens,
		  cost_micro_usd = excluded.cost_micro_usd,
		  harness_profile = excluded.harness_profile,
		  ended_at = excluded.ended_at`,
		turn.ID, turn.ThreadID, turn.TraceID, string(turn.Status), nullableString(turn.StopReason),
		turn.Steps, turn.InTokens, turn.OutTokens, turn.CacheReadTokens, turn.ReasoningTokens,
		turn.CostMicroUSD, turn.HarnessProfile, turn.StartedAt, nullableInt64(turn.EndedAt))
	if err != nil {
		return fmt.Errorf("tracestore: finish turn %s: %w", turn.ID, err)
	}
	return nil
}

// RecordSpan inserts or updates a single execution span.
func (s *Store) RecordSpan(ctx context.Context, span domain.Span) error {
	if span.AttrsJSON == "" {
		span.AttrsJSON = "{}"
	}
	if span.StartedAt == 0 {
		span.StartedAt = s.now().UTC().UnixMilli()
	}
	if err := span.Validate(); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO trace_spans
		(span_id, trace_id, parent_span_id, thread_id, turn_id, kind, name, step_index,
		 status, attrs_json, started_at, ended_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(span_id) DO UPDATE SET
		  status = excluded.status,
		  attrs_json = excluded.attrs_json,
		  ended_at = excluded.ended_at`,
		span.SpanID, span.TraceID, nullableString(span.ParentSpanID), nullableString(span.ThreadID),
		nullableString(span.TurnID), string(span.Kind), span.Name, span.StepIndex,
		string(span.Status), span.AttrsJSON, span.StartedAt, nullableInt64(span.EndedAt))
	if err != nil {
		return fmt.Errorf("tracestore: record span %s: %w", span.SpanID, err)
	}
	return nil
}

// AddAnnotation persists a human or automated annotation for a trace/turn.
func (s *Store) AddAnnotation(ctx context.Context, ann domain.Annotation) (domain.Annotation, error) {
	if err := ann.Validate(); err != nil {
		return domain.Annotation{}, err
	}
	if ann.ID == "" {
		ann.ID = store.NewID(store.PrefixAnnotation)
	}
	if ann.Author == "" {
		ann.Author = "user"
	}
	if ann.CreatedAt == 0 {
		ann.CreatedAt = s.now().UTC().UnixMilli()
	}
	var score any
	if ann.Score != nil {
		score = *ann.Score
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO trace_annotations
		(id, trace_id, turn_id, label, score, comment, author, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		ann.ID, ann.TraceID, nullableString(ann.TurnID), ann.Label, score, ann.Comment, ann.Author, ann.CreatedAt)
	if err != nil {
		return domain.Annotation{}, fmt.Errorf("tracestore: add annotation: %w", err)
	}
	return ann, nil
}

// ListTraces returns turns matching filter ordered most-recent first.
func (s *Store) ListTraces(ctx context.Context, filter domain.ListFilter) ([]domain.Turn, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	offset := max(filter.Offset, 0)

	var where []string
	var args []any
	if filter.ThreadID != "" {
		where = append(where, "thread_id = ?")
		args = append(args, filter.ThreadID)
	}
	if filter.Status != "" {
		where = append(where, "status = ?")
		args = append(args, filter.Status)
	}
	if filter.StopReason != "" {
		where = append(where, "stop_reason = ?")
		args = append(args, filter.StopReason)
	}

	query := `SELECT id, thread_id, trace_id, status, stop_reason, steps,
		in_tokens, out_tokens, cache_read_tokens, reasoning_tokens, cost_micro_usd,
		harness_profile, started_at, ended_at
		FROM turns`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY started_at DESC, id DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("tracestore: list traces: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.Turn, 0)
	for rows.Next() {
		t, err := scanTurn(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("tracestore: iterate traces: %w", err)
	}
	return out, nil
}

// GetTrace loads the full turn, spans, messages, tool calls, and annotations by trace_id or turn_id.
func (s *Store) GetTrace(ctx context.Context, traceOrTurnID string) (domain.TraceDetail, error) {
	if strings.TrimSpace(traceOrTurnID) == "" {
		return domain.TraceDetail{}, fmt.Errorf("%w: trace_id or turn_id is required", domain.ErrInvalidInput)
	}
	row := s.db.QueryRowContext(ctx, `SELECT id, thread_id, trace_id, status, stop_reason, steps,
		in_tokens, out_tokens, cache_read_tokens, reasoning_tokens, cost_micro_usd,
		harness_profile, started_at, ended_at
		FROM turns
		WHERE id = ? OR trace_id = ?
		ORDER BY started_at DESC
		LIMIT 1`, traceOrTurnID, traceOrTurnID)
	turn, err := scanTurn(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.TraceDetail{}, fmt.Errorf("%w: %s", domain.ErrNotFound, traceOrTurnID)
	}
	if err != nil {
		return domain.TraceDetail{}, fmt.Errorf("tracestore: get turn %s: %w", traceOrTurnID, err)
	}

	spans, err := s.loadSpans(ctx, turn.TraceID, turn.ID)
	if err != nil {
		return domain.TraceDetail{}, err
	}
	msgs, err := s.loadMessages(ctx, turn.ThreadID, turn.ID)
	if err != nil {
		return domain.TraceDetail{}, err
	}
	calls, err := s.loadToolCalls(ctx, turn.ThreadID, turn.ID)
	if err != nil {
		return domain.TraceDetail{}, err
	}
	anns, err := s.loadAnnotations(ctx, turn.TraceID, turn.ID)
	if err != nil {
		return domain.TraceDetail{}, err
	}

	return domain.TraceDetail{
		Turn:        turn,
		Spans:       spans,
		Messages:    msgs,
		ToolCalls:   calls,
		Annotations: anns,
	}, nil
}

func (s *Store) loadSpans(ctx context.Context, traceID, turnID string) ([]domain.Span, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT span_id, trace_id, parent_span_id, thread_id, turn_id,
		kind, name, step_index, status, attrs_json, started_at, ended_at
		FROM trace_spans
		WHERE trace_id = ? OR turn_id = ?
		ORDER BY started_at ASC, span_id ASC`, traceID, turnID)
	if err != nil {
		return nil, fmt.Errorf("tracestore: load spans: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.Span, 0)
	for rows.Next() {
		var sp domain.Span
		var parentID, threadID, tID sql.NullString
		var endedAt sql.NullInt64
		var kind, status string
		if err := rows.Scan(&sp.SpanID, &sp.TraceID, &parentID, &threadID, &tID,
			&kind, &sp.Name, &sp.StepIndex, &status, &sp.AttrsJSON, &sp.StartedAt, &endedAt); err != nil {
			return nil, fmt.Errorf("tracestore: scan span: %w", err)
		}
		sp.ParentSpanID = parentID.String
		sp.ThreadID = threadID.String
		sp.TurnID = tID.String
		sp.Kind = domain.SpanKind(kind)
		sp.Status = domain.SpanStatus(status)
		if endedAt.Valid {
			sp.EndedAt = endedAt.Int64
		}
		out = append(out, sp)
	}
	return out, rows.Err()
}

func (s *Store) loadMessages(ctx context.Context, threadID, turnID string) ([]domain.MessageRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, role, content, step_index, offload_ref, tainted, created_at
		FROM messages
		WHERE thread_id = ? AND turn_id = ?
		ORDER BY created_at ASC, id ASC`, threadID, turnID)
	if err != nil {
		return nil, fmt.Errorf("tracestore: load messages: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.MessageRecord, 0)
	for rows.Next() {
		var m domain.MessageRecord
		var offload sql.NullString
		var tainted int
		if err := rows.Scan(&m.ID, &m.Role, &m.Content, &m.StepIndex, &offload, &tainted, &m.CreatedAt); err != nil {
			return nil, fmt.Errorf("tracestore: scan message: %w", err)
		}
		m.OffloadRef = offload.String
		m.Tainted = tainted != 0
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) loadToolCalls(ctx context.Context, threadID, turnID string) ([]domain.ToolCallRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT tc.id, tc.message_id, tc.tool, tc.risk, tc.args_json,
		tc.status, tc.decision, tc.via, tc.result_summary, tc.result_json, tc.started_at, tc.ended_at
		FROM tool_calls tc
		JOIN messages m ON m.id = tc.message_id
		WHERE tc.thread_id = ? AND m.turn_id = ?
		ORDER BY tc.started_at ASC, tc.id ASC`, threadID, turnID)
	if err != nil {
		return nil, fmt.Errorf("tracestore: load tool_calls: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.ToolCallRecord, 0)
	for rows.Next() {
		var tc domain.ToolCallRecord
		var decision, via, summary, resJSON sql.NullString
		var endedAt sql.NullInt64
		if err := rows.Scan(&tc.ID, &tc.MessageID, &tc.Tool, &tc.Risk, &tc.ArgsJSON,
			&tc.Status, &decision, &via, &summary, &resJSON, &tc.StartedAt, &endedAt); err != nil {
			return nil, fmt.Errorf("tracestore: scan tool_call: %w", err)
		}
		tc.Decision = decision.String
		tc.Via = via.String
		tc.ResultSummary = summary.String
		tc.ResultJSON = resJSON.String
		if endedAt.Valid {
			tc.EndedAt = endedAt.Int64
		}
		out = append(out, tc)
	}
	return out, rows.Err()
}

func (s *Store) loadAnnotations(ctx context.Context, traceID, turnID string) ([]domain.Annotation, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, trace_id, turn_id, label, score, comment, author, created_at
		FROM trace_annotations
		WHERE trace_id = ? OR turn_id = ?
		ORDER BY created_at DESC, id DESC`, traceID, turnID)
	if err != nil {
		return nil, fmt.Errorf("tracestore: load annotations: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.Annotation, 0)
	for rows.Next() {
		var ann domain.Annotation
		var tID sql.NullString
		var score sql.NullFloat64
		if err := rows.Scan(&ann.ID, &ann.TraceID, &tID, &ann.Label, &score, &ann.Comment, &ann.Author, &ann.CreatedAt); err != nil {
			return nil, fmt.Errorf("tracestore: scan annotation: %w", err)
		}
		ann.TurnID = tID.String
		if score.Valid {
			v := score.Float64
			ann.Score = &v
		}
		out = append(out, ann)
	}
	return out, rows.Err()
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanTurn(row rowScanner) (domain.Turn, error) {
	var t domain.Turn
	var status string
	var stopReason sql.NullString
	var endedAt sql.NullInt64
	if err := row.Scan(&t.ID, &t.ThreadID, &t.TraceID, &status, &stopReason, &t.Steps,
		&t.InTokens, &t.OutTokens, &t.CacheReadTokens, &t.ReasoningTokens, &t.CostMicroUSD,
		&t.HarnessProfile, &t.StartedAt, &endedAt); err != nil {
		return domain.Turn{}, err
	}
	t.Status = domain.TurnStatus(status)
	t.StopReason = stopReason.String
	if endedAt.Valid {
		t.EndedAt = endedAt.Int64
	}
	return t, nil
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
