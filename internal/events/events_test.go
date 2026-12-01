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
