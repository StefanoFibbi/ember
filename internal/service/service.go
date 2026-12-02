// Package service runs the ember warmer in the background, starting at
// login: as a launchd agent on macOS (restarted if it stops), and from the
// Run key of the Windows registry on Windows. Other systems have no
// service; there the warmer runs in a terminal (`ember warmer`).
package service

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"

	"github.com/StefanoFibbi/ember/internal/events"
)

// Label is the launchd job label.
const Label = "dev.ember.warmer"

// Supported reports whether this system has a background service.
func Supported() bool { return supported }

// PlistPath is where the launchd agent definition lives (macOS).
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

func xmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return r.Replace(s)
}

// binaryInPlist is the program a launchd plist runs.
func binaryInPlist(content string) string {
	m := plistProgram.FindStringSubmatch(content)
	if m == nil {
		return ""
	}
	return strings.NewReplacer("&lt;", "<", "&gt;", ">", "&quot;", `"`, "&amp;", "&").Replace(m[1])
}

var plistProgram = regexp.MustCompile(`<key>ProgramArguments</key>\s*<array>\s*<string>([^<]*)</string>`)

// binaryInRunValue is the program in a Windows Run value like
// "C:\path\ember.exe" warmer --background.
func binaryInRunValue(v string) string {
	if strings.HasPrefix(v, `"`) {
		if i := strings.Index(v[1:], `"`); i >= 0 {
			return v[1 : i+1]
		}
	}
	return strings.TrimSuffix(v, " warmer --background")
}
