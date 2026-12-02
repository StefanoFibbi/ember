package service

import (
	"strings"
	"testing"
)

func TestRender(t *testing.T) {
	t.Setenv("EMBER_HOME", "/Users/ste/.ember")
	out, err := Render("/Users/ste/go/bin/ember", "/Users/ste/.local/bin:/usr/bin")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<string>/Users/ste/go/bin/ember</string><string>warmer</string>",
		"<string>" + xmlEscape(LogPath()) + "</string>",
		"<string>/Users/ste/.local/bin:/usr/bin</string>",
		"<string>dev.ember.warmer</string>",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("plist missing %q", want)
		}
	}
}

func TestBinaryFromDefinitions(t *testing.T) {
	bin := "/opt/homebrew/bin/ember & co"
	p, err := Render(bin, "/usr/bin")
	if err != nil {
		t.Fatal(err)
	}
	if got := binaryInPlist(p); got != bin {
		t.Errorf("binaryInPlist = %q, want %q", got, bin)
	}
	if got := binaryInRunValue(`"C:\Users\ste\scoop\apps\ember\current\ember.exe" warmer --background`); got != `C:\Users\ste\scoop\apps\ember\current\ember.exe` {
		t.Errorf("binaryInRunValue = %q", got)
	}
}
