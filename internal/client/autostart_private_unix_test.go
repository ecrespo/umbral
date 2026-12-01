//go:build unix

package client

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestAutostartRefusesARuntimeDirectorySomeoneElseMade_REQ_SEC_007: the client's autostart makes
// the runtime directory before the daemon does, to open the daemon's log in it. A directory
// another user made there in the meantime — stood in for by one open to every user — is
// refused before any file is opened in it and before anything is launched (T-HRD-37, L14).
func TestAutostartRefusesARuntimeDirectorySomeoneElseMade_REQ_SEC_007(t *testing.T) {
	t.Parallel()

	daemon, err := exec.LookPath("true")
	if err != nil {
		t.Skipf("no `true` to stand in for the daemon: %v", err)
	}
	dir := filepath.Join(t.TempDir(), "umbral-run")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	_, launched, err := launchDaemon(filepath.Join(dir, "umbral.sock"), daemon)
	if err == nil || launched {
		t.Errorf("launchDaemon in a 0777 runtime directory: launched %v, err %v; want refused", launched, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, LogFileName)); !os.IsNotExist(err) {
		t.Errorf("the daemon's log was opened in the refused directory: %v", err)
	}
}
