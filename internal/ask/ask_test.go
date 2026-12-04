package ask

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const permInput = `{"session_id":"s1","hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"rm -rf build"}}`

// TestWaitWaitsWithoutUI: a prompt that appears while ember is closed can
// be answered once ember opens.
func TestWaitWaitsWithoutUI(t *testing.T) {
	dir := t.TempDir()
	poll = 10 * time.Millisecond
	var out bytes.Buffer
	done := make(chan struct{})
	go func() { Wait(dir, strings.NewReader(permInput), &out); close(done) }()
	var reqs []Request
	for i := 0; i < 100 && len(reqs) == 0; i++ {
		time.Sleep(10 * time.Millisecond)
		reqs = List(dir)
	}
	if len(reqs) != 1 {
		t.Fatal("hook didn't wait while ember was closed")
	}
	Heartbeat(dir) // ember opens
	if err := Reply(dir, reqs[0].ID, Answer{Allow: true}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("hook did not return after the answer")
	}
	if !strings.Contains(out.String(), `"allow"`) {
		t.Errorf("out = %q", out.String())
	}
}

func TestWaitPrintsYourAnswer(t *testing.T) {
	dir := t.TempDir()
	poll = 10 * time.Millisecond
	Heartbeat(dir)
	var out bytes.Buffer
	done := make(chan struct{})
	go func() { Wait(dir, strings.NewReader(permInput), &out); close(done) }()

	var reqs []Request
	for i := 0; i < 100 && len(reqs) == 0; i++ {
		time.Sleep(10 * time.Millisecond)
		reqs = List(dir)
	}
	if len(reqs) != 1 || reqs[0].Tool != "Bash" || reqs[0].Input["command"] != "rm -rf build" {
		t.Fatalf("requests = %+v", reqs)
	}
	if err := Reply(dir, reqs[0].ID, Answer{Message: "use make clean", Interrupt: false}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("hook did not return after the answer")
	}
	var got struct {
		Out struct {
			Event    string `json:"hookEventName"`
			Decision struct {
				Behavior string `json:"behavior"`
				Message  string `json:"message"`
			} `json:"decision"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("output %q: %v", out.String(), err)
	}
	if got.Out.Event != "PermissionRequest" || got.Out.Decision.Behavior != "deny" || got.Out.Decision.Message != "use make clean" {
		t.Errorf("decision = %+v", got)
	}
	if len(List(dir)) != 0 {
		t.Error("request left behind")
	}
	if err := Reply(dir, reqs[0].ID, Answer{Allow: true}); err == nil {
		t.Error("answered a request nobody waits for")
	}
}

func TestAnsweredElsewhere(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "s.jsonl")
	pending := `{"type":"assistant","uuid":"a1","timestamp":"2026-12-03T10:00:00Z","message":{"id":"m1","role":"assistant","stop_reason":"tool_use","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{}}]}}` + "\n"
	_ = os.WriteFile(path, []byte(pending), 0o600)
	if answeredElsewhere(path, "Bash") {
		t.Error("pending call counted as answered")
	}
	result := `{"type":"user","uuid":"u1","timestamp":"2026-12-03T10:00:05Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"denied","is_error":true}]}}` + "\n"
	_ = os.WriteFile(path, []byte(pending+result), 0o600)
	if !answeredElsewhere(path, "Bash") {
		t.Error("call with a result still counted as waiting")
	}
}

func TestQuestions(t *testing.T) {
	var r Request
	_ = json.Unmarshal([]byte(`{"tool_name":"AskUserQuestion","tool_input":{"questions":[{"question":"Red or blue?","header":"Colour","multiSelect":false,"options":[{"label":"Red"},{"label":"Blue","description":"calm"}]}]}}`), &r)
	qs := r.Questions()
	if r.Kind() != Question || len(qs) != 1 || qs[0].Options[1].Description != "calm" {
		t.Errorf("questions = %+v", qs)
	}
}
