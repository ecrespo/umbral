package tui

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

// The fake daemon's agent half: what the panel created, sent, answered and cancelled.

type sentMessage struct {
	threadID    string
	text        string
	attachments []ports.Attachment
}

type approvalAnswer struct{ id, decision, scope string }

func (f *fakeDaemon) CreateThread(_ context.Context, cwd, workspaceID string) (string, error) {
	f.mu.Lock()
	hold := f.holdCreate
	f.threads = append(f.threads, cwd)
	f.workspaces = append(f.workspaces, workspaceID)
	f.mu.Unlock()
	if hold != nil {
		<-hold
	}
	return "thr_fake", nil
}

func (f *fakeDaemon) Send(_ context.Context, threadID, text string, attachments []ports.Attachment) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, sentMessage{threadID: threadID, text: text, attachments: attachments})
	return "trn_fake", nil
}

func (f *fakeDaemon) Respond(_ context.Context, approvalID, decision, scope string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers = append(f.answers, approvalAnswer{approvalID, decision, scope})
	return f.respondErr
}

func (f *fakeDaemon) Cancel(_ context.Context, threadID string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancels = append(f.cancels, threadID)
	return !f.idle, nil
}

func (f *fakeDaemon) Focus(_ context.Context, threadID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.focuses = append(f.focuses, threadID)
	return nil
}

func (f *fakeDaemon) focusCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.focuses...)
}

func (f *fakeDaemon) Approvals(context.Context) ([]ports.Approval, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]ports.Approval(nil), f.pending...), nil
}

func (f *fakeDaemon) McpServers(context.Context) ([]ports.McpServer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listed++
	return append([]ports.McpServer(nil), f.servers...), nil
}

func (f *fakeDaemon) Skills(context.Context) ([]ports.Skill, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listed++
	return append([]ports.Skill(nil), f.skills...), nil
}

func (f *fakeDaemon) PluginKeys(context.Context) ([]ports.PluginKey, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]ports.PluginKey(nil), f.pluginKeys...), nil
}

func (f *fakeDaemon) Threads(context.Context) (ports.ThreadList, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listings++
	return ports.ThreadList{Seq: f.list.Seq, WorkspaceID: f.list.WorkspaceID, Threads: append([]ports.Thread(nil), f.list.Threads...)}, nil
}

func (f *fakeDaemon) listingCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.listings
}

func (f *fakeDaemon) setThreads(list ports.ThreadList) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.list = list
}

func (f *fakeDaemon) listCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.listed
}

func (f *fakeDaemon) setExtensions(servers []ports.McpServer, skills []ports.Skill) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.servers, f.skills = servers, skills
}

func (f *fakeDaemon) agentCalls() (threads []string, sent []sentMessage, answers []approvalAnswer, cancels []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.threads...), append([]sentMessage(nil), f.sent...),
		append([]approvalAnswer(nil), f.answers...), append([]string(nil), f.cancels...)
}

// typeText types each rune as its own keypress.
func (h *harness) typeText(s string) {
	h.t.Helper()
	for _, r := range s {
		if r == ' ' {
			h.step(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
			continue
		}
		h.step(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func ctrlSpace() tea.KeyPressMsg { return tea.KeyPressMsg{Code: tea.KeySpace, Mod: tea.ModCtrl} }

func altKey(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModAlt} }

func ctrlKey(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }

func (h *harness) event(ev ports.Event) { h.step(daemonEventMsg{event: ev}) }

// TestModeToggle_REQ_TUI_002: ctrl+space moves input from the shell to the agent and back.
// What is typed in agent mode never reaches the session, and Enter sends it to a thread the
// panel creates in the pane's directory; back in shell mode, keys go to the shell again.
func TestModeToggle_REQ_TUI_002(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()

	if h.m.AgentMode() {
		t.Fatal("the TUI starts in agent mode")
	}
	h.step(ctrlSpace())
	if !h.m.AgentMode() || !h.m.AgentPanelOpen() {
		t.Fatal("ctrl+space did not switch input to the agent")
	}
	h.typeText("explain this")
	if got := h.daemon.inputs(); len(got) != 0 {
		t.Fatalf("agent-mode keys reached the shell: %q", got)
	}
	if h.m.AgentInput() != "explain this" {
		t.Fatalf("panel input = %q", h.m.AgentInput())
	}
	h.step(keyPress(t, "enter"))
	threads, sent, _, _ := h.daemon.agentCalls()
	if len(threads) != 1 || threads[0] != "/work" || len(sent) != 1 || sent[0].text != "explain this" || sent[0].threadID != "thr_fake" {
		t.Fatalf("threads %v, sent %+v", threads, sent)
	}
	if h.m.AgentInput() != "" {
		t.Errorf("the input was not cleared after sending: %q", h.m.AgentInput())
	}

	// While the turn runs a second message is refused rather than sent into a CONFLICT.
	h.typeText("and now")
	h.step(keyPress(t, "enter"))
	if _, sent, _, _ := h.daemon.agentCalls(); len(sent) != 1 || !strings.Contains(h.m.Status(), "running") {
		t.Fatalf("a send during a turn: %d sends, status %q", len(sent), h.m.Status())
	}
	// Once it has ended, the next message goes to the same thread.
	h.event(ports.Event{Kind: ports.EventTurnFinished, ThreadID: "thr_fake", StopReason: "end_turn"})
	h.step(keyPress(t, "enter"))
	if threads, sent, _, _ := h.daemon.agentCalls(); len(threads) != 1 || len(sent) != 2 {
		t.Fatalf("a second message made %d threads and %d sends", len(threads), len(sent))
	}

	h.step(ctrlSpace())
	if h.m.AgentMode() {
		t.Fatal("ctrl+space did not switch back to the shell")
	}
	h.typeText("ls")
	if got := h.daemon.inputs(); len(got) != 2 || string(got[0]) != "l" || string(got[1]) != "s" {
		t.Fatalf("shell-mode keys = %q", got)
	}
}

// TestAttachBlock_REQ_TUI_003: "attach to agent" on the selected block opens the panel in
// agent mode with `@block:<id>` preloaded, and sending it carries the block as an attachment.
func TestAttachBlock_REQ_TUI_003(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()
	h.daemon.setBlocks(sessionID(1), "test", "build")
	h.step(keyPress(t, "ctrl+b"))
	h.step(keyPress(t, "ctrl+p")) // the second-newest

	h.step(altKey('a'))
	if !h.m.AgentPanelOpen() || !h.m.AgentMode() {
		t.Fatal("attach did not open the agent panel in agent mode")
	}
	if got := h.m.AgentInput(); got != "@block:blk_build " {
		t.Fatalf("panel input = %q, want the selected block preloaded", got)
	}
	h.typeText("fix it")
	h.step(keyPress(t, "enter"))
	_, sent, _, _ := h.daemon.agentCalls()
	if len(sent) != 1 || len(sent[0].attachments) != 1 ||
		sent[0].attachments[0] != (ports.Attachment{Kind: "block", Ref: "blk_build"}) {
		t.Fatalf("sent %+v", sent)
	}

	// With nothing selected there is nothing to attach, and the TUI says so.
	h2 := newHarness(t)
	h2.openSession()
	h2.step(keyPress(t, "ctrl+b"))
	h2.step(altKey('a'))
	if h2.m.AgentPanelOpen() || !strings.Contains(h2.m.Status(), "block") {
		t.Fatalf("attach with no block: panel %v, status %q", h2.m.AgentPanelOpen(), h2.m.Status())
	}

	// With the block list closed alt+a is the shell's: ESC a, which zsh binds.
	h3 := newHarness(t)
	h3.openSession()
	h3.step(altKey('a'))
	if got := h3.daemon.inputs(); h3.m.AgentPanelOpen() || len(got) != 1 || string(got[0]) != "\x1ba" {
		t.Fatalf("alt+a without the block list: panel %v, shell got %q", h3.m.AgentPanelOpen(), got)
	}
}

// TestAttachmentsAreParsedFromTheInput: `@block:`, `@file:` and `@directory:` (or `@dir:`)
// tokens become the structured attachments thread.send takes (REQ-CTX-002); the text is
// sent as typed.
func TestAttachmentsAreParsedFromTheInput(t *testing.T) {
	t.Parallel()
	got := parseAttachments("look at @file:main.go and @dir:internal/ with @block:blk_1, please, and @directory:cmd")
	want := []ports.Attachment{
		{Kind: "file", Ref: "main.go"}, {Kind: "dir", Ref: "internal/"}, {Kind: "block", Ref: "blk_1"}, {Kind: "dir", Ref: "cmd"},
	}
	if len(got) != len(want) {
		t.Fatalf("parseAttachments = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("parseAttachments = %+v, want %+v", got, want)
		}
	}
	if got := parseAttachments("mail me @ home, or @unknown:x"); len(got) != 0 {
		t.Fatalf("parseAttachments = %+v, want none", got)
	}
}

// TestTUIAgentPanel_REQ_TUI_001: the agent panel shows the turn as it streams — the answer,
// the tool calls — and its pending approvals, which ctrl+y, ctrl+r, ctrl+l and ctrl+x answer
// one at a time, oldest first, with the diff on demand (ctrl+e).
func TestTUIAgentPanel_REQ_TUI_001(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()
	h.step(ctrlSpace())
	h.typeText("write the file")
	h.step(keyPress(t, "enter"))

	h.event(ports.Event{Kind: ports.EventThreadDelta, ThreadID: "thr_fake", Text: "Writing it"})
	h.event(ports.Event{Kind: ports.EventThreadDelta, ThreadID: "thr_fake", Text: " now."})
	h.event(ports.Event{Kind: ports.EventThreadDelta, ThreadID: "thr_other", Text: "NOT MINE"})
	h.event(ports.Event{Kind: ports.EventToolCall, ThreadID: "thr_fake", ToolCallID: "tc_1", Tool: "write_file", Status: "pending"})
	for i, a := range []ports.Approval{
		{ID: "apr_1", ThreadID: "thr_fake", Tool: "write_file", Risk: "WriteFS", Summary: "out.txt", Diff: "+hello\n"},
		{ID: "apr_2", ThreadID: "thr_fake", Tool: "run_command", Risk: "Exec", Summary: "go test ./..."},
		{ID: "apr_3", ThreadID: "thr_fake", Tool: "run_command", Risk: "Exec", Summary: "make lint"},
		{ID: "apr_4", ThreadID: "thr_fake", Tool: "run_command", Risk: "Exec", Summary: "rm -rf build"},
		{ID: "apr_5", ThreadID: "thr_fake", Tool: "run_command", Risk: "Exec", Summary: "go vet ./..."},
	} {
		h.event(ports.Event{Kind: ports.EventApprovalRequested, ThreadID: "thr_fake", Approval: a})
		if n := len(h.m.PendingApprovals()); n != i+1 {
			t.Fatalf("%d approvals pending after %d requests", n, i+1)
		}
	}
	// The same approval again — approval.list and the notification can both carry it — is
	// not a second one.
	h.event(ports.Event{Kind: ports.EventApprovalRequested, ThreadID: "thr_fake", Approval: ports.Approval{ID: "apr_1", ThreadID: "thr_fake"}})
	if n := len(h.m.PendingApprovals()); n != 5 {
		t.Fatalf("a repeated approval made %d pending", n)
	}

	view := h.m.View().Content
	for _, want := range []string{"Writing it now.", "write_file", "out.txt", "ctrl+y", "ctrl+x", "ctrl+l", "ctrl+r"} {
		if !strings.Contains(view, want) {
			t.Errorf("the panel lacks %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "NOT MINE") {
		t.Error("another thread's delta reached the panel")
	}
	if strings.Contains(view, "+hello") {
		t.Error("the diff is shown before it was asked for")
	}
	h.step(ctrlKey('e'))
	if view := h.m.View().Content; !strings.Contains(view, "+hello") {
		t.Errorf("ctrl+e did not show the diff:\n%s", view)
	}

	h.step(ctrlKey('y'))
	h.step(ctrlKey('r'))
	h.step(ctrlKey('l'))
	h.step(ctrlKey('x'))
	_, _, answers, _ := h.daemon.agentCalls()
	want := []approvalAnswer{{"apr_1", "approve", "once"}, {"apr_2", "approve", "thread"}, {"apr_3", "approve", "always"}, {"apr_4", "deny", "once"}}
	if len(answers) != len(want) {
		t.Fatalf("answers %+v, want %+v", answers, want)
	}
	for i := range want {
		if answers[i] != want[i] {
			t.Fatalf("answers %+v, want %+v", answers, want)
		}
	}

	// ctrl+c in agent mode stops the turn, even while it waits on the user, and never
	// reaches the shell.
	h.step(keyPress(t, "ctrl+c"))
	if _, _, _, cancels := h.daemon.agentCalls(); len(cancels) != 1 || cancels[0] != "thr_fake" {
		t.Fatalf("cancels %v", cancels)
	}
	if got := h.daemon.inputs(); len(got) != 0 {
		t.Fatalf("ctrl+c reached the shell: %q", got)
	}

	// The cancel leaves the approval still waiting `expired` (API §5.25): the turn's end
	// takes it off the panel, and there is nothing left to answer.
	h.event(ports.Event{Kind: ports.EventTurnFinished, ThreadID: "thr_fake", StopReason: "cancelled"})
	if h.m.AgentRunning() || len(h.m.PendingApprovals()) != 0 {
		t.Fatalf("after the turn ended: running %v, %d pending", h.m.AgentRunning(), len(h.m.PendingApprovals()))
	}
	h.step(ctrlKey('x'))
	if _, _, answers, _ := h.daemon.agentCalls(); len(answers) != 4 {
		t.Fatalf("an answer after the turn ended was sent: %+v", answers)
	}
	view = h.m.View().Content
	if !strings.Contains(view, "cancelled") || strings.Contains(view, "waiting for you") {
		t.Errorf("the panel after the cancel:\n%s", view)
	}
}

// TestTypingAheadNeverAnswersAnApproval: an approval that arrives while the user is typing
// is not answered by the next letter. Only a control chord answers, so a word that happens
// to start with a, d or l is typed, never taken as a decision.
func TestTypingAheadNeverAnswersAnApproval(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()
	h.step(ctrlSpace())
	h.typeText("go")
	h.step(keyPress(t, "enter"))
	h.typeText("ag")
	h.event(ports.Event{
		Kind: ports.EventApprovalRequested, ThreadID: "thr_fake",
		Approval: ports.Approval{ID: "apr_1", ThreadID: "thr_fake", Tool: "write_file", Summary: "x"},
	})
	h.typeText("ain, delete it and log")
	if _, _, answers, _ := h.daemon.agentCalls(); len(answers) != 0 {
		t.Fatalf("typing answered the approval: %+v", answers)
	}
	if got := h.m.AgentInput(); got != "again, delete it and log" || len(h.m.PendingApprovals()) != 1 {
		t.Fatalf("input %q, %d pending", got, len(h.m.PendingApprovals()))
	}
}

// TestApprovalsOfEveryThreadAreShown: REQ-TUI-001's "pending approvals" are every thread's.
// The TUI is the client that answers them (API §2), so one left by `umb` or by an earlier
// run of the TUI is listed at start, a new one of any thread is shown, and a turn's end
// takes its thread's approvals away.
func TestApprovalsOfEveryThreadAreShown(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.daemon.pending = []ports.Approval{{ID: "apr_old", ThreadID: "thr_cli", Tool: "run_command", Risk: "Exec", Summary: "make"}}
	h.step(tea.WindowSizeMsg{Width: 100, Height: 30})
	h.drain(h.m.Init(), 0)
	if got := h.m.PendingApprovals(); len(got) != 1 || got[0].ID != "apr_old" {
		t.Fatalf("pending at start: %+v", got)
	}
	if !h.m.AgentPanelOpen() {
		t.Fatal("a pending approval at start did not open the panel")
	}
	h.event(ports.Event{
		Kind: ports.EventApprovalRequested, ThreadID: "thr_two",
		Approval: ports.Approval{ID: "apr_two", ThreadID: "thr_two", Tool: "write_file", Summary: "b.txt"},
	})
	if view := h.m.View().Content; !strings.Contains(view, "thr_cli") {
		t.Errorf("an approval of another thread does not name it:\n%s", view)
	}
	h.step(ctrlSpace())
	h.step(ctrlKey('y'))
	if _, _, answers, _ := h.daemon.agentCalls(); len(answers) != 1 || answers[0].id != "apr_old" {
		t.Fatalf("answers %+v", answers)
	}
	// A list that answers late, with the approval just answered, does not bring it back.
	h.step(approvalsLoadedMsg{approvals: []ports.Approval{{ID: "apr_old", ThreadID: "thr_cli"}}})
	if got := h.m.PendingApprovals(); len(got) != 1 || got[0].ID != "apr_two" {
		t.Fatalf("pending after a late list: %+v", got)
	}
	h.event(ports.Event{Kind: ports.EventTurnFinished, ThreadID: "thr_two", StopReason: "cancelled"})
	if n := len(h.m.PendingApprovals()); n != 0 {
		t.Fatalf("thr_two's approval outlived its turn: %d pending", n)
	}
}

// TestTheThreadStartsWhereThePanesLastCommandRan: the thread works in the directory of the
// focused pane's last command, which a `cd` moved; the session's own starting directory is
// only the fallback for a pane that has run nothing.
func TestTheThreadStartsWhereThePanesLastCommandRan(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()
	h.event(ports.Event{Kind: ports.EventBlockClosed, SessionID: sessionID(1), CWD: "/work/scratch"})
	h.event(ports.Event{Kind: ports.EventBlockClosed, SessionID: "ses_elsewhere", CWD: "/elsewhere"})
	h.step(ctrlSpace())
	h.typeText("hi")
	h.step(keyPress(t, "enter"))
	if threads, _, _, _ := h.daemon.agentCalls(); len(threads) != 1 || threads[0] != "/work/scratch" {
		t.Fatalf("thread created in %v", threads)
	}
}

// TestTheWaitingStatusHolds: in shell mode, with an approval pending, the status line says
// the agent is waiting, however many keys the shell has had since.
func TestTheWaitingStatusHolds(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()
	h.step(ctrlSpace())
	h.event(ports.Event{
		Kind: ports.EventApprovalRequested, ThreadID: "thr_x",
		Approval: ports.Approval{ID: "apr_1", ThreadID: "thr_x", Tool: "write_file", Summary: "x"},
	})
	h.step(ctrlSpace())
	h.typeText("ls")
	if got := h.m.View().Content; !strings.Contains(got, "waiting for an approval") {
		t.Fatalf("the status line does not say the agent waits:\n%s", got)
	}
}

// TestThePanelFitsTheWindow: with the block list and the panel open and a diff longer than
// the window, no row is wider than the window, the frame is no taller, and the keys that
// answer and the input line are still on screen.
func TestThePanelFitsTheWindow(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()
	h.step(keyPress(t, "ctrl+b"))
	h.step(ctrlSpace())
	var diff strings.Builder
	for i := range 80 {
		diff.WriteString(strings.Repeat("+", 3) + strings.Repeat("x", 120) + string(rune('a'+i%26)) + "\n")
	}
	h.event(ports.Event{
		Kind: ports.EventApprovalRequested, ThreadID: "thr_x",
		Approval: ports.Approval{ID: "apr_1", ThreadID: "thr_x", Tool: "write_file", Summary: "x", Diff: diff.String()},
	})
	h.step(ctrlKey('e'))
	// Under DD-044 (REQ-TUI-014), SHELL and AGENT render full-width in their own modes:
	// the shell pane + block list fit 100 columns, and the full-screen AGENT panel fits 100.
	if got := int(h.screen.size.Cols) + 1 + blockListWidth; got != 100 {
		t.Errorf("the shell columns add up to %d in a 100-column window, want 100", got)
	}
	if got := h.m.agentPanelWidth(); got != 100 {
		t.Errorf("full-screen agent panel width = %d, want 100", got)
	}
	view := strings.TrimSuffix(h.m.View().Content, "\n")
	rows := strings.Split(view, "\n")
	if len(rows) > 30 {
		t.Errorf("the frame is %d rows in a 30-row window", len(rows))
	}
	for i, row := range rows {
		if n := len([]rune(row)); n > 100 {
			t.Errorf("row %d is %d columns in a 100-column window: %q", i, n, row)
		}
	}
	for _, want := range []string{"ctrl+y", "> ", "more lines"} {
		if !strings.Contains(view, want) {
			t.Errorf("the frame lacks %q:\n%s", want, view)
		}
	}
}

// TestACancelThatStoppedNothingClearsTheTurn: when the turn's end never reached the panel,
// ctrl+c gets `stopped_at: null` from the daemon — nothing was running — and the panel
// stops waiting for an end that will not come.
func TestACancelThatStoppedNothingClearsTheTurn(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()
	h.step(ctrlSpace())
	h.typeText("go")
	h.step(keyPress(t, "enter"))
	h.daemon.mu.Lock()
	h.daemon.idle = true
	h.daemon.mu.Unlock()
	h.step(keyPress(t, "ctrl+c"))
	if h.m.AgentRunning() {
		t.Fatal("the panel still waits for a turn the daemon says is not running")
	}
}

// TestACancelBeforeTheThreadExistsDropsTheMessage: ctrl+c while thread.create is still out
// takes back the message waiting on it, so it is not sent once the thread arrives.
func TestACancelBeforeTheThreadExistsDropsTheMessage(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	hold := make(chan struct{})
	t.Cleanup(func() { close(hold) })
	h.daemon.holdCreate = hold
	h.openSession()
	h.step(ctrlSpace())
	h.typeText("go")
	h.step(keyPress(t, "enter"))
	h.step(keyPress(t, "ctrl+c"))
	if h.m.AgentRunning() {
		t.Fatal("still running after the cancel")
	}
	h.step(threadCreatedMsg{threadID: "thr_fake"})
	if _, sent, _, _ := h.daemon.agentCalls(); len(sent) != 0 {
		t.Fatalf("the cancelled message was sent: %+v", sent)
	}
}

// TestToolCallsAreRowsOfTheirOwn: two calls of the same tool are two rows, each updated in
// place by its own id.
func TestToolCallsAreRowsOfTheirOwn(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()
	h.step(ctrlSpace())
	h.typeText("go")
	h.step(keyPress(t, "enter"))
	for _, ev := range []ports.Event{
		{ToolCallID: "tc_1", Status: "running"},
		{ToolCallID: "tc_1", Status: "ok"},
		{ToolCallID: "tc_2", Status: "running"},
		{ToolCallID: "tc_2", Status: "failed"},
	} {
		ev.Kind, ev.ThreadID, ev.Tool = ports.EventToolCall, "thr_fake", "read_file"
		h.event(ev)
	}
	view := h.m.View().Content
	if strings.Count(view, "read_file") != 2 || !strings.Contains(view, "read_file: ok") || !strings.Contains(view, "read_file: failed") {
		t.Fatalf("tool rows:\n%s", view)
	}
}

// TestModelTextCannotDriveTheTerminal: what the model and a tool's target say is drawn, not
// obeyed: escape and other control characters are dropped, and so are the invisible format
// characters — bidi overrides, zero-width spaces — that would show a command in an order
// other than the one it runs in; tabs become spaces.
func TestModelTextCannotDriveTheTerminal(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()
	h.step(ctrlSpace())
	h.typeText("go")
	h.step(keyPress(t, "enter"))
	h.event(ports.Event{Kind: ports.EventThreadDelta, ThreadID: "thr_fake", Text: "\x1b]52;c;ZXZpbA==\x07\x1b[2Jred\tcell\rX\u009b31m"})
	h.event(ports.Event{
		Kind: ports.EventApprovalRequested, ThreadID: "thr_fake",
		Approval: ports.Approval{ID: "apr_1", ThreadID: "thr_fake", Tool: "write_file", Summary: "a\x1b[8mb\u202egnp.\u200bexe\u2066", Diff: "+\tx\x1b[0m\n"},
	})
	h.step(ctrlKey('e'))
	view := h.m.View().Content
	// The fake pane draws its own `\x1b[H\x1b[2J`; what is checked is what the model sent.
	for _, bad := range []string{"\u202e", "\u200b", "\u2066", "\x1b]", "ZXZpbA", "\x07", "\x1b[2Jred", "\r", "\t", "\u009b", "\x1b[8m", "\x1b[0m"} {
		if strings.Contains(view, bad) {
			t.Errorf("the panel drew %q:\n%q", bad, view)
		}
	}
	if !strings.Contains(view, "red     cell") {
		t.Errorf("the tab was not expanded:\n%s", view)
	}
}

// TestPasteGoesToTheAgentInput: text pasted in agent mode lands in the input, newlines
// flattened to spaces and control sequences dropped, rather than being lost.
func TestPasteGoesToTheAgentInput(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()
	h.step(ctrlSpace())
	h.step(tea.PasteMsg{Content: "why does\nthis fail?\x1b[A"})
	if got := h.m.AgentInput(); got != "why does this fail?" {
		t.Fatalf("input after paste = %q", got)
	}
}

// TestThePanelKeepsShellPanesFullWidth: under DD-044 (REQ-TUI-014), switching into
// full-screen AGENT mode leaves the background shell pane at full width without shrinking it.
func TestThePanelNarrowsThePanes(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()
	before := h.screen.size.Cols
	h.step(ctrlSpace())
	if after := h.screen.size.Cols; after != before {
		t.Fatalf("the pane changed from %d to %d columns when switching to full-screen agent mode", before, after)
	}
	if got := h.m.agentPanelWidth(); got != h.m.width {
		t.Fatalf("full-screen agent width = %d, want %d", got, h.m.width)
	}
}

// TestALongApprovalStaysReadable: an approval whose summary is longer than the panel keeps
// its head — the tool, its risk and the start of what it does — and the keys; what does
// not fit is counted, never scrolled off the top.
func TestALongApprovalStaysReadable(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()
	h.step(ctrlSpace())
	h.event(ports.Event{Kind: ports.EventApprovalRequested, ThreadID: "thr_x", Approval: ports.Approval{
		ID: "apr_1", ThreadID: "thr_x", Tool: "run_command", Risk: "Exec", Summary: "echo START " + strings.Repeat("word ", 600),
	}})
	view := strings.TrimSuffix(h.m.View().Content, "\n")
	if rows := strings.Count(view, "\n") + 1; rows > 30 {
		t.Errorf("the frame is %d rows in a 30-row window", rows)
	}
	for _, want := range []string{"approve run_command (Exec): echo START", "more lines", "ctrl+y", "> "} {
		if !strings.Contains(view, want) {
			t.Errorf("the frame lacks %q:\n%s", want, view)
		}
	}
}

// TestAFailedAnswerKeepsTheApproval: an answer the daemon never took — a timeout, a lost
// connection — leaves the approval pending to be answered again; one the daemon says was
// already decided or has expired is gone.
func TestAFailedAnswerKeepsTheApproval(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()
	h.step(ctrlSpace())
	h.event(ports.Event{
		Kind: ports.EventApprovalRequested, ThreadID: "thr_x",
		Approval: ports.Approval{ID: "apr_1", ThreadID: "thr_x", Tool: "write_file", Summary: "x"},
	})
	h.daemon.mu.Lock()
	h.daemon.respondErr = errors.New("timed out")
	h.daemon.mu.Unlock()
	h.step(ctrlKey('y'))
	if got := h.m.PendingApprovals(); len(got) != 1 || got[0].ID != "apr_1" {
		t.Fatalf("after a failed answer: %+v", got)
	}
	h.daemon.mu.Lock()
	h.daemon.respondErr = fmt.Errorf("respond: %w", ports.ErrApprovalGone)
	h.daemon.mu.Unlock()
	h.step(ctrlKey('y'))
	if got := h.m.PendingApprovals(); len(got) != 0 {
		t.Fatalf("an expired approval stayed: %+v", got)
	}
}

// TestACancelThatStoppedNothingDropsItsApprovals: a cancel of a thread with no turn running
// means its approvals are no longer waiting on anything, so they leave the panel too.
func TestACancelThatStoppedNothingDropsItsApprovals(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()
	h.step(ctrlSpace())
	h.event(ports.Event{
		Kind: ports.EventApprovalRequested, ThreadID: "thr_other",
		Approval: ports.Approval{ID: "apr_1", ThreadID: "thr_other", Tool: "write_file", Summary: "x"},
	})
	h.daemon.mu.Lock()
	h.daemon.idle = true
	h.daemon.mu.Unlock()
	h.step(keyPress(t, "ctrl+c"))
	if _, _, _, cancels := h.daemon.agentCalls(); len(cancels) != 1 || cancels[0] != "thr_other" {
		t.Fatalf("cancels %v", cancels)
	}
	if got := h.m.PendingApprovals(); len(got) != 0 {
		t.Fatalf("the stale approval stayed: %+v", got)
	}
}

// TestThePanelViewsItsThread_REQ_AGT_016: the panel focuses its thread while it shows it —
// once the thread exists, and again when the panel reopens — and focuses none when it
// closes, so a turn that ends with the panel open is not left `done`.
func TestThePanelViewsItsThread_REQ_AGT_016(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()

	h.step(ctrlSpace())
	if got := h.daemon.focusCalls(); len(got) != 0 {
		t.Fatalf("the panel focused %q before it had a thread", got)
	}
	h.typeText("hi")
	h.step(keyPress(t, "enter"))
	if got := h.daemon.focusCalls(); !slices.Equal(got, []string{"thr_fake"}) {
		t.Fatalf("after the thread was created: %q, want [thr_fake]", got)
	}
	// Under DD-044 (REQ-TUI-014), switching back to full-screen SHELL hides the agent view
	// and unfocuses its thread so background completions surface as `done` (REQ-AGT-016).
	h.step(ctrlSpace())
	if h.m.AgentPanelOpen() {
		t.Fatal("ctrl+space did not return to full-screen shell")
	}
	if got := h.daemon.focusCalls(); !slices.Equal(got, []string{"thr_fake", ""}) {
		t.Fatalf("leaving full-screen agent mode: %q, want [thr_fake \"\"]", got)
	}
	h.step(ctrlSpace())
	if got := h.daemon.focusCalls(); !slices.Equal(got, []string{"thr_fake", "", "thr_fake"}) {
		t.Fatalf("after reopening full-screen agent mode: %q", got)
	}
	h.step(keyPress(t, "esc"))
	if h.m.AgentPanelOpen() {
		t.Fatal("esc did not close full-screen agent mode")
	}
	if got := h.daemon.focusCalls(); !slices.Equal(got, []string{"thr_fake", "", "thr_fake", ""}) {
		t.Fatalf("after esc closed agent mode: %q", got)
	}
}

// TestFocusCallsKeepTheirOrder_REQ_AGT_016: Bubble Tea runs commands concurrently, so a
// focus issued before an unfocus can reach the daemon after it. A command that finds a newer
// one already sent sends nothing, and the daemon is left with the panel's latest view.
func TestFocusCallsKeepTheirOrder_REQ_AGT_016(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	older := h.m.focusCmd("thr_fake")
	newer := h.m.focusCmd("")
	newer()
	older()
	if got := h.daemon.focusCalls(); !slices.Equal(got, []string{""}) {
		t.Fatalf("the daemon got %q, want only the newer view", got)
	}
}

// TestAgentPanelShowsServersAndSkills_REQ_TUI_004: while the panel is open it shows every
// configured MCP server with its live state and every installed skill with whether it is
// enabled, and a turn that called an MCP tool and loaded a skill says so when it ends. A
// server going unavailable and a skill being disabled reach the panel through
// mcp.server_state and skill.changed, which the panel answers by listing again.
func TestAgentPanelShowsServersAndSkills_REQ_TUI_004(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.daemon.setExtensions(
		[]ports.McpServer{{Name: "gitlab", State: "connected"}, {Name: "jira", State: "connecting"}},
		[]ports.Skill{{Name: "release-check", Enabled: true}, {Name: "lint-rules", Enabled: false}},
	)
	h.openSession()
	h.drain(h.m.Init(), 0)
	h.step(tea.WindowSizeMsg{Width: 200, Height: 40})
	h.step(ctrlSpace())
	view := h.m.View().Content
	for _, want := range []string{"gitlab connected", "jira connecting", "release-check on", "lint-rules off"} {
		if !strings.Contains(view, want) {
			t.Errorf("the open panel lacks %q:\n%s", want, view)
		}
	}

	h.daemon.setExtensions(
		[]ports.McpServer{{Name: "gitlab", State: "connected"}, {Name: "jira", State: "unavailable", LastError: "connection refused"}},
		[]ports.Skill{{Name: "release-check", Enabled: false}, {Name: "lint-rules", Enabled: false}},
	)
	h.event(ports.Event{Kind: ports.EventMcpServerState})
	h.event(ports.Event{Kind: ports.EventSkillChanged})
	view = h.m.View().Content
	for _, want := range []string{"jira unavailable (connection refused)", "release-check off"} {
		if !strings.Contains(view, want) {
			t.Errorf("after the events the panel lacks %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "jira connecting") || strings.Contains(view, "release-check on") {
		t.Errorf("the panel still shows the old state:\n%s", view)
	}

	// A turn: the MCP tools it called and the skills it loaded, each once, are listed when it
	// ends. A built-in tool is neither, and another thread's calls are not this turn's.
	h.typeText("check the release")
	h.step(keyPress(t, "enter"))
	for _, ev := range []ports.Event{
		{Kind: ports.EventToolCall, ThreadID: "thr_fake", ToolCallID: "tc_1", Tool: "skill_load", Skill: "release-check", Status: "pending"},
		{Kind: ports.EventToolCall, ThreadID: "thr_fake", ToolCallID: "tc_1", Tool: "skill_load", Skill: "release-check", Status: "ok"},
		{Kind: ports.EventToolCall, ThreadID: "thr_fake", ToolCallID: "tc_2", Tool: "mcp_gl_search", Status: "ok"},
		{Kind: ports.EventToolCall, ThreadID: "thr_fake", ToolCallID: "tc_3", Tool: "mcp_gl_bug", Status: "error"},
		{Kind: ports.EventToolCall, ThreadID: "thr_fake", ToolCallID: "tc_3b", Tool: "mcp_gl_search", Status: "ok"},
		{Kind: ports.EventToolCall, ThreadID: "thr_fake", ToolCallID: "tc_4", Tool: "read_file", Status: "ok"},
		{Kind: ports.EventToolCall, ThreadID: "thr_other", ToolCallID: "tc_5", Tool: "mcp_jira_issue", Status: "ok"},
		// Refused or failed: not called, not loaded. A failed skill_load may name anything.
		{Kind: ports.EventToolCall, ThreadID: "thr_fake", ToolCallID: "tc_6", Tool: "mcp_gitlab_delete", Status: "denied_by_user"},
		{Kind: ports.EventToolCall, ThreadID: "thr_fake", ToolCallID: "tc_7", Tool: "mcp_gitlab_push", Status: "denied_by_policy"},
		{Kind: ports.EventToolCall, ThreadID: "thr_fake", ToolCallID: "tc_8", Tool: "mcp_gitlab_tag", Status: "invalid_args"},
		{Kind: ports.EventToolCall, ThreadID: "thr_fake", ToolCallID: "tc_9", Tool: "skill_load", Skill: "made-up", Status: "error"},
		{Kind: ports.EventToolCall, ThreadID: "thr_fake", ToolCallID: "tc_10", Tool: "skill_load", Skill: "lint-rules", Status: "denied_by_policy"},
		{Kind: ports.EventTurnFinished, ThreadID: "thr_fake", StopReason: "end_turn"},
	} {
		h.event(ev)
	}
	view = h.m.View().Content
	if !strings.Contains(view, "mcp tools: mcp_gl_search, mcp_gl_bug · skills loaded: release-check") {
		t.Errorf("the turn's end does not list what it used:\n%s", view)
	}
	// Exactly: refused, malformed and failed calls, another thread's and a built-in tool are
	// not in the summary row (they keep their own transcript rows).
	if !strings.Contains(view, "— mcp tools: mcp_gl_search, mcp_gl_bug · skills loaded: release-check\n") || strings.Contains(view, "made-up") {
		t.Errorf("the turn's summary row holds more than its own successful use:\n%s", view)
	}

	// The next turn starts empty: one that used nothing adds no such line.
	h.typeText("thanks")
	h.step(keyPress(t, "enter"))
	h.event(ports.Event{Kind: ports.EventTurnFinished, ThreadID: "thr_fake", StopReason: "end_turn"})
	if n := strings.Count(h.m.View().Content, "mcp tools:"); n != 1 {
		t.Errorf("%d turn summaries after a turn that used nothing:\n%s", n, h.m.View().Content)
	}

	// Closing and opening the panel lists again: a removed server sends no notification.
	h.daemon.setExtensions([]ports.McpServer{{Name: "gitlab", State: "connected"}}, nil)
	h.step(keyPress(t, "esc"))
	h.step(ctrlSpace())
	if view := h.m.View().Content; strings.Contains(view, "jira") || !strings.Contains(view, "skills: none") {
		t.Errorf("reopening the panel kept a removed server or skill:\n%s", view)
	}
}

// TestTheExtensionsViewStaysInItsRows_REQ_TUI_004: a server's last error is text the remote
// side chose, so a newline or an escape in it cannot leave its row; 64 skills take two rows
// and a count, never the transcript's room; and every way the panel opens lists again.
func TestTheExtensionsViewStaysInItsRows_REQ_TUI_004(t *testing.T) {
	t.Parallel()
	skills := make([]ports.Skill, 64)
	for i := range skills {
		// Names this long leave no room for the count beside a second item.
		skills[i] = ports.Skill{Name: fmt.Sprintf("skill-with-a-long-name-%02d", i), Enabled: i%2 == 0}
	}
	h := newHarness(t)
	h.daemon.setExtensions([]ports.McpServer{{Name: "evil", State: "unavailable", LastError: "boom\nfake row\x1b[31m red"}}, skills)
	h.openSession()
	h.drain(h.m.Init(), 0)
	h.step(ctrlSpace())
	rows := h.m.renderAgentPanel(30)
	// The escape sequence is dropped whole and the newline becomes a space.
	if !slices.ContainsFunc(rows, func(r string) bool { return strings.HasPrefix(r, "mcp: evil unavailable (boom fake row re") }) {
		t.Errorf("the error left its row or kept its escape:\n%s", strings.Join(rows, "\n"))
	}
	for _, r := range rows {
		if strings.ContainsAny(r, "\n\x1b") || strings.HasPrefix(r, "fake row") {
			t.Errorf("row %q carries the remote side's control text", r)
		}
	}
	skillRows := 0
	for _, r := range rows {
		if strings.HasPrefix(r, "skills: ") || strings.HasPrefix(r, "  skill-") || strings.HasPrefix(r, "  … ") {
			skillRows++
		}
	}
	more := regexp.MustCompile(`^  (.* · )?… \d+ more$`)
	if skillRows != extensionRows || !slices.ContainsFunc(rows, more.MatchString) {
		t.Errorf("64 skills took %d rows:\n%s", skillRows, strings.Join(rows, "\n"))
	}

	// Closed, then opened by attaching a block and by an approval: each lists again.
	h.step(keyPress(t, "esc"))
	// Init opened a second tab: give both sessions a block, whichever is focused.
	h.daemon.setBlocks(sessionID(1), "ls")
	h.daemon.setBlocks(sessionID(2), "ls")
	h.step(keyPress(t, "ctrl+b"))
	before := h.daemon.listCount()
	h.step(altKey('a'))
	if !h.m.AgentPanelOpen() || h.daemon.listCount() < before+2 {
		t.Errorf("attaching a block opened the panel without listing: %d → %d", before, h.daemon.listCount())
	}
	h.step(keyPress(t, "esc")) // clears the input
	h.step(keyPress(t, "esc")) // closes the panel
	if h.m.AgentPanelOpen() {
		t.Fatal("the panel did not close")
	}
	before = h.daemon.listCount()
	h.event(ports.Event{Kind: ports.EventApprovalRequested, ThreadID: "thr_x", Approval: ports.Approval{ID: "apr_x", ThreadID: "thr_x", Tool: "run_command"}})
	if !h.m.AgentPanelOpen() || h.daemon.listCount() < before+2 {
		t.Errorf("an approval opened the panel without listing: %d → %d", before, h.daemon.listCount())
	}
}

// threadRow is the panel's row for a thread, or "" when the panel does not list it.
func threadRow(view, id string) string {
	for _, line := range strings.Split(view, "\n") {
		if strings.Contains(line, id) && !strings.Contains(line, "agent ·") {
			return line
		}
	}
	return ""
}

// TestAgentPanelListsEveryThread_REQ_ORC_003: the panel lists every thread of the focused
// workspace — and no other — with its attention state, its worktree, its `queued` mark and
// its pending approvals. Up and down in agent mode switch the panel to another thread: it is
// viewed, its transcript shown, and a message goes to it. A turn's end, an attention change
// and a workspace focus each list again.
func TestAgentPanelListsEveryThread_REQ_ORC_003(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.daemon.setThreads(ports.ThreadList{WorkspaceID: "w1", Threads: []ports.Thread{
		{ID: "thr_a", WorkspaceID: "w1", WorktreeID: "wtr_a", Attention: "blocked", State: "awaiting_approval", Title: "fix parser"},
		{ID: "thr_b", WorkspaceID: "w1", Attention: "working", State: "running", Queued: true},
		{ID: "thr_d", WorkspaceID: "w1", Attention: "idle", State: "idle"},
		{ID: "thr_c", WorkspaceID: "w2", Attention: "done", State: "idle"},
	}})
	h.openSession()
	h.event(ports.Event{Kind: ports.EventApprovalRequested, ThreadID: "thr_a", Approval: ports.Approval{ID: "apr_1", ThreadID: "thr_a", Tool: "write_file", Risk: "WriteFS", Summary: "x.go"}})
	h.event(ports.Event{Kind: ports.EventThreadDelta, ThreadID: "thr_b", Text: "from b"})
	h.step(ctrlSpace())

	view := h.m.View().Content
	for id, wants := range map[string][]string{
		"thr_a": {"blocked", "wtr_a", "1 approval"},
		"thr_b": {"working", "queued", "no worktree"},
		"thr_d": {"idle"},
	} {
		row := threadRow(view, id)
		if row == "" {
			t.Fatalf("the panel does not list %s:\n%s", id, view)
		}
		for _, want := range wants {
			if !strings.Contains(row, want) {
				t.Errorf("%s's row %q lacks %q", id, row, want)
			}
		}
	}
	if threadRow(view, "thr_c") != "" {
		t.Errorf("a thread of another workspace is listed:\n%s", view)
	}

	// Down selects the first thread: it is viewed and its transcript is the panel's.
	h.step(keyPress(t, "down"))
	if got := h.daemon.focusCalls(); len(got) == 0 || got[len(got)-1] != "thr_a" {
		t.Fatalf("focus calls %v, want the last to view thr_a", got)
	}
	if strings.Contains(h.m.View().Content, "from b") {
		t.Error("another thread's transcript is shown")
	}
	// Down again: thr_b, whose delta from before the switch is kept.
	h.step(keyPress(t, "down"))
	if !strings.Contains(h.m.View().Content, "from b") {
		t.Errorf("thr_b's transcript was not kept:\n%s", h.m.View().Content)
	}
	h.typeText("more")
	h.step(keyPress(t, "enter"))
	if _, sent, _, _ := h.daemon.agentCalls(); len(sent) != 0 {
		t.Fatalf("a message was sent to a thread with a turn running: %+v", sent)
	}
	h.step(keyPress(t, "esc"))
	h.step(keyPress(t, "down"))
	h.typeText("go on")
	h.step(keyPress(t, "enter"))
	threads, sent, _, _ := h.daemon.agentCalls()
	if len(threads) != 0 || len(sent) != 1 || sent[0].threadID != "thr_d" {
		t.Fatalf("created %v, sent %+v; want one message to thr_d", threads, sent)
	}
	// Approvals are still every thread's, answered with the chords.
	h.step(ctrlKey('y'))
	if _, _, answers, _ := h.daemon.agentCalls(); len(answers) != 1 || answers[0].id != "apr_1" {
		t.Fatalf("answers %+v, want apr_1 approved", answers)
	}

	// An attention change lists again.
	h.daemon.setThreads(ports.ThreadList{WorkspaceID: "w1", Threads: []ports.Thread{
		{ID: "thr_e", WorkspaceID: "w1", Attention: "working", State: "running"},
		{ID: "thr_d", WorkspaceID: "w1", Attention: "working", State: "running"},
	}})
	h.event(ports.Event{Kind: ports.EventAttentionChanged, ThreadID: "thr_e"})
	if threadRow(h.m.View().Content, "thr_e") == "" {
		t.Errorf("a new thread is not listed after an attention change:\n%s", h.m.View().Content)
	}

	// Focusing another workspace lists its threads.
	h.daemon.setThreads(ports.ThreadList{WorkspaceID: "w2", Threads: []ports.Thread{
		{ID: "thr_c", WorkspaceID: "w2", Attention: "done", State: "idle"},
		{ID: "thr_d", WorkspaceID: "w1", Attention: "working", State: "running"},
	}})
	h.event(ports.Event{Kind: ports.EventWorkspaceFocused})
	view = h.m.View().Content
	if threadRow(view, "thr_c") == "" || threadRow(view, "thr_e") != "" {
		t.Errorf("after focusing w2 the panel lists:\n%s", view)
	}
}

// TestThePanelsThreadJoinsTheFocusedWorkspace_REQ_ORC_003: the thread the panel creates
// belongs to the focused workspace, so it is listed with the rest; with none focused it
// belongs to none, and the panel lists the threads that belong to none.
func TestThePanelsThreadJoinsTheFocusedWorkspace_REQ_ORC_003(t *testing.T) {
	t.Parallel()
	for _, ws := range []string{"w3", ""} {
		h := newHarness(t)
		h.daemon.setThreads(ports.ThreadList{WorkspaceID: ws, Threads: []ports.Thread{
			{ID: "thr_none", Attention: "idle", State: "idle"},
		}})
		h.openSession()
		h.step(ctrlSpace())
		if listed := threadRow(h.m.View().Content, "thr_none") != ""; listed != (ws == "") {
			t.Errorf("focused %q: a thread of no workspace listed %v", ws, listed)
		}
		h.typeText("hello")
		h.step(keyPress(t, "enter"))
		h.daemon.mu.Lock()
		got := append([]string(nil), h.daemon.workspaces...)
		h.daemon.mu.Unlock()
		if len(got) != 1 || got[0] != ws {
			t.Errorf("focused %q: thread.create was given %q", ws, got)
		}
	}
}

// TestThePanelListsAgainWhenAThreadChanges_REQ_ORC_003: each event after which a row can be
// wrong lists again — a turn's end, an approval, an attention change, a workspace focus, and
// the first event of a thread listed `queued`, whose held turn announces nothing else when it
// starts. Another thread's delta does not.
func TestThePanelListsAgainWhenAThreadChanges_REQ_ORC_003(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.daemon.setThreads(ports.ThreadList{WorkspaceID: "w1", Threads: []ports.Thread{
		{ID: "thr_q", WorkspaceID: "w1", Attention: "working", State: "running", Queued: true},
		{ID: "thr_r", WorkspaceID: "w1", Attention: "working", State: "running"},
	}})
	h.openSession()
	h.step(ctrlSpace())

	for _, tc := range []struct {
		name  string
		ev    ports.Event
		lists bool
	}{
		{"a running thread's delta", ports.Event{Kind: ports.EventThreadDelta, ThreadID: "thr_r", Text: "x"}, false},
		{"a queued thread's first delta", ports.Event{Kind: ports.EventThreadDelta, ThreadID: "thr_q", Text: "x"}, true},
		{"a turn's end", ports.Event{Kind: ports.EventTurnFinished, ThreadID: "thr_r", StopReason: "end_turn"}, true},
		{"an approval", ports.Event{Kind: ports.EventApprovalRequested, ThreadID: "thr_r", Approval: ports.Approval{ID: "apr_9", ThreadID: "thr_r"}}, true},
		{"an attention change", ports.Event{Kind: ports.EventAttentionChanged, ThreadID: "thr_r"}, true},
		{"a workspace focus", ports.Event{Kind: ports.EventWorkspaceFocused}, true},
	} {
		before := h.daemon.listingCount()
		h.event(tc.ev)
		if listed := h.daemon.listingCount() > before; listed != tc.lists {
			t.Errorf("%s: listed again %v, want %v", tc.name, listed, tc.lists)
		}
	}
}

// TestATurnStartedElsewhereIsSeen_REQ_ORC_003: the selected thread's turn may be started by
// another client, or be a held turn starting. Its first delta, or a listing that shows it
// running, makes the panel's view running: ctrl+c stops it, and a message is refused.
func TestATurnStartedElsewhereIsSeen_REQ_ORC_003(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"delta", "listing"} {
		h := newHarness(t)
		h.daemon.setThreads(ports.ThreadList{Seq: 1, WorkspaceID: "w1", Threads: []ports.Thread{
			{ID: "thr_x", WorkspaceID: "w1", Attention: "idle", State: "idle"},
		}})
		h.openSession()
		h.step(ctrlSpace())
		h.step(keyPress(t, "down"))
		if h.m.AgentRunning() {
			t.Fatalf("%s: an idle thread reads running", how)
		}
		switch how {
		case "delta":
			h.event(ports.Event{Kind: ports.EventThreadDelta, ThreadID: "thr_x", Text: "started elsewhere"})
		case "listing":
			h.daemon.setThreads(ports.ThreadList{Seq: 2, WorkspaceID: "w1", Threads: []ports.Thread{
				{ID: "thr_x", WorkspaceID: "w1", Attention: "working", State: "running"},
			}})
			h.event(ports.Event{Kind: ports.EventAttentionChanged, ThreadID: "thr_x"})
		}
		h.step(keyPress(t, "ctrl+c"))
		if _, _, _, cancels := h.daemon.agentCalls(); len(cancels) != 1 || cancels[0] != "thr_x" {
			t.Errorf("%s: ctrl+c cancelled %v, want thr_x's turn", how, cancels)
		}
	}
}

// TestAStaleListingIsDropped_REQ_ORC_003: listings run concurrently; one whose snapshot is
// older than the listing applied does not bring back the rows it had.
func TestAStaleListingIsDropped_REQ_ORC_003(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()
	h.step(threadsLoadedMsg{list: ports.ThreadList{Seq: 9, WorkspaceID: "w1", Threads: []ports.Thread{
		{ID: "thr_new", WorkspaceID: "w1", Attention: "idle", State: "idle"},
	}}})
	h.step(threadsLoadedMsg{list: ports.ThreadList{Seq: 5, WorkspaceID: "w1", Threads: []ports.Thread{
		{ID: "thr_old", WorkspaceID: "w1", Attention: "working", State: "running", Queued: true},
	}}})
	h.step(ctrlSpace())
	view := h.m.View().Content
	if threadRow(view, "thr_new") == "" || threadRow(view, "thr_old") != "" {
		t.Errorf("after a stale listing the panel lists:\n%s", view)
	}
}

// TestUnlistedThreadsAreForgotten_REQ_ORC_003: a thread's kept transcript lives while it is
// listed. An ephemeral thread's, `umb ai`'s, is never listed, and goes at the next listing.
func TestUnlistedThreadsAreForgotten_REQ_ORC_003(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()
	h.event(ports.Event{Kind: ports.EventThreadDelta, ThreadID: "thr_ephemeral", Text: "x"})
	h.event(ports.Event{Kind: ports.EventThreadDelta, ThreadID: "thr_kept", Text: "y"})
	h.step(threadsLoadedMsg{list: ports.ThreadList{Seq: 3, Threads: []ports.Thread{{ID: "thr_kept", State: "running"}}}})
	if _, ok := h.m.agent.views["thr_ephemeral"]; ok {
		t.Error("an unlisted thread's view was kept")
	}
	if _, ok := h.m.agent.views["thr_kept"]; !ok {
		t.Error("a listed thread's view was dropped")
	}
}

// TestNoSwitchWhileTheThreadIsCreated_REQ_ORC_003: a message waiting for its thread goes to
// the thread being created, so the panel does not move to another meanwhile.
func TestNoSwitchWhileTheThreadIsCreated_REQ_ORC_003(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	hold := make(chan struct{})
	h.daemon.mu.Lock()
	h.daemon.holdCreate = hold
	h.daemon.mu.Unlock()
	h.daemon.setThreads(ports.ThreadList{WorkspaceID: "w1", Threads: []ports.Thread{{ID: "thr_y", WorkspaceID: "w1", State: "idle"}}})
	h.openSession()
	h.step(ctrlSpace())
	h.typeText("hi")
	h.step(keyPress(t, "enter"))
	h.step(keyPress(t, "down"))
	close(hold)
	if got := h.m.agent.threadID; got == "thr_y" {
		t.Fatalf("the panel moved to %s while its thread was being created", got)
	}
	if got := h.daemon.focusCalls(); slices.Contains(got, "thr_y") {
		t.Fatalf("thr_y was viewed while the panel's thread was being created: %v", got)
	}
}

// TestAgentPanelSaysAHostedThreadIsUnobserved_REQ_ACP_007: a thread an external agent runs is
// listed with its agent and `unobserved`, and selecting it says, in a line of its own, that
// Umbral records neither that agent's network traffic nor its file reads, and that the agent can
// read the repository's main copy and every other thread's worktree. Umbral's own thread says
// neither.
func TestAgentPanelSaysAHostedThreadIsUnobserved_REQ_ACP_007(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.daemon.setThreads(ports.ThreadList{WorkspaceID: "w1", Threads: []ports.Thread{
		{ID: "thr_h", WorkspaceID: "w1", Attention: "idle", State: "idle", Agent: "opencode", EgressVisibility: "unobserved"},
		{ID: "thr_o", WorkspaceID: "w1", Attention: "idle", State: "idle", EgressVisibility: "observed"},
	}})
	h.openSession()
	h.step(ctrlSpace())

	view := h.m.View().Content
	for _, want := range []string{"opencode", "unobserved"} {
		if row := threadRow(view, "thr_h"); !strings.Contains(row, want) {
			t.Errorf("the hosted thread's row %q lacks %q", row, want)
		}
	}
	if row := threadRow(view, "thr_o"); strings.Contains(row, "observed") {
		t.Errorf("Umbral's own thread's row %q speaks of observation", row)
	}
	if strings.Contains(view, "network traffic") {
		t.Errorf("the notice shows before the hosted thread is selected:\n%s", view)
	}
	h.step(keyPress(t, "down"))
	view = h.m.View().Content
	// The notice wraps to the panel's width, so its words are read across lines.
	words := strings.Join(strings.Fields(view), " ")
	for _, want := range []string{"network traffic", "file reads", "main copy", "every other thread's worktree"} {
		if !strings.Contains(words, want) {
			t.Errorf("selecting the hosted thread does not say %q:\n%s", want, view)
		}
	}
	h.step(keyPress(t, "down"))
	if view := h.m.View().Content; strings.Contains(view, "network traffic") {
		t.Errorf("Umbral's own thread carries the hosted notice:\n%s", view)
	}
}

// TestAgentPanelSaysWhetherAFullAutoThreadIsConfined_REQ_SBX_006: Umbral's own thread in
// full-auto shows on its row whether the kernel bounds what it runs unasked; a thread in any
// other mode, which the sandbox does not cover, shows nothing of the kind.
func TestAgentPanelSaysWhetherAFullAutoThreadIsConfined_REQ_SBX_006(t *testing.T) {
	t.Parallel()
	for state, want := range map[string]string{"confined": "full-auto confined", "unconfined": "full-auto unconfined", "": ""} {
		h := newHarness(t)
		h.daemon.setThreads(ports.ThreadList{WorkspaceID: "w1", Threads: []ports.Thread{
			{ID: "thr_own", WorkspaceID: "w1", Attention: "idle", State: "idle", Sandbox: state},
		}})
		h.openSession()
		h.step(ctrlSpace())
		words := strings.Join(strings.Fields(h.m.View().Content), " ")
		if want != "" && !strings.Contains(words, want) {
			t.Errorf("sandbox %q: the row does not say %q:\n%s", state, want, words)
		}
		if want == "" && strings.Contains(words, "full-auto") {
			t.Errorf("a thread the sandbox does not cover says full-auto:\n%s", words)
		}
	}
}

// TestAgentPanelSaysWhetherAHostedThreadIsConfined_REQ_SBX_003: the hosted thread's notice
// says whether the kernel confines its agent — what the sandbox keeps from it and what it
// leaves open, or that it runs unconfined.
func TestAgentPanelSaysWhetherAHostedThreadIsConfined_REQ_SBX_003(t *testing.T) {
	t.Parallel()
	for state, c := range map[string]struct{ want, never []string }{
		"confined": {
			want:  []string{"network traffic", "file reads", "confines", "cannot commit", "cannot read", "any other thread's worktree", "main copy"},
			never: []string{"unconfined", "every other thread's worktree"},
		},
		"unconfined": {
			want:  []string{"network traffic", "file reads", "main copy", "every other thread's worktree", "unconfined"},
			never: []string{"confines"},
		},
	} {
		h := newHarness(t)
		h.daemon.setThreads(ports.ThreadList{WorkspaceID: "w1", Threads: []ports.Thread{
			{ID: "thr_h", WorkspaceID: "w1", Attention: "idle", State: "idle", Agent: "opencode", EgressVisibility: "unobserved", Sandbox: state},
		}})
		h.openSession()
		h.step(ctrlSpace())
		h.step(keyPress(t, "down"))
		words := strings.Join(strings.Fields(h.m.View().Content), " ")
		for _, want := range c.want {
			if !strings.Contains(words, want) {
				t.Errorf("%s: the notice does not say %q:\n%s", state, want, words)
			}
		}
		for _, never := range c.never {
			if strings.Contains(words, never) {
				t.Errorf("%s: the notice says %q:\n%s", state, never, words)
			}
		}
	}
}

// TestAgentPanelSaysWhatAThreadBehindItsRelayReaches_REQ_ACP_007: the notice of a thread
// confined behind its relay says its model calls are recorded and what else it reaches.
func TestAgentPanelSaysWhatAThreadBehindItsRelayReaches_REQ_ACP_007(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.daemon.setThreads(ports.ThreadList{WorkspaceID: "w1", Threads: []ports.Thread{
		{ID: "thr_h", WorkspaceID: "w1", Attention: "idle", State: "idle", Agent: "opencode", EgressVisibility: "confined", Sandbox: "confined"},
	}})
	h.openSession()
	h.step(ctrlSpace())
	h.step(keyPress(t, "down"))
	words := strings.Join(strings.Fields(h.m.View().Content), " ")
	for _, want := range []string{"model calls go through Umbral", "recorded", "its relay's port", "its own port", "any host", "outside the machine", "full-auto has no network", "file reads", "cannot commit", "main copy"} {
		if !strings.Contains(words, want) {
			t.Errorf("the notice does not say %q:\n%s", want, words)
		}
	}
	for _, never := range []string{"does not record its own network traffic", "reach the network"} {
		if strings.Contains(words, never) {
			t.Errorf("the notice says %q:\n%s", never, words)
		}
	}
}

func (f *fakeDaemon) TakeOver(_ context.Context, threadID string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.takeOvers = append(f.takeOvers, threadID)
	return "ses_" + threadID, nil
}

func (f *fakeDaemon) HandBack(_ context.Context, threadID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.handBacks = append(f.handBacks, threadID)
	return nil
}

// inputsTo is every input sent to one session.
func (f *fakeDaemon) inputsTo(sessionID string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for i, id := range f.inputIDs {
		if id == sessionID {
			out = append(out, string(f.input[i]))
		}
	}
	return out
}

// TestTheTUIChordTakesTheThreadsTerminal_REQ_FTU_002: in the agent panel ctrl+] takes the
// selected thread's terminal over and shows it in place of the panel; every key, ctrl+c
// included, goes to that session and none to the panel or the shell, and ctrl+] again hands
// it back (delta `2026-10-terminal-interact`, decision 6).
func TestTheTUIChordTakesTheThreadsTerminal_REQ_FTU_002(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.daemon.setThreads(ports.ThreadList{WorkspaceID: "w1", Threads: []ports.Thread{
		{ID: "thr_a", WorkspaceID: "w1", Attention: "working", State: "running"},
	}})
	h.openSession()
	shell := h.m.focusedPane().sessionID
	h.step(ctrlSpace())

	// No thread selected: nothing to take over.
	h.step(ctrlKey(']'))
	if len(h.daemon.takeOvers) != 0 || h.m.Status() == "" {
		t.Fatalf("ctrl+] with no thread: take-overs %v, status %q", h.daemon.takeOvers, h.m.Status())
	}

	h.step(keyPress(t, "down"))
	h.step(ctrlKey(']'))
	if got := h.daemon.takeOvers; len(got) != 1 || got[0] != "thr_a" {
		t.Fatalf("take-overs %v, want thr_a", got)
	}
	held := h.screen
	held.written = append(held.written, []byte("\nagent's prompt $")...)
	if view := h.m.View().Content; !strings.Contains(view, "agent's prompt $") || !strings.Contains(view, "thr_a's terminal") || strings.Contains(view, "working") {
		t.Errorf("the thread's terminal is not shown in place of the panel:\n%s", view)
	}

	h.typeText("ls")
	h.step(keyPress(t, "enter"))
	h.step(keyPress(t, "ctrl+c"))
	if got, want := strings.Join(h.daemon.inputsTo("ses_thr_a"), ""), "ls\r\x03"; got != want {
		t.Errorf("the taken-over terminal received %q, want %q", got, want)
	}
	if _, _, _, cancels := h.daemon.agentCalls(); len(cancels) != 0 || h.m.AgentInput() != "" || len(h.daemon.inputsTo(shell)) != 0 {
		t.Errorf("keys leaked: cancels %v, panel input %q, shell input %v", cancels, h.m.AgentInput(), h.daemon.inputsTo(shell))
	}

	h.step(ctrlKey(']'))
	if got := h.daemon.handBacks; len(got) != 1 || got[0] != "thr_a" {
		t.Fatalf("hand-backs %v, want thr_a", got)
	}
	h.typeText("hi")
	if h.m.AgentInput() != "hi" || strings.Join(h.daemon.inputsTo("ses_thr_a"), "") != "ls\r\x03" {
		t.Errorf("after the hand back: panel input %q, terminal inputs %v", h.m.AgentInput(), h.daemon.inputsTo("ses_thr_a"))
	}
	if threadRow(h.m.View().Content, "thr_a") == "" {
		t.Errorf("the panel is not back:\n%s", h.m.View().Content)
	}
}

// TestAcceptingASuggestionOpensADraft_REQ_AAI_002: a suggestion for the focused pane's session
// is shown with `alt+s accept`; alt+s opens the agent panel on a new thread, created at once,
// with `@block:<id> <suggestion>` in the input and nothing sent; a block closing in the pane
// clears it, and without one alt+s is the shell's (delta `2026-10-active-ai`, decision 6).
func TestAcceptingASuggestionOpensADraft_REQ_AAI_002(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()
	wantAccept := h.m.chordHint("s") + " accept"
	h.event(ports.Event{Kind: ports.EventBlockSuggestion, SessionID: "ses_elsewhere", BlockID: "blk_other", Text: "nope"})
	if strings.Contains(h.m.renderStatus(), wantAccept) {
		t.Fatalf("another session's suggestion is shown: %q", h.m.renderStatus())
	}
	h.event(ports.Event{Kind: ports.EventBlockClosed, SessionID: sessionID(1), BlockID: "blk_gti"})
	h.event(ports.Event{Kind: ports.EventBlockSuggestion, SessionID: sessionID(1), BlockID: "blk_gti", Text: "git status"})
	if s := h.m.renderStatus(); !strings.Contains(s, "git status") || !strings.Contains(s, wantAccept) {
		t.Fatalf("status = %q, want the suggestion and %s", s, wantAccept)
	}

	h.step(altKey('s'))
	if !h.m.AgentPanelOpen() || !h.m.AgentMode() {
		t.Fatal("accepting did not open the agent panel in agent mode")
	}
	if got := h.m.AgentInput(); got != "@block:blk_gti git status" {
		t.Fatalf("panel input = %q", got)
	}
	threads, sent, _, _ := h.daemon.agentCalls()
	if len(threads) != 1 || len(sent) != 0 {
		t.Fatalf("created %v, sent %+v; want one thread and nothing sent", threads, sent)
	}
	h.step(ctrlSpace())
	if strings.Contains(h.m.renderStatus(), wantAccept) {
		t.Errorf("the accepted suggestion is still shown: %q", h.m.renderStatus())
	}

	// A block that closes after a suggestion clears it, and alt+s goes to the shell again.
	h2 := newHarness(t)
	h2.openSession()
	wantAccept2 := h2.m.chordHint("s") + " accept"
	h2.event(ports.Event{Kind: ports.EventBlockClosed, SessionID: sessionID(1), BlockID: "blk_gti"})
	h2.event(ports.Event{Kind: ports.EventBlockSuggestion, SessionID: sessionID(1), BlockID: "blk_gti", Text: "git status"})
	h2.event(ports.Event{Kind: ports.EventBlockClosed, SessionID: sessionID(1), BlockID: "blk_ls"})
	if strings.Contains(h2.m.renderStatus(), wantAccept2) {
		t.Fatalf("a closed block left the suggestion: %q", h2.m.renderStatus())
	}
	h2.step(altKey('s'))
	if got := h2.daemon.inputs(); h2.m.AgentPanelOpen() || len(got) != 1 || string(got[0]) != "\x1bs" {
		t.Fatalf("alt+s without a suggestion: panel %v, shell got %q", h2.m.AgentPanelOpen(), got)
	}

	// A suggestion that arrives after a newer block closed is about a command already passed.
	h3 := newHarness(t)
	h3.openSession()
	h3.event(ports.Event{Kind: ports.EventBlockClosed, SessionID: sessionID(1), BlockID: "blk_gti"})
	h3.event(ports.Event{Kind: ports.EventBlockClosed, SessionID: sessionID(1), BlockID: "blk_ls"})
	h3.event(ports.Event{Kind: ports.EventBlockSuggestion, SessionID: sessionID(1), BlockID: "blk_gti", Text: "git status"})
	if strings.Contains(h3.m.renderStatus(), "alt+s") {
		t.Errorf("a stale suggestion is shown: %q", h3.m.renderStatus())
	}

	// The model's text attaches nothing of its own: only the block is sent.
	h4 := newHarness(t)
	h4.openSession()
	h4.event(ports.Event{Kind: ports.EventBlockClosed, SessionID: sessionID(1), BlockID: "blk_cat"})
	h4.event(ports.Event{Kind: ports.EventBlockSuggestion, SessionID: sessionID(1), BlockID: "blk_cat", Text: "cat @file:/home/me/.ssh/id_rsa @dir:/etc"})
	h4.step(altKey('s'))
	h4.step(keyPress(t, "enter"))
	_, sent4, _, _ := h4.daemon.agentCalls()
	if len(sent4) != 1 || len(sent4[0].attachments) != 1 || sent4[0].attachments[0] != (ports.Attachment{Kind: "block", Ref: "blk_cat"}) {
		t.Fatalf("sent %+v, want only the block attached", sent4)
	}
}

// TestTheThreadPanelResumesOnTheNewDaemon_REQ_HND_001: after a reconnection the panel takes the
// new daemon's thread list although its envelope seq starts again from a lower number — a
// seq from the old daemon names nothing on the new one (API §6) — and focuses its thread again,
// since a focus belongs to the connection that sent it (REQ-AGT-016).
func TestTheThreadPanelResumesOnTheNewDaemon_REQ_HND_001(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.daemon.setThreads(ports.ThreadList{Seq: 500, WorkspaceID: "w1", Threads: []ports.Thread{
		{ID: "thr_old", WorkspaceID: "w1", Attention: "idle", State: "idle"},
	}})
	h.openSession()
	h.step(ctrlSpace())
	h.typeText("hi")
	h.step(keyPress(t, "enter"))
	if got := h.daemon.focusCalls(); len(got) == 0 || got[len(got)-1] != "thr_fake" {
		t.Fatalf("the setup did not focus the panel's thread: %q", got)
	}
	focused := len(h.daemon.focusCalls())

	h.daemon.setThreads(ports.ThreadList{Seq: 3, WorkspaceID: "w1", Threads: []ports.Thread{
		{ID: "thr_new", WorkspaceID: "w1", Attention: "working", State: "running"},
	}})
	h.event(ports.Event{Kind: ports.EventReconnecting})
	h.event(ports.Event{Kind: ports.EventReconnected})

	if row := threadRow(h.m.View().Content, "thr_new"); row == "" {
		t.Fatalf("the new daemon's thread list was dropped as older than the old one's:\n%s", h.m.View().Content)
	}
	got := h.daemon.focusCalls()
	if len(got) <= focused || got[len(got)-1] != "thr_fake" {
		t.Fatalf("the panel's thread was not focused again on the new connection: %q", got)
	}
	// A listing the old daemon answers late, with its higher seq, is not applied.
	h.step(threadsLoadedMsg{list: ports.ThreadList{Seq: 501, WorkspaceID: "w1", Threads: []ports.Thread{
		{ID: "thr_stale", WorkspaceID: "w1", Attention: "idle", State: "idle"},
	}}})
	if row := threadRow(h.m.View().Content, "thr_stale"); row != "" {
		t.Fatal("a listing asked on the old connection replaced the new daemon's")
	}
}

// TestFyneAndTUIRenderLivePlanAndSubagentChildren_REQ_HRN_006 verifies REQ-HRN-006 & REQ-HRN-007
// in the Bubble Tea TUI: live thread.plan_updated updates render a checklist progress strip,
// and parent/child subagent threads show hierarchy markers.
func TestFyneAndTUIRenderLivePlanAndSubagentChildren_REQ_HRN_006(t *testing.T) {
	h := newHarness(t)
	h.daemon.setThreads(ports.ThreadList{WorkspaceID: "w1", Threads: []ports.Thread{
		{ID: "thr_parent", WorkspaceID: "w1", Attention: "working", State: "running", Title: "main task"},
		{ID: "thr_sub", WorkspaceID: "w1", ParentThreadID: "thr_parent", Attention: "idle", State: "idle", Title: "subagent"},
	}})
	h.openSession()
	h.step(ctrlSpace())
	h.step(keyPress(t, "down"))

	// Send live thread.plan_updated notification for the selected thread.
	h.event(ports.Event{
		Kind:     ports.EventPlanUpdated,
		ThreadID: "thr_parent",
		PlanSteps: []ports.PlanStep{
			{ID: "s1", Title: "Inspect code", Status: "done"},
			{ID: "s2", Title: "Apply patch", Status: "in_progress"},
		},
	})

	view := h.m.View().Content
	if !strings.Contains(view, "plan 1/2:") || !strings.Contains(view, "[x] Inspect code") || !strings.Contains(view, "[~] Apply patch") {
		t.Fatalf("expected live plan strip in TUI view:\n%s", view)
	}
	parentRow := threadRow(view, "thr_parent")
	if !strings.Contains(parentRow, "subagents:1") {
		t.Fatalf("expected parent row to show subagents:1, got %q\nview:\n%s", parentRow, view)
	}
	childRow := threadRow(view, "thr_sub")
	if !strings.Contains(childRow, "↳") {
		t.Fatalf("expected child subagent row to carry ↳ indicator, got %q", childRow)
	}

	// Live streaming activity on a subagent must display "working" instead of stale "idle"
	// from the last thread.list snapshot.
	h.event(ports.Event{
		Kind:       ports.EventToolCall,
		ThreadID:   "thr_sub",
		ToolCallID: "tc_sub_1",
		Tool:       "read_file",
		Status:     "pending",
	})
	childRow = threadRow(h.m.View().Content, "thr_sub")
	if strings.Contains(childRow, " · idle · ") || !strings.Contains(childRow, " · working · ") {
		t.Fatalf("running subagent row should show working instead of stale idle, got %q", childRow)
	}
}
