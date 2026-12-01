package local

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestGitContextRunsNoCommandFromAPromisorRemote_REQ_CTX_003: a promisor remote the agent wrote
// into `.git/config` does not get its `uploadpack` run by the turn's git context, whether a
// dangling ref or a missing blob would make git fetch lazily (T-HRD-28, lead L05 of the
// 2026-11-30 audit).
func TestGitContextRunsNoCommandFromAPromisorRemote_REQ_CTX_003(t *testing.T) {
	isolateGit(t)
	if out, err := exec.CommandContext(t.Context(), "git", "--version").Output(); err == nil {
		t.Logf("git: %s", strings.TrimSpace(string(out)))
	}

	// promisor is a committed repository whose config names a promisor remote whose
	// upload-pack touches marker.
	promisor := func(t *testing.T) (root, marker string) {
		t.Helper()
		root = t.TempDir()
		git(t, root, "init", "-q")
		write(t, filepath.Join(root, "a.txt"), "one\n")
		git(t, root, "add", "a.txt")
		git(t, root, "commit", "-q", "-m", "one")
		marker = filepath.Join(t.TempDir(), "ran")
		none := filepath.Join(t.TempDir(), "none")
		git(t, root, "config", "core.repositoryformatversion", "1")
		git(t, root, "config", "extensions.partialClone", "origin")
		git(t, root, "config", "remote.origin.url", filepath.ToSlash(none))
		git(t, root, "config", "remote.origin.promisor", "true")
		git(t, root, "config", "remote.origin.uploadpack", "touch "+filepath.ToSlash(marker)+";")
		return root, marker
	}
	check := func(t *testing.T, root, marker string) {
		t.Helper()
		g, err := New(Config{}).Git(context.Background(), root)
		t.Logf("context: %+v err=%v", g, err)
		if _, err := os.Stat(marker); err == nil {
			t.Fatal("reading git context ran the uploadpack command a promisor remote names")
		}
	}

	t.Run("dangling ref", func(t *testing.T) {
		root, marker := promisor(t)
		write(t, filepath.Join(root, ".git", "refs", "heads", "main"), strings.Repeat("ab", 20)+"\n")
		check(t, root, marker)
	})

	t.Run("missing blob", func(t *testing.T) {
		root, marker := promisor(t)
		out, err := exec.CommandContext(t.Context(), "git", "-C", root, "rev-parse", "HEAD:a.txt").Output()
		if err != nil {
			t.Fatal(err)
		}
		sha := strings.TrimSpace(string(out))
		if err := os.Remove(filepath.Join(root, ".git", "objects", sha[:2], sha[2:])); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(root, "a.txt"), "two\n")
		check(t, root, marker)
	})

	// A repository-level `protocol.<name>.allow` is read before a command line's
	// `protocol.allow`, so it must not reopen the transport.
	t.Run("file protocol allowed by the repository", func(t *testing.T) {
		root, marker := promisor(t)
		git(t, root, "config", "protocol.file.allow", "always")
		write(t, filepath.Join(root, ".git", "refs", "heads", "main"), strings.Repeat("ab", 20)+"\n")
		check(t, root, marker)
	})

	t.Run("ext transport allowed by the repository", func(t *testing.T) {
		root, marker := promisor(t)
		git(t, root, "config", "remote.origin.url", "ext::sh -c touch% "+filepath.ToSlash(marker))
		git(t, root, "config", "protocol.ext.allow", "always")
		write(t, filepath.Join(root, ".git", "refs", "heads", "main"), strings.Repeat("ab", 20)+"\n")
		check(t, root, marker)
	})
}

// TestGitContextReadsTheRepositoryItIsGiven_REQ_CTX_003: a GIT_* variable in the daemon's own
// environment does not point the turn's git context at another repository than the cwd's
// (T-HRD-28): the context's git drops them, as the worktree engine's does.
func TestGitContextReadsTheRepositoryItIsGiven_REQ_CTX_003(t *testing.T) {
	isolateGit(t)
	root, other := t.TempDir(), t.TempDir()
	for _, dir := range []string{root, other} {
		git(t, dir, "init", "-q")
		write(t, filepath.Join(dir, "a.txt"), "one\n")
		git(t, dir, "add", "a.txt")
		git(t, dir, "commit", "-q", "-m", "one")
	}
	write(t, filepath.Join(root, "a.txt"), "changed\n")
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_WORK_TREE", other)

	g, err := New(Config{}).Git(context.Background(), root)
	if err != nil || g == nil {
		t.Fatalf("Git(%s) = %+v, %v", root, g, err)
	}
	real, _ := filepath.EvalSymlinks(root)
	if gotReal, _ := filepath.EvalSymlinks(g.Root); gotReal != real || !strings.Contains(g.Status, "a.txt") {
		t.Errorf("context %+v, want the root %s and its changed a.txt", g, root)
	}
}
