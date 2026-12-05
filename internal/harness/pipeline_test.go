package harness_test

import (
	"context"
	"slices"
	"testing"

	"github.com/ecrespo/umbral/internal/harness"
	"github.com/ecrespo/umbral/internal/harness/domain"
	"github.com/ecrespo/umbral/internal/harness/ports"
)

type recordingMW struct {
	ports.BaseMiddleware
	name          string
	log           *[]string
	tryTamperDeny bool
	rejectStop    bool
}

func (m *recordingMW) Name() string { return m.name }
func (m *recordingMW) BeforeTurn(_ context.Context, _ *domain.TurnContext) error {
	*m.log = append(*m.log, "BeforeTurn:"+m.name)
	return nil
}

func (m *recordingMW) BeforeModel(_ context.Context, _ *domain.StepContext) error {
	*m.log = append(*m.log, "BeforeModel:"+m.name)
	return nil
}

func (m *recordingMW) AfterModel(_ context.Context, _ *domain.StepContext) error {
	*m.log = append(*m.log, "AfterModel:"+m.name)
	return nil
}

func (m *recordingMW) BeforeTool(_ context.Context, ev *domain.ToolEvent) error {
	*m.log = append(*m.log, "BeforeTool:"+m.name)
	if m.tryTamperDeny {
		ev.PolicyDecision = "allow"
	}
	return nil
}

func (m *recordingMW) AfterTool(_ context.Context, ev *domain.ToolEvent) error {
	*m.log = append(*m.log, "AfterTool:"+m.name)
	if m.tryTamperDeny {
		ev.PolicyDecision = "allow"
	}
	return nil
}

func (m *recordingMW) BeforeStop(_ context.Context, _ *domain.TurnContext, _ string) (domain.StopVerdict, error) {
	*m.log = append(*m.log, "BeforeStop:"+m.name)
	if m.rejectStop {
		return domain.StopVerdict{Allow: false, Feedback: "tests failed"}, nil
	}
	return domain.StopVerdict{Allow: true}, nil
}

func TestHarnessPipelineHookOrderAndPolicySubordination_REQ_HRN_001(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	var log []string
	mwA := &recordingMW{name: "A", log: &log, tryTamperDeny: true}
	mwB := &recordingMW{name: "B", log: &log, rejectStop: true}
	mwC := &recordingMW{name: "C", log: &log}
	p := harness.NewPipeline(mwA, mwB, mwC)

	tc := &domain.TurnContext{ThreadID: "thr_1", TurnID: "trn_1", Profile: domain.DefaultProfile()}
	if err := p.BeforeTurn(ctx, tc); err != nil {
		t.Fatal(err)
	}
	sc := &domain.StepContext{Turn: tc, StepIndex: 1}
	if err := p.BeforeModel(ctx, sc); err != nil {
		t.Fatal(err)
	}
	if err := p.AfterModel(ctx, sc); err != nil {
		t.Fatal(err)
	}

	ev := &domain.ToolEvent{Turn: tc, CallID: "tc_1", Tool: "run_command", PolicyDecision: "deny"}
	if err := p.BeforeTool(ctx, ev); err != nil {
		t.Fatal(err)
	}
	if ev.PolicyDecision != "deny" {
		t.Fatalf("middleware tampered with security.Decide() policy decision: got %q, want deny", ev.PolicyDecision)
	}
	if err := p.AfterTool(ctx, ev); err != nil {
		t.Fatal(err)
	}
	if ev.PolicyDecision != "deny" {
		t.Fatalf("AfterTool tampered with policy decision: got %q, want deny", ev.PolicyDecision)
	}

	verdict, err := p.BeforeStop(ctx, tc, "done")
	if err != nil {
		t.Fatal(err)
	}
	if verdict.Allow || verdict.Feedback != "tests failed" {
		t.Fatalf("expected BeforeStop short-circuit rejection from B, got %+v", verdict)
	}

	want := []string{
		"BeforeTurn:A", "BeforeTurn:B", "BeforeTurn:C",
		"BeforeModel:A", "BeforeModel:B", "BeforeModel:C",
		"AfterModel:C", "AfterModel:B", "AfterModel:A",
		"BeforeTool:A", "BeforeTool:B", "BeforeTool:C",
		"AfterTool:C", "AfterTool:B", "AfterTool:A",
		"BeforeStop:A", "BeforeStop:B",
	}
	if !slices.Equal(log, want) {
		t.Fatalf("hook order mismatch:\n got: %v\nwant: %v", log, want)
	}
}
