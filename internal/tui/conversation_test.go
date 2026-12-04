package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/StefanoFibbi/ember/internal/monitor"
	"github.com/StefanoFibbi/ember/internal/transcript"
	"github.com/StefanoFibbi/ember/internal/warm"
)

const sampleConversation = `{"type":"user","uuid":"u1","timestamp":"2026-12-03T10:00:00Z","message":{"role":"user","content":"Why does login fail on Safari?"}}
{"type":"assistant","uuid":"a1","timestamp":"2026-12-03T10:00:01Z","message":{"id":"m1","role":"assistant","content":[{"type":"thinking","thinking":"secret reasoning that stays folded"}]}}
{"type":"assistant","uuid":"a2","timestamp":"2026-12-03T10:00:02Z","message":{"id":"m1","role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Grep","input":{"pattern":"SameSite"}}]}}
{"type":"user","uuid":"u2","timestamp":"2026-12-03T10:00:03Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"auth/cookie.go:12"}]}}
{"type":"assistant","uuid":"a3","timestamp":"2026-12-03T10:00:04Z","message":{"id":"m1","role":"assistant","content":[{"type":"tool_use","id":"t2","name":"Bash","input":{"command":"go test ./auth/...","description":"Run the auth tests"}}]}}
{"type":"user","uuid":"u3","timestamp":"2026-12-03T10:00:05Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t2","content":"--- FAIL: TestCookie\nexpected SameSite=None","is_error":true}]}}
{"type":"assistant","uuid":"a4","timestamp":"2026-12-03T10:00:06Z","message":{"id":"m1","role":"assistant","content":[{"type":"text","text":"The session cookie is set with **SameSite=Strict**, which Safari drops on the redirect back from the identity provider.\n\n| Browser | Result |\n| --- | --- |\n| Chrome | works |\n| Safari | fails |\n\nShall I switch it to ` + "`Lax`" + `?"}]}}
`

func conversationModel(t *testing.T) Model {
	t.Helper()
	t.Setenv("EMBER_HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "s1.jsonl")
	if err := os.WriteFile(path, []byte(sampleConversation), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &monitor.Session{ID: "s1", Title: "Fix Safari login", State: monitor.Completed, Conv: &transcript.Conversation{Path: path}}
	m := New(nil, Actions{})
	m.cfg = warm.DefaultConfig()
	m.sessions = []*monitor.Session{s}
	m.all = m.sessions
	m.warmList = map[string]warm.Entry{}
	out, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 45})
	return out.(Model)
}

// run applies msg and then every command it returns, like bubbletea would,
// skipping timers.
func run(m Model, msg tea.Msg) Model {
	out, cmd := m.Update(msg)
	m = out.(Model)
	var feed func(tea.Cmd)
	feed = func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		switch res := cmd().(type) {
		case convMsg:
			out, _ = m.Update(res)
			m = out.(Model)
		case tea.BatchMsg:
			for _, c := range res {
				feed(c)
			}
		}
	}
	feed(cmd)
	return m
}

func TestConversationPage(t *testing.T) {
	m := conversationModel(t)
	m = run(m, key("enter"))
	if m.view != convView {
		t.Fatalf("view = %v, want the conversation", m.view)
	}
	body := m.conv.content
	for _, want := range []string{"Why does login fail on Safari?", "∴ Thinking (5 words)", "Run the auth tests", "SameSite=Strict"} {
		if !strings.Contains(body, want) {
			t.Errorf("conversation is missing %q", want)
		}
	}
	if strings.Contains(body, "secret reasoning") || strings.Contains(body, "go test ./auth") {
		t.Error("reasoning or tool input shown while folded")
	}

	m = run(m, tea.KeyMsg{Type: tea.KeyCtrlT})
	if !strings.Contains(m.conv.content, "$ go test ./auth/...") || !strings.Contains(m.conv.content, "expected SameSite=None") {
		t.Error("ctrl+t did not show tool input and output")
	}

	out, _ := m.Update(key("esc"))
	m = out.(Model)
	if m.view != listView {
		t.Errorf("esc went to %v, want the list", m.view)
	}
}

// TestConversationShot writes the rendered page to $EMBER_SHOT, for
// screenshots. Skipped unless the variable is set.
func TestConversationShot(t *testing.T) {
	out := os.Getenv("EMBER_SHOT")
	if out == "" {
		t.Skip("EMBER_SHOT not set")
	}
	m := conversationModel(t)
	if os.Getenv("EMBER_SHOT_LIST") == "" {
		m = run(m, key("c"))
	}
	if os.Getenv("EMBER_SHOT_TOOLS") != "" {
		m = run(m, tea.KeyMsg{Type: tea.KeyCtrlT})
	}
	if err := os.WriteFile(out, []byte(m.View()), 0o600); err != nil {
		t.Fatal(err)
	}
}
