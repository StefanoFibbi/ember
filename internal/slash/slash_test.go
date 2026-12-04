package slash

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/StefanoFibbi/ember/internal/events"
	"github.com/StefanoFibbi/ember/internal/warm"
)

// writeTranscript makes a one-turn transcript whose last request, sent
// `ago` before now, wrote a 1h cache.
func writeTranscript(t *testing.T, ago time.Duration) string {
	t.Helper()
	at := time.Now().Add(-ago).UTC()
	lines := []string{
		fmt.Sprintf(`{"type":"user","sessionId":"s1","timestamp":%q,"message":{"role":"user","content":"hi"}}`, at.Format(time.RFC3339Nano)),
		fmt.Sprintf(`{"type":"assistant","sessionId":"s1","timestamp":%q,"requestId":"r1","message":{"id":"m1","role":"assistant","model":"claude-opus-5-5","stop_reason":"end_turn","content":[{"type":"text","text":"hello"}],"usage":{"input_tokens":3,"cache_read_input_tokens":0,"cache_creation_input_tokens":20000,"output_tokens":5,"cache_creation":{"ephemeral_1h_input_tokens":20000,"ephemeral_5m_input_tokens":0}}}}`, at.Add(2*time.Second).Format(time.RFC3339Nano)),
	}
	p := filepath.Join(t.TempDir(), "s1.jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func setup(t *testing.T) {
	t.Helper()
	t.Setenv("EMBER_HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv(events.SkipEnv, "")
}

func entry(t *testing.T, id string) (warm.Entry, bool) {
	t.Helper()
	m, err := (&warm.Store{}).Load()
	if err != nil {
		t.Fatal(err)
	}
	e, ok := m[id]
	return e, ok
}

func TestRunWarmsForTheGivenTime(t *testing.T) {
	setup(t)
	path := writeTranscript(t, time.Minute)
	now := time.Now()
	msg := Run("s1", path, "1h", now)
	if !strings.Contains(msg, "warm for 1h, until "+now.Add(time.Hour).Format("15:04")) {
		t.Errorf("message = %q", msg)
	}
	if !strings.Contains(msg, "warmer isn't running") {
		t.Errorf("should say the warmer isn't running: %q", msg)
	}
	e, ok := entry(t, "s1")
	if !ok || !e.Active() {
		t.Fatalf("not on the warm list: %+v", e)
	}
	if d := e.Until.Sub(now); d < 59*time.Minute || d > 61*time.Minute {
		t.Errorf("until is %s from now, want 1h", d)
	}

	// No argument: max_warm (4h by default). Spaces and case don't matter.
	Run("s1", path, "", now)
	if e, _ := entry(t, "s1"); e.Until.Sub(now) < 3*time.Hour {
		t.Errorf("default should be max_warm, got %s", e.Until.Sub(now))
	}
	Run("s1", path, "1 H 30M", now)
	if e, _ := entry(t, "s1"); e.Until.Sub(now).Round(time.Minute) != 90*time.Minute {
		t.Errorf("1 H 30M gave %s", e.Until.Sub(now))
	}

	Run("s1", path, "3", now)
	if e, _ := entry(t, "s1"); e.Until.Sub(now).Round(time.Minute) != 3*time.Hour {
		t.Errorf("3 gave %s, want 3h", e.Until.Sub(now))
	}
	Run("s1", path, "1.5", now)
	if e, _ := entry(t, "s1"); e.Until.Sub(now).Round(time.Minute) != 90*time.Minute {
		t.Errorf("1.5 gave %s, want 1h30m", e.Until.Sub(now))
	}
	if msg := Run("s1", path, "status", now); !strings.Contains(msg, "warm until") {
		t.Errorf("status = %q", msg)
	}
	if msg := Run("s1", path, "off", now); !strings.Contains(msg, "stopped") {
		t.Errorf("off = %q", msg)
	}
	if e, _ := entry(t, "s1"); e.Active() {
		t.Error("still warming after /ember off")
	}
	if msg := Run("s1", path, "off", now); !strings.Contains(msg, "wasn't") {
		t.Errorf("second off = %q", msg)
	}
	if msg := Run("s1", path, "status", now); !strings.Contains(msg, "turned off") {
		t.Errorf("status after off = %q", msg)
	}
}

func TestRunRefusesWhatItCannotWarm(t *testing.T) {
	setup(t)
	now := time.Now()
	for name, tc := range map[string]struct{ path, args, want string }{
		"bad duration":  {writeTranscript(t, time.Minute), "soon", "didn't understand"},
		"expired cache": {writeTranscript(t, 2*time.Hour), "1h", "already expired"},
		"no transcript": {filepath.Join(t.TempDir(), "none.jsonl"), "1h", "nothing is cached"},
	} {
		if msg := Run("s1", tc.path, tc.args, now); !strings.Contains(msg, tc.want) {
			t.Errorf("%s: message = %q, want it to contain %q", name, msg, tc.want)
		}
		if _, ok := entry(t, "s1"); ok {
			t.Errorf("%s: session was put on the warm list", name)
		}
	}
}

func TestHookBlocksOnlyTheEmberCommand(t *testing.T) {
	setup(t)
	path := writeTranscript(t, time.Minute)
	payload := func(prompt string) *bytes.Reader {
		raw, _ := json.Marshal(map[string]string{
			"hook_event_name": "UserPromptSubmit", "session_id": "s1", "transcript_path": path, "prompt": prompt,
		})
		return bytes.NewReader(raw)
	}
	var out bytes.Buffer
	for _, p := range []string{"fix the bug", "/embers 1h", "please run /ember 1h", "/clear"} {
		Hook(payload(p), &out)
	}
	if out.Len() != 0 {
		t.Fatalf("hook answered a prompt that isn't /ember: %s", out.String())
	}
	if _, ok := entry(t, "s1"); ok {
		t.Fatal("another prompt turned warming on")
	}

	Hook(payload("/ember 2h"), &out)
	var got struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("output isn't JSON: %s", out.String())
	}
	if got.Decision != "block" || !strings.Contains(got.Reason, "warm for 2h") {
		t.Errorf("output = %s", out.String())
	}
	if e, ok := entry(t, "s1"); !ok || !e.Active() {
		t.Error("/ember 2h didn't turn warming on")
	}

	// ember's own pings never run the command.
	t.Setenv(events.SkipEnv, "1")
	out.Reset()
	Hook(payload("/ember off"), &out)
	if e, _ := entry(t, "s1"); out.Len() != 0 || !e.Active() {
		t.Error("a ping's prompt ran the command")
	}
}
