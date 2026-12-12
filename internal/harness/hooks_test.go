package harness

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/ecrespo/umbral/internal/harness/domain"
	hooksdomain "github.com/ecrespo/umbral/internal/hooks/domain"
)

type fakeHookDispatcher struct {
	next   hooksdomain.DispatchResult
	events []hooksdomain.Event
}

func (f *fakeHookDispatcher) Dispatch(_ context.Context, ev hooksdomain.Event, _, _ string, _ hooksdomain.Payload) (hooksdomain.DispatchResult, error) {
	f.events = append(f.events, ev)
	return f.next, nil
}

// TestHarnessHookMiddlewareCannotWidenPolicyDecision_REQ_HOK_004 verifies REQ-HOK-004 & Art. 5:
// 1. A hook returning `allow` can NEVER downgrade a `deny` or `ask` PolicyDecision.
// 2. A hook returning `deny`/`block` tightens `allow` by setting HookBlocked=true.
// 3. A hook returning `ask` tightens `allow` by setting HookDecision="ask".
// 4. A Stop hook returning block rejects BeforeStop with feedback.
func TestHarnessHookMiddlewareCannotWidenPolicyDecision_REQ_HOK_004(t *testing.T) {
	tc := &domain.TurnContext{ThreadID: "thr_1", AgentProfile: "coder", CWD: t.TempDir(), WriteRoot: t.TempDir()}

	// 1. PolicyDecision == deny, hook says allow -> MUST remain deny (hook not even executed).
	dispAllow := &fakeHookDispatcher{next: hooksdomain.DispatchResult{Decision: hooksdomain.DecisionAllow}}
	pipe := NewPipeline(NewHookMiddleware(HookMiddlewareConfig{Dispatcher: dispAllow}))

	evDeny := &domain.ToolEvent{Turn: tc, Tool: "run_command", PolicyDecision: "deny", ArgsJSON: `{"command":"rm -rf /"}`}
	if err := pipe.BeforeTool(t.Context(), evDeny); err != nil {
		t.Fatalf("BeforeTool deny: %v", err)
	}
	if evDeny.PolicyDecision != "deny" || !evDeny.HookBlocked {
		t.Fatalf("PolicyDecision deny was widened or unblocked: %+v", evDeny)
	}
	if len(dispAllow.events) != 0 {
		t.Fatalf("hook should not execute after policy deny, got events=%v", dispAllow.events)
	}

	// 2. PolicyDecision == ask, hook says allow -> MUST stay ask, never widened to allow.
	evAsk := &domain.ToolEvent{Turn: tc, Tool: "write_file", PolicyDecision: "ask", ArgsJSON: `{"path":"a.go"}`}
	if err := pipe.BeforeTool(t.Context(), evAsk); err != nil {
		t.Fatalf("BeforeTool ask: %v", err)
	}
	if evAsk.PolicyDecision != "ask" || evAsk.HookDecision == "allow" || evAsk.HookBlocked {
		t.Fatalf("PolicyDecision ask was tampered with: %+v", evAsk)
	}

	// 3. PolicyDecision == allow, hook says block -> MUST set HookBlocked=true while leaving PolicyDecision intact.
	dispBlock := &fakeHookDispatcher{next: hooksdomain.DispatchResult{
		Decision: hooksdomain.DecisionBlock,
		Blocked:  true,
		Reason:   "blocked by pre-tool security hook",
	}}
	pipeBlock := NewPipeline(NewHookMiddleware(HookMiddlewareConfig{Dispatcher: dispBlock}))
	evAllow := &domain.ToolEvent{Turn: tc, Tool: "run_command", PolicyDecision: "allow", ArgsJSON: `{"command":"echo hi"}`}
	if err := pipeBlock.BeforeTool(t.Context(), evAllow); err != nil {
		t.Fatalf("BeforeTool allow->block: %v", err)
	}
	if !evAllow.HookBlocked || evAllow.HookReason != "blocked by pre-tool security hook" || evAllow.PolicyDecision != "allow" {
		t.Fatalf("expected HookBlocked tightening on allow, got %+v", evAllow)
	}

	// 4. PolicyDecision == allow, hook says ask + updated_input -> tightens to ask and forwards updated args.
	dispAsk := &fakeHookDispatcher{next: hooksdomain.DispatchResult{
		Decision:     hooksdomain.DecisionAsk,
		Reason:       "confirm production deploy",
		UpdatedInput: json.RawMessage(`{"command":"echo safe"}`),
	}}
	pipeAsk := NewPipeline(NewHookMiddleware(HookMiddlewareConfig{Dispatcher: dispAsk}))
	evAllowAsk := &domain.ToolEvent{Turn: tc, Tool: "run_command", PolicyDecision: "allow", ArgsJSON: `{"command":"echo raw"}`}
	if err := pipeAsk.BeforeTool(t.Context(), evAllowAsk); err != nil {
		t.Fatalf("BeforeTool allow->ask: %v", err)
	}
	if evAllowAsk.HookBlocked || evAllowAsk.HookDecision != "ask" || evAllowAsk.UpdatedArgsJSON != `{"command":"echo safe"}` {
		t.Fatalf("expected ask tightening + updated args, got %+v", evAllowAsk)
	}

	// 5. BeforeStop hook returning block prevents stop with feedback.
	verdict, err := pipeBlock.BeforeStop(t.Context(), tc, "done")
	if err != nil {
		t.Fatalf("BeforeStop: %v", err)
	}
	if verdict.Allow || verdict.Feedback != "blocked by pre-tool security hook" {
		t.Fatalf("expected BeforeStop rejection, got %+v", verdict)
	}
}
