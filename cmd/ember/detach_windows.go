package main

import "syscall"

// detachConsole lets go of the console window Windows opened for the
// warmer when it started at login, so the window closes.
func detachConsole() {
	_, _, _ = syscall.NewLazyDLL("kernel32.dll").NewProc("FreeConsole").Call()
}
