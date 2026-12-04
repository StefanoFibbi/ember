// Package slash answers the /ember command typed inside a Claude Code
// session: "/ember 1h" keeps that session's prompt cache warm for an hour.
//
// A UserPromptSubmit hook (`ember hook --ember-prompt`) sees the command
// first, changes the warm list, and blocks the prompt with a one-line
// answer, so the command costs no tokens and adds nothing to the
// conversation.
package slash

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/StefanoFibbi/ember/internal/events"
	"github.com/StefanoFibbi/ember/internal/monitor"
	"github.com/StefanoFibbi/ember/internal/transcript"
	"github.com/StefanoFibbi/ember/internal/warm"
)

// Usage is shown for /ember help and for arguments ember can't read.
const Usage = "/ember 1h keeps this session's cache warm for an hour (30m, 2h, 1d also work, and a bare number counts as hours; /ember alone uses max_warm). /ember off stops. /ember status shows what ember is doing."

// Hook reads a UserPromptSubmit payload. For the /ember command it does
// what was asked and tells Claude Code to block the prompt, showing the
// answer; for any other prompt it prints nothing. It never fails: a hook
// error must not disturb a session.
func Hook(r io.Reader, w io.Writer) {
	if os.Getenv(events.SkipEnv) != "" {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r, 4<<20))
	if err != nil {
		return
	}
	var in struct {
		SessionID      string `json:"session_id"`
		TranscriptPath string `json:"transcript_path"`
		Prompt         string `json:"prompt"`
	}
	if json.Unmarshal(raw, &in) != nil || in.SessionID == "" {
		return
	}
	args, ok := events.SlashArgs(in.Prompt)
	if !ok {
		if strings.HasPrefix(strings.TrimSpace(in.Prompt), events.SlashCommand) {
			Log("hook", in.SessionID, in.Prompt, "not the /ember command")
		}
		return
	}
	msg := Run(in.SessionID, in.TranscriptPath, args, time.Now())
	Log("hook", in.SessionID, in.Prompt, msg)
	// "block" drops the prompt and shows the reason to you alone. The
	// other way to stop it, "continue": false, leaves the command and the
	// answer in the conversation for Claude to read on the next turn.
	out, _ := json.Marshal(map[string]any{"decision": "block", "reason": msg})
	_, _ = w.Write(append(out, '\n'))
}

// Run carries out one /ember command for a session and returns the line
// to show. transcriptPath may be empty: the session is then looked up
// among recent ones.
func Run(sessionID, transcriptPath, args string, now time.Time) string {
	store := &warm.Store{}
	arg := strings.ToLower(strings.Join(strings.Fields(args), ""))
	switch arg {
	case "help", "-h", "--help", "?":
		return "ember: " + Usage
	case "off", "stop", "0":
		entries, err := store.Load()
		if err != nil {
			return "ember: couldn't read the warm list: " + err.Error()
		}
		if e, ok := entries[sessionID]; !ok || !e.Active() {
			return "ember wasn't keeping this session warm."
		}
		if err := store.Disable(sessionID); err != nil {
			return "ember: couldn't stop warming: " + err.Error()
		}
		return "ember stopped keeping this session warm."
	case "status":
		return status(store, sessionID, now)
	}
	cfg, _ := warm.LoadConfig()
	d := time.Duration(cfg.MaxWarm)
	if arg != "" {
		if n, err := strconv.ParseFloat(arg, 64); err == nil {
			arg = strconv.FormatFloat(n, 'f', -1, 64) + "h" // a bare number means hours
		}
		v, err := warm.ParseDuration(arg)
		if err != nil || v <= 0 {
			return fmt.Sprintf("ember didn't understand %q. %s", args, Usage)
		}
		d = v
	}
	conv := conversation(sessionID, transcriptPath)
	entries, _ := store.Load()
	var exp time.Time
	if conv != nil {
		exp, _ = warm.Expiry(conv, entries[sessionID])
	}
	switch {
	case exp.IsZero():
		return "ember: nothing is cached for this session yet, so there is nothing to keep warm. Send a message first, then run /ember again."
	case !now.Before(exp):
		return fmt.Sprintf("ember: this session's cache already expired at %s, so there is nothing to keep warm. Your next message rebuilds it; run /ember again after that.", clock(exp, now))
	}
	if err := store.Enable(sessionID, d); err != nil {
		return "ember: couldn't turn warming on: " + err.Error()
	}
	msg := fmt.Sprintf("ember keeps this session's cache warm for %s, until %s.", short(d), clock(now.Add(d), now))
	if !warm.Running() {
		msg += " The warmer isn't running, so no pings go out yet: turn on Background warmer in ember's settings, or run `ember warmer` in another terminal."
	}
	return msg
}

func status(store *warm.Store, id string, now time.Time) string {
	entries, err := store.Load()
	if err != nil {
		return "ember: couldn't read the warm list: " + err.Error()
	}
	e, ok := entries[id]
	switch {
	case ok && e.Active() && now.Before(e.Until):
		msg := fmt.Sprintf("ember keeps this session warm until %s (%d ping%s so far, $%.2f).", clock(e.Until, now), e.Pings, plural(e.Pings), e.CostUSD)
		if !warm.Running() {
			msg += " The warmer isn't running, so no pings go out."
		}
		return msg
	case ok && !e.Active():
		return fmt.Sprintf("ember isn't keeping this session warm: it stopped at %s (%s). /ember 1h turns it on again.", clock(e.Stopped, now), e.StopReason)
	}
	return "ember isn't keeping this session warm. /ember 1h turns it on."
}

// conversation reads the session's transcript, or nil when there is none
// (a session that hasn't had a turn yet).
func conversation(id, path string) *transcript.Conversation {
	if path != "" {
		if c, err := transcript.ParseFile(path); err == nil {
			return c
		}
	}
	sessions, err := monitor.New(monitor.Options{}).Scan()
	if err != nil {
		return nil
	}
	for _, s := range sessions {
		if s.ID == id {
			return s.Conv
		}
	}
	return nil
}

// LogPath is where the /ember command notes what it received and
// answered, so a command that does the wrong thing can be traced.
func LogPath() string { return filepath.Join(events.Dir(), "slash.log") }

// Log appends one line to LogPath. via is "hook" or "command" (the
// fallback that has Claude run ember slash).
func Log(via, sessionID, input, answer string) {
	b, err := json.Marshal(map[string]any{
		"at": time.Now().UTC(), "via": via, "session_id": sessionID, "input": input, "answer": answer,
	})
	if err != nil {
		return
	}
	p := LogPath()
	if fi, err := os.Stat(p); err == nil && fi.Size() > 256<<10 {
		_ = os.Rename(p, p+".1")
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

// clock formats a time of day, with the weekday when it isn't today.
func clock(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	if t.YearDay() != now.YearDay() || t.Year() != now.Year() {
		return t.Format("Mon 15:04")
	}
	return t.Format("15:04")
}

// short formats a duration like "1h", "1h30m", "45m" or "2d".
func short(d time.Duration) string {
	d = d.Round(time.Minute)
	if d >= 24*time.Hour && d%(24*time.Hour) == 0 {
		return fmt.Sprintf("%dd", d/(24*time.Hour))
	}
	h, m := int(d.Hours()), int(d.Minutes())%60
	switch {
	case h > 0 && m == 0:
		return fmt.Sprintf("%dh", h)
	case h > 0:
		return fmt.Sprintf("%dh%02dm", h, m)
	}
	return fmt.Sprintf("%dm", m)
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
