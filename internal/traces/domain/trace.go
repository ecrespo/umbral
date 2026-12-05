// Package domain holds the pure data types, invariants, and trajectory export logic for
// Umbral's local-first trace store (DD-019, REQ-TRC-001, REQ-TRC-002).
package domain

import (
	"errors"
	"fmt"
	"strings"
)

// Sentinel errors returned by the traces domain and store adapters.
var (
	ErrNotFound     = errors.New("traces: not found")
	ErrInvalidInput = errors.New("traces: invalid input")
)

// TurnStatus is the durable lifecycle state of a turn row.
type TurnStatus string

// Permitted SQLite turn lifecycle statuses.
const (
	TurnRunning   TurnStatus = "running"
	TurnCompleted TurnStatus = "completed"
	TurnFailed    TurnStatus = "failed"
	TurnCancelled TurnStatus = "cancelled"
)

// Valid reports whether s is a permitted SQLite turn status.
func (s TurnStatus) Valid() bool {
	switch s {
	case TurnRunning, TurnCompleted, TurnFailed, TurnCancelled:
		return true
	default:
		return false
	}
}

// SpanKind classifies an execution span inside a turn trajectory (Data Model §2.16).
type SpanKind string

// Permitted SQLite execution span kinds.
const (
	SpanTurn     SpanKind = "turn"
	SpanStep     SpanKind = "step"
	SpanLLM      SpanKind = "llm"
	SpanTool     SpanKind = "tool"
	SpanCompact  SpanKind = "compact"
	SpanApproval SpanKind = "approval"
	SpanPolicy   SpanKind = "policy"
	SpanVerify   SpanKind = "verify"
	SpanSubagent SpanKind = "subagent"
)

// Valid reports whether k is a permitted SQLite span kind.
func (k SpanKind) Valid() bool {
	switch k {
	case SpanTurn, SpanStep, SpanLLM, SpanTool, SpanCompact, SpanApproval, SpanPolicy, SpanVerify, SpanSubagent:
		return true
	default:
		return false
	}
}

// SpanStatus is the outcome of a single trace span.
type SpanStatus string

// Permitted SQLite execution span statuses.
const (
	SpanOK        SpanStatus = "ok"
	SpanError     SpanStatus = "error"
	SpanCancelled SpanStatus = "cancelled"
)

// Valid reports whether s is a permitted SQLite span status.
func (s SpanStatus) Valid() bool {
	switch s {
	case SpanOK, SpanError, SpanCancelled:
		return true
	default:
		return false
	}
}

// ExportFormat selects the wire format of trace.export (REQ-TRC-002).
type ExportFormat string

// Supported trace.export formats.
const (
	ExportAgentevalsJSON ExportFormat = "agentevals_json"
	ExportJSONL          ExportFormat = "jsonl"
)

// Valid reports whether f is a supported export format.
func (f ExportFormat) Valid() bool {
	return f == ExportAgentevalsJSON || f == ExportJSONL
}

// Turn is the durable record of one agent turn (Data Model §2.16).
type Turn struct {
	ID              string     `json:"turn_id"`
	ThreadID        string     `json:"thread_id"`
	TraceID         string     `json:"trace_id"`
	Status          TurnStatus `json:"status"`
	StopReason      string     `json:"stop_reason,omitempty"`
	Steps           int        `json:"steps"`
	InTokens        int        `json:"in_tokens"`
	OutTokens       int        `json:"out_tokens"`
	CacheReadTokens int        `json:"cache_read_tokens"`
	ReasoningTokens int        `json:"reasoning_tokens"`
	CostMicroUSD    int64      `json:"cost_micro_usd"`
	HarnessProfile  string     `json:"harness_profile"`
	StartedAt       int64      `json:"started_at"`
	EndedAt         int64      `json:"ended_at,omitempty"`
}

// Validate checks the core turn invariants before persistence.
func (t Turn) Validate() error {
	if !strings.HasPrefix(t.ID, "trn_") || len(t.ID) <= len("trn_") {
		return fmt.Errorf("%w: turn id %q must carry trn_ prefix", ErrInvalidInput, t.ID)
	}
	if strings.TrimSpace(t.ThreadID) == "" {
		return fmt.Errorf("%w: thread_id is required", ErrInvalidInput)
	}
	if strings.TrimSpace(t.TraceID) == "" {
		return fmt.Errorf("%w: trace_id is required", ErrInvalidInput)
	}
	if !t.Status.Valid() {
		return fmt.Errorf("%w: invalid turn status %q", ErrInvalidInput, t.Status)
	}
	if t.StartedAt <= 0 {
		return fmt.Errorf("%w: started_at must be positive epoch ms", ErrInvalidInput)
	}
	return nil
}

// Span is one structured execution span recorded inside a trace.
type Span struct {
	SpanID       string     `json:"span_id"`
	TraceID      string     `json:"trace_id"`
	ParentSpanID string     `json:"parent_span_id,omitempty"`
	ThreadID     string     `json:"thread_id,omitempty"`
	TurnID       string     `json:"turn_id,omitempty"`
	Kind         SpanKind   `json:"kind"`
	Name         string     `json:"name"`
	StepIndex    int        `json:"step_index"`
	Status       SpanStatus `json:"status"`
	AttrsJSON    string     `json:"attrs_json"`
	StartedAt    int64      `json:"started_at"`
	EndedAt      int64      `json:"ended_at,omitempty"`
}

// Validate checks the span invariants before persistence.
func (s Span) Validate() error {
	if strings.TrimSpace(s.SpanID) == "" {
		return fmt.Errorf("%w: span_id is required", ErrInvalidInput)
	}
	if strings.TrimSpace(s.TraceID) == "" {
		return fmt.Errorf("%w: trace_id is required", ErrInvalidInput)
	}
	if !s.Kind.Valid() {
		return fmt.Errorf("%w: invalid span kind %q", ErrInvalidInput, s.Kind)
	}
	if strings.TrimSpace(s.Name) == "" {
		return fmt.Errorf("%w: span name is required", ErrInvalidInput)
	}
	if !s.Status.Valid() {
		return fmt.Errorf("%w: invalid span status %q", ErrInvalidInput, s.Status)
	}
	if s.StartedAt <= 0 {
		return fmt.Errorf("%w: started_at must be positive epoch ms", ErrInvalidInput)
	}
	return nil
}

// Annotation is a human or automated label attached to a trace/turn (Loop 4 curation).
type Annotation struct {
	ID        string   `json:"id"`
	TraceID   string   `json:"trace_id"`
	TurnID    string   `json:"turn_id,omitempty"`
	Label     string   `json:"label"`
	Score     *float64 `json:"score,omitempty"`
	Comment   string   `json:"comment,omitempty"`
	Author    string   `json:"author"`
	CreatedAt int64    `json:"created_at"`
}

// Validate checks annotation invariants before persistence.
func (a Annotation) Validate() error {
	if strings.TrimSpace(a.TraceID) == "" {
		return fmt.Errorf("%w: trace_id is required", ErrInvalidInput)
	}
	l := strings.TrimSpace(a.Label)
	if len(l) == 0 || len(l) > 64 {
		return fmt.Errorf("%w: label must be 1..64 characters", ErrInvalidInput)
	}
	return nil
}

// MessageRecord is a persisted turn message reconstructed for trajectory inspection.
type MessageRecord struct {
	ID         string `json:"id"`
	Role       string `json:"role"`
	Content    string `json:"content"`
	StepIndex  int    `json:"step_index"`
	OffloadRef string `json:"offload_ref,omitempty"`
	Tainted    bool   `json:"tainted,omitempty"`
	CreatedAt  int64  `json:"created_at"`
}

// ToolCallRecord is a persisted tool call associated with a turn message.
type ToolCallRecord struct {
	ID            string `json:"id"`
	MessageID     string `json:"message_id"`
	Tool          string `json:"tool"`
	Risk          string `json:"risk"`
	ArgsJSON      string `json:"args_json"`
	Status        string `json:"status"`
	Decision      string `json:"decision,omitempty"`
	Via           string `json:"via,omitempty"`
	ResultSummary string `json:"result_summary,omitempty"`
	ResultJSON    string `json:"result_json,omitempty"`
	StartedAt     int64  `json:"started_at"`
	EndedAt       int64  `json:"ended_at,omitempty"`
}

// TraceDetail is the full reconstructed view of one traced turn.
type TraceDetail struct {
	Turn        Turn                `json:"turn"`
	Spans       []Span              `json:"spans"`
	Messages    []MessageRecord     `json:"messages"`
	ToolCalls   []ToolCallRecord    `json:"tool_calls"`
	Annotations []Annotation        `json:"annotations"`
	Trajectory  []TrajectoryMessage `json:"trajectory,omitempty"`
}

// ListFilter filters trace.list queries.
type ListFilter struct {
	ThreadID   string
	Status     string
	StopReason string
	Limit      int
	Offset     int
}
