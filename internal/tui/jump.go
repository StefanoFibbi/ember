package tui

import (
	"errors"
	"os/exec"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/StefanoFibbi/ember/internal/events"
	"github.com/StefanoFibbi/ember/internal/monitor"
	"github.com/StefanoFibbi/ember/internal/term"
)

// jumpMsg reports how switching to a session's tab went.
type jumpMsg struct{ text string }

// jump switches to the terminal tab running s: it selects the tab and
// brings its window to the front. A background session (claude --bg) has
// no tab, so ember opens it right here with claude attach and comes back
// when you detach.
func (m *Model) jump(s *monitor.Session) tea.Cmd {
	if s == nil {
		return nil
	}
	if s.State == monitor.Ended {
		m.flash = "This session has ended. To continue it: claude --resume " + s.ID
		return nil
	}
	in, ok := term.Load(events.Dir(), s.ID)
	if !ok {
		m.flash = "ember doesn't know this session's tab yet. It learns it the next time the session does something."
		return nil
	}
	if in.Job != "" {
		c := exec.Command("claude", "attach", in.Job)
		return tea.ExecProcess(c, func(err error) tea.Msg {
			if err != nil {
				return jumpMsg{"claude attach " + in.Job + " failed: " + err.Error()}
			}
			return jumpMsg{""}
		})
	}
	title := clip(s.Title, 40)
	return func() tea.Msg {
		err := term.Focus(in)
		switch {
		case err == nil:
			return jumpMsg{"Switched to " + title + " (" + in.Where() + ")."}
		case errors.Is(err, term.ErrUnsupported):
			if in.Where() == "" {
				return jumpMsg{"ember can't switch to this session's terminal."}
			}
			return jumpMsg{"ember can't switch tabs in " + in.Where() + ": " + err.Error()}
		}
		return jumpMsg{"Couldn't switch to " + title + ": " + err.Error()}
	}
}
