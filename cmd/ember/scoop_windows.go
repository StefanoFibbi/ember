package main

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

// scoopUpdateAfterExit opens a new console window that waits for this
// ember to exit, runs `scoop update ember`, restarts the background warmer
// if it was installed, and opens ember again if reopen is set.
func scoopUpdateAfterExit(restartService, reopen bool) error {
	script := fmt.Sprintf(`Write-Host 'Waiting for ember to close...'
Wait-Process -Id %d -ErrorAction SilentlyContinue
scoop update ember
if ($LASTEXITCODE -ne 0) { Write-Host 'The update failed.'; Read-Host 'Press Enter to close'; exit 1 }
`, os.Getpid())
	if restartService {
		script += "ember service install\n"
	}
	if reopen {
		script += "ember\n"
	} else {
		script += "Read-Host 'ember is updated. Press Enter to close'\n"
	}
	cmd := exec.Command("powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000010} // CREATE_NEW_CONSOLE
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("couldn't start the update: %w", err)
	}
	return cmd.Process.Release()
}
