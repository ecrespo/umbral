package agents

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
	llm "github.com/ecrespo/umbral/internal/llmgw/domain"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

const ulid1 = "01J9Z3K8T2QH6W4V5X7Y8Z9A0B"

// TestSendStreamsDeltas_REQ_AGT_001: thread.send runs the loop and the answer arrives as
// thread.delta notifications, then thread.turn_finished with the usage.
func TestSendStreamsDeltas_REQ_AGT_001(t *testing.T) {
	r := newRig(t, answer("hello there"))
	th := r.thread(t, domain.CreateParams{})
	res, end := r.send(t, th.ID, "hi", "")

	var text strings.Builder
	for _, ev := range r.bus.events() {
		if d, ok := ev.(ports.ThreadDelta); ok {
			if d.ThreadID != th.ID || d.TurnID != res.TurnID {
				t.Fatalf("delta %+v", d)
			}
			text.WriteString(d.Text)
		}
	}
	if text.String() != "hello there" {
		t.Fatalf("deltas said %q", text.String())
	}
	if end.StopReason != domain.StopEndTurn || end.Usage.InTokens != 100 || end.Usage.OutTokens != 20 || end.Usage.CostMicroUSD != 7 {
		t.Fatalf("turn finished %+v", end)
	}
	got, _ := r.rt.Get(t.Context(), th.ID)
	if got.State != domain.StateIdle || got.TokensUsed != 120 || got.CostMicroUSD != 7 {
		t.Fatalf("the thread after the turn: %+v", got)
	}
	msgs, _ := r.rt.Messages(t.Context(), th.ID)
	if len(msgs) != 2 || msgs[0].Content != "hi" || msgs[1].Content != "hello there" {
		t.Fatalf("history %+v", msgs)
	}
}

// TestPersistBeforeNotify_REQ_AGT_011: every delta, tool call status and turn end is in the
// store at the moment it is published (the checking bus fails the test otherwise).
func TestPersistBeforeNotify_REQ_AGT_011(t *testing.T) {
	r := newRig(t, callTool("read_file", `{"path":"a.go"}`), answer("done reading"))
	th := r.thread(t, domain.CreateParams{})
	_, end := r.send(t, th.ID, "read a.go", "")
	if end.StopReason != domain.StopEndTurn {
		t.Fatalf("stop %s", end.StopReason)
	}
	var statuses []domain.ToolStatus
	for _, ev := range r.bus.events() {
		if c, ok := ev.(ports.ThreadToolCall); ok {
			statuses = append(statuses, c.Call.Status)
		}
	}
	if len(statuses) != 2 || statuses[0] != domain.ToolPending || statuses[1] != domain.ToolOK {
		t.Fatalf("tool call statuses published %v", statuses)
	}
	if r.tools.tools["read_file"].ran.Load() != 1 {
		t.Fatal("the allowed tool did not run")
	}
	// The second model call reads the tool's result.
	reqs := r.models.requests()
	last := reqs[len(reqs)-1].Request.Messages
	if tm := last[len(last)-1]; tm.Role != llm.RoleTool || tm.Text != "file contents" {
		t.Fatalf("the model did not read the result: %+v", tm)
	}
}

// TestAWriteThatFailsStopsTheTurn_REQ_AGT_011: a write that fails stops the turn with
// storage_error, and nothing it would have recorded is published or run (Analyze C-01).
func TestAWriteThatFailsStopsTheTurn_REQ_AGT_011(t *testing.T) {
	r := newRig(t, callTool("read_file", `{"path":"a.go"}`), answer("never"))
	th := r.thread(t, domain.CreateParams{})
	r.store.mu.Lock()
	r.store.failAfter = 1 // the user's message is written; the tool call is not
	r.store.mu.Unlock()
	_, end := r.send(t, th.ID, "read", "")
	if end.StopReason != domain.StopStorageError {
		t.Fatalf("stop %s, want storage_error", end.StopReason)
	}
	if r.tools.tools["read_file"].ran.Load() != 0 {
		t.Fatal("a tool ran although its call could not be recorded")
	}
	for _, ev := range r.bus.events() {
		if _, ok := ev.(ports.ThreadToolCall); ok {
			t.Fatal("a tool call that was never persisted was published")
		}
	}
}

// TestStopsAtMaxSteps_REQ_AGT_008: a model that keeps calling tools is stopped at max_steps,
// and a thread past its token budget is stopped with budget.
func TestStopsAtMaxSteps_REQ_AGT_008(t *testing.T) {
	loop := make([][]llm.Event, 10)
	for i := range loop {
		loop[i] = callTool("read_file", `{"path":"a"}`)
	}
	r := newRig(t, loop...)
	th := r.thread(t, domain.CreateParams{MaxSteps: 3})
	_, end := r.send(t, th.ID, "loop", "")
	if end.StopReason != domain.StopMaxSteps || len(r.models.requests()) != 3 {
		t.Fatalf("stop %s after %d calls, want max_steps after 3", end.StopReason, len(r.models.requests()))
	}

	r2 := newRig(t, loop...)
	th2 := r2.thread(t, domain.CreateParams{BudgetTokens: 100})
	_, end = r2.send(t, th2.ID, "spend", "")
	if end.StopReason != domain.StopBudget || len(r2.models.requests()) != 2 {
		t.Fatalf("stop %s after %d calls, want budget after 2 (60 tokens each)", end.StopReason, len(r2.models.requests()))
	}
	if _, err := r2.rt.Send(t.Context(), ports.SendParams{ThreadID: th2.ID, Text: "more"}); !errors.Is(err, domain.ErrBudgetExceeded) {
		t.Fatalf("a send on a spent thread: %v", err)
	}
}

// TestMaxStepsFinalStepRequestsWrapUpSummaryWithoutTools_REQ_AGT_008 verifies that when a
// multi-step turn reaches its final step (MaxSteps), the runtime withholds tools and injects
// a wrap-up instruction so the model delivers a final summary message within MaxSteps calls.
func TestMaxStepsFinalStepRequestsWrapUpSummaryWithoutTools_REQ_AGT_008(t *testing.T) {
	r := newRig(t,
		callTool("read_file", `{"path":"a"}`),
		callTool("read_file", `{"path":"b"}`),
		answer("Completed steps 1-2; all links verified."),
	)
	th := r.thread(t, domain.CreateParams{MaxSteps: 3})
	_, end := r.send(t, th.ID, "organize books", "")
	if end.StopReason != domain.StopMaxSteps {
		t.Fatalf("stop_reason = %s, want max_steps", end.StopReason)
	}
	reqs := r.models.requests()
	if len(reqs) != 3 {
		t.Fatalf("model calls = %d, want 3 (must not exceed MaxSteps)", len(reqs))
	}
	lastReq := reqs[2].Request
	if len(lastReq.Tools) != 0 {
		t.Fatalf("final wrap-up step offered %d tools, want 0", len(lastReq.Tools))
	}
	if !strings.Contains(lastReq.System, "[Turn Step Limit]") {
		t.Fatalf("final wrap-up step missing step-limit system nudge: %q", lastReq.System)
	}
	msgs, err := r.rt.Messages(t.Context(), th.ID)
	if err != nil {
		t.Fatalf("Messages: %v", err)
	}
	foundSummary := false
	for _, m := range msgs {
		if m.Role == domain.RoleAssistant && strings.Contains(m.Content, "Completed steps 1-2") {
			foundSummary = true
		}
	}
	if !foundSummary {
		t.Fatalf("expected persisted assistant wrap-up summary, got %+v", msgs)
	}
}

// TestAskModeReadOnlyTools_REQ_AGT_009: in `ask` mode the model is offered ReadOnly tools
// only, and a call to another one is refused by the policy without running.
func TestAskModeReadOnlyTools_REQ_AGT_009(t *testing.T) {
	r := newRig(t, callTool("write_file", `{"path":"x","content":"x"}`), answer("ok"))
	th := r.thread(t, domain.CreateParams{Mode: secdomain.ModeAsk})
	r.send(t, th.ID, "write", "")
	offered := r.models.requests()[0].Request.Tools
	if len(offered) != 2 || offered[0].Name != "list_dir" || offered[1].Name != "read_file" {
		t.Fatalf("ask mode offered %+v, want the two ReadOnly tools", offered)
	}
	if r.tools.tools["write_file"].ran.Load() != 0 {
		t.Fatal("a tool ask mode does not expose ran")
	}
	calls, _ := r.store.ToolCalls(t.Context(), th.ID)
	if len(calls) != 1 || calls[0].Status != domain.ToolDeniedByPolicy {
		t.Fatalf("calls %+v", calls)
	}
}

// TestInvalidToolInputIsRecorded_REQ_AGT_002: input the tool refuses is invalid_args, and the
// model reads why.
func TestInvalidToolInputIsRecorded_REQ_AGT_002(t *testing.T) {
	r := newRig(t, callTool("read_file", `{}`), answer("ok"))
	th := r.thread(t, domain.CreateParams{})
	r.send(t, th.ID, "read", "")
	calls, _ := r.store.ToolCalls(t.Context(), th.ID)
	if len(calls) != 1 || calls[0].Status != domain.ToolInvalidArgs {
		t.Fatalf("calls %+v", calls)
	}
}

// TestModelSwitchNextTurn_REQ_AGT_010: a model change applies from the next turn and the
// history is kept whole.
func TestModelSwitchNextTurn_REQ_AGT_010(t *testing.T) {
	r := newRig(t, answer("first"), answer("second"))
	th := r.thread(t, domain.CreateParams{Model: "ollama/a"})
	r.send(t, th.ID, "one", "")
	model := "ollama/b"
	if _, err := r.rt.Update(t.Context(), th.ID, domain.UpdateParams{Model: &model}); err != nil {
		t.Fatal(err)
	}
	r.send(t, th.ID, "two", "")
	reqs := r.models.requests()
	if reqs[0].Model != "ollama/a" || reqs[1].Model != "ollama/b" {
		t.Fatalf("models used %q then %q", reqs[0].Model, reqs[1].Model)
	}
	history := reqs[1].Request.Messages
	if len(history) != 3 || history[0].Text != "one" || history[1].Text != "first" || history[2].Text != "two" {
		t.Fatalf("the second turn's history: %+v", history)
	}
}

// TestSendIdempotentByClientMsgID_REQ_AGT_015: two identical sends make one turn and run its
// tools once, while the first is running and after it.
func TestSendIdempotentByClientMsgID_REQ_AGT_015(t *testing.T) {
	r := newRig(t, callTool("read_file", `{"path":"a"}`), answer("done"))
	th := r.thread(t, domain.CreateParams{})
	// The model holds its answer until every repeat has returned: they all arrive while the
	// first turn runs.
	r.models.hold = make(chan struct{})

	var wg sync.WaitGroup
	results := make([]ports.SendResult, 4)
	errs := make([]error, 4)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = r.rt.Send(t.Context(), ports.SendParams{ThreadID: th.ID, Text: "go", ClientMsgID: ulid1})
		}()
	}
	wg.Wait()
	if got, _ := r.rt.Get(t.Context(), th.ID); got.State != domain.StateRunning {
		t.Fatalf("the repeats must arrive while the turn runs; state %s", got.State)
	}
	close(r.models.hold)
	<-r.bus.ended
	for i := range results {
		if errs[i] != nil || results[i] != results[0] {
			t.Fatalf("send %d: %+v %v, want %+v", i, results[i], errs[i], results[0])
		}
	}
	// The repeat returns the original without reading its attachments again (this rig has no
	// context gatherer, so reading one would fail).
	again, err := r.rt.Send(t.Context(), ports.SendParams{
		ThreadID: th.ID, Text: "go", ClientMsgID: ulid1,
		Attachments: []ports.AttachmentRef{{Kind: "file", Ref: "gone.txt"}},
	})
	if err != nil || again != results[0] {
		t.Fatalf("after the turn: %+v %v", again, err)
	}
	if n := r.tools.tools["read_file"].ran.Load(); n != 1 {
		t.Fatalf("the tool ran %d times", n)
	}
	if n := len(r.models.requests()); n != 2 {
		t.Fatalf("%d model calls, want the one turn's 2", n)
	}
}

// TestASecondSendWhileRunningConflicts_REQ_AGT_001: a different message while a turn runs is
// CONFLICT (API §5.20).
func TestASecondSendWhileRunningConflicts_REQ_AGT_001(t *testing.T) {
	r := newRig(t, answer("x"))
	th := r.thread(t, domain.CreateParams{})
	r.store.mu.Lock()
	running := r.store.threads[th.ID]
	running.State = domain.StateRunning
	r.store.threads[th.ID] = running
	r.store.mu.Unlock()
	if _, err := r.rt.Send(t.Context(), ports.SendParams{ThreadID: th.ID, Text: "x"}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("err %v", err)
	}
}

// TestCompactedEventPersistedThenPublished_REQ_CTX_004: over the window the history is
// compacted before the call, the summary is a system_note, and context.compacted follows it.
func TestCompactedEventPersistedThenPublished_REQ_CTX_004(t *testing.T) {
	r := newRig(t, answer("a summary of the past"), answer("fixed"))
	r.models.window = 2000
	th := r.thread(t, domain.CreateParams{})
	// A long history of earlier turns.
	for i := range 20 {
		turn := newID("trn")
		r.store.messages = append(r.store.messages,
			domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: turn, Role: domain.RoleUser, Content: strings.Repeat("q", 400)},
			domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: turn, Role: domain.RoleAssistant, Content: strings.Repeat("a", 400)},
		)
		_ = i
	}
	_, end := r.send(t, th.ID, "fix it", "")
	if end.StopReason != domain.StopEndTurn {
		t.Fatalf("stop %s", end.StopReason)
	}
	reqs := r.models.requests()
	if len(reqs) != 2 || reqs[0].Class != "fast" {
		t.Fatalf("the summary is made by the fast class first: %+v", reqs)
	}
	main := reqs[1].Request
	last := main.Messages[len(main.Messages)-1]
	if !strings.Contains(main.System, "a summary of the past") || last.Text != "fix it" || main.Messages[0].Role != llm.RoleUser {
		t.Fatalf("the call carries the summary and ends with the request: %q / %+v", main.System, last)
	}
	if len(main.Messages) >= 41 {
		t.Fatalf("nothing was dropped: %d messages", len(main.Messages))
	}
	var compacted *ports.ContextCompacted
	for _, ev := range r.bus.events() {
		if c, ok := ev.(ports.ContextCompacted); ok {
			compacted = &c
		}
	}
	if compacted == nil || compacted.ThreadID != th.ID || compacted.BeforeTokens <= compacted.AfterTokens {
		t.Fatalf("context.compacted %+v", compacted)
	}
}

// TestAnUnreachableModelEndsTheTurn_REQ_LLM_003: no candidate left is provider_error, and the
// thread takes the next message.
func TestAnUnreachableModelEndsTheTurn_REQ_LLM_003(t *testing.T) {
	r := newRig(t)
	th := r.thread(t, domain.CreateParams{})
	_, end := r.send(t, th.ID, "hi", "")
	if end.StopReason != domain.StopProviderError {
		t.Fatalf("stop %s", end.StopReason)
	}
	if got, _ := r.rt.Get(t.Context(), th.ID); got.State != domain.StateIdle {
		t.Fatalf("state %s", got.State)
	}
}

// TestCreateValidates_REQ_AGT_001: thread.create fills its defaults and refuses bad input.
func TestCreateValidates_REQ_AGT_001(t *testing.T) {
	r := newRig(t)
	th := r.thread(t, domain.CreateParams{})
	if th.Mode != secdomain.ModeNormal || th.ModelClass != "code" || th.MaxSteps != 50 || th.BudgetTokens != 400000 || !strings.HasPrefix(th.ID, "thr_") {
		t.Fatalf("defaults %+v", th)
	}
	for _, bad := range []domain.CreateParams{
		{Cwd: "relative"}, {Cwd: "/x", Mode: "yolo"}, {Cwd: "/x", ModelClass: "huge"}, {Cwd: "/x", MaxSteps: 201},
	} {
		if _, err := r.rt.Create(t.Context(), bad); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("%+v: %v", bad, err)
		}
	}
	for _, text := range []string{"", strings.Repeat("x", domain.MaxMessageChars+1)} {
		if _, err := r.rt.Send(t.Context(), ports.SendParams{ThreadID: th.ID, Text: text}); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("text of %d: %v", len(text), err)
		}
	}
	if _, err := r.rt.Send(t.Context(), ports.SendParams{ThreadID: th.ID, Text: "x", ClientMsgID: "not-a-ulid"}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("client_msg_id: %v", err)
	}
}

// TestEveryWriteThatFailsStopsTheTurn_REQ_AGT_011: whichever write fails — a delta, a tool
// call's first record — the turn stops with storage_error and publishes nothing unrecorded.
func TestEveryWriteThatFailsStopsTheTurn_REQ_AGT_011(t *testing.T) {
	for _, c := range []struct {
		name      string
		script    []llm.Event
		failAfter int
		ran       bool
	}{
		// user message, first delta's insert; the second delta's append fails.
		{"a delta", answer("hello there"), 2, false},
		// user message, the empty assistant message; the pending tool call fails.
		{"a pending tool call", callTool("read_file", `{"path":"a"}`), 2, false},
		// ... and its outcome after it ran.
		{"a tool call's outcome", callTool("read_file", `{"path":"a"}`), 3, true},
		// user message, assistant message, pending call; the approval it asks for fails.
		{"an approval", callTool("run", `{"path":"make"}`), 3, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, c.script, answer("never"))
			th := r.thread(t, domain.CreateParams{})
			r.store.mu.Lock()
			r.store.failAfter = c.failAfter
			r.store.mu.Unlock()
			_, end := r.send(t, th.ID, "go", "")
			if end.StopReason != domain.StopStorageError {
				t.Fatalf("stop %s, want storage_error", end.StopReason)
			}
			ran := r.tools.tools["read_file"].ran.Load()+r.tools.tools["run"].ran.Load() == 1
			if ran != c.ran {
				t.Fatalf("the tool ran: %v, want %v", ran, c.ran)
			}
		})
	}
}

// TestTheNextTurnReadsEarlierToolResults_REQ_AGT_011: a later turn rebuilds the history from
// the store, tool calls and results included, in order.
func TestTheNextTurnReadsEarlierToolResults_REQ_AGT_011(t *testing.T) {
	r := newRig(t, callTool("read_file", `{"path":"a"}`), answer("read it"), answer("again"))
	th := r.thread(t, domain.CreateParams{})
	r.send(t, th.ID, "read", "")
	r.send(t, th.ID, "and now?", "")
	reqs := r.models.requests()
	h := reqs[len(reqs)-1].Request.Messages
	if len(h) != 5 || len(h[1].ToolCalls) != 1 || h[2].Role != llm.RoleTool || h[2].Text != "file contents" ||
		h[2].ToolCallID != h[1].ToolCalls[0].ID || h[3].Text != "read it" || h[4].Text != "and now?" {
		t.Fatalf("the second turn's history: %+v", h)
	}
}

// TestAFailedSummaryRecordPublishesNothing_REQ_CTX_004: when the summary cannot be written, the
// turn stops with storage_error and context.compacted is not published.
func TestAFailedSummaryRecordPublishesNothing_REQ_CTX_004(t *testing.T) {
	r := newRig(t, answer("a summary"), answer("never"))
	r.models.window = 2000
	th := r.thread(t, domain.CreateParams{})
	for range 20 {
		r.store.messages = append(r.store.messages,
			domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: "trn_old", Role: domain.RoleUser, Content: strings.Repeat("q", 400)},
			domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: "trn_old", Role: domain.RoleAssistant, Content: strings.Repeat("a", 400)},
		)
	}
	r.store.mu.Lock()
	r.store.failAfter = 1
	r.store.mu.Unlock()
	_, end := r.send(t, th.ID, "fix it", "")
	if end.StopReason != domain.StopStorageError {
		t.Fatalf("stop %s", end.StopReason)
	}
	for _, ev := range r.bus.events() {
		if _, ok := ev.(ports.ContextCompacted); ok {
			t.Fatal("context.compacted published for a summary that was never recorded")
		}
	}
}

// TestASendWithNoModelIsProviderUnavailable_REQ_LLM_003: a thread none of whose candidates can
// serve it is PROVIDER_UNAVAILABLE at send, and nothing is persisted (API §5.20).
func TestASendWithNoModelIsProviderUnavailable_REQ_LLM_003(t *testing.T) {
	r := newRig(t, answer("x"))
	th := r.thread(t, domain.CreateParams{})
	r.models.unavailable = true
	if _, err := r.rt.Send(t.Context(), ports.SendParams{ThreadID: th.ID, Text: "hi"}); !errors.Is(err, domain.ErrProviderUnavailable) {
		t.Fatalf("err %v", err)
	}
	if msgs, _ := r.rt.Messages(t.Context(), th.ID); len(msgs) != 0 {
		t.Fatalf("a refused send persisted %+v", msgs)
	}
}

// TestTheTurnRunsWithTheModeItStartedIn_REQ_AGT_009: a mode change that lands between the
// send's read and the turn's start is the mode the turn runs with, not the stale one.
func TestTheTurnRunsWithTheModeItStartedIn_REQ_AGT_009(t *testing.T) {
	r := newRig(t, answer("ok"))
	th := r.thread(t, domain.CreateParams{})
	ask := secdomain.ModeAsk
	r.store.beforeBegin = func() {
		if _, err := r.store.UpdateThread(t.Context(), th.ID, domain.UpdateParams{Mode: &ask}, 5); err != nil {
			t.Error(err)
		}
	}
	r.send(t, th.ID, "hi", "")
	offered := r.models.requests()[0].Request.Tools
	if len(offered) != 2 || offered[0].Name != "list_dir" || offered[1].Name != "read_file" {
		t.Fatalf("the turn ran in the stale mode: offered %+v", offered)
	}
}

// TestAClosedRuntimeStartsNoTurn_REQ_AGT_001: a send racing Close starts nothing.
func TestAClosedRuntimeStartsNoTurn_REQ_AGT_001(t *testing.T) {
	r := newRig(t, answer("x"))
	th := r.thread(t, domain.CreateParams{})
	r.rt.Close()
	if _, err := r.rt.Send(t.Context(), ports.SendParams{ThreadID: th.ID, Text: "hi"}); err == nil {
		t.Fatal("a closed runtime accepted a turn")
	}
	if msgs, _ := r.rt.Messages(t.Context(), th.ID); len(msgs) != 0 {
		t.Fatal("a closed runtime persisted a message it will never answer")
	}
}

// TestAStdinAttachmentNeedsNoGatherer_REQ_CLI_001: what `umb ai` piped arrives inline, so it
// is read without the context gatherer — this rig has none — rendered into the message the
// model reads and persisted with it, and recorded as a `stdin` attachment with its sizes.
func TestAStdinAttachmentNeedsNoGatherer_REQ_CLI_001(t *testing.T) {
	r := newRig(t, answer("it panicked"))
	th := r.thread(t, domain.CreateParams{Mode: "ask", Ephemeral: true})
	if _, err := r.rt.Send(t.Context(), ports.SendParams{
		ThreadID: th.ID, Text: "why?",
		Attachments: []ports.AttachmentRef{{Kind: "stdin", Data: []byte("panic: boom\n"), Truncated: true}},
	}); err != nil {
		t.Fatal(err)
	}
	<-r.bus.ended
	msgs, _ := r.rt.Messages(t.Context(), th.ID)
	if len(msgs) != 2 {
		t.Fatalf("messages %+v", msgs)
	}
	user := msgs[0]
	if !strings.Contains(user.Content, "why?") || !strings.Contains(user.Content, "panic: boom") ||
		!strings.Contains(user.Content, `kind="stdin"`) || !strings.Contains(user.Content, "stopped reading stdin") {
		t.Fatalf("the persisted message:\n%s", user.Content)
	}
	if len(user.Attachments) != 1 || user.Attachments[0] != (domain.Attachment{Kind: "stdin", Ref: "stdin", Bytes: 12}) {
		t.Fatalf("recorded attachments %+v", user.Attachments)
	}
	reqs := r.models.requests()
	if last := reqs[0].Request.Messages; last[len(last)-1].Role != llm.RoleUser || !strings.Contains(last[len(last)-1].Text, "panic: boom") {
		t.Fatalf("the model never read stdin: %+v", last)
	}
}

// TestACostCapStopsTheTurn_REQ_AGT_008: `router.max_cost_usd_per_thread` (models.toml, in
// micro-USD) is a budget like the token one. Before each model call the thread's spend plus
// this turn's is checked, and a turn that has reached the cap stops with `budget` instead of
// calling the model again (delta `2026-10-cost-cap`).
func TestACostCapStopsTheTurn_REQ_AGT_008(t *testing.T) {
	// Two calls of 6 land exactly on a cap of 12: reached, so the third call is not made.
	r := newRig(t, costly("read_file", `{"path":"a"}`, 6), costly("read_file", `{"path":"b"}`, 6), answer("never"))
	r.maxCost.Store(12)
	th := r.thread(t, domain.CreateParams{})
	_, end := r.send(t, th.ID, "go", "")
	if end.StopReason != domain.StopBudget {
		t.Fatalf("stop %s, want budget", end.StopReason)
	}
	if n := len(r.models.requests()); n != 2 {
		t.Fatalf("%d model calls; the third would have spent past the cap", n)
	}
	if got, _ := r.rt.Get(t.Context(), th.ID); got.CostMicroUSD != 12 {
		t.Fatalf("the thread's cost is %d, want the 12 it spent", got.CostMicroUSD)
	}
}

// TestASpentCostCapRefusesTheSend_REQ_AGT_008: a thread that has already spent its cap answers
// thread.send with BUDGET_EXCEEDED and persists nothing. The cap is read live, so lowering it
// (config.reload) applies to the next send; without one (0, the default) nothing is refused.
func TestASpentCostCapRefusesTheSend_REQ_AGT_008(t *testing.T) {
	r := newRig(t, answer("first"), answer("second"))
	th := r.thread(t, domain.CreateParams{})
	if _, end := r.send(t, th.ID, "one", ""); end.StopReason != domain.StopEndTurn {
		t.Fatalf("stop %s", end.StopReason)
	}
	// The answer cost 7; a cap of 7 is spent.
	r.maxCost.Store(7)
	before := len(r.store.messages)
	if _, err := r.rt.Send(t.Context(), ports.SendParams{ThreadID: th.ID, Text: "two"}); !errors.Is(err, domain.ErrBudgetExceeded) {
		t.Fatalf("send on a spent cap = %v, want ErrBudgetExceeded", err)
	}
	if len(r.store.messages) != before {
		t.Fatal("a refused send persisted its message")
	}
	r.maxCost.Store(0)
	if _, end := r.send(t, th.ID, "two", ""); end.StopReason != domain.StopEndTurn {
		t.Fatalf("with no cap: stop %s", end.StopReason)
	}
}

// TestTheCostCapCountsEarlierTurns_REQ_AGT_008: the cap is on the thread, not the turn. A thread
// that earlier turns left 5 micro-USD into a cap of 10 stops after one call costing 6.
func TestTheCostCapCountsEarlierTurns_REQ_AGT_008(t *testing.T) {
	r := newRig(t, costly("read_file", `{"path":"a"}`, 6), answer("never"))
	r.maxCost.Store(10)
	th := r.thread(t, domain.CreateParams{})
	r.store.mu.Lock()
	spent := r.store.threads[th.ID]
	spent.CostMicroUSD = 5
	r.store.threads[th.ID] = spent
	r.store.mu.Unlock()
	_, end := r.send(t, th.ID, "go", "")
	if end.StopReason != domain.StopBudget || len(r.models.requests()) != 1 {
		t.Fatalf("stop %s after %d calls; want budget after 1 (5 earlier + 6 ≥ 10)", end.StopReason, len(r.models.requests()))
	}
}

// TestACompactionThatReachesTheCapStopsTheTurn_REQ_AGT_008: compaction's summary is a priced
// call too. When it alone reaches the cap, the turn stops with `budget` before the main call.
func TestACompactionThatReachesTheCapStopsTheTurn_REQ_AGT_008(t *testing.T) {
	r := newRig(t, answer("a summary of the past"), answer("never"))
	r.models.window = 2000
	r.maxCost.Store(7) // answer() costs 7: the summary alone spends the cap
	th := r.thread(t, domain.CreateParams{})
	for range 20 {
		turn := newID("trn")
		r.store.messages = append(r.store.messages,
			domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: turn, Role: domain.RoleUser, Content: strings.Repeat("q", 400)},
			domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: turn, Role: domain.RoleAssistant, Content: strings.Repeat("a", 400)},
		)
	}
	_, end := r.send(t, th.ID, "fix it", "")
	reqs := r.models.requests()
	if end.StopReason != domain.StopBudget || len(reqs) != 1 || reqs[0].Class != "fast" {
		t.Fatalf("stop %s after %d calls; want budget after the summary alone", end.StopReason, len(reqs))
	}
}

// TestUpdateThreadBudgetExtendsSpentThread_REQ_AGT_008 verifies that thread.update can raise
// budget_tokens on a thread that hit ErrBudgetExceeded and rejects non-positive budgets.
func TestUpdateThreadBudgetExtendsSpentThread_REQ_AGT_008(t *testing.T) {
	r := newRig(t, answer("continued after extending budget"))
	th := r.thread(t, domain.CreateParams{BudgetTokens: 100})
	r.store.mu.Lock()
	spent := r.store.threads[th.ID]
	spent.TokensUsed = 120
	r.store.threads[th.ID] = spent
	r.store.mu.Unlock()

	if _, err := r.rt.Send(t.Context(), ports.SendParams{ThreadID: th.ID, Text: "blocked"}); !errors.Is(err, domain.ErrBudgetExceeded) {
		t.Fatalf("send on spent token budget = %v, want ErrBudgetExceeded", err)
	}
	zero := int64(0)
	if _, err := r.rt.Update(t.Context(), th.ID, domain.UpdateParams{BudgetTokens: &zero}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("Update(budget_tokens=0) = %v, want ErrValidation", err)
	}
	extended := int64(500)
	updated, err := r.rt.Update(t.Context(), th.ID, domain.UpdateParams{BudgetTokens: &extended})
	if err != nil {
		t.Fatalf("Update(budget_tokens=500): %v", err)
	}
	if updated.BudgetTokens != 500 {
		t.Fatalf("updated.BudgetTokens = %d, want 500", updated.BudgetTokens)
	}
	if _, end := r.send(t, th.ID, "continue", ""); end.StopReason != domain.StopEndTurn {
		t.Fatalf("send after extending budget: stop = %s, want end_turn", end.StopReason)
	}
}
