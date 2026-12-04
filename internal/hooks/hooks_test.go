package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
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

func TestExecFormHooks(t *testing.T) {
	defer func(old bool) { execForm = old }(execForm)
	execForm = true
	path := filepath.Join(t.TempDir(), "settings.json")
	// An ember hook written in shell form earlier is replaced, not kept.
	orig := `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"ember hook --ember"}]}]}}`
	os.WriteFile(path, []byte(orig), 0o600)
	bin := `C:\Users\Ste Fibbi\bin\ember.exe`
	if _, err := Install(path, bin); err != nil {
		t.Fatal(err)
	}
	var s map[string]any
	raw, _ := os.ReadFile(path)
	json.Unmarshal(raw, &s)
	stop := s["hooks"].(map[string]any)["Stop"].([]any)
	if len(stop) != 1 {
		t.Fatalf("Stop groups = %d, want 1", len(stop))
	}
	h := stop[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)
	if h["command"] != bin || len(h["args"].([]any)) != 2 {
		t.Errorf("hook = %v", h)
	}
	if !Installed(path) {
		t.Error("not installed")
	}
	if _, err := Uninstall(path); err != nil {
		t.Fatal(err)
	}
	if Installed(path) || strings.Contains(readFile(path), "ember") {
		t.Errorf("left behind: %s", readFile(path))
	}
}

func readFile(path string) string {
	b, _ := os.ReadFile(path)
	return string(b)
}

func TestInstalledBinary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if got := InstalledBinary(path); got != "" {
		t.Fatalf("no settings: got %q", got)
	}
	for _, bin := range []string{"/opt/homebrew/bin/ember", "/Users/it's me/go/bin/ember"} {
		if _, err := Install(path, bin); err != nil {
			t.Fatal(err)
		}
		if got := InstalledBinary(path); got != bin {
			t.Errorf("InstalledBinary = %q, want %q", got, bin)
		}
	}
}

func TestAskHookInstalledAndRepaired(t *testing.T) {
	defer func(old bool) { execForm = old }(execForm)
	execForm = false // these tests read the shell-form command line
	path := filepath.Join(t.TempDir(), "settings.json")
	if _, err := Install(path, "/usr/local/bin/ember"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "hook --ember-ask") || !Installed(path) {
		t.Fatalf("ask hook missing:\n%s", raw)
	}
	if got := InstalledBinary(path); got != "/usr/local/bin/ember" {
		t.Errorf("InstalledBinary = %q", got)
	}
	// An older ember's hooks: everything but the ask hook.
	old := strings.Replace(string(raw), `"/usr/local/bin/ember hook --ember-ask"`, `"other"`, 1)
	_ = os.WriteFile(path, []byte(old), 0o600)
	if Installed(path) || !Present(path) {
		t.Error("old hooks should count as present but not installed")
	}
	if _, err := Uninstall(path); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(path)
	if strings.Contains(string(raw), "--ember") {
		t.Errorf("uninstall left ember hooks:\n%s", raw)
	}
}

func TestEmberCommandInstalledAndRemoved(t *testing.T) {
	defer func(old bool) { execForm = old }(execForm)
	execForm = false // these tests read the shell-form command line
	path := filepath.Join(t.TempDir(), "settings.json")
	if _, err := Install(path, "/usr/local/bin/ember"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "hook --ember-prompt") {
		t.Fatalf("prompt hook missing:\n%s", raw)
	}
	bin := "/usr/local/bin/ember"
	if runtime.GOOS == "windows" {
		bin = `"/usr/local/bin/ember"` // commandBody double-quotes it there
	}
	cmd, err := os.ReadFile(CommandPath(path))
	if err != nil || !strings.Contains(string(cmd), bin+" slash ${CLAUDE_SESSION_ID} $ARGUMENTS") {
		t.Fatalf("command file: %v\n%s", err, cmd)
	}
	// Hooks from before /ember: no prompt hook, no command file.
	_ = os.Remove(CommandPath(path))
	if Installed(path) || !Present(path) {
		t.Error("without the command file, hooks should count as present but not installed")
	}
	if _, err := Install(path, "/usr/local/bin/ember"); err != nil || !Installed(path) {
		t.Fatalf("reinstall: %v", err)
	}
	if _, err := Uninstall(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(CommandPath(path)); !os.IsNotExist(err) {
		t.Error("uninstall left the command file")
	}

	// An /ember command of your own is left alone, both ways.
	mine := []byte("my own ember command\n")
	_ = os.WriteFile(CommandPath(path), mine, 0o600)
	if _, err := Install(path, "/usr/local/bin/ember"); err != nil {
		t.Fatal(err)
	}
	if _, err := Uninstall(path); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(CommandPath(path)); string(got) != string(mine) {
		t.Errorf("ember changed a command file that isn't its own: %q", got)
	}
}
