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
		"<string>/Users/ste/.ember/warmer.log</string>",
		"<string>/Users/ste/.local/bin:/usr/bin</string>",
		"<string>dev.ember.warmer</string>",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("plist missing %q", want)
		}
	}
}
