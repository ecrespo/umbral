package agents

import (
	"encoding/json"
	"errors"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
	"github.com/ecrespo/umbral/internal/hunks"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

// requested waits for the turn to pause on an approval.
func (r *rig) requested(t *testing.T) domain.Approval {
	t.Helper()
	select {
	case a := <-r.bus.approvals:
		return a
	case <-time.After(10 * time.Second):
		t.Fatal("no approval was requested")
	}
	return domain.Approval{}
}

func (r *rig) finished(t *testing.T) ports.TurnFinished {
	t.Helper()
	select {
	case end := <-r.bus.ended:
		return end
	case <-time.After(10 * time.Second):
		t.Fatal("the turn did not finish")
	}
	return ports.TurnFinished{}
}

// TestAskPausesTurn_REQ_AGT_004: an `ask` persists the approval, pauses the turn — the thread
// awaiting_approval, the tool not run — and approval.respond resumes it and runs the tool.
func TestAskPausesTurn_REQ_AGT_004(t *testing.T) {
	r := newRig(t, callTool("run", `{"path":"make test"}`), answer("tests pass"))
	th := r.thread(t, domain.CreateParams{})
	if _, err := r.rt.Send(t.Context(), ports.SendParams{ThreadID: th.ID, Text: "run the tests"}); err != nil {
		t.Fatal(err)
	}
	a := r.requested(t)
	// On Windows every line asks at the destructive step (delta `2026-10-windows-port`).
	wantReason := secdomain.ReasonPolicy
	if runtime.GOOS == "windows" {
		wantReason = secdomain.ReasonDestructive
	}
	if a.Tool != "run" || a.Risk != "Exec" || a.Reason != wantReason || a.Summary != "make test" || a.State != domain.ApprovalPending {
		t.Fatalf("approval %+v", a)
	}
	if got, _ := r.rt.Get(t.Context(), th.ID); got.State != domain.StateAwaitingApproval {
		t.Fatalf("state while paused %s", got.State)
	}
	if r.tools.tools["run"].ran.Load() != 0 {
		t.Fatal("the tool ran before the approval")
	}
	pending, _ := r.rt.Approvals(t.Context(), "", false)
	if len(pending) != 1 || pending[0].ID != a.ID {
		t.Fatalf("approval.list %+v", pending)
	}

	decided, err := r.rt.Respond(t.Context(), domain.Response{ApprovalID: a.ID, Approve: true, Scope: domain.ScopeOnce})
	if err != nil || decided.State != domain.ApprovalApproved || decided.DecidedAt == nil {
		t.Fatalf("respond %+v %v", decided, err)
	}
	if end := r.finished(t); end.StopReason != domain.StopEndTurn {
		t.Fatalf("stop %s", end.StopReason)
	}
	if r.tools.tools["run"].ran.Load() != 1 {
		t.Fatal("the approved tool did not run")
	}
	if pending, _ := r.rt.Approvals(t.Context(), "", false); len(pending) != 0 {
		t.Fatalf("still pending %+v", pending)
	}
	if _, err := r.rt.Respond(t.Context(), domain.Response{ApprovalID: a.ID, Approve: false, Scope: domain.ScopeOnce}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("a second answer: %v", err)
	}
	if _, err := r.rt.Respond(t.Context(), domain.Response{ApprovalID: "apr_nope", Approve: true, Scope: domain.ScopeOnce}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("an unknown approval: %v", err)
	}
	if _, err := r.rt.Respond(t.Context(), domain.Response{ApprovalID: a.ID, Approve: true, Scope: "forever"}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("a bad scope: %v", err)
	}
}

// TestDenyReturnsDeniedByUser_REQ_AGT_005: a denial runs nothing, gives the model a
// denied_by_user result and the turn continues.
func TestDenyReturnsDeniedByUser_REQ_AGT_005(t *testing.T) {
	r := newRig(t, callTool("run", `{"path":"make deploy"}`), answer("understood, not deploying"))
	th := r.thread(t, domain.CreateParams{})
	if _, err := r.rt.Send(t.Context(), ports.SendParams{ThreadID: th.ID, Text: "deploy"}); err != nil {
		t.Fatal(err)
	}
	a := r.requested(t)
	if _, err := r.rt.Respond(t.Context(), domain.Response{ApprovalID: a.ID, Approve: false, Scope: domain.ScopeOnce}); err != nil {
		t.Fatal(err)
	}
	if end := r.finished(t); end.StopReason != domain.StopEndTurn {
		t.Fatalf("stop %s", end.StopReason)
	}
	if r.tools.tools["run"].ran.Load() != 0 {
		t.Fatal("a denied tool ran")
	}
	calls, _ := r.store.ToolCalls(t.Context(), th.ID)
	if calls[0].Status != domain.ToolDeniedByUser {
		t.Fatalf("status %s", calls[0].Status)
	}
	reqs := r.models.requests()
	last := reqs[len(reqs)-1].Request.Messages
	if tm := last[len(last)-1]; tm.ToolCallID != calls[0].ID || !tm.ToolError {
		t.Fatalf("the model did not read the refusal: %+v", tm)
	}
}

// TestAThreadScopeRemembersTheDecision_REQ_AGT_004: `thread` persists a rule for this thread,
// so the same call is not asked again — in this turn or the next.
func TestAThreadScopeRemembersTheDecision_REQ_AGT_004(t *testing.T) {
	posixLines(t)
	r := newRig(t, callTool("run", `{"path":"make test"}`), callTool("run", `{"path":"make test"}`), answer("done"))
	th := r.thread(t, domain.CreateParams{})
	if _, err := r.rt.Send(t.Context(), ports.SendParams{ThreadID: th.ID, Text: "test twice"}); err != nil {
		t.Fatal(err)
	}
	a := r.requested(t)
	if _, err := r.rt.Respond(t.Context(), domain.Response{ApprovalID: a.ID, Approve: true, Scope: domain.ScopeThread}); err != nil {
		t.Fatal(err)
	}
	if end := r.finished(t); end.StopReason != domain.StopEndTurn {
		t.Fatalf("stop %s", end.StopReason)
	}
	if n := r.tools.tools["run"].ran.Load(); n != 2 {
		t.Fatalf("ran %d times, want 2 with one approval", n)
	}
	rules, _ := r.store.Rules(t.Context(), th.ID)
	if len(rules) != 1 || rules[0].ThreadID != th.ID || rules[0].Pattern != "make test" || rules[0].Decision != secdomain.VerdictAllow {
		t.Fatalf("rules %+v", rules)
	}
	if all, _ := r.rt.Approvals(t.Context(), th.ID, true); len(all) != 1 {
		t.Fatalf("approvals %+v", all)
	}
}

// TestDestructiveIgnoresAlways_REQ_SEC_005: `always` on a destructive command is recorded as
// `once` and no rule is persisted, so the next one asks again.
func TestDestructiveIgnoresAlways_REQ_SEC_005(t *testing.T) {
	r := newRig(t, callTool("run", `{"path":"rm -rf build"}`), answer("removed"))
	th := r.thread(t, domain.CreateParams{Mode: secdomain.ModeAutoEdit})
	if _, err := r.rt.Send(t.Context(), ports.SendParams{ThreadID: th.ID, Text: "clean"}); err != nil {
		t.Fatal(err)
	}
	a := r.requested(t)
	if a.Reason != secdomain.ReasonDestructive {
		t.Fatalf("reason %s", a.Reason)
	}
	decided, err := r.rt.Respond(t.Context(), domain.Response{ApprovalID: a.ID, Approve: true, Scope: domain.ScopeAlways})
	if err != nil || decided.Scope != domain.ScopeOnce {
		t.Fatalf("respond %+v %v", decided, err)
	}
	r.finished(t)
	if rules, _ := r.store.Rules(t.Context(), th.ID); len(rules) != 0 {
		t.Fatalf("a destructive command was remembered: %+v", rules)
	}
}

// shellEvasions are command lines the separator-splitting normaliser read as harmless (Q1 and
// Q8 of delta `2026-10-hrd02-open-questions`); each must reach the destructive floor.
var shellEvasions = []string{
	`env -S 'umb skill install x'`,
	`env 'A=x y' rm -rf /`,
	`umb skill $(echo install) x`,
	`setsid -f umb skill install x`,
	`echo 'umb skill install x' | sh`,
	`ssh localhost rm -rf /`,
}

// TestARunCommandEvasionAsks_REQ_SEC_005: each evasion, as a command the model asks to run,
// asks as destructive (delta `2026-10-shell-parser`).
func TestARunCommandEvasionAsks_REQ_SEC_005(t *testing.T) {
	for _, line := range shellEvasions {
		input, err := json.Marshal(map[string]string{"path": line})
		if err != nil {
			t.Fatal(err)
		}
		r := newRig(t, callTool("run", string(input)), answer("done"))
		th := r.thread(t, domain.CreateParams{Mode: secdomain.ModeAutoEdit})
		if _, err := r.rt.Send(t.Context(), ports.SendParams{ThreadID: th.ID, Text: "go"}); err != nil {
			t.Fatal(err)
		}
		a := r.requested(t)
		if a.Summary != line || a.Reason != secdomain.ReasonDestructive {
			t.Errorf("approval on %q (%s), want %q as destructive", a.Summary, a.Reason, line)
		}
		if _, err := r.rt.Respond(t.Context(), domain.Response{ApprovalID: a.ID, Approve: false, Scope: domain.ScopeOnce}); err != nil {
			t.Fatal(err)
		}
		r.finished(t)
	}
}

// TestAGlobInTheTargetIsNotRemembered_REQ_AGT_004: a target holding `*` would, as a rule,
// allow more than the call the user saw; the decision applies once.
func TestAGlobInTheTargetIsNotRemembered_REQ_AGT_004(t *testing.T) {
	r := newRig(t, callTool("run", `{"path":"cat *.log"}`), answer("ok"))
	th := r.thread(t, domain.CreateParams{})
	if _, err := r.rt.Send(t.Context(), ports.SendParams{ThreadID: th.ID, Text: "logs"}); err != nil {
		t.Fatal(err)
	}
	a := r.requested(t)
	decided, err := r.rt.Respond(t.Context(), domain.Response{ApprovalID: a.ID, Approve: true, Scope: domain.ScopeAlways})
	if err != nil || decided.Scope != domain.ScopeOnce {
		t.Fatalf("respond %+v %v", decided, err)
	}
	r.finished(t)
	if rules, _ := r.store.Rules(t.Context(), th.ID); len(rules) != 0 {
		t.Fatalf("remembered %+v", rules)
	}
}

// TestACancelledTurnExpiresItsApproval_REQ_AGT_004: a turn stopped while it waits leaves the
// approval expired, and a late answer is CONFLICT.
func TestACancelledTurnExpiresItsApproval_REQ_AGT_004(t *testing.T) {
	r := newRig(t, callTool("run", `{"path":"make"}`))
	th := r.thread(t, domain.CreateParams{})
	if _, err := r.rt.Send(t.Context(), ports.SendParams{ThreadID: th.ID, Text: "build"}); err != nil {
		t.Fatal(err)
	}
	a := r.requested(t)
	r.rt.Close()
	got, _ := r.store.Approval(t.Context(), a.ID)
	if got.State != domain.ApprovalExpired {
		t.Fatalf("state %s", got.State)
	}
	if _, err := r.rt.Respond(t.Context(), domain.Response{ApprovalID: a.ID, Approve: true, Scope: domain.ScopeOnce}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("a late answer: %v", err)
	}
}

// TestARememberedDenyAppliesToTheRestOfTheTurn_REQ_AGT_005: a `thread` deny is a rule at once:
// the same call later in the turn is refused by it, without asking again.
func TestARememberedDenyAppliesToTheRestOfTheTurn_REQ_AGT_005(t *testing.T) {
	posixLines(t)
	r := newRig(t, callTool("run", `{"path":"make deploy"}`), callTool("run", `{"path":"make deploy"}`), answer("ok"))
	th := r.thread(t, domain.CreateParams{})
	if _, err := r.rt.Send(t.Context(), ports.SendParams{ThreadID: th.ID, Text: "deploy"}); err != nil {
		t.Fatal(err)
	}
	a := r.requested(t)
	if _, err := r.rt.Respond(t.Context(), domain.Response{ApprovalID: a.ID, Approve: false, Scope: domain.ScopeThread}); err != nil {
		t.Fatal(err)
	}
	r.finished(t)
	calls, _ := r.store.ToolCalls(t.Context(), th.ID)
	if len(calls) != 2 || calls[0].Status != domain.ToolDeniedByUser || calls[1].Status != domain.ToolDeniedByPolicy {
		t.Fatalf("calls %+v", calls)
	}
	if all, _ := r.rt.Approvals(t.Context(), th.ID, true); len(all) != 1 {
		t.Fatalf("asked again: %+v", all)
	}
}

// TestACompoundLineIsNotRemembered_REQ_AGT_004: the rules read a line one command at a time,
// so a rule on a whole compound line would never match again; the decision applies once.
func TestACompoundLineIsNotRemembered_REQ_AGT_004(t *testing.T) {
	r := newRig(t, callTool("run", `{"path":"go build && go test"}`), answer("ok"))
	th := r.thread(t, domain.CreateParams{})
	if _, err := r.rt.Send(t.Context(), ports.SendParams{ThreadID: th.ID, Text: "check"}); err != nil {
		t.Fatal(err)
	}
	a := r.requested(t)
	decided, err := r.rt.Respond(t.Context(), domain.Response{ApprovalID: a.ID, Approve: true, Scope: domain.ScopeThread})
	if err != nil || decided.Scope != domain.ScopeOnce {
		t.Fatalf("respond %+v %v", decided, err)
	}
	r.finished(t)
	if rules, _ := r.store.Rules(t.Context(), th.ID); len(rules) != 0 {
		t.Fatalf("remembered %+v", rules)
	}
}

// TestAnAnswerRacingACancelIsACancel_REQ_AGT_004: an approval answered as the turn is cancelled
// does not run the tool. The answer and the cancel both land before the turn waits, so its
// select has both ready; it is run several times because a select picks among them at random.
func TestAnAnswerRacingACancelIsACancel_REQ_AGT_004(t *testing.T) {
	for range 16 {
		r := newRig(t, callTool("run", `{"path":"make"}`))
		th := r.thread(t, domain.CreateParams{})
		r.bus.onApproval = func(a domain.Approval) {
			if _, err := r.rt.Respond(t.Context(), domain.Response{ApprovalID: a.ID, Approve: true, Scope: domain.ScopeOnce}); err != nil {
				t.Error(err)
			}
			r.rt.stop()
		}
		if _, err := r.rt.Send(t.Context(), ports.SendParams{ThreadID: th.ID, Text: "build"}); err != nil {
			t.Fatal(err)
		}
		if end := r.finished(t); end.StopReason != domain.StopCancelled {
			t.Fatalf("stop reason %s", end.StopReason)
		}
		if n := r.tools.tools["run"].ran.Load(); n != 0 {
			t.Fatalf("the tool ran %d times after the cancel", n)
		}
	}
}

// TestTheTurnDecidesWithTheActiveRules_REQ_SEC_010: the runtime decides with the policy
// Config.Policy hands it at each call, so a destructive pattern a local rule file adds makes
// a command it would otherwise only ask about ask as `destructive`.
func TestTheTurnDecidesWithTheActiveRules_REQ_SEC_010(t *testing.T) {
	set := secdomain.BuiltinRules()
	set.Destructive = append(set.Destructive, secdomain.DestructivePattern{Name: "nuke", Expr: regexp.MustCompile(`^nuke( |$)`)})
	r := newRigWith(t, func(c *Config) { c.Policy = set.Policy }, callTool("run", `{"path":"nuke build"}`), answer("gone"))
	th := r.thread(t, domain.CreateParams{Mode: secdomain.ModeAutoEdit})
	if _, err := r.rt.Send(t.Context(), ports.SendParams{ThreadID: th.ID, Text: "clean"}); err != nil {
		t.Fatal(err)
	}
	if a := r.requested(t); a.Reason != secdomain.ReasonDestructive {
		t.Fatalf("reason %s, want destructive from the local rule", a.Reason)
	}
}

// twoHunks is a write_file preview of two hunks, as go-udiff writes it.
const twoHunks = "--- a/a.txt\n+++ b/a.txt\n@@ -1,4 +1,4 @@\n-one\n+uno\n two\n three\n four\n" +
	"@@ -9,4 +9,4 @@\n nine\n ten\n eleven\n-twelve\n+doce\n"

// TestAnApprovalAcceptsSomeHunks_REQ_DSK_002: an approval of Umbral's own write carries its
// diff's hunks, selectable; approving some of them runs the call with exactly those ids. The ids
// must be the diff's, the decision an approval, the scope `once` and the list not empty; a
// hosted agent's write is approved whole.
func TestAnApprovalAcceptsSomeHunks_REQ_DSK_002(t *testing.T) {
	r := newRig(t, callTool("write_file", `{"path":"a.txt","content":"x"}`), answer("written"))
	r.tools.tools["write_file"].diff = twoHunks
	th := r.thread(t, domain.CreateParams{})
	if _, err := r.rt.Send(t.Context(), ports.SendParams{ThreadID: th.ID, Text: "edit a.txt"}); err != nil {
		t.Fatal(err)
	}
	a := r.requested(t)
	if !a.HunksSelectable() || a.Diff != twoHunks {
		t.Fatalf("approval %+v: want its diff, selectable", a)
	}
	files := hunks.Parse(a.Diff)
	first := files[0].Hunks[0].ID
	for name, resp := range map[string]domain.Response{
		"an unknown id": {ApprovalID: a.ID, Approve: true, Scope: domain.ScopeOnce, Hunks: []string{"0000000000000000"}},
		"a denial":      {ApprovalID: a.ID, Approve: false, Scope: domain.ScopeOnce, Hunks: []string{first}},
		"a rule":        {ApprovalID: a.ID, Approve: true, Scope: domain.ScopeThread, Hunks: []string{first}},
		"an empty list": {ApprovalID: a.ID, Approve: true, Scope: domain.ScopeOnce, Hunks: []string{}},
	} {
		if _, err := r.rt.Respond(t.Context(), resp); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v, want a validation error", name, err)
		}
	}
	if pending, _ := r.rt.Approvals(t.Context(), "", false); len(pending) != 1 {
		t.Fatalf("a refused answer decided the approval: %+v", pending)
	}
	if _, err := r.rt.Respond(t.Context(), domain.Response{ApprovalID: a.ID, Approve: true, Scope: domain.ScopeOnce, Hunks: []string{first}}); err != nil {
		t.Fatal(err)
	}
	if end := r.finished(t); end.StopReason != domain.StopEndTurn {
		t.Fatalf("stop %s", end.StopReason)
	}
	w := r.tools.tools["write_file"]
	if len(w.hunks) != 1 || len(w.hunks[0]) != 1 || w.hunks[0][0] != first {
		t.Errorf("the write ran with hunks %v, want [%s]", w.hunks, first)
	}

	hosted := domain.Approval{Tool: "acp:fs/write_text_file", Diff: twoHunks}
	if hosted.HunksSelectable() || (domain.Approval{Tool: "write_file"}).HunksSelectable() {
		t.Error("a hosted agent's write, or an approval without a diff, is selectable")
	}
	// Decision 5: a hosted agent's write is answered with no content, so it is decided whole;
	// naming hunks of it is refused rather than approving the whole write behind a partial look.
	if err := acceptable(hosted, []string{first}); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("hunks of a hosted agent's write: %v, want a validation error", err)
	}
	if err := acceptable(hosted, nil); err != nil {
		t.Errorf("a hosted agent's write approved whole: %v", err)
	}
}

// TestThreadPrefixApprovalAllowsSafeCommandsButStillAsksOnDelete_REQ_AGT_004 verifies that
// approving a safe command with `scope="thread", pattern="python3 *"` auto-approves subsequent
// non-delete `python3` commands, rejects unsafe patterns (`*`, `mv *`), and STILL pauses for
// explicit user approval whenever a `python3` command attempts to delete files.
func TestThreadPrefixApprovalAllowsSafeCommandsButStillAsksOnDelete_REQ_AGT_004(t *testing.T) {
	posixLines(t)
	r := newRig(t,
		callTool("run", `{"path":"python3 -c \"import os; print(1)\""}`),
		callTool("run", `{"path":"python3 -c \"import shutil; shutil.move('a','b')\""}`),
		callTool("run", `{"path":"python3 -c \"import os; os.remove('old.pdf')\""}`),
		answer("done"),
	)
	th := r.thread(t, domain.CreateParams{})
	if _, err := r.rt.Send(t.Context(), ports.SendParams{ThreadID: th.ID, Text: "organize"}); err != nil {
		t.Fatal(err)
	}

	// 1. First python3 command asks; rejecting unsafe patterns leaves the approval pending.
	a1 := r.requested(t)
	for _, bad := range []domain.Response{
		{ApprovalID: a1.ID, Approve: true, Scope: domain.ScopeThread, Pattern: "*"},
		{ApprovalID: a1.ID, Approve: true, Scope: domain.ScopeThread, Pattern: "mv *"},
		{ApprovalID: a1.ID, Approve: true, Scope: domain.ScopeOnce, Pattern: "python3 *"},
	} {
		if _, err := r.rt.Respond(t.Context(), bad); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("Respond(%+v) = %v, want ErrValidation", bad, err)
		}
	}

	// 2. Approve with `pattern: "python3 *"` -> persists thread rule; step 2 runs automatically;
	// step 3 (os.remove) MUST pause and ask the user again!
	if _, err := r.rt.Respond(t.Context(), domain.Response{
		ApprovalID: a1.ID, Approve: true, Scope: domain.ScopeThread, Pattern: "python3 *",
	}); err != nil {
		t.Fatalf("Respond(python3 *): %v", err)
	}
	aDelete := r.requested(t)
	if !strings.Contains(aDelete.Summary, "os.remove") {
		t.Fatalf("expected delete command to ask for approval, got %q", aDelete.Summary)
	}
	// Attempting to prefix-approve a delete command is rejected with ErrValidation.
	if _, err := r.rt.Respond(t.Context(), domain.Response{
		ApprovalID: aDelete.ID, Approve: true, Scope: domain.ScopeThread, Pattern: "python3 *",
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("prefix-approving delete command = %v, want ErrValidation", err)
	}
	// Approve the single delete call once -> turn completes cleanly.
	if _, err := r.rt.Respond(t.Context(), domain.Response{
		ApprovalID: aDelete.ID, Approve: true, Scope: domain.ScopeOnce,
	}); err != nil {
		t.Fatalf("Respond(delete once): %v", err)
	}
	if end := r.finished(t); end.StopReason != domain.StopEndTurn {
		t.Fatalf("stop = %s, want end_turn", end.StopReason)
	}
	if n := r.tools.tools["run"].ran.Load(); n != 3 {
		t.Fatalf("ran %d times, want 3 (2nd auto-approved, 3rd asked because delete)", n)
	}
}
