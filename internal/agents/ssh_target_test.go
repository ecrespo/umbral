package agents

import (
	"errors"
	"runtime"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

func TestSSHDirectThreadRefusesFullAuto_REQ_RMT_007(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	rig := newRig(t, answer("ok"))

	// 1. Worktree cannot be enabled on an ssh_direct thread.
	if _, err := rig.rt.Create(ctx, domain.CreateParams{
		Cwd:             "/srv/api",
		ExecutionTarget: "ssh:prod-api",
		Worktree:        true,
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("ssh_direct + worktree err = %v, want ErrValidation", err)
	}

	// 2. Creating an ssh_direct thread persists execution_target cleanly.
	thr, err := rig.rt.Create(ctx, domain.CreateParams{
		Title:           "Deploy API",
		Cwd:             "/srv/api",
		ExecutionTarget: "ssh:prod-api",
		Mode:            secdomain.ModeNormal,
	})
	if err != nil {
		t.Fatalf("Create ssh_direct thread: %v", err)
	}
	if thr.ExecutionTarget != "ssh:prod-api" || !thr.IsSSHDirect() || thr.TargetBadge() != "[SSH: prod-api]" {
		t.Fatalf("created thread = %+v", thr)
	}

	// 3. Attempting to enable full-auto on an ssh_direct thread MUST be refused with ErrValidation (REQ-RMT-007).
	fullAuto := secdomain.ModeFullAuto
	if _, err := rig.rt.Update(ctx, thr.ID, domain.UpdateParams{Mode: &fullAuto}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("Update full-auto on ssh_direct thread err = %v, want ErrValidation", err)
	}

	// 4. Switching between ask / normal / auto-edit remains allowed.
	ask := secdomain.ModeAsk
	updated, err := rig.rt.Update(ctx, thr.ID, domain.UpdateParams{Mode: &ask})
	if err != nil || updated.Mode != secdomain.ModeAsk || updated.ExecutionTarget != "ssh:prod-api" {
		t.Fatalf("Update ask on ssh_direct thread = (%+v, %v)", updated, err)
	}
}

func TestSSHDirectApprovalKeepsEnumReasonAndBadgesSummary_REQ_RMT_008(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r := newRig(t, callTool("run", `{"path":"hostname"}`), answer("remote ok"))
	thr := r.thread(t, domain.CreateParams{
		Title:           "SSH check",
		Cwd:             "/srv/api",
		ExecutionTarget: "ssh:prod-api",
		Mode:            secdomain.ModeNormal,
	})

	var gotApproval domain.Approval
	var patternErr error
	var decidedScope domain.Scope
	r.bus.onApproval = func(a domain.Approval) {
		gotApproval = a
		// Prefix pattern rules MUST remain refused for direct SSH approvals.
		_, patternErr = r.rt.Respond(ctx, domain.Response{
			ApprovalID: a.ID,
			Approve:    true,
			Scope:      domain.ScopeThread,
			Pattern:    "hostname *",
		})
		// ScopeThread without pattern MUST downgrade to ScopeOnce (not rememberable).
		decided, err := r.rt.Respond(ctx, domain.Response{
			ApprovalID: a.ID,
			Approve:    true,
			Scope:      domain.ScopeThread,
		})
		if err != nil {
			t.Errorf("Respond: %v", err)
			return
		}
		decidedScope = decided.Scope
	}

	if _, err := r.rt.Send(ctx, ports.SendParams{ThreadID: thr.ID, Text: "check hostname"}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	end := r.finished(t)
	if end.StopReason != domain.StopEndTurn {
		t.Fatalf("stop reason = %s, want end_turn (reason CHECK violation must not occur)", end.StopReason)
	}
	wantReason := secdomain.ReasonPolicy
	if runtime.GOOS == "windows" {
		wantReason = secdomain.ReasonDestructive
	}
	if gotApproval.Reason != wantReason {
		t.Fatalf("approval reason = %q, want %q (SQLite CHECK enum)", gotApproval.Reason, wantReason)
	}
	if !strings.HasPrefix(gotApproval.Summary, "[SSH: prod-api] ") {
		t.Fatalf("approval summary = %q, want '[SSH: prod-api] ' prefix", gotApproval.Summary)
	}
	if !errors.Is(patternErr, domain.ErrValidation) {
		t.Fatalf("pattern approval on SSH thread err = %v, want ErrValidation", patternErr)
	}
	if decidedScope != domain.ScopeOnce {
		t.Fatalf("decided scope = %q, want %q (SSH approvals are not rememberable)", decidedScope, domain.ScopeOnce)
	}
	if rules, _ := r.store.Rules(ctx, thr.ID); len(rules) != 0 {
		t.Fatalf("SSH approval should not persist policy rules, got %+v", rules)
	}
}
