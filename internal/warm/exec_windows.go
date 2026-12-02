//go:build windows

package warm

import (
	"os/exec"
	"syscall"
)

// hideWindow keeps Windows from opening a console window for cmd when the
// warmer runs in the background, without one of its own.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}
