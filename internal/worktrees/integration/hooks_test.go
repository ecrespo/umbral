package integration

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/worktrees/adapters/gitcli"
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
