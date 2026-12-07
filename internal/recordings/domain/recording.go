// Package domain holds the pure types, validation rules, streaming secret redactor,
// asciicast v2 encoder, and open-format exporters for terminal & agent session
// recordings (DD-031, REQ-REC-001..005). It imports only the Go standard library
// and security/domain (Art. 3).
package domain

import (
	"errors"
	"fmt"
	"strings"
)

// Errors returned by the recordings module; internal/api maps them onto API §3.
var (
	ErrValidation = errors.New("recordings: invalid request")
	ErrNotFound   = errors.New("recordings: not found")
	ErrConflict   = errors.New("recordings: conflict")
)

// Kind identifies what streams a recording captures.
type Kind string

// Recording kinds supported by Umbral.
const (
	KindTerminal Kind = "terminal"
	KindAgent    Kind = "agent"
	KindCombined Kind = "combined"
)

// State tracks a recording's lifecycle.
type State string

// Recording lifecycle states.
const (
	StateRecording State = "recording"
	StatePaused    State = "paused"
	StateStopped   State = "stopped"
)

// ExportFormat identifies an open recording export format (REQ-REC-003, Art. 8).
type ExportFormat string

// Supported recording export formats.
const (
	FormatCast     ExportFormat = "cast"
	FormatMarkdown ExportFormat = "markdown"
	FormatJSONL    ExportFormat = "jsonl"
	FormatBundle   ExportFormat = "bundle"
)

// DefaultMaxBytes caps one recording at 100 MiB by default (REQ-REC-002).
const DefaultMaxBytes int64 = 100 << 20

// Recording is one persisted row in `recordings` (migration 0018, Data Model §2.21).
type Recording struct {
	ID             string `json:"id"`
	Kind           Kind   `json:"kind"`
	SessionID      string `json:"session_id,omitempty"`
	ThreadID       string `json:"thread_id,omitempty"`
	WorkspaceID    string `json:"workspace_id,omitempty"`
	Title          string `json:"title,omitempty"`
	State          State  `json:"state"`
	CastPath       string `json:"cast_path,omitempty"`
	AgentPath      string `json:"agent_path,omitempty"`
	Cols           int    `json:"cols"`
	Rows           int    `json:"rows"`
	CaptureInput   bool   `json:"capture_input"`
	StartedAt      int64  `json:"started_at"`
	EndedAt        *int64 `json:"ended_at,omitempty"`
	DurationMS     int64  `json:"duration_ms"`
	BytesWritten   int64  `json:"bytes_written"`
	EventCount     int64  `json:"event_count"`
	RedactionCount int64  `json:"redaction_count"`
}

// StartParams configures `recording.start`.
type StartParams struct {
	Kind         Kind
	SessionID    string
	ThreadID     string
	WorkspaceID  string
	Title        string
	Cols         int
	Rows         int
	CaptureInput bool
}

// Normalize validates and defaults StartParams.
func (p StartParams) Normalize() (StartParams, error) {
	p.SessionID = strings.TrimSpace(p.SessionID)
	p.ThreadID = strings.TrimSpace(p.ThreadID)
	p.WorkspaceID = strings.TrimSpace(p.WorkspaceID)
	p.Title = strings.TrimSpace(p.Title)
	if len(p.Title) > 200 {
		p.Title = p.Title[:200]
	}
	if p.Kind == "" {
		switch {
		case p.SessionID != "" && p.ThreadID != "":
			p.Kind = KindCombined
		case p.SessionID != "":
			p.Kind = KindTerminal
		case p.ThreadID != "":
			p.Kind = KindAgent
		default:
			return StartParams{}, fmt.Errorf("%w: session_id or thread_id is required", ErrValidation)
		}
	}
	switch p.Kind {
	case KindTerminal:
		if p.SessionID == "" {
			return StartParams{}, fmt.Errorf("%w: session_id is required for terminal recording", ErrValidation)
		}
	case KindAgent:
		if p.ThreadID == "" {
			return StartParams{}, fmt.Errorf("%w: thread_id is required for agent recording", ErrValidation)
		}
	case KindCombined:
		if p.SessionID == "" && p.ThreadID == "" {
			return StartParams{}, fmt.Errorf("%w: session_id or thread_id is required for combined recording", ErrValidation)
		}
	default:
		return StartParams{}, fmt.Errorf("%w: unsupported kind %q (want terminal, agent, or combined)", ErrValidation, p.Kind)
	}
	if p.Cols <= 0 {
		p.Cols = 80
	}
	if p.Rows <= 0 {
		p.Rows = 24
	}
	return p, nil
}

// ListFilter filters `recording.list`.
type ListFilter struct {
	State     State
	SessionID string
	ThreadID  string
	Limit     int
}

// ExportParams configures `recording.export`.
type ExportParams struct {
	RecordingID string
	Format      ExportFormat
	OutputPath  string
}

// Validate checks ExportParams.
func (p ExportParams) Validate() error {
	if strings.TrimSpace(p.RecordingID) == "" {
		return fmt.Errorf("%w: recording_id is required", ErrValidation)
	}
	switch p.Format {
	case FormatCast, FormatMarkdown, FormatJSONL, FormatBundle:
		return nil
	default:
		return fmt.Errorf("%w: unsupported export format %q (want cast, markdown, jsonl, or bundle)", ErrValidation, p.Format)
	}
}

// ExportResult is returned by `recording.export`.
type ExportResult struct {
	RecordingID string       `json:"recording_id"`
	Format      ExportFormat `json:"format"`
	OutputPath  string       `json:"output_path,omitempty"`
	Content     string       `json:"content,omitempty"`
	Bytes       int64        `json:"bytes"`
	SHA256      string       `json:"sha256"`
}

// AgentEvent is one JSONL line in `.agent.jsonl`, correlated with `.cast` by relative time T.
type AgentEvent struct {
	T          float64        `json:"t"`
	Timestamp  int64          `json:"ts_ms"`
	Type       string         `json:"type"`
	ThreadID   string         `json:"thread_id,omitempty"`
	SessionID  string         `json:"session_id,omitempty"`
	TurnID     string         `json:"turn_id,omitempty"`
	Summary    string         `json:"summary,omitempty"`
	Text       string         `json:"text,omitempty"`
	Attributes map[string]any `json:"attrs,omitempty"`
}
