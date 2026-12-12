// Package worktrees is the worktree engine (PRD F2 REQ-WT-001…008): a thread's isolated copy of
// a repository, created outside it, shown as a diff, squashed back into the branch it came from
// or discarded, and marked missing when someone removes it behind Umbral's back.
//
// The engine owns the rows' states and the order of the git operations; the git mechanics are
// the Git port's, and every refusal leaves both copies as they were.
package worktrees

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	hooksdomain "github.com/ecrespo/umbral/internal/hooks/domain"
	hooksports "github.com/ecrespo/umbral/internal/hooks/ports"
	"github.com/ecrespo/umbral/internal/worktrees/domain"
	"github.com/ecrespo/umbral/internal/worktrees/ports"
)

// DefaultCommitTimeout is `[worktrees] commit_timeout`'s default (REQ-WT-004).
const DefaultCommitTimeout = 60 * time.Second

// Options wires the engine. cmd/umbrald fills it.
type Options struct {
	Store         ports.Store
	Git           ports.Git
	Root          string        // $XDG_DATA_HOME/umbral/worktrees
	CommitTimeout time.Duration // DefaultCommitTimeout when zero
	NewID         func() string // a wtr_ ULID
	Now           func() time.Time
	// Hooks optionally dispatches WorktreeCreate and WorktreeRemove lifecycle hooks (REQ-WT-009, REQ-HOK-001).
	Hooks hooksports.Dispatcher
}

// Service is the engine, and the module's inbound port.
type Service struct {
	o Options
	// mu serialises the operations that change a repository — create, merge and discard — so
	// two threads landing into one working copy never interleave a cherry-pick and a reset.
	mu sync.Mutex

	// versionMu guards the version check's result. Only a definitive answer is kept: a git that
	// could not be run — a cancelled request, a missing binary — is asked again next time.
	versionMu   sync.Mutex
	versionDone bool
	versionErr  error
}

var _ ports.Worktrees = (*Service)(nil)

// New returns an engine.
func New(o Options) *Service {
	if o.CommitTimeout <= 0 {
		o.CommitTimeout = DefaultCommitTimeout
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Service{o: o}
}

// checkVersion refuses a git older than 2.34 once per daemon, before any other git runs.
func (s *Service) checkVersion(ctx context.Context) error {
	s.versionMu.Lock()
	defer s.versionMu.Unlock()
	if s.versionDone {
		return s.versionErr
	}
	out, err := s.o.Git.Version(ctx)
	if err != nil {
		return fmt.Errorf("worktrees: run git: %w", err)
	}
	if !domain.GitVersionSupported(out) {
		s.versionErr = &domain.Refusal{
			Reason: domain.ReasonOldGit,
			Detail: fmt.Sprintf("%s; %d.%d or later is required", out, domain.MinGitMajor, domain.MinGitMinor),
		}
	}
	s.versionDone = true
	return s.versionErr
}

// CreateRequest is `worktree.create`.
type CreateRequest struct {
	ThreadID string
	Cwd      string // the thread's cwd, inside the repository
	Base     string // a revision; HEAD when empty
}

// Create makes the thread's worktree (REQ-WT-001, REQ-WT-008).
func (s *Service) Create(ctx context.Context, req CreateRequest) (domain.Worktree, error) {
	if !domain.ValidThreadID(req.ThreadID) {
		return domain.Worktree{}, &domain.Refusal{Reason: domain.ReasonBadThread, Detail: req.ThreadID}
	}
	if err := s.checkVersion(ctx); err != nil {
		return domain.Worktree{}, err
	}
	repo, err := s.o.Git.Inspect(ctx, req.Cwd)
	if err != nil {
		return domain.Worktree{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok, err := s.o.Store.Active(ctx, req.ThreadID); err != nil {
		return domain.Worktree{}, err
	} else if ok {
		return domain.Worktree{}, &domain.Refusal{Reason: domain.ReasonExists, Detail: req.ThreadID}
	}
	base := repo.Head
	if req.Base != "" {
		if base, err = s.o.Git.ResolveCommit(ctx, repo.Top, req.Base); err != nil {
			return domain.Worktree{}, err
		}
	}
	now := s.o.Now().UnixMilli()
	w := domain.Worktree{
		ID: s.o.NewID(), ThreadID: req.ThreadID, RepoRoot: repo.Top, RepoID: domain.RepoID(repo.CommonDir),
		BaseCommit: base, OriginBranch: repo.Branch, Branch: domain.BranchFor(req.ThreadID),
		State: domain.StateActive, CreatedAt: now, UpdatedAt: now,
	}
	w.Path = filepath.Join(s.o.Root, w.RepoID, req.ThreadID)
	if _, err := os.Lstat(w.Path); err == nil {
		return domain.Worktree{}, fmt.Errorf("worktrees: %s already exists", w.Path)
	}
	if err := s.o.Git.AddWorktree(ctx, w.RepoRoot, w.Path, w.Branch, w.BaseCommit); err != nil {
		// git can fail part way — a post-checkout hook runs after the checkout — and leave the
		// directory and the branch, which would refuse every retry. The path did not exist above.
		return domain.Worktree{}, errors.Join(err, s.o.Git.RemoveWorktree(context.WithoutCancel(ctx), w.RepoRoot, w.Path, w.Branch))
	}
	// Safely materialize `.worktreeinclude` regular files into the new worktree (REQ-WT-010).
	// Warnings/skipped entries are non-fatal by contract; unsafe entries are never copied.
	_, _, _ = ApplyWorktreeInclude(w.RepoRoot, w.Path)
	if s.o.Hooks != nil {
		hRes, hErr := s.o.Hooks.Dispatch(ctx, hooksdomain.EventWorktreeCreate, w.RepoRoot, w.Branch, hooksdomain.Payload{
			ThreadID:     w.ThreadID,
			Cwd:          w.RepoRoot,
			WorktreePath: w.Path,
		})
		if hErr == nil && hRes.Blocked {
			reason := hRes.Reason
			if reason == "" {
				reason = "blocked by WorktreeCreate hook"
			}
			_ = s.o.Git.RemoveWorktree(context.WithoutCancel(ctx), w.RepoRoot, w.Path, w.Branch)
			return domain.Worktree{}, fmt.Errorf("worktrees: %s", reason)
		}
	}
	if err := s.o.Store.Insert(ctx, w); err != nil {
		// No row may be missing for a worktree on disk: undo the git side.
		return domain.Worktree{}, errors.Join(err, s.o.Git.RemoveWorktree(context.WithoutCancel(ctx), w.RepoRoot, w.Path, w.Branch))
	}
	return w, nil
}

// Get returns a worktree, marking it missing first if it has gone (REQ-WT-006).
func (s *Service) Get(ctx context.Context, id string) (domain.Worktree, error) {
	w, err := s.o.Store.Get(ctx, id)
	if err != nil {
		return domain.Worktree{}, err
	}
	return s.check(ctx, w)
}

// check marks an active worktree missing when its directory or its branch is gone. It never
// recreates either, and touches no other branch.
func (s *Service) check(ctx context.Context, w domain.Worktree) (domain.Worktree, error) {
	if w.State != domain.StateActive {
		return w, nil
	}
	var present bool
	if info, err := os.Stat(w.Path); err != nil || !info.IsDir() {
		present = false
	} else if ok, err := s.o.Git.BranchExists(ctx, w.RepoRoot, w.Branch); err != nil {
		if _, statErr := os.Stat(w.RepoRoot); statErr != nil {
			present = false // the repository itself is gone
		} else {
			return w, err
		}
	} else {
		present = ok
	}
	if present {
		return w, nil
	}
	now := s.o.Now().UnixMilli()
	if err := s.o.Store.SetState(ctx, w.ID, domain.StateMissing, now); err != nil {
		return w, err
	}
	w.State, w.UpdatedAt = domain.StateMissing, now
	return w, nil
}

// List returns the worktrees of these threads, every one when threadIDs is nil, oldest first.
// Listing is an access: an active worktree that has gone is marked missing first (REQ-WT-006).
func (s *Service) List(ctx context.Context, threadIDs []string) ([]domain.Worktree, error) {
	rows, err := s.o.Store.List(ctx, threadIDs)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		if rows[i], err = s.check(ctx, rows[i]); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

// ActiveFor returns the thread's active worktree, after the check that marks a gone one missing:
// the agent runtime asks it at the start of every turn for the turn's cwd and write root
// (REQ-WT-002).
func (s *Service) ActiveFor(ctx context.Context, threadID string) (domain.Worktree, bool, error) {
	w, ok, err := s.o.Store.Active(ctx, threadID)
	if err != nil || !ok {
		return domain.Worktree{}, false, err
	}
	if w, err = s.check(ctx, w); err != nil {
		return domain.Worktree{}, false, err
	}
	return w, w.State == domain.StateActive, nil
}

// CheckAll marks every active worktree that has gone as missing; the daemon runs it at start.
func (s *Service) CheckAll(ctx context.Context) error {
	rows, err := s.o.Store.ListActive(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, w := range rows {
		if _, err := s.check(ctx, w); err != nil {
			errs = append(errs, fmt.Errorf("worktree %s: %w", w.ID, err))
		}
	}
	return errors.Join(errs...)
}

// active returns the worktree if it is still active after the check, and a not_active refusal
// otherwise.
func (s *Service) active(ctx context.Context, id string) (domain.Worktree, error) {
	w, err := s.Get(ctx, id)
	if err != nil {
		return w, err
	}
	if w.State != domain.StateActive {
		return w, &domain.Refusal{Reason: domain.ReasonNotActive, Detail: string(w.State)}
	}
	return w, nil
}

// Diff is the worktree's changes since its base, split into files and hunks (REQ-WT-003).
func (s *Service) Diff(ctx context.Context, id string) (domain.DiffResult, error) {
	w, err := s.active(ctx, id)
	if err != nil {
		return domain.DiffResult{}, err
	}
	text, revision, err := s.o.Git.Diff(ctx, w.RepoRoot, w.Path, w.BaseCommit)
	if err != nil {
		return domain.DiffResult{}, err
	}
	return s.diffResult(ctx, w.RepoRoot, text, revision)
}

func (s *Service) diffResult(ctx context.Context, repoRoot, text, revision string) (domain.DiffResult, error) {
	files := domain.ParseUnifiedDiff(text)
	res := domain.DiffResult{Files: files, Revision: revision}
	if !hasAddedOrModified(files) {
		return res, nil
	}
	cfg, err := s.o.Git.LandingConfig(ctx, repoRoot)
	if err != nil {
		return domain.DiffResult{}, err
	}
	res.Warnings = domain.LandingWarnings(files, cfg)
	return res, nil
}

func hasAddedOrModified(files []domain.FileDiff) bool {
	for _, f := range files {
		if f.Status != "deleted" {
			return true
		}
	}
	return false
}

// Merge squashes the worktree into its origin branch in the main copy, then removes the
// worktree's directory and branch and marks it merged (REQ-WT-004).
func (s *Service) Merge(ctx context.Context, req domain.MergeRequest) (domain.MergeResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, err := s.active(ctx, req.ID)
	if err != nil {
		return domain.MergeResult{}, err
	}
	repo, err := s.o.Git.Inspect(ctx, w.RepoRoot)
	if err != nil {
		return domain.MergeResult{}, err
	}
	switch {
	case repo.Branch == "":
		return domain.MergeResult{}, &domain.Refusal{Reason: domain.ReasonDetached, Detail: w.RepoRoot}
	case repo.Branch != w.OriginBranch:
		return domain.MergeResult{}, &domain.Refusal{
			Reason: domain.ReasonOtherBranch,
			Detail: fmt.Sprintf("%s is on %s, the worktree came from %q", w.RepoRoot, repo.Branch, w.OriginBranch),
		}
	}
	if dirty, err := s.o.Git.Dirty(ctx, w.RepoRoot); err != nil {
		return domain.MergeResult{}, err
	} else if dirty {
		return domain.MergeResult{}, &domain.Refusal{Reason: domain.ReasonDirty, Detail: w.RepoRoot}
	}
	msg := req.Message
	if msg == "" {
		msg = fmt.Sprintf("Merge Umbral worktree %s\n\nThread %s, from %s.", w.Branch, w.ThreadID, short(w.BaseCommit))
	}
	commit, err := s.o.Git.Squash(ctx, w.RepoRoot, w.Path, w.BaseCommit, req.Revision, msg, s.o.CommitTimeout)
	if err != nil {
		return domain.MergeResult{}, err
	}
	// The work is in the origin branch now. The row is marked first: a directory left behind
	// by a failed removal is harmless, a row still active over landed work is not.
	if err := s.o.Store.SetState(ctx, w.ID, domain.StateMerged, s.o.Now().UnixMilli()); err != nil {
		return domain.MergeResult{Commit: commit}, err
	}
	// The merge has happened: a directory or branch that will not go is left over, not a
	// failure, or the caller would lose the commit it landed.
	return domain.MergeResult{Commit: commit, Leftover: s.o.Git.RemoveWorktree(ctx, w.RepoRoot, w.Path, w.Branch)}, nil
}

// Discard removes the worktree's directory and branch and keeps its row as discarded. It needs
// confirm, since the work in it is lost (REQ-WT-005).
func (s *Service) Discard(ctx context.Context, id string, confirm bool) error {
	if !confirm {
		return &domain.Refusal{Reason: domain.ReasonConfirmRequired, Detail: "discarding a worktree loses its changes"}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	w, err := s.active(ctx, id)
	if err != nil {
		return err
	}
	if s.o.Hooks != nil {
		_, _ = s.o.Hooks.Dispatch(ctx, hooksdomain.EventWorktreeRemove, w.RepoRoot, w.Branch, hooksdomain.Payload{
			ThreadID:     w.ThreadID,
			Cwd:          w.RepoRoot,
			WorktreePath: w.Path,
		})
	}
	if err := s.o.Git.RemoveWorktree(ctx, w.RepoRoot, w.Path, w.Branch); err != nil {
		return err
	}
	return s.o.Store.SetState(ctx, w.ID, domain.StateDiscarded, s.o.Now().UnixMilli())
}

// CloseGroup reports every worktree of the group's threads with its state and, for an active
// one, whether it holds changes, then discards the active ones the request names, so closing a
// group never loses an unmerged change silently (REQ-WT-007). A named worktree that is not
// active has nothing to discard. Every check runs before the first discard: a discard the
// request may not make, or the guard refuses, leaves every worktree as it was. A discard that
// fails part way returns its error; the ones before it stand, each complete.
func (s *Service) CloseGroup(ctx context.Context, req domain.CloseGroupRequest) ([]domain.GroupEntry, error) {
	if len(req.Discard) > 0 && !req.Confirm {
		return nil, &domain.Refusal{Reason: domain.ReasonConfirmRequired, Detail: "discarding a worktree loses its changes"}
	}
	rows, err := s.List(ctx, req.ThreadIDs)
	if err != nil {
		return nil, err
	}
	entries := make([]domain.GroupEntry, len(rows))
	index := make(map[string]int, len(rows))
	for i, w := range rows {
		entries[i].Worktree, index[w.ID] = w, i
		if w.State != domain.StateActive {
			continue
		}
		d, err := s.Diff(ctx, w.ID)
		if err != nil {
			return nil, err
		}
		entries[i].Changes = domain.ChangesClean
		if len(d.Files) > 0 {
			entries[i].Changes = domain.ChangesChanged
		}
	}
	var discard []int
	for _, id := range req.Discard {
		i, ok := index[id]
		if !ok {
			return nil, &domain.Refusal{Reason: domain.ReasonNotInGroup, Detail: id}
		}
		if entries[i].Worktree.State == domain.StateActive && !slices.Contains(discard, i) {
			discard = append(discard, i)
		}
	}
	guard := req.Guard
	if guard == nil {
		guard = func(_ context.Context, _ string, discard func() error) error { return discard() }
	}
	// Every discard runs inside the guards of all the threads it touches, entered once each in
	// a fixed order: a turn cannot start on one thread after another's worktree is gone, so a
	// refusal leaves everything as it was (API Spec §5.41), and two groups never take the same
	// threads' locks in opposite orders.
	var threads []string
	for _, i := range discard {
		threads = append(threads, entries[i].Worktree.ThreadID)
	}
	slices.Sort(threads)
	threads = slices.Compact(threads)
	var within func(k int) error
	within = func(k int) error {
		if k < len(threads) {
			return guard(ctx, threads[k], func() error { return within(k + 1) })
		}
		for _, i := range discard {
			e := &entries[i]
			if err := s.Discard(ctx, e.Worktree.ID, true); err != nil {
				return err
			}
			w, err := s.o.Store.Get(ctx, e.Worktree.ID)
			if err != nil {
				return err
			}
			e.Worktree, e.Discarded = w, true
		}
		return nil
	}
	if err := within(0); err != nil {
		return nil, err
	}
	return entries, nil
}

func short(commit string) string {
	if len(commit) > 12 {
		return commit[:12]
	}
	return commit
}
