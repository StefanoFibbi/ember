//go:build !windows

package main

import "errors"

// scoopUpdateAfterExit is only needed on Windows.
func scoopUpdateAfterExit(restartService, reopen bool) error {
	return errors.New("scoop updates run on Windows only")
}
