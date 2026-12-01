package monitor

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/StefanoFibbi/ember/internal/events"
)

func setup(t *testing.T) (projects string) {
	t.Helper()
	t.Setenv("EMBER_HOME", t.TempDir())
	t.Setenv(events.SkipEnv, "")
	return t.TempDir()
}

func record(t *testing.T, ev string) {
	t.Helper()
	if err := events.Record(strings.NewReader(ev)); err != nil {
		t.Fatal(err)
	}
}

func TestStates(t *testing.T) {
	projects := setup(t)
	dir := filepath.Join(projects, "-Users-ste-proj")

	// done: finished turn, unseen -> Completed
	writeJSONL(t, filepath.Join(dir, "done.jsonl"),
		map[string]any{"type": "ai-title", "aiTitle": "Fix the login bug", "sessionId": "done"},
		user("u1", "", ts(-10*time.Minute), "fix the login bug"),
		assistant("a1", "u1", ts(-9*time.Minute), "m1", "end_turn", text("Fixed it.\nAll tests pass.")),
	)
	// approval: tool call pending + permission event -> NeedsApproval
	writeJSONL(t, filepath.Join(dir, "approval.jsonl"),
		user("u1", "", ts(-3*time.Minute), "deploy it"),
		assistant("a1", "u1", ts(-2*time.Minute), "m1", "tool_use", toolUse("t1", "Bash", map[string]any{"command": "make deploy", "description": "Deploy to staging"})),
	)
	// question: AskUserQuestion pending -> NeedsAnswer
	writeJSONL(t, filepath.Join(dir, "question.jsonl"),
		user("u1", "", ts(-3*time.Minute), "pick a name"),
		assistant("a1", "u1", ts(-2*time.Minute), "m1", "tool_use", toolUse("t1", "AskUserQuestion", map[string]any{"questions": []any{map[string]any{"question": "Which name do you prefer?"}}})),
	)
	// working: tool result just recorded -> Working
	writeJSONL(t, filepath.Join(dir, "working.jsonl"),
		user("u1", "", ts(-1*time.Minute), "run the tests"),
		assistant("a1", "u1", ts(-50*time.Second), "m1", "tool_use", toolUse("t1", "Bash", map[string]any{"description": "Run tests"})),
		user("u2", "a1", ts(-10*time.Second), toolResult("t1")),
	)
	record(t, `{"hook_event_name":"PermissionRequest","session_id":"approval","tool_name":"Bash"}`)

	m := New(Options{ProjectsDir: projects})
	sessions, err := m.Scan()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]*Session{}
	for _, s := range sessions {
		got[s.ID] = s
	}
	want := map[string]State{"done": Completed, "approval": NeedsApproval, "question": NeedsAnswer, "working": Working}
	for id, st := range want {
		if got[id] == nil {
			t.Fatalf("session %s missing", id)
		}
		if got[id].State != st {
			t.Errorf("%s: state %v, want %v (detail %q)", id, got[id].State, st, got[id].Detail)
		}
	}
	if sessions[0].ID != "approval" {
		t.Errorf("most urgent first: got %s", sessions[0].ID)
	}
	if got["done"].Title != "Fix the login bug" {
		t.Errorf("title = %q", got["done"].Title)
	}
	if !strings.Contains(got["approval"].Detail, "Deploy to staging") {
		t.Errorf("approval detail = %q", got["approval"].Detail)
	}
	if got["question"].Detail != "Which name do you prefer?" {
		t.Errorf("question detail = %q", got["question"].Detail)
	}

	// Once seen, a completed session becomes idle.
	if err := MarkSeen("done"); err != nil {
		t.Fatal(err)
	}
	sessions, _ = m.Scan()
	for _, s := range sessions {
		if s.ID == "done" && s.State != Idle {
			t.Errorf("seen session state = %v, want idle", s.State)
		}
	}

	// Once the tool runs after approval, the session is working again.
	record(t, `{"hook_event_name":"PostToolUse","session_id":"approval","tool_name":"Bash"}`)
	sessions, _ = m.Scan()
	for _, s := range sessions {
		if s.ID == "approval" && s.State != Working {
			t.Errorf("after approval state = %v, want working", s.State)
		}
	}
}

func TestSubagents(t *testing.T) {
	projects := setup(t)
	dir := filepath.Join(projects, "-Users-ste-proj")
	prompt := "Find every caller of Login and list them."
	writeJSONL(t, filepath.Join(dir, "p.jsonl"),
		user("u1", "", ts(-5*time.Minute), "refactor login"),
		assistant("a1", "u1", ts(-4*time.Minute), "m1", "tool_use",
			toolUse("t1", "Agent", map[string]any{"description": "Find Login callers", "subagent_type": "Explore", "prompt": prompt})),
		user("u2", "a1", ts(-2*time.Minute), toolResult("t1")),
		assistant("a2", "u2", ts(-1*time.Minute), "m2", "end_turn", text("Done.")),
	)
	writeJSONL(t, filepath.Join(dir, "p", "subagents", "agent-abc123.jsonl"),
		user("x1", "", ts(-4*time.Minute), prompt),
		assistant("x2", "x1", ts(-3*time.Minute), "n1", "tool_use", toolUse("g1", "Grep", map[string]any{"pattern": "Login("})),
		user("x3", "x2", ts(-3*time.Minute), toolResult("g1")),
		assistant("x4", "x3", ts(-2*time.Minute), "n2", "end_turn", text("Callers: auth.go, api.go")),
	)
	sessions, err := New(Options{ProjectsDir: projects}).Scan()
	if err != nil || len(sessions) != 1 {
		t.Fatalf("sessions = %d, err = %v", len(sessions), err)
	}
	subs := sessions[0].Subagents
	if len(subs) != 1 {
		t.Fatalf("subagents = %d", len(subs))
	}
	a := subs[0]
	if a.ID != "abc123" || a.Type != "Explore" || a.Description != "Find Login callers" || a.Running {
		t.Errorf("subagent = %+v", a)
	}
	if a.Conv.LastText != "Callers: auth.go, api.go" || len(a.Conv.Tools) != 1 {
		t.Errorf("subagent conv: text %q tools %d", a.Conv.LastText, len(a.Conv.Tools))
	}
}

func TestCacheExpiry(t *testing.T) {
	projects := setup(t)
	dir := filepath.Join(projects, "-x")
	start := time.Now().Add(-20 * time.Minute)
	writeJSONL(t, filepath.Join(dir, "c.jsonl"),
		user("u1", "", start.UTC().Format(time.RFC3339Nano), "hi"),
		assistant("a1", "u1", start.Add(3*time.Minute).UTC().Format(time.RFC3339Nano), "m1", "end_turn", text("hello")),
	)
	sessions, _ := New(Options{ProjectsDir: projects}).Scan()
	c := sessions[0].Conv
	// The TTL runs from when the request was sent (the prompt), not the reply.
	want := start.Add(time.Hour)
	if d := c.CacheExpiresAt().Sub(want); d > time.Second || d < -time.Second {
		t.Errorf("expires %v, want %v", c.CacheExpiresAt(), want)
	}
	if c.LastUsage.Context() != 70503 {
		t.Errorf("context = %d", c.LastUsage.Context())
	}
}
