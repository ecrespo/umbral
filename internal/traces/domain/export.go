package domain

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// TrajectoryMessage mirrors the OpenAI / langchain-ai/agentevals message trajectory schema
// so traces exported from Umbral can be graded natively by internal/evals or external tools.
type TrajectoryMessage struct {
	Role       string               `json:"role"`
	Content    string               `json:"content"`
	ToolCalls  []TrajectoryToolCall `json:"tool_calls,omitempty"`
	ToolCallID string               `json:"tool_call_id,omitempty"`
	Name       string               `json:"name,omitempty"`
}

// TrajectoryToolCall represents a single model-issued tool invocation inside a trajectory.
type TrajectoryToolCall struct {
	ID       string             `json:"id"`
	Type     string             `json:"type"`
	Function TrajectoryFunction `json:"function"`
}

// TrajectoryFunction carries the tool name and JSON-encoded arguments.
type TrajectoryFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// AgentevalsExport is the top-level document returned by Export(..., ExportAgentevalsJSON).
type AgentevalsExport struct {
	TraceID     string              `json:"trace_id"`
	TurnID      string              `json:"turn_id"`
	ThreadID    string              `json:"thread_id"`
	Status      TurnStatus          `json:"status"`
	StopReason  string              `json:"stop_reason,omitempty"`
	Outputs     []TrajectoryMessage `json:"outputs"`
	Spans       []Span              `json:"spans"`
	Annotations []Annotation        `json:"annotations,omitempty"`
}

// RedactDetail returns a deep copy of detail with every user/model/tool text field scrubbed
// through redact (REQ-TRC-002, Art. 5).
func RedactDetail(detail TraceDetail, redact func(string) string) TraceDetail {
	if redact == nil {
		redact = func(s string) string { return s }
	}
	out := detail
	out.Spans = make([]Span, len(detail.Spans))
	for i, sp := range detail.Spans {
		sp.AttrsJSON = redactJSONString(sp.AttrsJSON, redact)
		out.Spans[i] = sp
	}
	out.Messages = make([]MessageRecord, len(detail.Messages))
	for i, m := range detail.Messages {
		m.Content = redact(m.Content)
		out.Messages[i] = m
	}
	out.ToolCalls = make([]ToolCallRecord, len(detail.ToolCalls))
	for i, tc := range detail.ToolCalls {
		tc.ArgsJSON = redactJSONString(tc.ArgsJSON, redact)
		tc.ResultSummary = redact(tc.ResultSummary)
		tc.ResultJSON = redactJSONString(tc.ResultJSON, redact)
		out.ToolCalls[i] = tc
	}
	out.Annotations = make([]Annotation, len(detail.Annotations))
	for i, ann := range detail.Annotations {
		ann.Comment = redact(ann.Comment)
		out.Annotations[i] = ann
	}
	out.Trajectory = BuildTrajectory(out)
	return out
}

const roleAssistant = "assistant"

// BuildTrajectory reconstructs an agentevals-compatible sequence of messages from an
// already-redacted TraceDetail.
func BuildTrajectory(detail TraceDetail) []TrajectoryMessage {
	byMsg := make(map[string][]ToolCallRecord)
	for _, tc := range detail.ToolCalls {
		byMsg[tc.MessageID] = append(byMsg[tc.MessageID], tc)
	}

	traj := make([]TrajectoryMessage, 0, len(detail.Messages)+len(detail.ToolCalls))
	emittedCalls := make(map[string]bool, len(detail.ToolCalls))

	for _, m := range detail.Messages {
		role := m.Role
		if role == "system_note" {
			role = "system"
		}
		tm := TrajectoryMessage{
			Role:    role,
			Content: m.Content,
		}
		if calls := byMsg[m.ID]; len(calls) > 0 && role == roleAssistant {
			tm.ToolCalls = make([]TrajectoryToolCall, 0, len(calls))
			for _, tc := range calls {
				args := tc.ArgsJSON
				if args == "" {
					args = "{}"
				}
				tm.ToolCalls = append(tm.ToolCalls, TrajectoryToolCall{
					ID:   tc.ID,
					Type: "function",
					Function: TrajectoryFunction{
						Name:      tc.Tool,
						Arguments: args,
					},
				})
				emittedCalls[tc.ID] = true
			}
		}
		traj = append(traj, tm)

		// Emit corresponding tool-result messages directly after the assistant step that
		// requested them, matching OpenAI / agentevals conversation ordering.
		if calls := byMsg[m.ID]; len(calls) > 0 && role == roleAssistant {
			for _, tc := range calls {
				traj = append(traj, TrajectoryMessage{
					Role:       "tool",
					ToolCallID: tc.ID,
					Name:       tc.Tool,
					Content:    toolResultContent(tc),
				})
			}
		}
	}

	// Include any orphan tool calls (e.g. ACP calls logged without an assistant message match).
	for _, tc := range detail.ToolCalls {
		if emittedCalls[tc.ID] {
			continue
		}
		args := tc.ArgsJSON
		if args == "" {
			args = "{}"
		}
		traj = append(traj, TrajectoryMessage{
			Role: roleAssistant,
			ToolCalls: []TrajectoryToolCall{{
				ID:   tc.ID,
				Type: "function",
				Function: TrajectoryFunction{
					Name:      tc.Tool,
					Arguments: args,
				},
			}},
		})
		traj = append(traj, TrajectoryMessage{
			Role:       "tool",
			ToolCallID: tc.ID,
			Name:       tc.Tool,
			Content:    toolResultContent(tc),
		})
	}
	return traj
}

func toolResultContent(tc ToolCallRecord) string {
	if tc.ResultJSON != "" {
		var parsed struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal([]byte(tc.ResultJSON), &parsed); err == nil && parsed.Text != "" {
			return parsed.Text
		}
		return tc.ResultJSON
	}
	if tc.ResultSummary != "" {
		return tc.ResultSummary
	}
	return tc.Status
}

// Export formats a redacted TraceDetail into agentevals JSON or JSONL (REQ-TRC-002).
func Export(detail TraceDetail, format ExportFormat, redact func(string) string) ([]byte, error) {
	if !format.Valid() {
		return nil, fmt.Errorf("%w: unsupported export format %q", ErrInvalidInput, format)
	}
	safe := RedactDetail(detail, redact)
	switch format {
	case ExportAgentevalsJSON:
		doc := AgentevalsExport{
			TraceID:     safe.Turn.TraceID,
			TurnID:      safe.Turn.ID,
			ThreadID:    safe.Turn.ThreadID,
			Status:      safe.Turn.Status,
			StopReason:  safe.Turn.StopReason,
			Outputs:     safe.Trajectory,
			Spans:       safe.Spans,
			Annotations: safe.Annotations,
		}
		return json.MarshalIndent(doc, "", "  ")
	case ExportJSONL:
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		for _, m := range safe.Trajectory {
			if err := enc.Encode(m); err != nil {
				return nil, err
			}
		}
		return buf.Bytes(), nil
	default:
		return nil, fmt.Errorf("%w: unsupported export format %q", ErrInvalidInput, format)
	}
}

// redactJSONString scrubs string values inside JSON without breaking JSON validity.
func redactJSONString(raw string, redact func(string) string) string {
	if raw == "" {
		return raw
	}
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return redact(raw)
	}
	cleaned := walkRedact(v, redact)
	b, err := json.Marshal(cleaned)
	if err != nil {
		return redact(raw)
	}
	return string(b)
}

func walkRedact(v any, redact func(string) string) any {
	switch x := v.(type) {
	case string:
		return redact(x)
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = walkRedact(item, redact)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = walkRedact(val, redact)
		}
		return out
	default:
		return v
	}
}
