package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/StefanoFibbi/ember/internal/ask"
	"github.com/StefanoFibbi/ember/internal/events"
	"github.com/StefanoFibbi/ember/internal/monitor"
	"github.com/StefanoFibbi/ember/internal/transcript"
	"github.com/StefanoFibbi/ember/internal/warm"
)

// waiting puts a request in ember's state dir as the hook would, and
// returns the model with it listed.
func waiting(t *testing.T, tool string, input map[string]any, suggestions []map[string]any) (Model, ask.Request) {
	t.Helper()
	t.Setenv("EMBER_HOME", t.TempDir())
	req := ask.Request{ID: "r1", SessionID: "s1", Tool: tool, Input: input, Suggestions: suggestions, At: time.Now(), PID: os.Getpid()}
	b, _ := json.Marshal(req)
	dir := ask.Dir(events.Dir())
	_ = os.MkdirAll(dir, 0o700)
	if err := os.WriteFile(filepath.Join(dir, "r1.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	s := &monitor.Session{ID: "s1", Title: "Fix Safari login", State: monitor.NeedsApproval, Conv: &transcript.Conversation{}}
	m := New(nil, Actions{})
	m.cfg = warm.DefaultConfig()
	out, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 45})
	m = out.(Model)
	out, _ = m.Update(scanMsg{sessions: []*monitor.Session{s}, asks: ask.List(events.Dir()), warm: map[string]warm.Entry{}})
	return out.(Model), req
}

// answered runs the command a key returned and reads the answer it wrote.
func answered(t *testing.T, cmd tea.Cmd) ask.Answer {
	t.Helper()
	if cmd == nil {
		t.Fatal("no answer sent")
	}
	if msg, ok := cmd().(sentMsg); !ok || strings.HasPrefix(msg.text, "Couldn't") {
		t.Fatalf("send: %+v", msg)
	}
	b, err := os.ReadFile(filepath.Join(ask.Dir(events.Dir()), "r1.answer.json"))
	if err != nil {
		t.Fatal(err)
	}
	var a ask.Answer
	_ = json.Unmarshal(b, &a)
	return a
}

func TestReplyAllowsATool(t *testing.T) {
	sugg := []map[string]any{{"type": "addRules", "behavior": "allow", "destination": "localSettings", "rules": []any{map[string]any{"toolName": "Bash", "ruleContent": "npm test"}}}}
	m, _ := waiting(t, "Bash", map[string]any{"command": "npm test", "description": "Run the tests"}, sugg)
	out, _ := m.Update(key("r"))
	m = out.(Model)
	if m.view != convView || !strings.Contains(m.vp.View(), "$ npm test") || !strings.Contains(m.vp.View(), "Bash(npm test)") {
		t.Fatalf("reply page:\n%s", m.vp.View())
	}
	out, cmd := m.Update(key("2"))
	m = out.(Model)
	a := answered(t, cmd)
	if !a.Allow || len(a.UpdatedPermissions) != 1 || m.view != convView || m.reply.req != nil {
		t.Errorf("answer = %+v, view %v", a, m.view)
	}
}

func TestReplyDeniesWithAReason(t *testing.T) {
	m, _ := waiting(t, "Bash", map[string]any{"command": "rm -rf /"}, nil)
	m, _ = pressAll(m, "r")
	for _, r := range "use make clean" {
		out, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = out.(Model)
	}
	_, cmd := m.Update(key("enter"))
	if a := answered(t, cmd); a.Allow || !strings.Contains(a.Message, "use make clean") || a.Interrupt {
		t.Errorf("answer = %+v", a)
	}
}

func TestReplyAnswersQuestions(t *testing.T) {
	m, _ := waiting(t, "AskUserQuestion", map[string]any{"questions": []any{
		map[string]any{"question": "Which DB?", "header": "DB", "options": []any{map[string]any{"label": "Postgres"}, map[string]any{"label": "SQLite"}}},
		map[string]any{"question": "Which ORM?", "header": "ORM", "multiSelect": true, "options": []any{map[string]any{"label": "sqlc"}, map[string]any{"label": "gorm"}}},
	}}, nil)
	m, _ = pressAll(m, "r", "2") // SQLite
	if m.reply == nil || m.reply.qIdx != 1 {
		t.Fatal("did not move to the second question")
	}
	m, _ = pressAll(m, "1", "2", "4") // tick both, Done
	if m.reply.qIdx != 2 || !strings.Contains(m.vp.View(), "Review your answers") {
		t.Fatalf("did not move to the Submit tab:\n%s", m.vp.View())
	}
	_, cmd := m.Update(key("enter")) // Submit answers
	a := answered(t, cmd)
	got, _ := a.UpdatedInput["answers"].(map[string]any)
	if !a.Allow || got["Which DB?"] != "SQLite" || got["Which ORM?"] != "sqlc, gorm" || a.UpdatedInput["questions"] == nil {
		t.Errorf("answer = %+v", a)
	}
}

func TestReplyStepsThroughQuestions(t *testing.T) {
	m, _ := waiting(t, "AskUserQuestion", map[string]any{"questions": []any{
		map[string]any{"question": "Which DB?", "header": "DB", "options": []any{map[string]any{"label": "Postgres"}, map[string]any{"label": "SQLite"}}},
		map[string]any{"question": "Which cache?", "header": "Cache", "options": []any{map[string]any{"label": "Redis"}, map[string]any{"label": "None"}}},
	}}, nil)
	m, _ = pressAll(m, "r")
	if v := m.vp.View(); !strings.Contains(v, "DB") || !strings.Contains(v, "Submit") {
		t.Fatalf("no question tabs:\n%s", v)
	}
	// Skip ahead to the Submit tab: it won't send with answers missing.
	m, _ = pressAll(m, "right", "right")
	if m.reply.qIdx != 2 {
		t.Fatalf("qIdx = %d, want the Submit tab", m.reply.qIdx)
	}
	m, cmd := pressAll(m, "enter")
	if cmd != nil || m.reply.qIdx != 0 || !strings.Contains(m.flash, "nswer") {
		t.Fatalf("submitted with answers missing: qIdx %d flash %q", m.reply.qIdx, m.flash)
	}
	// Answer both, then go back and change the first.
	m, _ = pressAll(m, "1", "2")
	if m.reply.qIdx != 2 {
		t.Fatalf("qIdx = %d after answering both", m.reply.qIdx)
	}
	m, _ = pressAll(m, "left", "left")
	if m.reply.qIdx != 0 || m.reply.sel != 0 || m.chosenOption() != 0 {
		t.Fatalf("back on the first question: qIdx %d sel %d chosen %d", m.reply.qIdx, m.reply.sel, m.chosenOption())
	}
	if !strings.Contains(m.vp.View(), "← your answer") {
		t.Fatalf("earlier answer not marked:\n%s", m.vp.View())
	}
	m, _ = pressAll(m, "2") // SQLite instead; the next unanswered is none, so Submit
	if m.reply.qIdx != 2 {
		t.Fatalf("qIdx = %d after re-answering", m.reply.qIdx)
	}
	// Going back shows the earlier answer picked; tab moves on again.
	m, _ = pressAll(m, "shift+tab")
	if m.reply.qIdx != 1 || m.reply.sel != 1 {
		t.Fatalf("second question: qIdx %d sel %d", m.reply.qIdx, m.reply.sel)
	}
	_, cmd = pressAll(m, "tab", "enter")
	a := answered(t, cmd)
	got, _ := a.UpdatedInput["answers"].(map[string]any)
	if got["Which DB?"] != "SQLite" || got["Which cache?"] != "None" {
		t.Errorf("answers = %v", got)
	}
}

// TestReplyKeepsTicksAndDrafts: ticks count as soon as you make them, and
// text you typed waits for you, when you move between questions.
func TestReplyKeepsTicksAndDrafts(t *testing.T) {
	m, _ := waiting(t, "AskUserQuestion", map[string]any{"questions": []any{
		map[string]any{"question": "Rollout?", "header": "Rollout", "options": []any{map[string]any{"label": "Latest"}, map[string]any{"label": "Draft"}}},
		map[string]any{"question": "Platforms?", "header": "Platforms", "multiSelect": true, "options": []any{map[string]any{"label": "macOS"}, map[string]any{"label": "Windows"}, map[string]any{"label": "Linux"}}},
	}}, nil)
	m, _ = pressAll(m, "r", "right", "2") // tick Windows only
	m, _ = pressAll(m, "left")
	for _, r := range "half typed" {
		out, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = out.(Model)
	}
	m, _ = pressAll(m, "tab")
	if !m.reply.multi[1] || m.reply.multi[0] || m.reply.answers["Platforms?"] != "Windows" || m.reply.sel != 1 {
		t.Fatalf("ticks lost: multi %v answers %v sel %d", m.reply.multi, m.reply.answers, m.reply.sel)
	}
	if v := m.vp.View(); !strings.Contains(v, "☒ Platforms") {
		t.Fatalf("Platforms not marked answered:\n%s", v)
	}
	m, _ = pressAll(m, "shift+tab")
	if m.reply.input.Value() != "half typed" || m.reply.sel != 2 {
		t.Fatalf("draft lost: %q sel %d", m.reply.input.Value(), m.reply.sel)
	}
}

// TestReplyQuestionsKeepTheirHeight: moving between questions with
// different numbers of options doesn't move the page.
func TestReplyQuestionsKeepTheirHeight(t *testing.T) {
	m, _ := waiting(t, "AskUserQuestion", map[string]any{"questions": []any{
		map[string]any{"question": "Short?", "header": "A", "options": []any{map[string]any{"label": "x"}, map[string]any{"label": "y"}}},
		map[string]any{"question": "Long?", "header": "B", "multiSelect": true, "options": []any{
			map[string]any{"label": "a", "description": "1"}, map[string]any{"label": "b", "description": "2"},
			map[string]any{"label": "c", "description": "3"}, map[string]any{"label": "d", "description": "4"}}},
	}}, nil)
	m, _ = pressAll(m, "r")
	h := lipgloss.Height(m.vp.View())
	lines := m.vp.TotalLineCount()
	for _, k := range []string{"right", "right", "left", "left"} {
		m, _ = pressAll(m, k)
		if m.vp.TotalLineCount() != lines || lipgloss.Height(m.vp.View()) != h {
			t.Fatalf("after %s on tab %d: %d lines, want %d", k, m.reply.qIdx, m.vp.TotalLineCount(), lines)
		}
	}
}

// TestReplyKeepsAnswersWhenThePromptComesBack: if the request goes away
// for a moment and comes back under a new id, your answers stay.
func TestReplyKeepsAnswersWhenThePromptComesBack(t *testing.T) {
	m, req := waiting(t, "AskUserQuestion", map[string]any{"questions": []any{
		map[string]any{"question": "Which DB?", "header": "DB", "options": []any{map[string]any{"label": "Postgres"}, map[string]any{"label": "SQLite"}}},
		map[string]any{"question": "Which cache?", "header": "Cache", "options": []any{map[string]any{"label": "Redis"}, map[string]any{"label": "None"}}},
	}}, nil)
	m, _ = pressAll(m, "r", "2")
	req.ID = "r2"
	out, _ := m.Update(scanMsg{sessions: m.all, asks: []ask.Request{req}, warm: map[string]warm.Entry{}})
	m = out.(Model)
	if m.reply.req == nil || m.reply.req.ID != "r2" || m.reply.answers["Which DB?"] != "SQLite" {
		t.Fatalf("answers lost: %+v", m.reply.answers)
	}
}

func TestReplyAcceptsAPlan(t *testing.T) {
	m, _ := waiting(t, "ExitPlanMode", map[string]any{"plan": "## Plan\n1. Do it"}, nil)
	m, cmd := pressAll(m, "r", "1")
	_ = m
	a := answered(t, cmd)
	if !a.Allow || a.UpdatedInput["plan"] == nil || a.UpdatedPermissions[0]["mode"] != "acceptEdits" {
		t.Errorf("answer = %+v", a)
	}
}

func TestReplyClosesWhenAnsweredInTerminal(t *testing.T) {
	m, _ := waiting(t, "Bash", map[string]any{"command": "ls"}, nil)
	m, _ = pressAll(m, "r")
	out, _ := m.Update(scanMsg{sessions: m.all, warm: map[string]warm.Entry{}})
	m = out.(Model)
	if m.view != convView || m.reply.req != nil || !strings.Contains(m.flash, "terminal") {
		t.Errorf("view %v flash %q", m.view, m.flash)
	}
}

func pressAll(m Model, keys ...string) (Model, tea.Cmd) {
	var cmd tea.Cmd
	for _, k := range keys {
		var out tea.Model
		out, cmd = m.Update(key(k))
		m = out.(Model)
	}
	return m, cmd
}

// TestReplyShot writes the reply page to $EMBER_SHOT_REPLY, for screenshots.
func TestReplyShot(t *testing.T) {
	out := os.Getenv("EMBER_SHOT_REPLY")
	if out == "" {
		t.Skip("EMBER_SHOT_REPLY not set")
	}
	var m Model
	switch os.Getenv("EMBER_SHOT_KIND") {
	case "plan":
		m, _ = waiting(t, "ExitPlanMode", map[string]any{"plan": "## Fix the Safari login\n\n1. Set the session cookie to `SameSite=Lax` in `auth/cookie.go`.\n2. Add a test that follows the identity provider's redirect.\n3. Run the auth tests."}, nil)
	case "question":
		m, _ = waiting(t, "AskUserQuestion", map[string]any{"questions": []any{
			map[string]any{"question": "Which cookie setting should I use?", "header": "Cookie", "options": []any{
				map[string]any{"label": "SameSite=Lax", "description": "Works with the redirect; still blocks most cross-site requests"},
				map[string]any{"label": "SameSite=None; Secure", "description": "Sent everywhere, needs HTTPS"}}}}}, nil)
	case "questions", "review":
		m, _ = waiting(t, "AskUserQuestion", map[string]any{"questions": []any{
			map[string]any{"question": "Which cookie setting should I use?", "header": "Cookie", "options": []any{
				map[string]any{"label": "SameSite=Lax", "description": "Works with the redirect; still blocks most cross-site requests"},
				map[string]any{"label": "SameSite=None; Secure", "description": "Sent everywhere, needs HTTPS"}}},
			map[string]any{"question": "Which browsers should the test cover?", "header": "Browsers", "multiSelect": true, "options": []any{
				map[string]any{"label": "Safari"}, map[string]any{"label": "Chrome"}, map[string]any{"label": "Firefox"}}},
			map[string]any{"question": "Ship it behind a flag?", "header": "Rollout", "options": []any{
				map[string]any{"label": "Yes, a flag"}, map[string]any{"label": "No, ship it"}}}}}, nil)
		m, _ = pressAll(m, "r", "1", "1")
		if os.Getenv("EMBER_SHOT_KIND") == "review" {
			m, _ = pressAll(m, "5", "right")
		}
		if os.Getenv("EMBER_SHOT_BACK") != "" {
			m, _ = pressAll(m, "5", "2", "left", "left", "left")
		}
		if err := os.WriteFile(out, []byte(m.View()), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	default:
		sugg := []map[string]any{{"type": "addRules", "behavior": "allow", "destination": "localSettings", "rules": []any{map[string]any{"toolName": "Bash", "ruleContent": "go test ./auth/..."}}}}
		m, _ = waiting(t, "Bash", map[string]any{"command": "go test ./auth/...", "description": "Run the auth tests"}, sugg)
	}
	m, _ = pressAll(m, "r")
	if err := os.WriteFile(out, []byte(m.View()), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestReplyTextBoxTakesShortcutKeys(t *testing.T) {
	m, _ := waiting(t, "Bash", map[string]any{"command": "ls"}, nil)
	m, _ = pressAll(m, "r")
	for _, r := range "why? quit r o c" {
		out, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = out.(Model)
	}
	if m.view != convView || m.reply.input.Value() != "why? quit r o c" {
		t.Errorf("view %v, text %q", m.view, m.reply.input.Value())
	}
}

func TestReplyShowsAPromptItCantAnswer(t *testing.T) {
	t.Setenv("EMBER_HOME", t.TempDir())
	s := &monitor.Session{ID: "s1", Title: "Release", State: monitor.NeedsAnswer, Conv: &transcript.Conversation{
		Pending: []transcript.ToolCall{{Name: "AskUserQuestion", Input: map[string]any{"questions": []any{
			map[string]any{"question": "Which version?", "options": []any{map[string]any{"label": "0.2.0-beta.9"}}}}}}}}}
	m := New(nil, Actions{})
	m.cfg = warm.DefaultConfig()
	out, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 45})
	m = out.(Model)
	out, _ = m.Update(scanMsg{sessions: []*monitor.Session{s}, warm: map[string]warm.Entry{}})
	m = out.(Model)
	m, _ = pressAll(m, "r")
	if m.view != convView || !strings.Contains(m.vp.View(), "version?") || !strings.Contains(m.vp.View(), "started before the hook") {
		t.Fatalf("view %v flash %q:\n%s", m.view, m.flash, m.vp.View())
	}
	m, cmd := pressAll(m, "1")
	if cmd != nil || m.reply.req == nil || !strings.Contains(m.flash, "claude --resume s1") {
		t.Errorf("picking should explain, not send: flash %q", m.flash)
	}
	out, _ = m.Update(scanMsg{sessions: []*monitor.Session{s}, warm: map[string]warm.Entry{}})
	if out.(Model).reply.req == nil {
		t.Error("closed while the prompt is still open")
	}
}
