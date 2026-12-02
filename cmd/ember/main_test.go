package main

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestStableBinary(t *testing.T) {
	brewLink := "/opt/homebrew/bin/ember"
	cask := "/opt/homebrew/Caskroom/ember/0.1.0/ember"
	noPath := func(string) (string, error) { return "", errors.New("not found") }
	cases := []struct{ bin, resolved, want string }{
		// Started through Homebrew's link: keep the link, not the versioned folder.
		{brewLink, cask, brewLink},
		// Not installed by a package manager: the real file.
		{"/usr/local/bin/ember", "/Users/ste/src/ember/ember", "/Users/ste/src/ember/ember"},
		// Scoop keeps versions side by side; "current" follows upgrades.
		{`C:/Users/ste/scoop/apps/ember/0.1.0/ember.exe`, `C:/Users/ste/scoop/apps/ember/0.1.0/ember.exe`, `C:/Users/ste/scoop/apps/ember/current/ember.exe`},
		{`C:/Users/ste/scoop/apps/ember/current/ember.exe`, `C:/Users/ste/scoop/apps/ember/current/ember.exe`, `C:/Users/ste/scoop/apps/ember/current/ember.exe`},
	}
	for _, c := range cases {
		// Compare with forward slashes: on Windows the result uses backslashes.
		if got := filepath.ToSlash(stableBinary(c.bin, c.resolved, noPath)); got != c.want {
			t.Errorf("stableBinary(%q, %q) = %q, want %q", c.bin, c.resolved, got, c.want)
		}
	}
}
