// Package gitenv is the environment every `git` the daemon runs starts with (T-HRD-28). It is
// a leaf with the standard library only, so the context adapter and the worktree engine build
// git's environment the same way without reaching each other.
package gitenv

import (
	"os"
	"strings"
)

// inherited are the variables of the daemon's own environment that would point a command at
// another repository, index or object store than the one named, or carry configuration past
// the overrides a caller sets. They are dropped from every git's environment.
var inherited = []string{
	"GIT_DIR=", "GIT_WORK_TREE=", "GIT_INDEX_FILE=", "GIT_COMMON_DIR=", "GIT_OBJECT_DIRECTORY=",
	"GIT_ALTERNATE_OBJECT_DIRECTORIES=", "GIT_CONFIG_PARAMETERS=", "GIT_CONFIG_COUNT=",
	"GIT_CONFIG_KEY_", "GIT_CONFIG_VALUE_",
}

// Environ is the daemon's environment without the inherited git variables, with no prompt, no
// pager and the C locale, then extra.
func Environ(extra ...string) []string {
	var env []string
	for _, kv := range os.Environ() {
		if !dropped(kv) {
			env = append(env, kv)
		}
	}
	env = append(env, "GIT_TERMINAL_PROMPT=0", "GIT_PAGER=cat", "LC_ALL=C")
	return append(env, extra...)
}

func dropped(kv string) bool {
	for _, p := range inherited {
		if strings.HasPrefix(kv, p) {
			return true
		}
	}
	return false
}

// NoRemoteEnv and NoRemoteArgs are what a git that only reads a repository runs with, so that
// nothing a repository's configuration names can make it reach a remote: no lazy fetch of a
// promisor remote's missing objects, whose `uploadpack` would run as a command, and no
// transport at all.
//
// GIT_ALLOW_PROTOCOL is the guard that holds on every supported git: an allow-list git checks
// before any `protocol.*` setting, so a repository's own `protocol.file.allow=always` cannot
// reopen a transport — that setting is read before a command line's `protocol.allow`, which is
// why NoRemoteArgs alone does not hold. GIT_NO_LAZY_FETCH, which stops the fetch before any
// transport is chosen, exists from git 2.45 only.
var (
	NoRemoteEnv  = []string{"GIT_ALLOW_PROTOCOL=none", "GIT_NO_LAZY_FETCH=1"}
	NoRemoteArgs = []string{"-c", "protocol.allow=never"}
)
