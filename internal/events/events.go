// Package events records Claude Code hook events to a local log and reads
// them back, so ember knows what each session is waiting on.
package events

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// SkipEnv is set by ember on Claude Code processes it starts itself (warming
// pings), so their hook events are not recorded as real sessions.
const SkipEnv = "EMBER_INTERNAL"

// Event is one hook invocation, as Claude Code sent it on stdin, plus the
// time ember received it.
type Event struct {
	At               time.Time `json:"at"`
	HookEventName    string    `json:"hook_event_name"`
	SessionID        string    `json:"session_id"`
	TranscriptPath   string    `json:"transcript_path,omitempty"`
	Cwd              string    `json:"cwd,omitempty"`
	NotificationType string    `json:"notification_type,omitempty"`
	Message          string    `json:"message,omitempty"`
	Matcher          string    `json:"matcher,omitempty"`
	Source           string    `json:"source,omitempty"` // SessionStart source
	Reason           string    `json:"reason,omitempty"` // SessionEnd reason
	AgentID          string    `json:"agent_id,omitempty"`
	AgentType        string    `json:"agent_type,omitempty"`
	ToolName         string    `json:"tool_name,omitempty"`
	PermissionMode   string    `json:"permission_mode,omitempty"`
}

const maxLogSize = 5 << 20

// Dir is ember's state directory (~/.ember, or $EMBER_HOME).
func Dir() string {
	if d := os.Getenv("EMBER_HOME"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".ember")
}

// LogPath is the event log file.
func LogPath() string { return filepath.Join(Dir(), "events.jsonl") }

// Record reads one hook payload from r and appends it to the log.
// It never fails loudly: a broken hook must not disturb Claude Code.
func Record(r io.Reader) error {
	_, err := RecordEvent(r)
	return err
}

// RecordEvent is Record, also returning the event it logged (zero when it
// logged nothing).
func RecordEvent(r io.Reader) (Event, error) {
	if os.Getenv(SkipEnv) != "" {
		return Event{}, nil
	}
	raw, err := io.ReadAll(io.LimitReader(r, 1<<20))
	if err != nil {
		return Event{}, err
	}
	var ev Event
	if err := json.Unmarshal(raw, &ev); err != nil {
		return Event{}, err
	}
	// Claude Code names the notification kind in different fields across
	// versions; keep whichever is present.
	if ev.NotificationType == "" {
		var extra struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal(raw, &extra)
		ev.NotificationType = extra.Type
	}
	if ev.HookEventName == "UserPromptSubmit" {
		// "/ember 1h" is answered by ember's own hook and never starts a
		// turn, so it must not make the session look busy.
		var extra struct {
			Prompt string `json:"prompt"`
		}
		_ = json.Unmarshal(raw, &extra)
		if _, ok := SlashArgs(extra.Prompt); ok {
			return Event{}, nil
		}
	}
	if ev.SessionID == "" {
		return Event{}, nil
	}
	ev.At = time.Now().UTC()
	if err := Append(ev); err != nil {
		return Event{}, err
	}
	return ev, nil
}

// Append adds ev to the log as it is, stamping it with the current time if
// it has none. ember uses it to record what it did itself, like ending a
// session.
func Append(ev Event) error {
	if ev.At.IsZero() {
		ev.At = time.Now().UTC()
	}
	line, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	// Keep the log small: rotate once it passes maxLogSize.
	if fi, err := os.Stat(LogPath()); err == nil && fi.Size() > maxLogSize {
		_ = os.Rename(LogPath(), LogPath()+".1")
	}
	f, err := os.OpenFile(LogPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(line, '\n'))
	return err
}

// SlashCommand is what you type in Claude Code to talk to ember.
const SlashCommand = "/ember"

// SlashArgs reports whether a prompt is the /ember command, and returns
// what follows it ("1h" for "/ember 1h").
func SlashArgs(prompt string) (string, bool) {
	p := strings.TrimSpace(prompt)
	if p == SlashCommand {
		return "", true
	}
	rest, ok := strings.CutPrefix(p, SlashCommand)
	if !ok || !strings.ContainsAny(rest[:1], " \t\n") {
		return "", false
	}
	return strings.TrimSpace(rest), true
}

// Latest returns the most recent event per session from the log, ignoring
// events older than since.
func Latest(since time.Time) (map[string]Event, error) {
	out := map[string]Event{}
	f, err := os.Open(LogPath())
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return latest(f, since)
}

func latest(r io.Reader, since time.Time) (map[string]Event, error) {
	out := map[string]Event{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		var ev Event
		if json.Unmarshal(sc.Bytes(), &ev) != nil || ev.SessionID == "" {
			continue
		}
		if ev.At.Before(since) {
			continue
		}
		// Sub-agent events describe a sub-agent, not the session's own state;
		// sub-agents are read from their transcripts instead.
		if ev.AgentID != "" || ev.HookEventName == "SubagentStart" || ev.HookEventName == "SubagentStop" {
			continue
		}
		if prev, ok := out[ev.SessionID]; !ok || !ev.At.Before(prev.At) {
			out[ev.SessionID] = ev
		}
	}
	return out, sc.Err()
}
