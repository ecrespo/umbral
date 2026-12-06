//go:build darwin

package sessions

import (
	"context"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const darwinCWDTimeout = 250 * time.Millisecond

// processCWD reads the live working directory of pid on macOS using lsof so shells
// whose prompt suppresses OSC 7 still report their current directory (DD-024).
func processCWD(pid int) (string, bool) {
	if pid <= 0 {
		return "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), darwinCWDTimeout)
	defer cancel()
	// #nosec G204 -- pid is a positive integer formatted with strconv.Itoa and fixed flags.
	out, err := exec.CommandContext(ctx, "lsof", "-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-Fn").Output()
	if err != nil {
		return "", false
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		if strings.HasPrefix(line, "n") && len(line) > 1 {
			dir := strings.TrimSpace(line[1:])
			if filepath.IsAbs(dir) {
				return filepath.Clean(dir), true
			}
		}
	}
	return "", false
}
