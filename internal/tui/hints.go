package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/StefanoFibbi/ember/internal/ask"
	"github.com/StefanoFibbi/ember/internal/monitor"
)

// hint is one key shown in the header.
type hint struct{ key, label string }

// keyStyle draws a key as a badge, in the help screen.
var keyStyle = lipgloss.NewStyle().Bold(true).Background(lipgloss.AdaptiveColor{Light: "130", Dark: "214"}).
	Foreground(lipgloss.AdaptiveColor{Light: "231", Dark: "16"})

// fit fills the space under the header: body at the top, footer (if any)
// on the last line, cut to fit.
func (m Model) fit(body, footer string) string {
	h := m.height - headerHeight
	if m.height <= 0 {
		h = 40
	}
	lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
	room := h
	if footer != "" {
		room -= strings.Count(footer, "\n") + 1
	}
	if len(lines) > room {
		lines = lines[:max(0, room)]
	}
	for len(lines) < room {
		lines = append(lines, "")
	}
	if footer != "" {
		lines = append(lines, footer)
	}
	return strings.Join(lines, "\n")
}

func (m Model) quitHint() hint {
	if n := m.activeWarm(); n > 0 && !m.cfg.KeepWarmAfterQuit {
		return hint{"q", fmt.Sprintf("quit (stops warming %d session%s)", n, plural(n))}
	}
	return hint{"q", "quit"}
}

// hints returns the keys for the current screen.
func (m Model) hints() []hint {
	if m.confirmEnd != "" {
		return []hint{{"y", "end session"}, {"any key", "cancel"}}
	}
	if m.picking != "" {
		return []hint{{"←/→", "choose"}, {"enter", "keep warm"}, {"1-5", "pick"}, {"esc", "cancel"}}
	}
	switch m.view {
	case settingsView:
		if m.setup {
			return []hint{{"↑/↓", "choose"}, {"←/→", "change"}, {"enter", "on Done to finish"}, {"esc", "finish"}}
		}
		return []hint{{"↑/↓", "choose"}, {"←/→", "change"}, {"?", "help"}, {"esc", "back"}}
	case helpView:
		return []hint{{"↑/↓", "scroll"}, {"esc", "back"}}
	case sessionView:
		return []hint{{"↑/↓", "sub-agent"}, {"enter", "open"}, {"c", "chat"}, {"o", "open tab"}, {"w", "warm on/off"}, {"x", "end"}, {"pgup/pgdn", "scroll"}, {"esc", "back"}, {"s", "settings"}, {"?", "help"}, m.quitHint()}
	case convView:
		tools := "tool output"
		if m.conv != nil && m.conv.tools {
			tools = "hide tool output"
		}
		h := []hint{{"type", "reply"}}
		if m.reply != nil && m.reply.req != nil {
			h = append(h, hint{"↑/↓ 1-9", "choose"}, hint{"enter", "send"})
			if m.reply.req.Kind() == ask.Question && len(m.reply.req.Questions()) > 1 {
				h = append(h, hint{"←/→ tab", "questions"})
			}
		} else {
			h = append(h, hint{"enter", "send"}, hint{"↑/↓", "scroll"})
		}
		return append(h, hint{"pgup/pgdn", "scroll"}, hint{"ctrl+o", "open tab"}, hint{"ctrl+t", tools}, hint{"ctrl+w", "keep warm"}, hint{"ctrl+d", "details"}, hint{"esc", "back"})
	case agentView:
		return []hint{{"pgup/pgdn", "scroll"}, {"esc", "back"}, {"?", "help"}, m.quitHint()}
	}
	list := []hint{{"↑/↓", "move"}, {"enter", "open"}, {"o", "open tab"}, {"w", "keep warm on/off"}, {"d", "details"}, {"x", "end"}, {"s", "settings"}}
	switch {
	case m.showOld:
		list = append(list, hint{"a", "hide old"})
	case m.hidden > 0:
		list = append(list, hint{"a", fmt.Sprintf("show %d hidden", m.hidden)})
	}
	if m.update.CanUpgrade {
		list = append(list, hint{"u", "update ember"})
	}
	return append(list, hint{"?", "help"}, m.quitHint())
}

// helpText is the full legend: keys, states and columns.
func (m Model) helpText() string {
	var b strings.Builder
	b.WriteString(heading.Render("ember help") + "\n")
	row := func(k, v string) {
		b.WriteString("  " + keyStyle.Render(" "+k+" ") + " " + v + "\n")
	}
	b.WriteString("\n" + m.section("Keys: session list") + "\n")
	row("↑/↓ j/k", "move between sessions")
	row("enter", "open the session's chat: the whole conversation, what Claude asks, and a box to reply")
	row("o", "switch to the terminal tab the session runs in (background sessions open right here)")
	row("w", "keep the session's cache warm (pick for how long), or stop")
	row("d", "the session's details: cache, sub-agents and how to resume it")
	row("x", "end an idle session: its Claude Code process exits (you confirm with y first); resume it later with claude --resume")
	row("s", "settings: live status, background warmer, warming defaults")
	row("ctrl+r", "refresh now (ember also refreshes every second)")
	row("a", "show or hide sessions idle for longer than the limit in settings (default 3 days), and ended ones if settings hide them")
	row("u", "update ember, when the list says a newer version is out (ember restarts)")
	row("?", "this help")
	row("q", "quit; unless you changed it in settings, this stops all warming")

	b.WriteString("\n" + m.section("Keys: chat") + "\n")
	row("type", "your next prompt; enter sends it (ember types it into the session's tab)")
	row("↑/↓ 1-9", "when Claude asks something, choose an answer; enter sends it")
	row("←/→ tab", "when Claude asks several questions, move between them and the Submit tab")
	row("type", "…or answer in your own words: a custom answer, what to do instead, or plan feedback")
	row("", "Claude's own prompt stays in the terminal too: whichever you answer first wins")
	row("pgup/pgdn", "scroll the conversation (the mouse wheel works too); ↑/↓ scroll when nothing is asked")
	row("ctrl+o", "switch to the session's terminal tab")
	row("ctrl+t", "show or hide each tool call's input and output")
	row("ctrl+w", "keep the cache warm, or stop")
	row("ctrl+d", "details and sub-agents")
	row("esc", "clear the box; with the box empty, go back")

	b.WriteString("\n" + m.section("Keys: details and sub-agent pages") + "\n")
	row("↑/↓", "choose a sub-agent")
	row("enter", "open the sub-agent's task, tool calls and result")
	row("x", "end the session, when it's idle")
	row("pgup/pgdn", "scroll (the mouse wheel works too)")
	row("esc", "go back")

	b.WriteString("\n" + m.section("States") + "\n")
	for _, s := range []struct {
		st   monitor.State
		desc string
	}{
		{monitor.NeedsApproval, "Claude is waiting for you to approve a tool call"},
		{monitor.NeedsAnswer, "Claude asked you a question"},
		{monitor.Failed, "the last turn ended with an error"},
		{monitor.Completed, "Claude finished; you haven't looked yet (opening it marks it seen)"},
		{monitor.Working, "Claude is working"},
		{monitor.Idle, "nothing to do"},
		{monitor.Ended, "the Claude Code session was closed"},
	} {
		b.WriteString("  " + stateStyle(s.st).Render(fmt.Sprintf("%s %-15s", stateIcon(s.st), s.st.String())) + s.desc + "\n")
	}

	b.WriteString("  " + warmMark() + " after the state: ember is keeping this idle session warm right now\n")

	b.WriteString("\n" + m.section("Columns") + "\n")
	col := func(k, v string) { b.WriteString("  " + bold.Render(fmt.Sprintf("%-11s", k)) + " " + v + "\n") }
	col("ACTIVE", "time since the session last did anything")
	col("TTL", "how long the prompt cache lasts after each request: 5m or 1h")
	col("EXPIRES IN", "time until the cache goes cold, counting ember's pings (\"cold\" once expired)")
	col("KEPT WARM", "whether ember keeps the cache warm, and until when")
	col("NEXT PING", "time until ember's next keep-warm ping, 10s (your lead) before expiry")
	col("AGENTS", "sub-agents the session started, and how many are running")
	return b.String()
}
