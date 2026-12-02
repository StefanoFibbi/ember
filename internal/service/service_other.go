//go:build !darwin && !windows

package service

import "fmt"

const supported = false

// Install is not available here: run `ember warmer` in a terminal instead.
func Install(bin, claudeDir string) error {
	return fmt.Errorf("there is no background service on this system yet; run `ember warmer` in a terminal instead")
}

// Uninstall does nothing where there is no service.
func Uninstall() error { return nil }

// Installed is always false where there is no service.
func Installed() bool { return false }

// Binary is the ember binary the background service runs: none here.
func Binary() string { return "" }
