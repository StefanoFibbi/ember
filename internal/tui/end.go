package tui

import (
	"errors"
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/StefanoFibbi/ember/internal/events"
	"github.com/StefanoFibbi/ember/internal/monitor"
	"github.com/StefanoFibbi/ember/internal/term"
)

// terminate ends a session's Claude Code process; tests replace it.
var terminate = term.Terminate

// askEnd starts ending s (x): it checks that s is idle and that ember knows
// its process, then asks for confirmation.
func (m *Model) askEnd(s *monitor.Session) {
	if s == nil {
		return
	}
	title := clip(s.Title, 40)
	switch s.State {
	case monitor.Idle, monitor.Completed:
	case monitor.Ended:
		m.flash = title + " has already ended."
		return
	case monitor.Working:
		m.flash = "Claude is working in " + title + ": wait for it to finish, or stop it in its tab."
		return
	default:
		m.flash = title + " is waiting on you: answer it, or quit it in its tab."
		return
	}
	if _, ok := term.Load(events.Dir(), s.ID); !ok {
		m.flash = "ember doesn't know this session's process yet. It learns it the next time the session does something."
		return
	}
	m.confirmEnd = s.ID
	m.flash = ""
}

// confirmLine is the question shown while confirming x.
func (m *Model) confirmLine() string {
	title := m.confirmEnd
	if s := m.sessionByID(m.confirmEnd); s != nil {
		title = clip(s.Title, 40)
	}
	return fmt.Sprintf("End %s? Its Claude Code process exits; resume it later with claude --resume. y: end, any other key: cancel", title)
}

// endKey answers the confirmation: y ends the session, anything else cancels.
func (m Model) endKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	id := m.confirmEnd
	m.confirmEnd = ""
	if k.String() != "y" && k.String() != "Y" {
		m.flash = ""
		return m, nil
	}
	s := m.sessionByID(id)
	if s == nil {
		m.flash = "This session is no longer listed."
		return m, nil
	}
	title := clip(s.Title, 40)
	project := s.Project
	m.flash = "Ending " + title + "…"
	return m, func() tea.Msg {
		in, ok := term.Load(events.Dir(), id)
		if !ok {
			return jumpMsg{"ember doesn't know this session's process yet."}
		}
		err := terminate(in)
		switch {
		case errors.Is(err, term.ErrGone):
			// Already gone: still mark it ended below.
		case errors.Is(err, term.ErrUnsupported):
			return jumpMsg{"ember can't end this session here: quit it in its tab (/exit)."}
		case err != nil:
			return jumpMsg{"Couldn't end " + title + ": " + err.Error()}
		}
		// Claude Code may not run its SessionEnd hook when signalled, so
		// record the end ourselves: the list and the warmer see it at once.
		_ = events.Append(events.Event{HookEventName: "SessionEnd", SessionID: id, Cwd: project, Reason: "ember"})
		return jumpMsg{"Ended " + title + ". To continue it: claude --resume " + id}
	}
}
