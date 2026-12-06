//go:build linux

package sessions

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// processCWD reads the live working directory of pid from /proc/<pid>/cwd on Linux so
// shells whose prompt suppresses OSC 7 still report their current directory (DD-024).
func processCWD(pid int) (string, bool) {
	if pid <= 0 {
		return "", false
	}
	target, err := os.Readlink(fmt.Sprintf("/proc/%d/cwd", pid))
	if err != nil || target == "" || strings.HasSuffix(target, " (deleted)") {
		return "", false
	}
	if !filepath.IsAbs(target) {
		return "", false
	}
	return filepath.Clean(target), true
}
