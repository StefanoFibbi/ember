package service

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows/registry"

	"github.com/StefanoFibbi/ember/internal/events"
)

const supported = true

// runKey is the registry key whose values Windows runs at login, for the
// current user only (no administrator rights needed).
const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// runValue is the name of ember's entry under runKey.
const runValue = "ember warmer"

// Install adds the warmer to the programs Windows starts at login and
// starts it now. It runs as `ember warmer --background`, which detaches
// from its console window and writes to LogPath. claudeDir is not needed:
// the warmer runs with the user's own PATH.
func Install(bin, claudeDir string) error {
	if err := os.MkdirAll(events.Dir(), 0o700); err != nil {
		return err
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("can't open the login items in the registry: %w", err)
	}
	defer k.Close()
	if err := k.SetStringValue(runValue, fmt.Sprintf(`"%s" warmer --background`, bin)); err != nil {
		return fmt.Errorf("can't add the warmer to the login items: %w", err)
	}
	// Start it now, detached and without a window.
	cmd := exec.Command(bin, "warmer", "--background")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x00000008 | 0x00000200 | 0x08000000, // DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP | CREATE_NO_WINDOW
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("added to the login items, but couldn't start it now: %w", err)
	}
	return cmd.Process.Release()
}

// Uninstall removes the warmer from the login items. The caller stops a
// warmer that is running.
func Uninstall() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return nil // no Run key, so nothing to remove
	}
	defer k.Close()
	if err := k.DeleteValue(runValue); err != nil && err != registry.ErrNotExist {
		return err
	}
	return nil
}

// Installed reports whether the warmer is among the login items.
func Installed() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue(runValue)
	return err == nil
}

// Binary is the ember binary the login item runs, or "".
func Binary() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetStringValue(runValue)
	if err != nil {
		return ""
	}
	return binaryInRunValue(v)
}
