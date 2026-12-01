package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/worktrees/adapters/gitcli"
)

// TestAWorktreeReadRunsNoCommandFromAPromisorRemote_REQ_WT_003: reading a repository to show
// it — here `Dirty`'s status on a branch whose commit the object store lacks — does not run the
// `uploadpack` a promisor remote in its configuration names, even where the repository allows
// the file protocol itself (T-HRD-28): the engine's reads reach no remote, as the turn's git
// context does not.
func TestAWorktreeReadRunsNoCommandFromAPromisorRemote_REQ_WT_003(t *testing.T) {
	f := newFixture(t)
	marker := filepath.Join(t.TempDir(), "ran")
	f.git(f.repo, "config", "core.repositoryformatversion", "1")
	f.git(f.repo, "config", "extensions.partialClone", "origin")
	f.git(f.repo, "config", "remote.origin.url", filepath.ToSlash(filepath.Join(t.TempDir(), "none")))
	f.git(f.repo, "config", "remote.origin.promisor", "true")
	f.git(f.repo, "config", "remote.origin.uploadpack", "touch "+filepath.ToSlash(marker)+";")
	f.git(f.repo, "config", "protocol.file.allow", "always")
	f.write(f.repo, filepath.Join(".git", "refs", "heads", "main"), strings.Repeat("ab", 20)+"\n")

	dirty, err := gitcli.New(gitcli.Options{Env: f.env}).Dirty(t.Context(), f.repo)
	t.Logf("Dirty = %v, %v", dirty, err)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a worktree read ran the uploadpack command a promisor remote names")
	}
}
