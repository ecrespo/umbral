//go:build !windows

package runner

import (
	"context"
	"os/exec"
)

func buildShellCommand(ctx context.Context, command string) *exec.Cmd {
	return exec.CommandContext(ctx, "sh", "-c", command) //nolint:gosec // G204: trusted declarative hook command
}
