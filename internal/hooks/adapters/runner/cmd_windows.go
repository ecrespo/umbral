//go:build windows

package runner

import (
	"context"
	"os/exec"
	"syscall"
)

func buildShellCommand(ctx context.Context, command string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine: `cmd.exe /C ` + command,
	}
	return cmd
}
