// Package monitor combines Claude Code transcripts with ember's hook event
// log into a list of sessions and what each one needs from you.
package monitor

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/StefanoFibbi/ember/internal/events"
	"github.com/StefanoFibbi/ember/internal/transcript"
)

// State is what a session needs, most urgent first.
type State int

const (
	NeedsApproval State = iota // waiting for you to allow a tool
	NeedsAnswer                // asked you a question
	Failed                     // the turn ended with an API error
	Completed                  // finished a turn you haven't looked at yet
	Working                    // Claude is working
	Idle                       // finished, and you've seen it (or it's old)
	Ended                      // the Claude Code process exited
)

func (s State) String() string {
	return [...]string{"needs approval", "question", "failed", "completed", "working", "idle", "ended"}[s]
}

// NeedsYou reports whether the state should be flagged for attention.
func (s State) NeedsYou() bool { return s <= Completed }

// Subagent is one sub-agent run inside a session.
type Subagent struct {
	ID          string
	Type        string // subagent_type from the Agent tool call, if found
	Description string
	Running     bool
	Conv        *transcript.Conversation
}

// Session is one Claude Code conversation.
type Session struct {
	ID        string
	Project   string // working directory
	Title     string
	State     State
	Detail    string // what it's waiting on, or the latest status line
	Conv      *transcript.Conversation
	Event     *events.Event // latest hook event, if any
	Subagents []Subagent
}

// LastActive is the later of the transcript's last record and the latest hook event.
func (s *Session) LastActive() time.Time {
	t := s.Conv.LastActive
	if s.Event != nil && s.Event.At.After(t) {
		t = s.Event.At
	}
	return t
}

// Options control which sessions are listed.
type Options struct {
	ProjectsDir  string        // default ~/.claude/projects
	MaxAge       time.Duration // ignore sessions idle longer than this (default 7 days)
	CompletedFor time.Duration // a finished turn counts as "completed" (needs you) for this long if unseen (default 24h)
}

// ProjectsDir returns Claude Code's transcript directory.
func ProjectsDir() string {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return filepath.Join(d, "projects")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "projects")
}

// Monitor scans sessions, re-parsing only transcripts that changed.
type Monitor struct {
	opts  Options
	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	size  int64
	mtime time.Time
	conv  *transcript.Conversation
}

// New returns a Monitor with defaults filled in.
func New(opts Options) *Monitor {
	if opts.ProjectsDir == "" {
		opts.ProjectsDir = ProjectsDir()
	}
	if opts.MaxAge == 0 {
		opts.MaxAge = 7 * 24 * time.Hour
	}
	if opts.CompletedFor == 0 {
		opts.CompletedFor = 24 * time.Hour
	}
	return &Monitor{opts: opts, cache: map[string]cached{}}
}

func (m *Monitor) parse(path string, fi os.FileInfo) *transcript.Conversation {
	m.mu.Lock()
	c, ok := m.cache[path]
	m.mu.Unlock()
	if ok && c.size == fi.Size() && c.mtime.Equal(fi.ModTime()) {
		return c.conv
	}
	conv, err := transcript.ParseFile(path)
	if err != nil && conv == nil {
		return nil
	}
	if conv.LastActive.IsZero() {
		conv.LastActive = fi.ModTime()
	}
	m.mu.Lock()
	m.cache[path] = cached{fi.Size(), fi.ModTime(), conv}
	m.mu.Unlock()
	return conv
}

// Scan lists recent sessions, most urgent first.
func (m *Monitor) Scan() ([]*Session, error) {
	now := time.Now()
	evs, err := events.Latest(now.Add(-m.opts.MaxAge))
	if err != nil {
		evs = map[string]events.Event{}
	}
	seen := LoadSeen()

	files, err := filepath.Glob(filepath.Join(m.opts.ProjectsDir, "*", "*.jsonl"))
	if err != nil {
		return nil, err
	}
	var out []*Session
	for _, path := range files {
		fi, err := os.Stat(path)
		if err != nil || now.Sub(fi.ModTime()) > m.opts.MaxAge {
			continue
		}
		conv := m.parse(path, fi)
		if conv == nil || conv.Status == transcript.StatusEmpty {
			continue
		}
		id := strings.TrimSuffix(filepath.Base(path), ".jsonl")
		s := &Session{ID: id, Project: conv.Cwd, Title: conv.Title, Conv: conv}
		if ev, ok := evs[id]; ok {
			ev := ev
			s.Event = &ev
		}
		s.Subagents = m.subagents(path, conv)
		classify(s, seen[id], now, m.opts.CompletedFor)
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].State != out[j].State {
			return out[i].State < out[j].State
		}
		return out[i].LastActive().After(out[j].LastActive())
	})
	return out, nil
}

// classify decides the session's state from its transcript and latest hook event.
// A hook event wins when it is at least as new as the transcript, because the
// transcript can't tell a running tool from one waiting for permission.
func classify(s *Session, seenAt time.Time, now time.Time, completedFor time.Duration) {
	c := s.Conv
	state := Idle
	detail := ""
	switch c.Status {
	case transcript.StatusWorking, transcript.StatusToolPending:
		state = Working
		if n := len(c.Pending); n > 0 {
			p := c.Pending[n-1]
			detail = strings.TrimSpace(p.Name + " " + p.Summary)
		}
	case transcript.StatusQuestion:
		state = NeedsAnswer
		detail = c.Pending[len(c.Pending)-1].Summary
	case transcript.StatusDone:
		state = Completed
		detail = transcript.PlainLine(c.LastText, 120)
	}

	if ev := s.Event; ev != nil && !ev.At.Before(c.LastActive.Add(-2*time.Second)) {
		switch ev.HookEventName {
		case "PermissionRequest":
			switch ev.ToolName {
			case "AskUserQuestion", "ExitPlanMode":
				// Questions and plans reach hooks as permission requests too.
				state = NeedsAnswer
				if n := len(c.Pending); n > 0 {
					detail = c.Pending[n-1].Summary
				}
				if ev.ToolName == "ExitPlanMode" {
					detail = "approve the plan?"
				}
			default:
				state, detail = NeedsApproval, permissionDetail(c, ev)
			}
		case "Notification":
			switch ev.NotificationType {
			case "permission_prompt":
				state, detail = NeedsApproval, permissionDetail(c, ev)
			case "elicitation_dialog", "elicitation_url_dialog", "agent_needs_input":
				state, detail = NeedsAnswer, ev.Message
			case "idle_prompt":
				if state != NeedsAnswer {
					state = Completed
				}
			}
		case "UserPromptSubmit", "PostToolUse":
			state = Working
		case "Stop":
			if state != NeedsAnswer {
				state = Completed
			}
		case "StopFailure":
			state, detail = Failed, "the turn ended with an API error"
		case "SessionEnd":
			state = Ended
		case "SessionStart":
			if c.Status == transcript.StatusDone || c.Status == transcript.StatusEmpty {
				state = Idle
			}
		}
	}

	// Without hooks, a "working" transcript that hasn't moved in a long time
	// was most likely interrupted or closed.
	if state == Working && s.Event == nil && now.Sub(c.LastActive) > 30*time.Minute {
		state = Idle
		detail = "no activity for " + Ago(now, c.LastActive)
	}
	if state == Completed && (!seenAt.Before(s.LastActive()) || now.Sub(s.LastActive()) > completedFor) {
		state = Idle
	}
	s.State, s.Detail = state, detail
}

func permissionDetail(c *transcript.Conversation, ev *events.Event) string {
	if n := len(c.Pending); n > 0 {
		p := c.Pending[n-1]
		return strings.TrimSpace("allow " + p.Name + "? " + p.Summary)
	}
	if ev.Message != "" {
		return ev.Message
	}
	if ev.ToolName != "" {
		return "allow " + ev.ToolName + "?"
	}
	return "waiting for permission"
}

// subagents reads <session>/subagents/agent-*.jsonl next to the transcript.
func (m *Monitor) subagents(path string, parent *transcript.Conversation) []Subagent {
	dir := filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents")
	files, _ := filepath.Glob(filepath.Join(dir, "agent-*.jsonl"))
	if len(files) == 0 {
		return nil
	}
	// Match each sub-agent to the Agent tool call that started it, by prompt.
	calls := map[string]transcript.ToolCall{}
	for _, t := range parent.Tools {
		if t.Name != "Agent" && t.Name != "Task" {
			continue
		}
		if p, ok := t.Input["prompt"].(string); ok {
			calls[strings.TrimSpace(p)] = t
		}
	}
	var out []Subagent
	for _, f := range files {
		fi, err := os.Stat(f)
		if err != nil {
			continue
		}
		conv := m.parse(f, fi)
		if conv == nil {
			continue
		}
		sa := Subagent{
			ID:   strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "agent-"), ".jsonl"),
			Conv: conv,
		}
		if call, ok := calls[strings.TrimSpace(conv.FirstPrompt)]; ok {
			sa.Type, _ = call.Input["subagent_type"].(string)
			sa.Description = call.Summary
			sa.Running = !call.Done
		} else {
			sa.Running = conv.Status != transcript.StatusDone && time.Since(conv.LastActive) < 10*time.Minute
		}
		if sa.Description == "" {
			sa.Description = transcript.FirstLine(conv.FirstPrompt, 80)
		}
		out = append(out, sa)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Conv.Started.Before(out[j].Conv.Started) })
	return out
}

// Ago formats the time since t compactly, like "3m" or "2h".
func Ago(now, t time.Time) string {
	if t.IsZero() {
		return "?"
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return itoa(int(d.Minutes())) + "m"
	case d < 48*time.Hour:
		return itoa(int(d.Hours())) + "h"
	default:
		return itoa(int(d.Hours()/24)) + "d"
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

// seen.json records when you last looked at each session in ember, so a
// finished turn stops being flagged once you've seen it.

func seenPath() string { return filepath.Join(events.Dir(), "seen.json") }

// LoadSeen returns session id -> time last viewed.
func LoadSeen() map[string]time.Time {
	out := map[string]time.Time{}
	raw, err := os.ReadFile(seenPath())
	if err == nil {
		_ = json.Unmarshal(raw, &out)
	}
	return out
}

// MarkSeen records that you looked at a session now.
func MarkSeen(id string) error {
	seen := LoadSeen()
	seen[id] = time.Now()
	// Forget sessions not seen for a month.
	for k, t := range seen {
		if time.Since(t) > 30*24*time.Hour {
			delete(seen, k)
		}
	}
	raw, err := json.Marshal(seen)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(events.Dir(), 0o700); err != nil {
		return err
	}
	return os.WriteFile(seenPath(), raw, 0o600)
}
