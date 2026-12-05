//go:build linux

package api

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/ecrespo/umbral/internal/config"
)

// Security audit 2026-11-30, lead L14 (T-HRD-37): with XDG_RUNTIME_DIR unset on Linux the
// runtime directory is <tmp>/umbral-<uid>, checked by RuntimeDir only if it already exists; the
// later MkdirAll in AcquireInstanceLock / LoadOrCreateToken accepts one that appeared in between.
//
// A second account cannot be simulated with one uid, so "made by someone else" is stood in for
// by the properties such a directory could have: open to every user (0777), or a link to a
// directory elsewhere. The owner half is config.MakePrivateDir's uid check, read and not run
// with a second account; the two-account race is the Tech Lead's to run.

// TestARuntimeDirectorySomeoneElseMadeIsRefused_REQ_SEC_007 asserts the secure invariant: a
// runtime directory that is not private when the daemon comes to use it is refused, whether it
// existed at RuntimeDir time or appeared after it. FAIL = L14's unit half confirmed.
func TestARuntimeDirectorySomeoneElseMadeIsRefused_REQ_SEC_007(t *testing.T) {
	parent := t.TempDir() // stands in for the world-writable /tmp
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("TMPDIR", parent)

	// 1. Resolution: the directory does not exist yet, and that passes.
	dir, err := config.RuntimeDir()
	if err != nil {
		t.Fatalf("RuntimeDir on a missing directory: %v", err)
	}
	if want := filepath.Join(parent, "umbral-"+strconv.Itoa(os.Getuid())); dir != want {
		t.Fatalf("RuntimeDir = %q, want %q", dir, want)
	}
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatalf("precondition: %s should not exist yet (%v)", dir, err)
	}
	t.Logf("RuntimeDir(%s) = nil error while the directory is missing", dir)

	// 2. In the window, "someone else" makes it, open to everyone.
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	// Control: resolving it now refuses it, so the check exists — at resolution time only.
	if _, err := config.RuntimeDir(); err == nil {
		t.Fatalf("control: RuntimeDir accepted a 0777 runtime directory")
	} else {
		t.Logf("control: RuntimeDir now refuses it: %v", err)
	}

	// 3. The daemon's next steps on the path it already resolved.
	lock, err := config.AcquireInstanceLock(dir)
	if err == nil {
		_ = lock.Release()
		t.Errorf("L14: AcquireInstanceLock(%s) accepted a 0777 runtime directory made after "+
			"RuntimeDir checked it, and took the lock inside it", dir)
	}

	token, err := LoadOrCreateToken(filepath.Join(dir, config.TokenFileName))
	if err == nil {
		t.Errorf("L14: LoadOrCreateToken wrote the token (%d bytes) into the 0777 runtime "+
			"directory %s", len(token), dir)
	}

	if _, err := os.Stat(filepath.Join(dir, config.TokenFileName)); !os.IsNotExist(err) {
		t.Errorf("a token file is in the refused directory: %v", err)
	}
}

// TestARuntimeDirectoryThatIsALinkIsRefused_REQ_SEC_007: a link put where the runtime directory
// goes, pointing at a directory someone else controls, is followed by MkdirAll; the daemon
// refuses it rather than put its lock or token at the link's target (T-HRD-37).
func TestARuntimeDirectoryThatIsALinkIsRefused_REQ_SEC_007(t *testing.T) {
	parent := t.TempDir()
	elsewhere := t.TempDir()
	if err := os.Chmod(elsewhere, 0o700); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(parent, "umbral-link")
	if err := os.Symlink(elsewhere, dir); err != nil {
		t.Fatal(err)
	}
	if lock, err := config.AcquireInstanceLock(dir); err == nil {
		_ = lock.Release()
		t.Errorf("AcquireInstanceLock(%s) followed a link to %s", dir, elsewhere)
	}
	if _, err := LoadOrCreateToken(filepath.Join(dir, config.TokenFileName)); err == nil {
		t.Errorf("LoadOrCreateToken wrote through a link to %s", elsewhere)
	}
	if entries, _ := os.ReadDir(elsewhere); len(entries) != 0 {
		t.Errorf("the link's target holds %d entries, want none", len(entries))
	}
}

// TestARuntimeDirectoryAnotherUserOwnsIsRefused_REQ_SEC_007 runs the owner half of L14 without a
// second account: a directory that already exists and belongs to root, not writable by every
// user, is what another user's runtime directory looks like to MkdirAll, and it is refused.
func TestARuntimeDirectoryAnotherUserOwnsIsRefused_REQ_SEC_007(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root owns the directory used as another user's")
	}
	if err := config.MakePrivateDir("/"); err == nil {
		t.Error("MakePrivateDir accepted /, which root owns")
	}
}
