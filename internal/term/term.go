// Package term finds and focuses the terminal tab a Claude Code session runs
// in. ember's hook records where each session runs (Capture, Save) and the
// UI later brings that tab to the front (Focus).
package term

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Info says where a session runs. Every field is optional: hooks inherit
// Claude Code's environment, and each terminal sets its own variables.
type Info struct {
	Program string `json:"program,omitempty"` // TERM_PROGRAM: Apple_Terminal, iTerm.app, ghostty, WezTerm, vscode…
	Bundle  string `json:"bundle,omitempty"`  // macOS app hosting the session (__CFBundleIdentifier)
	TTY     string `json:"tty,omitempty"`     // the session's terminal device, e.g. /dev/ttys003
	PID     int    `json:"pid,omitempty"`     // the claude process
	Cwd     string `json:"cwd,omitempty"`

	TmuxPane    string `json:"tmux_pane,omitempty"`   // TMUX_PANE, e.g. %3
	TmuxSocket  string `json:"tmux_socket,omitempty"` // first field of TMUX
	ItermID     string `json:"iterm_id,omitempty"`    // ITERM_SESSION_ID after the colon
	KittyWindow string `json:"kitty_window,omitempty"`
	KittyListen string `json:"kitty_listen,omitempty"`
	WeztermPane string `json:"wezterm_pane,omitempty"`

	// Job is the background-session id (claude --bg), from CLAUDE_JOB_DIR.
	// Such a session has no tab: ember opens it with claude attach.
	Job string `json:"job,omitempty"`

	// The session's message inbox (Claude Code 2.1.224+), for sending it a
	// prompt later.
	Socket string `json:"socket,omitempty"`
	Token  string `json:"token,omitempty"`
}

// Capture describes the terminal of the Claude Code process that ran this
// hook, from the environment and the process tree.
func Capture(cwd string) Info {
	env := os.Getenv
	in := Info{
		Program:     env("TERM_PROGRAM"),
		Bundle:      env("__CFBundleIdentifier"),
		Cwd:         cwd,
		TmuxPane:    env("TMUX_PANE"),
		KittyWindow: env("KITTY_WINDOW_ID"),
		KittyListen: env("KITTY_LISTEN_ON"),
		WeztermPane: env("WEZTERM_PANE"),
		Socket:      env("CLAUDE_CODE_MESSAGING_SOCKET"),
		Token:       env("CLAUDE_CODE_MESSAGING_TOKEN"),
	}
	if d := env("CLAUDE_JOB_DIR"); d != "" {
		in.Job = filepath.Base(d)
	}
	if t := env("TMUX"); t != "" {
		in.TmuxSocket, _, _ = strings.Cut(t, ",")
	}
	if id := env("ITERM_SESSION_ID"); id != "" {
		if _, after, ok := strings.Cut(id, ":"); ok {
			id = after
		}
		in.ItermID = id
	}
	in.PID, in.TTY = claudeTTY()
	return in
}

// Where is a short description of where the session runs, for the UI.
func (in Info) Where() string {
	app := AppName(in)
	switch {
	case in.Job != "":
		return "background session " + in.Job
	case in.TmuxPane != "":
		return "tmux pane " + in.TmuxPane + inApp(app)
	case in.TTY != "":
		return strings.TrimPrefix(in.TTY, "/dev/") + inApp(app)
	}
	return strings.TrimPrefix(inApp(app), " in ")
}

func inApp(app string) string {
	if app == "" {
		return ""
	}
	return " in " + app
}

// AppName is the terminal's display name, or "" when unknown.
func AppName(in Info) string {
	switch in.Program {
	case "Apple_Terminal":
		return "Terminal"
	case "iTerm.app":
		return "iTerm2"
	case "ghostty":
		return "Ghostty"
	case "WezTerm":
		return "WezTerm"
	case "vscode":
		if strings.Contains(strings.ToLower(in.Bundle), "cursor") {
			return "Cursor"
		}
		return "VS Code"
	case "tmux":
		return ""
	}
	if in.KittyWindow != "" {
		return "kitty"
	}
	return in.Program
}

// Dir holds one file per session.
func Dir(stateDir string) string { return filepath.Join(stateDir, "terms") }

// Save records where the session runs.
func Save(stateDir, sessionID string, in Info) error {
	if sessionID == "" || strings.ContainsAny(sessionID, `/\`) {
		return errors.New("bad session id")
	}
	if err := os.MkdirAll(Dir(stateDir), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	path := filepath.Join(Dir(stateDir), sessionID+".json")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Load returns where the session runs, if a hook recorded it.
func Load(stateDir, sessionID string) (Info, bool) {
	if sessionID == "" || strings.ContainsAny(sessionID, `/\`) {
		return Info{}, false
	}
	b, err := os.ReadFile(filepath.Join(Dir(stateDir), sessionID+".json"))
	if err != nil {
		return Info{}, false
	}
	var in Info
	if json.Unmarshal(b, &in) != nil {
		return Info{}, false
	}
	return in, true
}

// Known reports whether a hook already recorded the session.
func Known(stateDir, sessionID string) bool {
	_, err := os.Stat(filepath.Join(Dir(stateDir), sessionID+".json"))
	return err == nil
}

// ErrUnsupported means ember can't focus this kind of terminal.
var ErrUnsupported = errors.New("can't switch to this terminal")

func nameOr(in Info, def string) string {
	if n := AppName(in); n != "" {
		return n
	}
	return def
}
