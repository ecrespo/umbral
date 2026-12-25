package threadstore

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/store"
)

func open(t *testing.T) *Store {
	t.Helper()
	db, err := store.Open(t.Context(), store.Options{Path: filepath.Join(t.TempDir(), "umbral.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	s, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func thread(t *testing.T, s *Store, budget int64) domain.Thread {
	t.Helper()
	th := domain.Thread{
		ID: store.NewID(store.PrefixThread), Mode: secdomain.ModeNormal, ModelClass: "code", Cwd: "/w",
		State: domain.StateIdle, AttentionState: "idle", MaxSteps: 50, BudgetTokens: budget, CreatedAt: 1, UpdatedAt: 1,
	}
	if err := s.CreateThread(t.Context(), th); err != nil {
		t.Fatal(err)
	}
	return th
}

func userMessage(th domain.Thread, clientID string) domain.Message {
	return domain.Message{
		ID: store.NewID(store.PrefixMessage), ThreadID: th.ID, TurnID: "trn_1", Role: domain.RoleUser,
		Content: "hi", ClientMsgID: clientID, CreatedAt: 2,
		Attachments: []domain.Attachment{{Kind: "file", Ref: "a.go", Bytes: 10}},
	}
}

func TestBeginTurnPersistsAndGuards_REQ_AGT_015(t *testing.T) {
	s := open(t)
	th := thread(t, s, 1000)
	ctx := t.Context()
	first := userMessage(th, "01J9Z3K8T2QH6W4V5X7Y8Z9A0B")
	_, running, err := s.BeginTurn(ctx, first, false, 0, 3)
	if err != nil || running.State != domain.StateRunning || running.Mode != secdomain.ModeNormal {
		t.Fatalf("BeginTurn returns the thread it read: %+v %v", running, err)
	}
	got, _ := s.Thread(ctx, th.ID)
	if got.State != domain.StateRunning || got.AttentionState != "working" {
		t.Fatalf("thread after BeginTurn: %+v", got)
	}
	// The same client id, even while running, returns the original.
	orig, _, err := s.BeginTurn(ctx, userMessage(th, first.ClientMsgID), false, 0, 4)
	if !errors.Is(err, ports.ErrDuplicate) || orig.ID != first.ID || orig.TurnID != "trn_1" {
		t.Fatalf("duplicate: %+v %v", orig, err)
	}
	// Another message while running conflicts.
	if _, _, err := s.BeginTurn(ctx, userMessage(th, ""), false, 0, 4); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("while running: %v", err)
	}
	if err := s.FinishTurn(ctx, th.ID, domain.StateIdle, false, domain.Usage{InTokens: 900, OutTokens: 100, CostMicroUSD: 42}, 5); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Thread(ctx, th.ID)
	if got.State != domain.StateIdle || got.TokensUsed != 1000 || got.CostMicroUSD != 42 || got.AttentionState != "done" {
		t.Fatalf("thread after the turn: %+v", got)
	}
	if _, _, err := s.BeginTurn(ctx, userMessage(th, ""), false, 0, 6); !errors.Is(err, domain.ErrBudgetExceeded) {
		t.Fatalf("past the budget: %v", err)
	}
	// The cost cap is checked in the same transaction (delta `2026-10-cost-cap`): the thread has
	// spent 42 micro-USD, so a cap of 42 is reached and one of 43 is not; the token budget above
	// already refuses, so the cap is checked on a thread with tokens left.
	fresh := thread(t, s, 1<<30)
	if _, _, err := s.BeginTurn(ctx, userMessage(fresh, ""), false, 0, 7); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishTurn(ctx, fresh.ID, domain.StateIdle, false, domain.Usage{InTokens: 1, CostMicroUSD: 42}, 7); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.BeginTurn(ctx, userMessage(fresh, ""), false, 42, 8); !errors.Is(err, domain.ErrBudgetExceeded) {
		t.Fatalf("at the cost cap: %v", err)
	}
	if _, _, err := s.BeginTurn(ctx, userMessage(fresh, ""), false, 43, 8); err != nil {
		t.Fatalf("under the cost cap: %v", err)
	}
	if _, _, err := s.BeginTurn(ctx, domain.Message{ID: store.NewID(store.PrefixMessage), ThreadID: "thr_nope", TurnID: "t", Role: domain.RoleUser}, false, 0, 7); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown thread: %v", err)
	}
	msgs, _ := s.Messages(ctx, th.ID)
	if len(msgs) != 1 || msgs[0].Attachments[0].Ref != "a.go" || msgs[0].ClientMsgID != first.ClientMsgID {
		t.Fatalf("messages %+v", msgs)
	}
}

func TestMessagesAndToolCallsRoundTrip_REQ_AGT_011(t *testing.T) {
	s := open(t)
	th := thread(t, s, 1000)
	ctx := t.Context()
	am := domain.Message{ID: store.NewID(store.PrefixMessage), ThreadID: th.ID, TurnID: "trn_1", Role: domain.RoleAssistant, Content: "hel", CreatedAt: 2}
	if err := s.AppendMessage(ctx, am); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendContent(ctx, am.ID, "lo"); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendContent(ctx, "msg_missing", "x"); err == nil {
		t.Fatal("appending to a missing message must fail")
	}
	c := domain.ToolCall{
		ID: store.NewID(store.PrefixToolCall), ThreadID: th.ID, MessageID: am.ID, Tool: "fetch_url",
		Risk: "Network", Args: json.RawMessage(`{"url":"https://x"}`), Status: domain.ToolPending, StartedAt: 3,
	}
	if err := s.SaveToolCall(ctx, c); err != nil {
		t.Fatal(err)
	}
	end := int64(4)
	c.Status, c.Result, c.ResultSummary, c.Tainted, c.EndedAt = domain.ToolOK, "<html>", "200 OK", true, &end
	if err := s.SaveToolCall(ctx, c); err != nil {
		t.Fatal(err)
	}
	later := domain.Message{ID: store.NewID(store.PrefixMessage), ThreadID: th.ID, TurnID: "trn_1", Role: domain.RoleUser, Content: "next", CreatedAt: 2}
	if err := s.AppendMessage(ctx, later); err != nil {
		t.Fatal(err)
	}
	msgs, _ := s.Messages(ctx, th.ID)
	calls, _ := s.ToolCalls(ctx, th.ID)
	if len(msgs) != 2 || msgs[0].Content != "hello" || msgs[1].Content != "next" {
		t.Fatalf("messages %+v", msgs)
	}
	if len(calls) != 1 || calls[0].Status != domain.ToolOK || calls[0].Result != "<html>" || !calls[0].Tainted ||
		calls[0].ResultSummary != "200 OK" || *calls[0].EndedAt != 4 || string(calls[0].Args) != `{"url":"https://x"}` {
		t.Fatalf("calls %+v", calls)
	}
}

func TestUpdateThreadRefusesAModeChangeDuringATurn_REQ_AGT_010(t *testing.T) {
	s := open(t)
	th := thread(t, s, 1000)
	ctx := t.Context()
	model, title := "ollama/b", "renamed"
	got, err := s.UpdateThread(ctx, th.ID, domain.UpdateParams{Model: &model, Title: &title}, 9)
	if err != nil || got.Model != model || got.Title != title || got.UpdatedAt != 9 {
		t.Fatalf("update %+v %v", got, err)
	}
	if _, _, err := s.BeginTurn(ctx, userMessage(th, ""), false, 0, 10); err != nil {
		t.Fatal(err)
	}
	ask := secdomain.ModeAsk
	if _, err := s.UpdateThread(ctx, th.ID, domain.UpdateParams{Mode: &ask}, 11); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("mode during a turn: %v", err)
	}
	if _, err := s.UpdateThread(ctx, th.ID, domain.UpdateParams{Model: &model}, 11); err != nil {
		t.Fatalf("a model change during a turn is allowed (it applies next turn): %v", err)
	}
	if _, err := s.UpdateThread(ctx, "thr_nope", domain.UpdateParams{Mode: &ask}, 11); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown thread: %v", err)
	}
}

func TestThreadsListLeavesOutEphemeral_REQ_AGT_001(t *testing.T) {
	s := open(t)
	kept := thread(t, s, 10)
	eph := domain.Thread{
		ID: store.NewID(store.PrefixThread), Mode: secdomain.ModeAsk, ModelClass: "code", Cwd: "/w",
		State: domain.StateIdle, AttentionState: "idle", Ephemeral: true, MaxSteps: 5, BudgetTokens: 10, CreatedAt: 1, UpdatedAt: 1,
	}
	if err := s.CreateThread(t.Context(), eph); err != nil {
		t.Fatal(err)
	}
	list, err := s.Threads(t.Context())
	if err != nil || len(list) != 1 || list[0].ID != kept.ID {
		t.Fatalf("list %+v %v", list, err)
	}
	if _, err := s.Thread(t.Context(), "thr_missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func TestRulesAreTheThreadsAndTheGlobalOnes_REQ_AGT_014(t *testing.T) {
	s := open(t)
	a, b := thread(t, s, 10), thread(t, s, 10)
	for _, row := range []struct {
		thread any
		tool   string
	}{{nil, "run_command"}, {a.ID, "write_file"}, {b.ID, "fetch_url"}} {
		if _, err := s.db.ExecContext(t.Context(), `INSERT INTO policy_rules(thread_id, tool, pattern, decision, source, created_at)
			VALUES (?, ?, 'go test*', 'allow', 'user_decision', 1)`, row.thread, row.tool); err != nil {
			t.Fatal(err)
		}
	}
	rules, err := s.Rules(t.Context(), a.ID)
	if err != nil || len(rules) != 2 || rules[0].Tool != "run_command" || rules[0].ThreadID != "" ||
		rules[1].ThreadID != a.ID || rules[1].Decision != secdomain.VerdictAllow || rules[1].Pattern != "go test*" {
		t.Fatalf("rules %+v %v", rules, err)
	}
}

func TestApprovalsRoundTrip_REQ_AGT_004(t *testing.T) {
	s := open(t)
	th := thread(t, s, 1000)
	ctx := t.Context()
	if _, _, err := s.BeginTurn(ctx, userMessage(th, ""), false, 0, 2); err != nil {
		t.Fatal(err)
	}
	am := domain.Message{ID: store.NewID(store.PrefixMessage), ThreadID: th.ID, TurnID: "trn_1", Role: domain.RoleAssistant, CreatedAt: 3}
	if err := s.AppendMessage(ctx, am); err != nil {
		t.Fatal(err)
	}
	call := domain.ToolCall{
		ID: store.NewID(store.PrefixToolCall), ThreadID: th.ID, MessageID: am.ID, Tool: "run_command",
		Risk: "Exec", Args: json.RawMessage(`{"command":"make"}`), Status: domain.ToolPending, StartedAt: 3,
	}
	if err := s.SaveToolCall(ctx, call); err != nil {
		t.Fatal(err)
	}
	a := domain.Approval{
		ID: store.NewID(store.PrefixApproval), ThreadID: th.ID, ToolCallID: call.ID, Tool: "run_command",
		Risk: "Exec", Reason: "policy", Summary: "make", Diff: "", State: domain.ApprovalPending, CreatedAt: 4,
	}
	if err := s.RequestApproval(ctx, a); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Thread(ctx, th.ID)
	if got.State != domain.StateAwaitingApproval || got.AttentionState != "blocked" {
		t.Fatalf("thread while waiting %+v", got)
	}
	pending, _ := s.Approvals(ctx, "", false)
	if len(pending) != 1 || pending[0].ID != a.ID || pending[0].DecidedAt != nil {
		t.Fatalf("pending %+v", pending)
	}
	rule := &secdomain.Rule{ThreadID: th.ID, Tool: "run_command", Pattern: "make", Decision: secdomain.VerdictAllow, Source: secdomain.RuleSourceUser}
	decided, err := s.DecideApproval(ctx, a.ID, domain.ApprovalApproved, domain.ScopeThread, rule, 5)
	if err != nil || decided.State != domain.ApprovalApproved || decided.Scope != domain.ScopeThread || *decided.DecidedAt != 5 {
		t.Fatalf("decide %+v %v", decided, err)
	}
	if got, _ := s.Thread(ctx, th.ID); got.State != domain.StateRunning {
		t.Fatalf("the thread did not resume: %s", got.State)
	}
	if rules, _ := s.Rules(ctx, th.ID); len(rules) != 1 || rules[0].Pattern != "make" {
		t.Fatalf("rules %+v", rules)
	}
	if _, err := s.DecideApproval(ctx, a.ID, domain.ApprovalDenied, domain.ScopeOnce, nil, 6); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("a second decision: %v", err)
	}
	if _, err := s.Approval(ctx, "apr_nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
	if pending, _ := s.Approvals(ctx, "", false); len(pending) != 0 {
		t.Fatalf("still pending %+v", pending)
	}
	if all, _ := s.Approvals(ctx, th.ID, true); len(all) != 1 {
		t.Fatalf("all %+v", all)
	}
	if other, _ := s.Approvals(ctx, "thr_other", true); len(other) != 0 {
		t.Fatalf("another thread's %+v", other)
	}
	// Direct SSH approval keeps Reason within the SQLite CHECK enum and carries [SSH: host] in Summary (REQ-RMT-008).
	sshCall := domain.ToolCall{
		ID: store.NewID(store.PrefixToolCall), ThreadID: th.ID, MessageID: am.ID, Tool: "run_command",
		Risk: "Exec", Args: json.RawMessage(`{"command":"hostname"}`), Status: domain.ToolPending, StartedAt: 7,
	}
	if err := s.SaveToolCall(ctx, sshCall); err != nil {
		t.Fatal(err)
	}
	badSSH := domain.Approval{
		ID: store.NewID(store.PrefixApproval), ThreadID: th.ID, ToolCallID: sshCall.ID, Tool: "run_command",
		Risk: "Exec", Reason: "[SSH: prod-api] policy", Summary: "hostname", State: domain.ApprovalPending, CreatedAt: 7,
	}
	if err := s.RequestApproval(ctx, badSSH); err == nil {
		t.Fatal("expected SQLite CHECK constraint to reject non-enum reason '[SSH: prod-api] policy'")
	}
	goodSSH := domain.Approval{
		ID: store.NewID(store.PrefixApproval), ThreadID: th.ID, ToolCallID: sshCall.ID, Tool: "run_command",
		Risk: "Exec", Reason: "policy", Summary: "[SSH: prod-api] hostname", State: domain.ApprovalPending, CreatedAt: 7,
	}
	if err := s.RequestApproval(ctx, goodSSH); err != nil {
		t.Fatalf("RequestApproval with SQLite-safe reason and SSH summary badge failed: %v", err)
	}
}

// TestTurnStatusReadsTheThreadAndItsLatestTurn: one query answers what a wait pins — the
// thread's state, its attention state and its latest user message's turn.
func TestTurnStatusReadsTheThreadAndItsLatestTurn(t *testing.T) {
	s := open(t)
	th := thread(t, s, 100000)
	ctx := t.Context()
	st, err := s.TurnStatus(ctx, th.ID)
	if err != nil || st.State != domain.StateIdle || st.Attention != "idle" || st.TurnID != "" {
		t.Fatalf("before a turn: %+v %v", st, err)
	}
	first := userMessage(th, "")
	if _, _, err := s.BeginTurn(ctx, first, false, 0, 3); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishTurn(ctx, th.ID, domain.StateIdle, false, domain.Usage{}, 4); err != nil {
		t.Fatal(err)
	}
	second := userMessage(th, "")
	second.TurnID, second.CreatedAt = "trn_2", 5
	if _, _, err := s.BeginTurn(ctx, second, false, 0, 5); err != nil {
		t.Fatal(err)
	}
	st, err = s.TurnStatus(ctx, th.ID)
	if err != nil || st.State != domain.StateRunning || st.Attention != "working" || st.TurnID != "trn_2" {
		t.Fatalf("during the second turn: %+v %v", st, err)
	}
	if _, err := s.TurnStatus(ctx, "thr_nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown thread: %v", err)
	}
}

// TestSeenAndViewedEnds_REQ_AGT_016: a turn's end writes `done` unless a client views the
// thread, when it writes `idle` and seen_at; MarkSeen moves `done` to `idle` and records
// seen_at, and changes nothing else.
func TestSeenAndViewedEnds_REQ_AGT_016(t *testing.T) {
	s := open(t)
	th := thread(t, s, 1000)
	ctx := t.Context()
	seenAt := func() *int64 {
		t.Helper()
		var at *int64
		if err := s.db.QueryRowContext(ctx, `SELECT seen_at FROM threads WHERE id = ?`, th.ID).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	attention := func() string {
		t.Helper()
		got, err := s.Thread(ctx, th.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got.AttentionState
	}

	if changed, err := s.MarkSeen(ctx, th.ID, 5); err != nil || changed {
		t.Fatalf("MarkSeen on an idle thread: changed %v, %v", changed, err)
	}
	if at := seenAt(); at == nil || *at != 5 {
		t.Fatalf("seen_at = %v, want 5", at)
	}

	if _, _, err := s.BeginTurn(ctx, userMessage(th, ""), false, 0, 6); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishTurn(ctx, th.ID, domain.StateIdle, false, domain.Usage{}, 7); err != nil {
		t.Fatal(err)
	}
	if got := attention(); got != "done" {
		t.Fatalf("an end nobody views: %q, want done", got)
	}
	if at := seenAt(); *at != 5 {
		t.Fatalf("an end nobody views moved seen_at to %d", *at)
	}
	if changed, err := s.MarkSeen(ctx, th.ID, 8); err != nil || !changed {
		t.Fatalf("MarkSeen on a done thread: changed %v, %v", changed, err)
	}
	if got := attention(); got != "idle" {
		t.Fatalf("after MarkSeen: %q, want idle", got)
	}

	msg := userMessage(th, "")
	msg.TurnID = "trn_2"
	if _, _, err := s.BeginTurn(ctx, msg, false, 0, 9); err != nil {
		t.Fatal(err)
	}
	if changed, err := s.MarkSeen(ctx, th.ID, 10); err != nil || changed {
		t.Fatalf("MarkSeen on a working thread: changed %v, %v", changed, err)
	}
	if got := attention(); got != "working" {
		t.Fatalf("MarkSeen moved a working thread to %q", got)
	}
	if err := s.FinishTurn(ctx, th.ID, domain.StateIdle, true, domain.Usage{}, 11); err != nil {
		t.Fatal(err)
	}
	if got := attention(); got != "idle" {
		t.Fatalf("an end a client views: %q, want idle", got)
	}
	if at := seenAt(); *at != 11 {
		t.Fatalf("an end a client views left seen_at %d, want 11", *at)
	}

	if _, err := s.MarkSeen(ctx, "thr_nope", 12); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("MarkSeen on an unknown thread: %v", err)
	}
}

// TestAThreadKeepsItsWorkspaceAndWorktree_REQ_ORC_003: a thread stores the workspace it was
// created in and its latest worktree, a workspace lists its threads oldest first, an unknown
// workspace is refused by its foreign key, and a deleted thread is gone.
func TestAThreadKeepsItsWorkspaceAndWorktree_REQ_ORC_003(t *testing.T) {
	s := open(t)
	ctx := t.Context()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO workspaces(id, label, cwd, created_at) VALUES ('w1', 'one', '/w', 1)`); err != nil {
		t.Fatal(err)
	}
	mk := func(ws string, at int64) domain.Thread {
		th := domain.Thread{
			ID: store.NewID(store.PrefixThread), Mode: secdomain.ModeNormal, ModelClass: "code", Cwd: "/w",
			State: domain.StateIdle, AttentionState: "idle", MaxSteps: 50, BudgetTokens: 1, CreatedAt: at, UpdatedAt: at,
			WorkspaceID: ws,
		}
		if err := s.CreateThread(ctx, th); err != nil {
			t.Fatal(err)
		}
		return th
	}
	later := mk("w1", 20)
	earlier := mk("w1", 10)
	mk("", 5)
	if err := s.CreateThread(ctx, domain.Thread{
		ID: store.NewID(store.PrefixThread), Mode: secdomain.ModeNormal,
		ModelClass: "code", Cwd: "/w", State: domain.StateIdle, AttentionState: "idle", MaxSteps: 1, BudgetTokens: 1,
		WorkspaceID: "w9",
	}); err == nil {
		t.Error("a thread in an unknown workspace was stored")
	}
	got, err := s.ThreadsInWorkspace(ctx, "w1")
	if err != nil || len(got) != 2 || got[0].ID != earlier.ID || got[1].ID != later.ID || got[0].WorkspaceID != "w1" {
		t.Fatalf("ThreadsInWorkspace = %+v, %v", got, err)
	}

	if _, err := s.db.ExecContext(ctx, `INSERT INTO worktrees(id, thread_id, repo_root, repo_id, base_commit, origin_branch,
		branch, path, created_at, updated_at) VALUES ('wtr_1', ?, '/r', '0123456789abcdef', 'abc', 'main', 'b', '/p', 1, 1)`, later.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetWorktree(ctx, later.ID, "wtr_1", 30); err != nil {
		t.Fatal(err)
	}
	if th, _ := s.Thread(ctx, later.ID); th.WorktreeID != "wtr_1" || th.UpdatedAt != 30 {
		t.Fatalf("after SetWorktree: %+v", th)
	}
	if err := s.SetWorktree(ctx, "thr_none", "wtr_1", 30); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("SetWorktree of an unknown thread: %v", err)
	}
	if err := s.DeleteThread(ctx, earlier.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Thread(ctx, earlier.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a deleted thread: %v", err)
	}
}

// TestQueuedRoundTrips_REQ_ORC_002: a turn begun held reads queued until Dequeue, and a turn's
// end clears it too — a held turn cancelled ends without ever being dequeued.
func TestQueuedRoundTrips_REQ_ORC_002(t *testing.T) {
	s := open(t)
	ctx := t.Context()
	th := thread(t, s, 1000)
	if _, running, err := s.BeginTurn(ctx, userMessage(th, ""), true, 0, 2); err != nil || !running.Queued {
		t.Fatalf("BeginTurn held: queued=%v %v", running.Queued, err)
	}
	if got, _ := s.Thread(ctx, th.ID); !got.Queued || got.State != domain.StateRunning || got.AttentionState != "working" {
		t.Fatalf("a held turn's thread: %+v", got)
	}
	if err := s.Dequeue(ctx, th.ID, 3); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Thread(ctx, th.ID); got.Queued || got.State != domain.StateRunning {
		t.Fatalf("after Dequeue: %+v", got)
	}
	if err := s.FinishTurn(ctx, th.ID, domain.StateIdle, false, domain.Usage{}, 4); err != nil {
		t.Fatal(err)
	}

	other := thread(t, s, 1000)
	if _, _, err := s.BeginTurn(ctx, userMessage(other, ""), true, 0, 5); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishTurn(ctx, other.ID, domain.StateStopped, false, domain.Usage{}, 6); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Thread(ctx, other.ID); got.Queued || got.State != domain.StateStopped {
		t.Fatalf("a held turn cancelled: %+v", got)
	}
}

// TestFullAutoFollowsTheWorktreeRow_REQ_ORC_004: thread.update's full-auto sets the flag only
// while the thread's worktree row is active, in the same write, and leaves the thread's own
// mode; any other mode sets the mode and clears the flag. The flag reads back as FullAuto.
func TestFullAutoFollowsTheWorktreeRow_REQ_ORC_004(t *testing.T) {
	s := open(t)
	ctx := t.Context()
	th := thread(t, s, 1000)
	full := secdomain.ModeFullAuto
	if _, err := s.UpdateThread(ctx, th.ID, domain.UpdateParams{Mode: &full}, 2); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("full-auto without a worktree row: %v, want a validation error", err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO worktrees(id, thread_id, repo_root, repo_id, base_commit, origin_branch,
		branch, path, created_at, updated_at) VALUES ('wtr_1', ?, '/r', '0123456789abcdef', 'abc', 'main', 'b', '/p', 1, 1)`, th.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetWorktree(ctx, th.ID, "wtr_1", 3); err != nil {
		t.Fatal(err)
	}
	got, err := s.UpdateThread(ctx, th.ID, domain.UpdateParams{Mode: &full}, 4)
	if err != nil || !got.FullAuto || got.Mode != th.Mode {
		t.Fatalf("full-auto with an active worktree: %+v, %v; want the flag beside mode %s", got, err, th.Mode)
	}
	ask := secdomain.ModeAsk
	if got, err = s.UpdateThread(ctx, th.ID, domain.UpdateParams{Mode: &ask}, 5); err != nil || got.FullAuto || got.Mode != ask {
		t.Fatalf("leaving full-auto for ask: %+v, %v", got, err)
	}
	if _, err := s.UpdateThread(ctx, th.ID, domain.UpdateParams{Mode: &full}, 6); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE worktrees SET state = 'merged' WHERE id = 'wtr_1'`); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.Thread(ctx, th.ID); got.FullAuto || got.Mode != ask {
		t.Fatalf("after the merge: %+v, want the flag cleared and mode ask", got)
	}
	if _, err := s.UpdateThread(ctx, th.ID, domain.UpdateParams{Mode: &full}, 7); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("full-auto with a merged worktree: %v, want a validation error", err)
	}
}

// TestAThreadsNetworkProfileIsRecorded_REQ_ACP_007: a thread starts with an open network, its
// agent's launch records whether it was confined, and nothing but the two values is stored.
func TestAThreadsNetworkProfileIsRecorded_REQ_ACP_007(t *testing.T) {
	s := open(t)
	th := thread(t, s, 0)
	got, err := s.Thread(t.Context(), th.ID)
	if err != nil || got.NetworkProfile != domain.NetworkOpen {
		t.Fatalf("a new thread's network profile is %q (%v), want %q", got.NetworkProfile, err, domain.NetworkOpen)
	}
	if err := s.SetNetworkProfile(t.Context(), th.ID, domain.NetworkConfined); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Thread(t.Context(), th.ID); err != nil || got.NetworkProfile != domain.NetworkConfined {
		t.Errorf("after confining, %q (%v)", got.NetworkProfile, err)
	}
	if err := s.SetNetworkProfile(t.Context(), th.ID, "sometimes"); err == nil {
		t.Error("a value the column does not know was stored")
	}
	if err := s.SetNetworkProfile(t.Context(), "thr_missing", domain.NetworkOpen); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("an unknown thread: %v, want ErrNotFound", err)
	}
}
