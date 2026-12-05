package traces_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/traces"
	"github.com/ecrespo/umbral/internal/traces/domain"
)

type fakeStore struct {
	detail domain.TraceDetail
	anns   []domain.Annotation
}

func (f *fakeStore) StartTurn(context.Context, domain.Turn) error  { return nil }
func (f *fakeStore) FinishTurn(context.Context, domain.Turn) error { return nil }
func (f *fakeStore) RecordSpan(context.Context, domain.Span) error { return nil }
func (f *fakeStore) ListTraces(context.Context, domain.ListFilter) ([]domain.Turn, error) {
	return []domain.Turn{f.detail.Turn}, nil
}

func (f *fakeStore) GetTrace(context.Context, string) (domain.TraceDetail, error) {
	return f.detail, nil
}

func (f *fakeStore) AddAnnotation(_ context.Context, ann domain.Annotation) (domain.Annotation, error) {
	ann.ID = "ann_01TEST"
	f.anns = append(f.anns, ann)
	return ann, nil
}

func TestServiceRedactsExportsAndBuildsAgentevalsTrajectory_REQ_TRC_002(t *testing.T) {
	t.Parallel()
	secret := "sk-ant-secret-99999"
	redact := func(s string) string { return strings.ReplaceAll(s, secret, "[REDACTED]") }

	fs := &fakeStore{
		detail: domain.TraceDetail{
			Turn: domain.Turn{
				ID:         "trn_01TEST",
				ThreadID:   "thr_01TEST",
				TraceID:    "trace-1",
				Status:     domain.TurnCompleted,
				StopReason: "end_turn",
				StartedAt:  1000,
			},
			Messages: []domain.MessageRecord{
				{ID: "msg_1", Role: "user", Content: "use token " + secret, CreatedAt: 1001},
				{ID: "msg_2", Role: "assistant", Content: "checking config", CreatedAt: 1002},
			},
			ToolCalls: []domain.ToolCallRecord{
				{
					ID:         "tc_1",
					MessageID:  "msg_2",
					Tool:       "read_file",
					ArgsJSON:   `{"path":".env","token":"` + secret + `"}`,
					Status:     "ok",
					ResultJSON: `{"text":"KEY=` + secret + `"}`,
					StartedAt:  1003,
				},
			},
			Spans: []domain.Span{
				{SpanID: "sp_1", TraceID: "trace-1", Kind: domain.SpanTool, Name: "read_file", Status: domain.SpanOK, AttrsJSON: `{"raw":"` + secret + `"}`, StartedAt: 1003},
			},
		},
	}

	svc, err := traces.NewService(traces.Config{Store: fs, Redact: redact})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	jsonBytes, err := svc.Export(t.Context(), "trace-1", domain.ExportAgentevalsJSON)
	if err != nil {
		t.Fatalf("Export JSON: %v", err)
	}
	if strings.Contains(string(jsonBytes), secret) {
		t.Fatalf("exported JSON leaked raw secret: %s", jsonBytes)
	}
	var doc domain.AgentevalsExport
	if err := json.Unmarshal(jsonBytes, &doc); err != nil {
		t.Fatalf("unmarshal export: %v", err)
	}
	if len(doc.Outputs) != 3 {
		t.Fatalf("expected 3 trajectory messages (user, assistant+tool_call, tool), got %d: %+v", len(doc.Outputs), doc.Outputs)
	}
	if doc.Outputs[1].Role != "assistant" || len(doc.Outputs[1].ToolCalls) != 1 || doc.Outputs[1].ToolCalls[0].Function.Name != "read_file" {
		t.Fatalf("unexpected assistant tool call message: %+v", doc.Outputs[1])
	}
	if doc.Outputs[2].Role != "tool" || doc.Outputs[2].ToolCallID != "tc_1" {
		t.Fatalf("unexpected tool result message: %+v", doc.Outputs[2])
	}

	jsonlBytes, err := svc.Export(t.Context(), "trace-1", domain.ExportJSONL)
	if err != nil {
		t.Fatalf("Export JSONL: %v", err)
	}
	if strings.Contains(string(jsonlBytes), secret) {
		t.Fatalf("exported JSONL leaked raw secret")
	}
	lines := strings.Split(strings.TrimSpace(string(jsonlBytes)), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 JSONL lines, got %d", len(lines))
	}
}
