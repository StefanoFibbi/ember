package transcript

import (
	"strings"
	"testing"
)

func TestEntries(t *testing.T) {
	lines := []string{
		`{"type":"user","uuid":"u1","timestamp":"2026-12-03T10:00:00Z","message":{"role":"user","content":"Fix the login bug"}}`,
		`{"type":"user","uuid":"u0","isMeta":true,"timestamp":"2026-12-03T10:00:00Z","message":{"role":"user","content":"meta"}}`,
		`{"type":"assistant","uuid":"a1","timestamp":"2026-12-03T10:00:01Z","message":{"id":"m1","role":"assistant","content":[{"type":"thinking","thinking":"let me look at the code"}]}}`,
		`{"type":"assistant","uuid":"a2","timestamp":"2026-12-03T10:00:02Z","message":{"id":"m1","role":"assistant","content":[{"type":"text","text":"Looking at **auth.go**."}]}}`,
		`{"type":"assistant","uuid":"a3","timestamp":"2026-12-03T10:00:03Z","message":{"id":"m1","role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"go test ./...","description":"Run tests"}}]}}`,
		`{"type":"user","uuid":"u2","timestamp":"2026-12-03T10:00:04Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":[{"type":"text","text":"FAIL auth"}],"is_error":true}]}}`,
		`{"type":"assistant","uuid":"s1","isSidechain":true,"timestamp":"2026-12-03T10:00:05Z","message":{"id":"m9","role":"assistant","content":[{"type":"text","text":"side chain"}]}}`,
		`{"type":"system","subtype":"compact_boundary","uuid":"c1","timestamp":"2026-12-03T10:00:06Z"}`,
		`{"type":"user","uuid":"u3","isCompactSummary":true,"timestamp":"2026-12-03T10:00:06Z","message":{"role":"user","content":"This session is being continued..."}}`,
		`{"type":"user","uuid":"u4","timestamp":"2026-12-03T10:00:07Z","message":{"role":"user","content":[{"type":"text","text":"[Request interrupted by user]"}]}}`,
		`{"type":"user","uuid":"u5","timestamp":"2026-12-03T10:00:08Z","message":{"role":"user","content":"<command-name>/clear</command-name>"}}`,
		`{"type":"assistant","uuid":"a4","timestamp":"2026-12-03T10:00:09Z","message":{"id":"m2","role":"assistant","content":[{"type":"tool_use","id":"t2","name":"AskUserQuestion","input":{"questions":[{"question":"Which DB?"}]}}]}}`,
	}
	got, err := Entries(strings.NewReader(strings.Join(lines, "\n")))
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		kind EntryKind
		text string
	}{
		{EntryPrompt, "Fix the login bug"},
		{EntryThinking, "let me look at the code"},
		{EntryText, "Looking at **auth.go**."},
		{EntryTool, "Run tests"},
		{EntryCompacted, ""},
		{EntryInterrupt, "[Request interrupted by user]"},
		{EntryTool, "Which DB?"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d entries, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i].Kind != w.kind || got[i].Text != w.text {
			t.Errorf("entry %d = %v %q, want %v %q", i, got[i].Kind, got[i].Text, w.kind, w.text)
		}
	}
	if tool := got[3]; !tool.Done || !tool.IsError || tool.Result != "FAIL auth" {
		t.Errorf("tool result not attached: %+v", tool)
	}
	if got[6].Done {
		t.Errorf("pending question marked done")
	}
}
