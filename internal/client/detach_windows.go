package client

import (
	"syscall"

	"golang.org/x/sys/windows"
)

// detachAttr starts the daemon in a process group of its own and with a hidden console, so it
// survives the window that started it, never receives Ctrl-C meant for a foreground `umb`, and
// reliably preserves inherited stdout/stderr log handles (unlike DETACHED_PROCESS with cmd.exe).
func detachAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW}
}
