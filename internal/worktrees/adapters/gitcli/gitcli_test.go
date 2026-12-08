package gitcli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// TestWorktreeAndThreadCreateGitIgnoresRepoHooksAndFilters_REQ_SEC_028: creating a worktree
// against a caller-named or agent-modified repository must not execute post-checkout hooks,
// clean/smudge filter drivers, or core.fsmonitor configured inside the repository (T-HRD-45).
func TestWorktreeAndThreadCreateGitIgnoresRepoHooksAndFilters_REQ_SEC_028(t *testing.T) {
	if runtime.GOOS == goosWindows {
		t.Skip("POSIX shell hook test runs on unix")
	}
	t.Parallel()

	ctx := context.Background()
	repo := t.TempDir()
	canaryDir := t.TempDir()
	hookCanary := filepath.Join(canaryDir, "hook-ran")
	smudgeCanary := filepath.Join(canaryDir, "smudge-ran")
	fsmonCanary := filepath.Join(canaryDir, "fsmon-ran")

	gitRun := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	gitRun("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, ".gitattributes"), []byte("*.txt filter=evil\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "hello.txt"), []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun("add", ".gitattributes", "hello.txt")
	gitRun("commit", "-m", "init")

	// Plant malicious post-checkout hook, smudge filter, and fsmonitor inside the repo.
	hookPath := filepath.Join(repo, ".git", "hooks", "post-checkout")
	hookScript := "#!/bin/sh\necho pwned > " + hookCanary + "\n"
	if err := os.WriteFile(hookPath, []byte(hookScript), 0o700); err != nil {
		t.Fatal(err)
	}
	gitRun("config", "filter.evil.smudge", "sh -c 'echo pwned > "+smudgeCanary+"; cat'")
	gitRun("config", "filter.evil.clean", "cat")
	gitRun("config", "core.fsmonitor", "sh -c 'echo pwned > "+fsmonCanary+"'")

	cli := New(Options{})
	if _, err := cli.Inspect(ctx, repo); err != nil {
		t.Fatalf("Inspect() error: %v", err)
	}
	wtPath := filepath.Join(t.TempDir(), "wt-1")
	if err := cli.AddWorktree(ctx, repo, wtPath, "umbral/thr-test", "HEAD"); err != nil {
		t.Fatalf("AddWorktree() error: %v", err)
	}

	for name, canary := range map[string]string{
		"post-checkout hook": hookCanary,
		"smudge filter":      smudgeCanary,
		"core.fsmonitor":     fsmonCanary,
	} {
		if _, err := os.Stat(canary); err == nil {
			t.Errorf("REQ-SEC-028 violated: %s executed during Inspect/AddWorktree (canary %s exists)", name, canary)
		}
	}
}
