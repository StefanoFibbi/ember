package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/StefanoFibbi/ember/internal/monitor"
)

// The key bar is pinned to the bottom row of every screen: keys are drawn
// as bright badges on a bar that stands out from the content.

type hint struct{ key, label string }

var (
	barBg    = lipgloss.AdaptiveColor{Light: "254", Dark: "236"}
	barStyle = lipgloss.NewStyle().Background(barBg).Foreground(lipgloss.AdaptiveColor{Light: "235", Dark: "252"})
	keyStyle = lipgloss.NewStyle().Bold(true).Background(lipgloss.AdaptiveColor{Light: "130", Dark: "214"}).
			Foreground(lipgloss.AdaptiveColor{Light: "231", Dark: "16"})
	warnKey = lipgloss.NewStyle().Bold(true).Background(lipgloss.AdaptiveColor{Light: "160", Dark: "203"}).
		Foreground(lipgloss.AdaptiveColor{Light: "231", Dark: "16"})
)

// keyBar renders hints across the full width. Hints that don't fit are
// dropped from the end, but the last one (usually quit) always stays.
func (m Model) keyBar(hints []hint) string {
	w := m.width
	if w <= 0 {
		w = 100
	}
	render := func(h hint) string {
		ks := keyStyle
		if strings.HasPrefix(h.label, "quit (stops") {
			ks = warnKey
		}
		return ks.Render(" "+h.key+" ") + barStyle.Render(" "+h.label+"  ")
	}
	keep := func(h hint) bool { return h.key == "?" || h.key == "q" || h.key == "esc" }
	join := func(hs []hint) string {
		var b strings.Builder
		b.WriteString(barStyle.Render(" "))
		for _, h := range hs {
			b.WriteString(render(h))
		}
		return b.String()
	}
	// Drop the last droppable hint until the bar fits; help, back and
	// quit always stay.
	hs := append([]hint(nil), hints...)
	for lipgloss.Width(join(hs)) > w {
		i := len(hs) - 1
		for i >= 0 && keep(hs[i]) {
			i--
		}
		if i < 0 {
			break
		}
		hs = append(hs[:i], hs[i+1:]...)
	}
	line := join(hs)
	if pad := w - lipgloss.Width(line); pad > 0 {
		line += barStyle.Render(strings.Repeat(" ", pad))
	}
	return line
}

// pinBottom puts footer on the last row of the screen, below body.
func (m Model) pinBottom(body, footer string) string {
	body = strings.TrimRight(body, "\n")
	lines := strings.Count(body, "\n") + 1
	footLines := strings.Count(footer, "\n") + 1
	gap := m.height - lines - footLines + 1
	if m.height <= 0 || gap < 1 {
		gap = 1
	}
	return body + strings.Repeat("\n", gap) + footer
}

func (m Model) quitHint() hint {
	if n := m.activeWarm(); n > 0 && !m.cfg.KeepWarmAfterQuit {
		return hint{"q", fmt.Sprintf("quit (stops warming %d session%s)", n, plural(n))}
	}
	return hint{"q", "quit"}
}

// hints returns the keys for the current screen.
func (m Model) hints() []hint {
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
		return []hint{{"↑/↓", "sub-agent"}, {"enter", "open"}, {"w", "warm on/off"}, {"pgup/pgdn", "scroll"}, {"esc", "back"}, {"s", "settings"}, {"?", "help"}, m.quitHint()}
	case agentView:
		return []hint{{"pgup/pgdn", "scroll"}, {"esc", "back"}, {"?", "help"}, m.quitHint()}
	}
	return []hint{{"↑/↓", "move"}, {"enter", "details"}, {"w", "keep warm on/off"}, {"s", "settings"}, {"r", "refresh"}, {"?", "help"}, m.quitHint()}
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
	row("enter", "open a session: its prompt, Claude's last message, cache and sub-agents")
	row("w", "keep the session's cache warm (pick for how long), or stop")
	row("s", "settings: live status, background warmer, warming defaults")
	row("r", "refresh now (ember also refreshes every second)")
	row("?", "this help")
	row("q", "quit; unless you changed it in settings, this stops all warming")
	b.WriteString("\n" + m.section("Keys: session and sub-agent pages") + "\n")
	row("↑/↓", "choose a sub-agent")
	row("enter", "open the sub-agent's task, tool calls and result")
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
