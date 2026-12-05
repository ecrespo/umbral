package gitenv

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestEnvironDropsInheritedGitVariables_REQ_CTX_003: a git variable of the daemon's own
// environment that would move the repository, index, object store or configuration is not
// passed on; the fixed variables and the caller's extra ones are (T-HRD-28).
func TestEnvironDropsInheritedGitVariables_REQ_CTX_003(t *testing.T) {
	dropped := []string{
		"GIT_DIR=/x", "GIT_WORK_TREE=/x", "GIT_INDEX_FILE=/x", "GIT_COMMON_DIR=/x",
		"GIT_OBJECT_DIRECTORY=/x", "GIT_ALTERNATE_OBJECT_DIRECTORIES=/x",
		"GIT_CONFIG_PARAMETERS='core.fsmonitor'='x'", "GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=core.fsmonitor", "GIT_CONFIG_VALUE_0=x",
	}
	for _, kv := range dropped {
		k, v, _ := strings.Cut(kv, "=")
		t.Setenv(k, v)
	}
	t.Setenv("UMBRAL_KEEP", "1")
	env := Environ("EXTRA=1")
	for _, kv := range dropped {
		if slices.Contains(env, kv) {
			t.Errorf("Environ passed on %q", kv)
		}
	}
	for _, want := range []string{"UMBRAL_KEEP=1", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C", "EXTRA=1"} {
		if !slices.Contains(env, want) {
			t.Errorf("Environ lacks %q", want)
		}
	}
}

// TestNoRemoteHoldsWithoutLazyFetchOff_REQ_CTX_003: on a git older than 2.45, which ignores
// GIT_NO_LAZY_FETCH, the other guards still keep a read from reaching a promisor remote — even
// when the repository itself allows the file protocol, which a command line's
// `protocol.allow` does not override (T-HRD-28).
func TestNoRemoteHoldsWithoutLazyFetchOff_REQ_CTX_003(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	root, marker := t.TempDir(), filepath.Join(t.TempDir(), "ran")
	run := func(env []string, args ...string) error {
		cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", root}, args...)...)
		cmd.Env = env
		return cmd.Run()
	}
	setup := Environ("GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
	for _, args := range [][]string{
		{"init", "-q"},
		{"commit", "-q", "--allow-empty", "-m", "one"},
		{"config", "core.repositoryformatversion", "1"},
		{"config", "extensions.partialClone", "origin"},
		{"config", "remote.origin.url", filepath.ToSlash(filepath.Join(t.TempDir(), "none"))},
		{"config", "remote.origin.promisor", "true"},
		{"config", "remote.origin.uploadpack", "touch " + filepath.ToSlash(marker) + ";"},
		{"config", "protocol.file.allow", "always"},
	} {
		if err := run(setup, args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	head, err := os.ReadFile(filepath.Join(root, ".git", "HEAD"))
	if err != nil {
		t.Fatal(err)
	}
	ref := strings.TrimSpace(strings.TrimPrefix(string(head), "ref: "))
	if err := os.WriteFile(filepath.Join(root, ".git", filepath.FromSlash(ref)), []byte(strings.Repeat("ab", 20)+"\n"), 0o600); err != nil {
		t.Fatal(err) // HEAD now names a commit the object store lacks
	}

	var old []string // what a git before 2.45 honours of NoRemoteEnv
	for _, kv := range NoRemoteEnv {
		if !strings.HasPrefix(kv, "GIT_NO_LAZY_FETCH=") {
			old = append(old, kv)
		}
	}
	_ = run(Environ(old...), append(slices.Clone(NoRemoteArgs), "status", "--short")...)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("without GIT_NO_LAZY_FETCH the read reached the promisor remote and ran its uploadpack")
	}
}
