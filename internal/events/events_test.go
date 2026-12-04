package events

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestRecordAndLatest(t *testing.T) {
	t.Setenv("EMBER_HOME", t.TempDir())
	t.Setenv(SkipEnv, "")
	must := func(s string) {
		if err := Record(strings.NewReader(s)); err != nil {
			t.Fatal(err)
		}
	}
	must(`{"hook_event_name":"UserPromptSubmit","session_id":"a"}`)
	must(`{"hook_event_name":"Notification","session_id":"a","notification_type":"permission_prompt","message":"Claude needs your permission to use Bash"}`)
	must(`{"hook_event_name":"SubagentStop","session_id":"a","agent_id":"x"}`)
	must(`{"hook_event_name":"Stop","session_id":"b"}`)

	got, err := Latest(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if got["a"].NotificationType != "permission_prompt" {
		t.Errorf("session a: got %+v", got["a"])
	}
	if got["b"].HookEventName != "Stop" {
		t.Errorf("session b: got %+v", got["b"])
	}
}

func TestRecordSkipsInternal(t *testing.T) {
	t.Setenv("EMBER_HOME", t.TempDir())
	t.Setenv(SkipEnv, "1")
	if err := Record(strings.NewReader(`{"hook_event_name":"Stop","session_id":"a"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(LogPath()); !os.IsNotExist(err) {
		t.Errorf("expected no log for internal sessions")
	}
}

func TestSlashArgs(t *testing.T) {
	for prompt, want := range map[string]string{
		"/ember": "", "/ember 1h": "1h", "  /ember   off \n": "off", "/ember\t2h": "2h",
	} {
		if got, ok := SlashArgs(prompt); !ok || got != want {
			t.Errorf("SlashArgs(%q) = %q, %v; want %q", prompt, got, ok, want)
		}
	}
	for _, prompt := range []string{"", "/embers", "/ember-x 1h", "run /ember 1h", "ember 1h"} {
		if _, ok := SlashArgs(prompt); ok {
			t.Errorf("SlashArgs(%q) matched", prompt)
		}
	}
}

func TestRecordSkipsTheEmberCommand(t *testing.T) {
	t.Setenv("EMBER_HOME", t.TempDir())
	t.Setenv(SkipEnv, "")
	_ = Record(strings.NewReader(`{"hook_event_name":"Stop","session_id":"a"}`))
	_ = Record(strings.NewReader(`{"hook_event_name":"UserPromptSubmit","session_id":"a","prompt":"/ember 1h"}`))
	got, _ := Latest(time.Time{})
	if got["a"].HookEventName != "Stop" {
		t.Errorf("/ember was recorded as a turn: %+v", got["a"])
	}
	_ = Record(strings.NewReader(`{"hook_event_name":"UserPromptSubmit","session_id":"a","prompt":"fix it"}`))
	got, _ = Latest(time.Time{})
	if got["a"].HookEventName != "UserPromptSubmit" {
		t.Errorf("a real prompt wasn't recorded: %+v", got["a"])
	}
}

func TestAppend(t *testing.T) {
	t.Setenv("EMBER_HOME", t.TempDir())
	if err := Append(Event{HookEventName: "SessionEnd", SessionID: "s1", Reason: "ember"}); err != nil {
		t.Fatal(err)
	}
	got, err := Latest(time.Now().Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	ev, ok := got["s1"]
	if !ok || ev.HookEventName != "SessionEnd" || ev.Reason != "ember" || ev.At.IsZero() {
		t.Fatalf("got %+v", got)
	}
}
