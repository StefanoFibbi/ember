//go:build !windows

package term

import (
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// endWait is how long Terminate waits for the process to exit.
var endWait = 3 * time.Second

// Terminate ends the Claude Code process of a session, the way closing its
// tab would: it sends SIGTERM and waits for the process to exit. It checks
// first that the recorded pid still belongs to claude, so a pid reused by
// another program is never signalled.
func Terminate(in Info) error {
	if in.Job != "" {
		return ErrBackground
	}
	if in.PID <= 0 {
		return ErrUnsupported
	}
	if !isClaude(in.PID) {
		return ErrGone
	}
	if err := syscall.Kill(in.PID, syscall.SIGTERM); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return ErrGone
		}
		return err
	}
	deadline := time.Now().Add(endWait)
	for time.Now().Before(deadline) {
		if !alive(in.PID) {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("process %d is still running after %s", in.PID, endWait)
}

// isClaude reports whether pid runs claude (the native binary, or the npm
// package under node).
func isClaude(pid int) bool {
	out, err := exec.Command("ps", "-o", "args=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(string(out)), "claude")
}

func alive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
