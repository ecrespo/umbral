package agents

import (
	"errors"
	"testing"

	"github.com/ecrespo/umbral/internal/agents/domain"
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
