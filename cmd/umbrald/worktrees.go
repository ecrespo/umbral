package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"time"

	agentsports "github.com/ecrespo/umbral/internal/agents/ports"
	hooksports "github.com/ecrespo/umbral/internal/hooks/ports"
	"github.com/ecrespo/umbral/internal/store"
	"github.com/ecrespo/umbral/internal/worktrees"
	"github.com/ecrespo/umbral/internal/worktrees/adapters/gitcli"
	"github.com/ecrespo/umbral/internal/worktrees/adapters/sqlstore"
	wtdomain "github.com/ecrespo/umbral/internal/worktrees/domain"
)

// newWorktrees builds the worktree engine (T-F2-02) over the daemon's database and the git
// binary. Worktrees live in `worktrees/` beside the database — $XDG_DATA_HOME/umbral/worktrees
// for the default one (REQ-WT-001) — as the skill store does.
//
// Every active worktree gone from disk is marked missing before anyone can ask for it
// (REQ-WT-006). A git that cannot be run is logged and does not stop the daemon: worktrees
// are refused then, and everything else works.
func newWorktrees(ctx context.Context, db *store.Store, commitTimeout time.Duration, logger *slog.Logger, hooksDisp ...hooksports.Dispatcher) *worktrees.Service {
	var hd hooksports.Dispatcher
	if len(hooksDisp) > 0 {
		hd = hooksDisp[0]
	}
	svc := worktrees.New(worktrees.Options{
		Store:         sqlstore.New(db.DB()),
		Git:           gitcli.New(gitcli.Options{}),
		Root:          filepath.Join(filepath.Dir(db.Path()), "worktrees"),
		CommitTimeout: commitTimeout,
		NewID:         func() string { return store.NewID(store.PrefixWorktree) },
		Hooks:         hd,
	})
	if err := svc.CheckAll(ctx); err != nil {
		logger.Warn("cannot check the worktrees at start", slog.Any("error", err))
	}
	return svc
}

// runtimeWorktrees is the engine as the agent runtime reaches it (agents ports.Worktrees).
type runtimeWorktrees struct{ svc *worktrees.Service }

func (w runtimeWorktrees) Create(ctx context.Context, threadID, cwd, base string) (agentsports.Worktree, error) {
	row, err := w.svc.Create(ctx, worktrees.CreateRequest{ThreadID: threadID, Cwd: cwd, Base: base})
	var refusal *wtdomain.Refusal
	if errors.As(err, &refusal) && !refusal.Conflict() {
		// Not a repository, bare, too old: the runtime keeps the thread without one (REQ-WT-008).
		return agentsports.Worktree{}, fmt.Errorf("%w: %w", agentsports.ErrWorktreeRefused, err)
	}
	if err != nil {
		return agentsports.Worktree{}, err
	}
	return agentsports.Worktree{ID: row.ID, Path: row.Path, RepoRoot: row.RepoRoot, Branch: row.Branch}, nil
}

func (w runtimeWorktrees) Active(ctx context.Context, threadID string) (agentsports.Worktree, bool, error) {
	row, ok, err := w.svc.ActiveFor(ctx, threadID)
	if err != nil || !ok {
		return agentsports.Worktree{}, false, err
	}
	return agentsports.Worktree{ID: row.ID, Path: row.Path, RepoRoot: row.RepoRoot, Branch: row.Branch}, true, nil
}

// DiffSummary implements agentsports.WorktreeDiffReader for subagent worktree reporting (REQ-WT-009).
func (w runtimeWorktrees) DiffSummary(ctx context.Context, worktreeID string) ([]string, string, error) {
	diff, err := w.svc.Diff(ctx, worktreeID)
	if err != nil {
		return nil, "", err
	}
	files := make([]string, 0, len(diff.Files))
	var adds, dels int
	for _, f := range diff.Files {
		if f.Path != "" {
			files = append(files, f.Path)
		}
		for _, h := range f.Hunks {
			for _, line := range h.Lines {
				switch {
				case len(line) > 0 && line[0] == '+':
					adds++
				case len(line) > 0 && line[0] == '-':
					dels++
				}
			}
		}
	}
	if len(files) == 0 {
		return nil, "", nil
	}
	return files, fmt.Sprintf("%d file(s) changed, +%d -%d", len(files), adds, dels), nil
}
