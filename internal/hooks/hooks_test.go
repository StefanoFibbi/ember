package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallKeepsOtherSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	orig := `{"model":"opus","hooks":{"Stop":[{"hooks":[{"type":"command","command":"say done"}]}]}}`
	if err := os.WriteFile(path, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}
	backup, err := Install(path, "/usr/local/bin/ember")
	if err != nil {
		t.Fatal(err)
	}
	if backup == "" {
		t.Error("expected a backup")
	}
	if !Installed(path) {
		t.Fatal("hooks not installed")
	}
	// Installing twice must not duplicate entries.
	if _, err := Install(path, "/usr/local/bin/ember"); err != nil {
		t.Fatal(err)
	}
	var s map[string]any
	raw, _ := os.ReadFile(path)
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	if s["model"] != "opus" {
		t.Error("lost unrelated setting")
	}
	stop := s["hooks"].(map[string]any)["Stop"].([]any)
	if len(stop) != 2 {
		t.Errorf("Stop groups = %d, want 2 (user's + ember's)", len(stop))
	}

	if _, err := Uninstall(path); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(path)
	s = nil
	_ = json.Unmarshal(raw, &s)
	hooks := s["hooks"].(map[string]any)
	if len(hooks) != 1 || len(hooks["Stop"].([]any)) != 1 {
		t.Errorf("after uninstall, hooks = %v", hooks)
	}
	if Installed(path) {
		t.Error("still installed")
	}
}

func TestInstallRefusesBrokenJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	_ = os.WriteFile(path, []byte(`{"model": `), 0o600)
	if _, err := Install(path, "ember"); err == nil {
		t.Fatal("expected an error for invalid JSON")
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != `{"model": ` {
		t.Error("broken file was modified")
	}
}

func TestCommandQuoting(t *testing.T) {
	if got := Command("/Users/a b/ember"); got != `'/Users/a b/ember' hook --ember` {
		t.Errorf("got %q", got)
	}
}

func TestSetIdleCompaction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(path, []byte(`{"model":"opus","hooks":{"Stop":[]}}`), 0o600)
	if _, err := SetIdleCompaction(path, true); err != nil {
		t.Fatal(err)
	}
	if !IdleCompactionOff(path) {
		t.Fatal("idle compaction still on")
	}
	if _, err := SetIdleCompaction(path, false); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if IdleCompactionOff(path) || strings.Contains(string(raw), "idleCompaction") || !strings.Contains(string(raw), `"model": "opus"`) {
		t.Errorf("settings after turning it back on: %s", raw)
	}
}
