package service

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/StefanoFibbi/ember/internal/events"
)

const supported = true

// Install writes the launchd agent and starts it. claudeDir is added to the
// agent's PATH so the warmer can find the claude binary.
func Install(bin, claudeDir string) error {
	path := "/usr/local/bin:/opt/homebrew/bin:/usr/bin:/bin"
	if claudeDir != "" {
		path = claudeDir + ":" + path
	}
	content, err := Render(bin, path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(PlistPath()), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(events.Dir(), 0o700); err != nil {
		return err
	}
	_ = bootout() // replace an earlier version, if loaded
	if err := os.WriteFile(PlistPath(), []byte(content), 0o644); err != nil {
		return err
	}
	out, err := exec.Command("launchctl", "bootstrap", domain(), PlistPath()).CombinedOutput()
	if err != nil {
		return fmt.Errorf("launchctl bootstrap: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Uninstall stops the agent and removes its definition.
func Uninstall() error {
	_ = bootout()
	err := os.Remove(PlistPath())
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// Installed reports whether the agent definition exists.
func Installed() bool {
	_, err := os.Stat(PlistPath())
	return err == nil
}

func bootout() error {
	return exec.Command("launchctl", "bootout", domain()+"/"+Label).Run()
}

func domain() string { return fmt.Sprintf("gui/%d", os.Getuid()) }

// Binary is the ember binary the installed agent runs, or "".
func Binary() string {
	raw, err := os.ReadFile(PlistPath())
	if err != nil {
		return ""
	}
	return binaryInPlist(string(raw))
}
