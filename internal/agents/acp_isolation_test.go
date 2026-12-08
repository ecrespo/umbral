package agents

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

// TestHostedACPThreadWithoutWorktreeCannotAutoWriteUnconfined_REQ_SEC_029: a hosted ACP thread
// created without an isolated worktree refuses full-auto mode (both on Create and Update),
// keeps WriteRoot pinned to thread.Cwd (never widening to an enclosing repo), surfaces
// EgressUnobserved disclosure, and mediates writes outside Cwd or into .git control files
// through interactive approval (T-HRD-46).
func TestHostedACPThreadWithoutWorktreeCannotAutoWriteUnconfined_REQ_SEC_029(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	repo := t.TempDir()
	sub := filepath.Join(repo, "sub")

	r := acpRig(t, nil, func(_ context.Context, _ ports.ExternalRequest, _ ports.ExternalSink) {})

	// 1. Creating a hosted ACP thread in full-auto without a worktree MUST fail.
	if _, err := r.rt.Create(ctx, domain.CreateParams{
		Cwd:   sub,
		Agent: "fake",
		Mode:  secdomain.ModeFullAuto,
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("Create(hosted, full-auto, no worktree) err = %v, want ErrValidation", err)
	}

	// 2. Creating a hosted ACP thread without a worktree in normal mode succeeds with unobserved egress.
	th, err := r.rt.Create(ctx, domain.CreateParams{
		Cwd:   sub,
		Agent: "fake",
		Mode:  secdomain.ModeNormal,
	})
	if err != nil {
		t.Fatalf("Create(hosted, normal, no worktree) error: %v", err)
	}
	if th.EgressVisibility != domain.EgressUnobserved {
		t.Fatalf("EgressVisibility = %q, want %q", th.EgressVisibility, domain.EgressUnobserved)
	}

	// 3. Updating a non-worktree hosted ACP thread to full-auto MUST fail with ErrValidation.
	fullAuto := secdomain.ModeFullAuto
	if _, err := r.rt.Update(ctx, th.ID, domain.UpdateParams{Mode: &fullAuto}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("Update(hosted, no worktree -> full-auto) err = %v, want ErrValidation", err)
	}

	// 4. TurnPlace never elevates to full-auto even if FullAuto flag is stale, and pins WriteRoot to Cwd
	// rather than widening to an enclosing git repository.
	stale := th
	stale.FullAuto = true
	place, err := TurnPlace(ctx, nil, func(dir string) bool { return dir == repo }, stale)
	if err != nil {
		t.Fatalf("TurnPlace() error: %v", err)
	}
	if place.Mode == secdomain.ModeFullAuto {
		t.Fatalf("TurnPlace elevated non-worktree hosted thread to full-auto: %+v", place)
	}
	if place.WriteRoot != sub {
		t.Fatalf("TurnPlace WriteRoot = %q, want pinned %q (not enclosing repo %q)", place.WriteRoot, sub, repo)
	}

	// 5. Writes targeting parent repo or .git control files are mediated (ask, never allow).
	for _, target := range []string{
		filepath.Join(repo, "outside.txt"),
		filepath.Join(sub, ".git", "config"),
	} {
		d := secdomain.Decide(secdomain.Action{
			Tool: "edit", Risk: secdomain.RiskWriteFS,
			Target: target, Cwd: place.Cwd, WriteRoot: place.WriteRoot,
		}, secdomain.ModeAutoEdit, nil, false)
		if d.Verdict != secdomain.VerdictAsk {
			t.Errorf("Decide(edit %q) = %+v, want ask", target, d)
		}
	}
}
