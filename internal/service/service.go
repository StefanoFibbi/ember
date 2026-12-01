// Package service installs the ember warmer as a macOS launchd agent, so it
// starts at login and restarts if it stops.
package service

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"text/template"

	"github.com/StefanoFibbi/ember/internal/events"
)

// Label is the launchd job label.
const Label = "dev.ember.warmer"

// PlistPath is where the launchd agent definition lives.
func PlistPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", Label+".plist")
}

// LogPath is where the warmer's output goes.
func LogPath() string { return filepath.Join(events.Dir(), "warmer.log") }

var plist = template.Must(template.New("plist").Parse(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>{{.Label}}</string>
  <key>ProgramArguments</key>
  <array><string>{{.Bin}}</string><string>warmer</string></array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>ProcessType</key><string>Background</string>
  <key>StandardOutPath</key><string>{{.Log}}</string>
  <key>StandardErrorPath</key><string>{{.Log}}</string>
  <key>EnvironmentVariables</key>
  <dict>
    <key>PATH</key><string>{{.Path}}</string>
  </dict>
</dict>
</plist>
`))

// Render returns the plist for the given ember binary and PATH.
func Render(bin, path string) (string, error) {
	var b bytes.Buffer
	err := plist.Execute(&b, map[string]string{
		"Label": Label, "Bin": xmlEscape(bin), "Log": xmlEscape(LogPath()), "Path": xmlEscape(path),
	})
	return b.String(), err
}

// Install writes the launchd agent and starts it. claudeDir is added to the
// agent's PATH so the warmer can find the claude binary.
func Install(bin, claudeDir string) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("the background service is macOS-only for now; run `ember warmer` in a terminal instead")
	}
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
	if runtime.GOOS != "darwin" {
		return nil
	}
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

func xmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return r.Replace(s)
}
