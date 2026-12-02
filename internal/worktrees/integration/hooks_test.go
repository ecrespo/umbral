package integration

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/worktrees/adapters/gitcli"
	"github.com/ecrespo/umbral/internal/worktrees/domain"
)

// TestTheSnapshotHooksPathIsOutsideTheWorktree_REQ_WT_003: on every OS, the hooks path a snapshot
// runs with resolves to an absolute path outside the agent's worktree — a relative one, such as
// Windows' `NUL`, would be read inside it, where the agent could create it (T-HRD-29).
func TestTheSnapshotHooksPathIsOutsideTheWorktree_REQ_WT_003(t *testing.T) {
	f := newFixture(t)
	w := f.create("thr_a")
	override := gitcli.NoHooksPath()
	if !filepath.IsAbs(override) {
		t.Fatalf("hooks path %q is not absolute", override)
	}
	got := f.git(w.Path, "-c", "core.hooksPath="+override, "rev-parse", "--git-path", "hooks/post-index-change")
	if !filepath.IsAbs(got) || strings.HasPrefix(filepath.Clean(got), filepath.Clean(w.Path)) {
		t.Errorf("the hook resolves to %s, inside the worktree %s", got, w.Path)
	}
}

// TestWorktreeDiffWarnsOfLandingHooksAndFSMonitor_REQ_WT_003: when the repository's git
// configuration names a hooks path or an fsmonitor inside the repository and the diff adds or
// modifies a file there, worktree.diff warns that landing will run it; without such a setting
// (or when the setting points outside, or when the hook hunk is rejected) no warning is returned
// (T-HRD-41).
func TestWorktreeDiffWarnsOfLandingHooksAndFSMonitor_REQ_WT_003(t *testing.T) {
	t.Run("relative hooksPath warns and reject_hunks clears it", func(t *testing.T) {
		f := newFixture(t)
		f.git(f.repo, "config", "core.hooksPath", ".hooks")
		w := f.create("thr_a")
		f.write(w.Path, ".hooks/pre-commit", "#!/bin/sh\necho hi\n")
		f.write(w.Path, "a.txt", "one\nTWO\nthree\n")

		d, err := f.svc.Diff(t.Context(), w.ID)
		if err != nil {
			t.Fatalf("Diff: %v", err)
		}
		if len(d.Warnings) != 1 || d.Warnings[0].Kind != domain.WarningKindHook ||
			d.Warnings[0].Path != ".hooks/pre-commit" || d.Warnings[0].Setting != "core.hooksPath" ||
			!strings.Contains(d.Warnings[0].Message, "landing will run") {
			t.Fatalf("Warnings = %+v, want one hook warning for .hooks/pre-commit", d.Warnings)
		}
		// Rejecting the hunk that added .hooks/pre-commit removes the warning from the refreshed diff.
		var hookHunk string
		for _, file := range d.Files {
			if file.Path == ".hooks/pre-commit" && len(file.Hunks) == 1 {
				hookHunk = file.Hunks[0].ID
			}
		}
		if hookHunk == "" {
			t.Fatalf("no hunk for .hooks/pre-commit in %+v", d.Files)
		}
		after, err := f.svc.RejectHunks(t.Context(), domain.RejectRequest{ID: w.ID, Revision: d.Revision, HunkIDs: []string{hookHunk}})
		if err != nil {
			t.Fatalf("RejectHunks: %v", err)
		}
		if len(after.Warnings) != 0 {
			t.Errorf("Warnings after rejecting hook = %+v, want none", after.Warnings)
		}
	})

	t.Run("no relative hooksPath reads no warning", func(t *testing.T) {
		f := newFixture(t)
		w := f.create("thr_a")
		f.write(w.Path, ".hooks/pre-commit", "#!/bin/sh\necho hi\n")
		d, err := f.svc.Diff(t.Context(), w.ID)
		if err != nil {
			t.Fatalf("Diff: %v", err)
		}
		if len(d.Warnings) != 0 {
			t.Errorf("Warnings = %+v, want none without core.hooksPath", d.Warnings)
		}
	})

	t.Run("hooksPath outside repo reads no warning, absolute inside repo warns", func(t *testing.T) {
		f := newFixture(t)
		outside := t.TempDir()
		f.git(f.repo, "config", "core.hooksPath", outside)
		w := f.create("thr_a")
		f.write(w.Path, ".hooks/pre-commit", "#!/bin/sh\necho hi\n")
		d, err := f.svc.Diff(t.Context(), w.ID)
		if err != nil {
			t.Fatalf("Diff (outside): %v", err)
		}
		if len(d.Warnings) != 0 {
			t.Errorf("Warnings with outside hooksPath = %+v, want none", d.Warnings)
		}

		f.git(f.repo, "config", "core.hooksPath", filepath.Join(f.repo, ".hooks"))
		d, err = f.svc.Diff(t.Context(), w.ID)
		if err != nil {
			t.Fatalf("Diff (inside abs): %v", err)
		}
		if len(d.Warnings) != 1 || d.Warnings[0].Kind != domain.WarningKindHook || d.Warnings[0].Path != ".hooks/pre-commit" {
			t.Errorf("Warnings with inside absolute hooksPath = %+v, want .hooks/pre-commit", d.Warnings)
		}
	})

	t.Run("relative fsmonitor warns; boolean and bare PATH commands do not", func(t *testing.T) {
		f := newFixture(t)
		f.git(f.repo, "config", "core.fsmonitor", "tools/fsmon")
		w := f.create("thr_a")
		f.write(w.Path, "tools/fsmon", "#!/bin/sh\nexit 0\n")
		d, err := f.svc.Diff(t.Context(), w.ID)
		if err != nil {
			t.Fatalf("Diff: %v", err)
		}
		if len(d.Warnings) != 1 || d.Warnings[0].Kind != domain.WarningKindFSMonitor ||
			d.Warnings[0].Path != "tools/fsmon" || d.Warnings[0].Setting != "core.fsmonitor" {
			t.Fatalf("Warnings = %+v, want fsmonitor warning for tools/fsmon", d.Warnings)
		}

		// Shell-wrapped fsmonitor naming the relative script also warns.
		f.git(f.repo, "config", "core.fsmonitor", "sh ./tools/fsmon --v2")
		d, err = f.svc.Diff(t.Context(), w.ID)
		if err != nil {
			t.Fatalf("Diff (wrapped): %v", err)
		}
		if len(d.Warnings) != 1 || d.Warnings[0].Kind != domain.WarningKindFSMonitor || d.Warnings[0].Path != "tools/fsmon" {
			t.Fatalf("Warnings (wrapped) = %+v, want fsmonitor warning for tools/fsmon", d.Warnings)
		}

		// Built-in boolean fsmonitor and bare PATH names do not warn.
		for _, val := range []string{"true", "false", "watchman"} {
			f.git(f.repo, "config", "core.fsmonitor", val)
			d, err = f.svc.Diff(t.Context(), w.ID)
			if err != nil {
				t.Fatalf("Diff (%s): %v", val, err)
			}
			if len(d.Warnings) != 0 {
				t.Errorf("core.fsmonitor=%q gave warnings %+v, want none", val, d.Warnings)
			}
		}
	})
}
