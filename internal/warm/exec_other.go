//go:build !windows

package warm

import "os/exec"

func hideWindow(cmd *exec.Cmd) {}
