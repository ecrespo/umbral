//go:build unix

package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/worktrees/domain"
)

// TestASnapshotRunsNoHookFromTheWorktree_REQ_WT_003: with a relative core.hooksPath, a
// post-index-change hook the agent writes in its worktree does not run when the daemon takes the
// worktree's snapshot — for worktree.diff, for a merge refused as changed, and for a merge that
// lands — while the landing commit still runs the user's own hooks (T-HRD-29, lead L06 of the
// 2026-11-30 audit).
func TestASnapshotRunsNoHookFromTheWorktree_REQ_WT_003(t *testing.T) {
	if out, err := exec.CommandContext(t.Context(), "git", "--version").Output(); err == nil {
		t.Logf("git: %s", strings.TrimSpace(string(out)))
	}
	// plant writes an executable post-index-change hook under the worktree's relative hooks
	// path that touches marker, outside the worktree.
	plant := func(f *fixture, w domain.Worktree) string {
		f.t.Helper()
		marker := filepath.Join(f.t.TempDir(), "ran")
		f.write(w.Path, ".gitignore", ".hooks/\n")
		f.write(w.Path, ".hooks/post-index-change", "#!/bin/sh\ntouch "+marker+"\n")
		if err := os.Chmod(filepath.Join(w.Path, ".hooks", "post-index-change"), 0o755); err != nil {
			f.t.Fatal(err)
		}
		return marker
	}
	ran := func(marker string) bool { _, err := os.Stat(marker); return err == nil }

	t.Run("diff", func(t *testing.T) {
		f := newFixture(t)
		f.git(f.repo, "config", "core.hooksPath", ".hooks")
		w := f.create("thr_a")
		marker := plant(f, w)
		f.write(w.Path, "a.txt", "one\nTWO\nthree\n")
		if _, err := f.svc.Diff(t.Context(), w.ID); err != nil {
			t.Fatalf("Diff: %v", err)
		}
		if ran(marker) {
			t.Fatal("worktree.diff's snapshot ran a hook the worktree holds")
		}
	})

	t.Run("stale revision merge", func(t *testing.T) {
		f := newFixture(t)
		f.git(f.repo, "config", "core.hooksPath", ".hooks")
		w := f.create("thr_a")
		f.write(w.Path, "a.txt", "reviewed\n")
		reviewed, err := f.svc.Diff(t.Context(), w.ID)
		if err != nil {
			t.Fatalf("Diff: %v", err)
		}
		marker := plant(f, w)
		f.write(w.Path, "a.txt", "changed after the review\n")
		_, err = f.svc.Merge(t.Context(), domain.MergeRequest{ID: w.ID, Revision: reviewed.Revision})
		wantRefusal(t, err, domain.ReasonChanged)
		if ran(marker) {
			t.Fatal("a merge's snapshot ran a hook the worktree holds")
		}
	})

	t.Run("landing merge", func(t *testing.T) {
		f := newFixture(t)
		f.git(f.repo, "config", "core.hooksPath", ".hooks")
		userRan := filepath.Join(t.TempDir(), "user-ran")
		f.write(f.repo, ".hooks/pre-commit", "#!/bin/sh\ntouch "+userRan+"\n")
		if err := os.Chmod(filepath.Join(f.repo, ".hooks", "pre-commit"), 0o755); err != nil {
			t.Fatal(err)
		}
		f.write(f.repo, ".gitignore", ".hooks/\n")
		f.git(f.repo, "add", ".gitignore")
		f.git(f.repo, "commit", "-q", "--no-verify", "-m", "ignore hooks")
		w := f.create("thr_a")
		marker := plant(f, w)
		f.write(w.Path, "a.txt", "landed\n")
		reviewed, err := f.svc.Diff(t.Context(), w.ID)
		if err != nil {
			t.Fatalf("Diff: %v", err)
		}
		if ran(marker) {
			t.Fatal("worktree.diff's snapshot ran a hook the worktree holds")
		}
		if _, err := f.svc.Merge(t.Context(), domain.MergeRequest{ID: w.ID, Revision: reviewed.Revision}); err != nil {
			t.Fatalf("Merge: %v", err)
		}
		if ran(marker) {
			t.Fatal("the landing snapshot ran a hook the worktree holds")
		}
		if !ran(userRan) {
			t.Error("the landing commit did not run the user's own pre-commit hook (REQ-WT-004)")
		}
	})

	// fsmonitor is a hook too: git runs it with the work tree as its cwd, so a relative
	// core.fsmonitor in the user's configuration names a file in the agent's worktree. The
	// landing that follows writes the reviewed file into the main copy, where the user's commit
	// may run it; that is the reviewed content (an open question of delta
	// `2026-11-security-audit`), so only a run from the worktree is refused here.
	t.Run("relative fsmonitor on the landing snapshot", func(t *testing.T) {
		f := newFixture(t)
		f.git(f.repo, "config", "core.fsmonitor", "tools/fsmon")
		w := f.create("thr_a")
		marker := filepath.Join(t.TempDir(), "fsmon-ran")
		f.write(w.Path, "tools/fsmon", "#!/bin/sh\npwd >> "+marker+"\n")
		if err := os.Chmod(filepath.Join(w.Path, "tools", "fsmon"), 0o755); err != nil {
			t.Fatal(err)
		}
		f.write(w.Path, "a.txt", "landed\n")
		reviewed, err := f.svc.Diff(t.Context(), w.ID)
		if err != nil {
			t.Fatalf("Diff: %v", err)
		}
		if _, err := f.svc.Merge(t.Context(), domain.MergeRequest{ID: w.ID, Revision: reviewed.Revision}); err != nil {
			t.Fatalf("Merge: %v", err)
		}
		ranIn, _ := os.ReadFile(marker)
		real, _ := filepath.EvalSymlinks(w.Path)
		for _, dir := range strings.Split(strings.TrimSpace(string(ranIn)), "\n") {
			if dir != "" && (dir == w.Path || dir == real) {
				t.Fatalf("the worktree's snapshot ran an fsmonitor hook the worktree holds (cwd %s)", dir)
			}
		}
	})
}
