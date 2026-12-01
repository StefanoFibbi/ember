// Package tui is ember's terminal interface: a list of Claude Code sessions,
// what each needs from you, and a drill-down into their sub-agents.
package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/StefanoFibbi/ember/internal/monitor"
	"github.com/StefanoFibbi/ember/internal/transcript"
)

const refreshEvery = 2 * time.Second

type view int

const (
	listView view = iota
	sessionView
	agentView
)

// Model is the bubbletea model.
type Model struct {
	mon      *monitor.Monitor
	hooksOK  bool
	sessions []*monitor.Session
	err      error
	cursor   int
	view     view
	open     string // session id shown in detail views
	agentIdx int
	vp       viewport.Model
	width    int
	height   int
	lastScan time.Time
}

// New returns the initial model.
func New(mon *monitor.Monitor, hooksInstalled bool) Model {
	return Model{mon: mon, hooksOK: hooksInstalled, vp: viewport.New(80, 20)}
}

type scanMsg struct {
	sessions []*monitor.Session
	err      error
}
type tickMsg time.Time

func (m Model) scan() tea.Cmd {
	return func() tea.Msg {
		s, err := m.mon.Scan()
		return scanMsg{s, err}
	}
}

func tick() tea.Cmd {
	return tea.Tick(refreshEvery, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// Init starts the first scan and the refresh timer.
func (m Model) Init() tea.Cmd { return tea.Batch(m.scan(), tick()) }

// Update handles input and refreshes.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.vp.Width, m.vp.Height = msg.Width, msg.Height-3
		m.refreshDetail(false)
	case tickMsg:
		return m, tea.Batch(m.scan(), tick())
	case scanMsg:
		m.sessions, m.err, m.lastScan = msg.sessions, msg.err, time.Now()
		if m.cursor >= len(m.sessions) {
			m.cursor = max(0, len(m.sessions)-1)
		}
		m.refreshDetail(false)
	case tea.KeyMsg:
		return m.key(msg)
	case tea.MouseMsg:
		if m.view != listView {
			var cmd tea.Cmd
			m.vp, cmd = m.vp.Update(msg)
			return m, cmd
		}
	}
	return m, nil
}

func (m Model) key(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "ctrl+c", "q":
		return m, tea.Quit
	case "r":
		return m, m.scan()
	}
	switch m.view {
	case listView:
		switch k.String() {
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < len(m.sessions)-1 {
				m.cursor++
			}
		case "home", "g":
			m.cursor = 0
		case "end", "G":
			m.cursor = max(0, len(m.sessions)-1)
		case "enter", "right", "l":
			if s := m.current(); s != nil {
				m.open, m.view, m.agentIdx = s.ID, sessionView, 0
				_ = monitor.MarkSeen(s.ID)
				m.refreshDetail(true)
			}
		}
	case sessionView:
		switch k.String() {
		case "esc", "left", "h", "backspace":
			m.view = listView
			return m, m.scan()
		case "up", "k":
			if m.agentIdx > 0 {
				m.agentIdx--
				m.refreshDetail(false)
			}
		case "down", "j":
			if s := m.session(); s != nil && m.agentIdx < len(s.Subagents)-1 {
				m.agentIdx++
				m.refreshDetail(false)
			}
		case "enter", "right", "l":
			if s := m.session(); s != nil && len(s.Subagents) > 0 {
				m.view = agentView
				m.refreshDetail(true)
			}
		default:
			var cmd tea.Cmd
			m.vp, cmd = m.vp.Update(k)
			return m, cmd
		}
	case agentView:
		switch k.String() {
		case "esc", "left", "h", "backspace":
			m.view = sessionView
			m.refreshDetail(true)
		default:
			var cmd tea.Cmd
			m.vp, cmd = m.vp.Update(k)
			return m, cmd
		}
	}
	return m, nil
}

func (m *Model) current() *monitor.Session {
	if m.cursor < len(m.sessions) {
		return m.sessions[m.cursor]
	}
	return nil
}

func (m *Model) session() *monitor.Session {
	for _, s := range m.sessions {
		if s.ID == m.open {
			return s
		}
	}
	return nil
}

func (m *Model) refreshDetail(top bool) {
	if m.view == listView {
		return
	}
	s := m.session()
	if s == nil {
		m.vp.SetContent("This session is no longer listed.")
		return
	}
	if m.view == sessionView {
		m.vp.SetContent(m.sessionDetail(s))
	} else if m.agentIdx < len(s.Subagents) {
		m.vp.SetContent(m.agentDetail(s, s.Subagents[m.agentIdx]))
	}
	if top {
		m.vp.GotoTop()
	}
}

// ---- styles ----

var (
	dim      = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "245", Dark: "243"})
	bold     = lipgloss.NewStyle().Bold(true)
	selected = lipgloss.NewStyle().Reverse(true)
	heading  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "130", Dark: "214"})
	warnSt   = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "160", Dark: "203"})
)

func stateStyle(s monitor.State) lipgloss.Style {
	c := map[monitor.State]lipgloss.AdaptiveColor{
		monitor.NeedsApproval: {Light: "160", Dark: "203"},
		monitor.NeedsAnswer:   {Light: "130", Dark: "214"},
		monitor.Failed:        {Light: "160", Dark: "203"},
		monitor.Completed:     {Light: "28", Dark: "114"},
		monitor.Working:       {Light: "25", Dark: "75"},
		monitor.Idle:          {Light: "245", Dark: "243"},
		monitor.Ended:         {Light: "245", Dark: "243"},
	}[s]
	return lipgloss.NewStyle().Foreground(c)
}

func stateIcon(s monitor.State) string {
	return map[monitor.State]string{
		monitor.NeedsApproval: "!",
		monitor.NeedsAnswer:   "?",
		monitor.Failed:        "x",
		monitor.Completed:     "✓",
		monitor.Working:       "●",
		monitor.Idle:          "·",
		monitor.Ended:         "-",
	}[s]
}

// ---- views ----

// View renders the current screen.
func (m Model) View() string {
	switch m.view {
	case sessionView, agentView:
		help := "↑/↓ sub-agent · enter open · pgup/pgdn scroll · esc back · q quit"
		if m.view == agentView {
			help = "pgup/pgdn scroll · esc back · q quit"
		}
		return m.vp.View() + "\n" + dim.Render(help)
	}
	return m.listView()
}

func (m Model) listView() string {
	var b strings.Builder
	now := time.Now()
	counts := map[string]int{}
	for _, s := range m.sessions {
		switch {
		case s.State.NeedsYou():
			counts["need you"]++
		case s.State == monitor.Working:
			counts["working"]++
		default:
			counts["idle"]++
		}
	}
	b.WriteString(heading.Render("ember") + "  " +
		bold.Render(fmt.Sprintf("%d need you", counts["need you"])) +
		dim.Render(fmt.Sprintf(" · %d working · %d idle", counts["working"], counts["idle"])) + "\n")
	if !m.hooksOK {
		b.WriteString(warnSt.Render("Live status is off: run `ember install` so approvals and finished turns show up right away.") + "\n")
	}
	if m.err != nil {
		b.WriteString(warnSt.Render("Error: "+m.err.Error()) + "\n")
	}
	b.WriteString("\n")

	w := m.width
	if w <= 0 {
		w = 100
	}
	titleW := max(20, w-74)
	header := fmt.Sprintf("  %-16s %-*s %-16s %6s  %-14s %s", "STATE", titleW, "SESSION", "PROJECT", "ACTIVE", "CACHE", "AGENTS")
	b.WriteString(dim.Render(header) + "\n")

	rows := max(1, m.height-8)
	start := 0
	if m.cursor >= rows {
		start = m.cursor - rows + 1
	}
	for i := start; i < len(m.sessions) && i < start+rows; i++ {
		s := m.sessions[i]
		state := stateIcon(s.State) + " " + s.State.String()
		agents := ""
		if n := len(s.Subagents); n > 0 {
			running := 0
			for _, a := range s.Subagents {
				if a.Running {
					running++
				}
			}
			agents = fmt.Sprintf("%d", n)
			if running > 0 {
				agents += fmt.Sprintf(" (%d running)", running)
			}
		}
		line := fmt.Sprintf("%-16s %-*s %-16s %6s  %-14s %s",
			state, titleW, clip(s.Title, titleW), clip(projectName(s.Project), 16),
			monitor.Ago(now, s.LastActive()), cacheShort(s.Conv, now), agents)
		if i == m.cursor {
			b.WriteString(selected.Render("> " + line))
		} else {
			b.WriteString("  " + stateStyle(s.State).Render(line))
		}
		b.WriteString("\n")
	}
	if len(m.sessions) == 0 {
		b.WriteString(dim.Render("  No Claude Code sessions in the last 7 days.") + "\n")
	}
	if s := m.current(); s != nil && s.Detail != "" {
		b.WriteString("\n" + stateStyle(s.State).Render(clip(s.Detail, w-2)) + "\n")
	}
	b.WriteString("\n" + dim.Render("↑/↓ move · enter details · r refresh · q quit"))
	return b.String()
}

func (m Model) sessionDetail(s *monitor.Session) string {
	now := time.Now()
	c := s.Conv
	var b strings.Builder
	b.WriteString(heading.Render(s.Title) + "\n")
	b.WriteString(stateStyle(s.State).Render(stateIcon(s.State)+" "+s.State.String()) + "  " + s.Detail + "\n\n")

	kv := func(k, v string) {
		if v != "" {
			b.WriteString(dim.Render(fmt.Sprintf("%-10s", k)) + v + "\n")
		}
	}
	kv("Session", s.ID)
	kv("Project", s.Project)
	kv("Branch", c.GitBranch)
	kv("Model", c.Model)
	kv("Active", monitor.Ago(now, s.LastActive())+" ago")
	kv("Cache", cacheLong(c, now))
	kv("Resume", "cd "+shellPath(s.Project)+" && claude --resume "+s.ID)

	if c.LastPrompt != "" {
		b.WriteString("\n" + bold.Render("Your last prompt") + "\n" + wrap(transcript.FirstLine(c.LastPrompt, 400), m.width) + "\n")
	}
	if c.LastText != "" {
		b.WriteString("\n" + bold.Render("Claude's last message") + "\n" + wrap(lastLines(c.LastText, 25), m.width) + "\n")
	}
	if len(c.Pending) > 0 {
		b.WriteString("\n" + bold.Render("Waiting on") + "\n")
		for _, p := range c.Pending {
			b.WriteString("  " + p.Name + "  " + dim.Render(p.Summary) + "\n")
		}
	}

	b.WriteString("\n" + bold.Render(fmt.Sprintf("Sub-agents (%d)", len(s.Subagents))) + "\n")
	if len(s.Subagents) == 0 {
		b.WriteString(dim.Render("  none") + "\n")
	}
	for i, a := range s.Subagents {
		status := "done"
		if a.Running {
			status = "running"
		}
		line := fmt.Sprintf("%-8s %-16s %s  %s", status, clip(a.Type, 16), a.Description,
			dim.Render(fmt.Sprintf("%d tools · %s", len(a.Conv.Tools), monitor.Ago(now, a.Conv.LastActive))))
		if i == m.agentIdx {
			b.WriteString(selected.Render("> "+line) + "\n")
		} else {
			b.WriteString("  " + line + "\n")
		}
	}
	return b.String()
}

func (m Model) agentDetail(s *monitor.Session, a monitor.Subagent) string {
	now := time.Now()
	c := a.Conv
	var b strings.Builder
	b.WriteString(heading.Render(a.Description) + "\n")
	status := "done"
	if a.Running {
		status = "running"
	}
	b.WriteString(dim.Render(fmt.Sprintf("%s · %s · in session %q", a.Type, status, s.Title)) + "\n\n")
	kv := func(k, v string) {
		if v != "" {
			b.WriteString(dim.Render(fmt.Sprintf("%-10s", k)) + v + "\n")
		}
	}
	kv("Agent", a.ID)
	kv("Model", c.Model)
	kv("Started", c.Started.Local().Format("15:04:05"))
	kv("Active", monitor.Ago(now, c.LastActive)+" ago")
	kv("Tokens", fmt.Sprintf("%s in (%s from cache) · %s out", kTokens(c.TotalUsage.Context()), kTokens(c.TotalUsage.CacheRead), kTokens(c.TotalUsage.Output)))
	kv("File", c.Path)

	b.WriteString("\n" + bold.Render("Task") + "\n" + wrap(c.FirstPrompt, m.width) + "\n")
	b.WriteString("\n" + bold.Render(fmt.Sprintf("Tool calls (%d)", len(c.Tools))) + "\n")
	for _, t := range c.Tools {
		mark := "✓"
		if !t.Done {
			mark = "…"
		} else if t.IsError {
			mark = "x"
		}
		b.WriteString(fmt.Sprintf("  %s %s %-10s %s\n", dim.Render(t.At.Local().Format("15:04:05")), mark, t.Name, dim.Render(t.Summary)))
	}
	if c.LastText != "" {
		title := "Result"
		if a.Running {
			title = "Latest message"
		}
		b.WriteString("\n" + bold.Render(title) + "\n" + wrap(c.LastText, m.width) + "\n")
	}
	return b.String()
}

// ---- helpers ----

func cacheShort(c *transcript.Conversation, now time.Time) string {
	exp := c.CacheExpiresAt()
	if exp.IsZero() {
		return ""
	}
	size := kTokens(c.LastUsage.Context())
	if now.After(exp) {
		return "cold " + size
	}
	return fmt.Sprintf("warm %dm %s", int(exp.Sub(now).Minutes())+1, size)
}

func cacheLong(c *transcript.Conversation, now time.Time) string {
	exp := c.CacheExpiresAt()
	if exp.IsZero() {
		return "no cache recorded"
	}
	ttl := c.CacheTTL
	if ttl == "" {
		ttl = "5m"
	}
	size := kTokens(c.LastUsage.Context())
	if now.After(exp) {
		return fmt.Sprintf("cold since %s (%s TTL). The next turn re-caches about %s tokens.", exp.Local().Format("15:04"), ttl, size)
	}
	return fmt.Sprintf("warm for %dm more, until %s (%s TTL, %s tokens)", int(exp.Sub(now).Minutes())+1, exp.Local().Format("15:04"), ttl, size)
}

func kTokens(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1000:
		return fmt.Sprintf("%dk", n/1000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

func projectName(p string) string {
	if p == "" {
		return "?"
	}
	return filepath.Base(p)
}

func shellPath(p string) string {
	if strings.ContainsAny(p, " '\"$") {
		return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
	}
	return p
}

func clip(s string, n int) string {
	r := []rune(strings.ReplaceAll(s, "\n", " "))
	if n <= 1 || len(r) <= n {
		return string(r)
	}
	return string(r[:n-1]) + "…"
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = append([]string{"…"}, lines[len(lines)-n:]...)
	}
	return strings.Join(lines, "\n")
}

func wrap(s string, width int) string {
	if width <= 10 {
		width = 100
	}
	return lipgloss.NewStyle().Width(width - 2).PaddingLeft(2).Render(strings.TrimSpace(s))
}
