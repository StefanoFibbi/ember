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
	"github.com/StefanoFibbi/ember/internal/warm"
)

const refreshEvery = time.Second

type view int

const (
	listView view = iota
	sessionView
	agentView
	settingsView
	helpView
)

// Model is the bubbletea model.
type Model struct {
	mon      *monitor.Monitor
	hooksOK  bool
	idleOff  bool // idleCompaction is false in Claude Code settings
	store    *warm.Store
	warmList map[string]warm.Entry
	warmer   bool // background warmer is running
	flash    string
	picking  string // session id while choosing how long to keep it warm
	act      Actions
	setup    bool // first-run setup is showing
	prevView view
	setRow   int
	helpFrom view // the screen help was opened from
	pickIdx  int  // highlighted option in warm.Durations
	cfg      warm.Config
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
func New(mon *monitor.Monitor, act Actions) Model {
	m := Model{mon: mon, act: act, store: &warm.Store{}, vp: viewport.New(80, 20)}
	m.cfg, _ = warm.LoadConfig()
	m.refreshStatus()
	return m
}

// Setup returns the model with the first-run setup screen open.
func (m Model) Setup() Model {
	m.openSettings(true)
	return m
}

type scanMsg struct {
	sessions []*monitor.Session
	warm     map[string]warm.Entry
	warmer   bool
	err      error
}
type tickMsg time.Time

func (m Model) scan() tea.Cmd {
	return func() tea.Msg {
		s, err := m.mon.Scan()
		w, _ := m.store.Load()
		return scanMsg{sessions: s, warm: w, warmer: warm.Running(), err: err}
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
		m.vp.Width, m.vp.Height = msg.Width, max(3, msg.Height-3)
		m.refreshDetail(false)
	case tickMsg:
		return m, tea.Batch(m.scan(), tick())
	case scanMsg:
		m.sessions, m.err, m.lastScan = msg.sessions, msg.err, time.Now()
		m.warmList, m.warmer = msg.warm, msg.warmer
		m.cfg, _ = warm.LoadConfig()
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
	if m.view == helpView {
		switch k.String() {
		case "esc", "?", "q", "left", "backspace":
			m.view = m.helpFrom
			m.refreshDetail(false)
		case "ctrl+c":
			return m, tea.Quit
		default:
			var cmd tea.Cmd
			m.vp, cmd = m.vp.Update(k)
			return m, cmd
		}
		return m, nil
	}
	if k.String() == "?" && m.picking == "" {
		m.helpFrom = m.view
		if m.view == settingsView {
			m.helpFrom = settingsView
		}
		m.view = helpView
		m.vp.SetContent(m.helpText())
		m.vp.GotoTop()
		return m, nil
	}
	if m.view == settingsView {
		return m.settingsKey(k)
	}
	if m.picking != "" {
		return m.pickKey(k)
	}
	switch k.String() {
	case "ctrl+c", "q":
		return m, tea.Quit
	case "r":
		return m, m.scan()
	case "s":
		m.openSettings(false)
		return m, nil
	case "w":
		var s *monitor.Session
		if m.view == listView {
			s = m.current()
		} else {
			s = m.session()
		}
		if s != nil {
			if e, ok := m.warmList[s.ID]; ok && e.Active() {
				_ = m.store.Disable(s.ID)
				m.flash = "Stopped warming " + clip(s.Title, 40)
				return m, m.scan()
			}
			if msg := coldReason(m, s, time.Now()); msg != "" {
				m.flash = msg
				return m, nil
			}
			m.picking, m.flash, m.pickIdx = s.ID, "", defaultPick(time.Duration(m.cfg.MaxWarm))
			m.refreshDetail(false)
		}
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

// pickKey handles the duration picker shown after pressing w.
func (m Model) pickKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	id := m.picking
	var d time.Duration
	switch key := k.String(); key {
	case "esc", "w", "q":
		m.picking = ""
		m.refreshDetail(false)
		return m, nil
	case "left", "h", "up", "k", "shift+tab":
		if m.pickIdx > 0 {
			m.pickIdx--
		}
		return m, nil
	case "right", "l", "down", "j", "tab":
		if m.pickIdx < len(warm.Durations)-1 {
			m.pickIdx++
		}
		return m, nil
	case "enter", " ":
		d = warm.Durations[m.pickIdx]
	default:
		if len(key) == 1 && key[0] >= '1' && int(key[0]-'1') < len(warm.Durations) {
			d = warm.Durations[key[0]-'1']
		} else {
			return m, nil
		}
	}
	m.picking = ""
	title := id
	for _, s := range m.sessions {
		if s.ID == id {
			title = s.Title
		}
	}
	if err := m.store.Enable(id, d); err != nil {
		m.flash = "Couldn't turn on warming: " + err.Error()
	} else {
		m.flash = fmt.Sprintf("Keeping %s warm until %s", clip(title, 40), time.Now().Add(d).Format("15:04"))
	}
	return m, m.scan()
}

func (m Model) pickerLine() string {
	var opts []string
	for i, d := range warm.Durations {
		o := " " + shortDur(d) + " "
		if i == m.pickIdx {
			o = selected.Render(o)
		}
		opts = append(opts, o)
	}
	until := time.Now().Add(warm.Durations[m.pickIdx]).Format("15:04")
	return heading.Render("Keep warm for: ") + strings.Join(opts, " ") +
		"  until " + until
}

// defaultPick is the picker option that starts highlighted: the configured
// max warm time, or the longest option that does not exceed it.
func defaultPick(max time.Duration) int {
	idx := 0
	for i, d := range warm.Durations {
		if d <= max {
			idx = i
		}
	}
	return idx
}

// coldReason explains why a session can't be kept warm right now, or
// returns "" when it can.
func coldReason(m Model, s *monitor.Session, now time.Time) string {
	exp, _ := m.expiry(s)
	if exp.IsZero() {
		return clip(s.Title, 40) + " has no prompt cache yet. Send it a message first."
	}
	if !now.Before(exp) {
		return fmt.Sprintf("The cache of %s already expired at %s. Warming it now would pay for a full rebuild, so send it a message first, then press w.",
			clip(s.Title, 40), exp.Format("15:04"))
	}
	return ""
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
	if m.view == listView || m.view == settingsView || m.view == helpView {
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
	bar := m.keyBar(m.hints())
	switch m.view {
	case settingsView:
		return m.pinBottom(m.settingsView(), bar)
	case helpView:
		return m.pinBottom(m.vp.View(), bar)
	case sessionView, agentView:
		above := ""
		if m.picking != "" {
			above = m.pickerLine()
		} else if m.flash != "" {
			above = heading.Render(clip(m.flash, max(10, m.width-2)))
		}
		return m.pinBottom(m.vp.View()+"\n"+above, bar)
	}
	foot := bar
	if m.picking != "" {
		foot = m.pickerLine() + "\n" + bar
	}
	return m.pinBottom(m.listView(), foot)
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
		b.WriteString(warnSt.Render("Live status is off: press s and turn it on, so approvals and finished turns show up right away.") + "\n")
	}
	if !m.warmer && m.activeWarm() > 0 {
		b.WriteString(warnSt.Render("The warmer isn't running, so nothing is being kept warm: press s and turn on the background warmer, or run `ember warmer` in another terminal.") + "\n")
	}
	if m.err != nil {
		b.WriteString(warnSt.Render("Error: "+m.err.Error()) + "\n")
	}
	b.WriteString("\n")

	w := m.width
	if w <= 0 {
		w = 100
	}
	titleW := max(16, w-96)
	header := fmt.Sprintf("  %-16s %-*s %-12s %6s  %-4s %-11s %-13s %-10s %s", "STATE", titleW, "SESSION", "PROJECT", "ACTIVE", "TTL", "EXPIRES IN", "KEPT WARM", "NEXT PING", "AGENTS")
	b.WriteString(dim.Render(header) + "\n")

	// Lines that aren't session rows: what's above, plus the current
	// session's detail, the message line, the picker, the key bar and a gap.
	fixed := strings.Count(b.String(), "\n") + 1 + 3 + 2 + 2
	if m.picking != "" {
		fixed++
	}
	rows := max(1, m.height-fixed)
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
		ttl, expires := m.cacheCols(s, now)
		kept, next := m.warmCols(s, now)
		line := fmt.Sprintf("%-16s %-*s %-12s %6s  %-4s %-11s %-13s %-10s %s",
			state, titleW, clip(s.Title, titleW), clip(projectName(s.Project), 12),
			monitor.Ago(now, s.LastActive()), ttl, expires, kept, next, agents)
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
	if m.flash != "" {
		b.WriteString("\n" + heading.Render(m.flash))
	}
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
	kv("Cache", m.cacheLong(s, now))
	kv("Kept warm", m.warmLong(s, now))
	kv("Resume", "cd "+shellPath(s.Project)+" && claude --resume "+s.ID)

	if c.LastPrompt != "" {
		b.WriteString("\n" + m.section("Your last prompt") + "\n" + wrap(transcript.FirstLine(c.LastPrompt, 400), m.width) + "\n")
	}
	if c.LastText != "" {
		b.WriteString("\n" + m.section("Claude's last message") + "\n" + markdown(c.LastText, m.width) + "\n")
	}
	if len(c.Pending) > 0 {
		b.WriteString("\n" + m.section("Waiting on") + "\n")
		for _, p := range c.Pending {
			b.WriteString("  " + p.Name + "  " + dim.Render(p.Summary) + "\n")
		}
	}

	b.WriteString("\n" + m.section(fmt.Sprintf("Sub-agents (%d)", len(s.Subagents))) + "\n")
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

	b.WriteString("\n" + m.section("Task") + "\n" + markdown(c.FirstPrompt, m.width) + "\n")
	b.WriteString("\n" + m.section(fmt.Sprintf("Tool calls (%d)", len(c.Tools))) + "\n")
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
		b.WriteString("\n" + m.section(title) + "\n" + markdown(c.LastText, m.width) + "\n")
	}
	return b.String()
}

// ---- helpers ----

func (m Model) expiry(s *monitor.Session) (time.Time, string) {
	if e, ok := m.warmList[s.ID]; ok {
		return warm.Expiry(s.Conv, e)
	}
	return s.Conv.CacheExpiresAt(), s.Conv.CacheTTL
}

// cacheCols returns the TTL and "expires in" columns.
func (m Model) cacheCols(s *monitor.Session, now time.Time) (string, string) {
	exp, ttl := m.expiry(s)
	if exp.IsZero() {
		return "", ""
	}
	if ttl == "" {
		ttl = "5m"
	}
	if !now.Before(exp) {
		return ttl, "cold"
	}
	return ttl, countdown(exp.Sub(now))
}

func (m Model) cacheLong(s *monitor.Session, now time.Time) string {
	exp, ttl := m.expiry(s)
	if exp.IsZero() {
		return "no cache recorded"
	}
	if ttl == "" {
		ttl = "5m"
	}
	size := kTokens(s.Conv.LastUsage.Context())
	if !now.Before(exp) {
		return fmt.Sprintf("%s TTL · cold since %s · the next turn re-caches about %s tokens", ttl, exp.Local().Format("15:04:05"), size)
	}
	return fmt.Sprintf("%s TTL · expires in %s (at %s) · %s tokens", ttl, countdown(exp.Sub(now)), exp.Local().Format("15:04:05"), size)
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

func wrap(s string, width int) string {
	if width <= 10 {
		width = 100
	}
	return lipgloss.NewStyle().Width(width - 2).PaddingLeft(2).Render(strings.TrimSpace(s))
}

func (m Model) activeWarm() int {
	n := 0
	for _, e := range m.warmList {
		if e.Active() {
			n++
		}
	}
	return n
}

// warmCols returns the "kept warm" and "next ping" columns.
func (m Model) warmCols(s *monitor.Session, now time.Time) (string, string) {
	e, ok := m.warmList[s.ID]
	if !ok {
		return "no", ""
	}
	if !e.Active() {
		if now.Sub(e.Stopped) < 24*time.Hour && e.StopReason != "turned off" {
			return "stopped", ""
		}
		return "no", ""
	}
	kept := "until " + e.Until.Local().Format("15:04")
	if !m.warmer {
		return kept, "not running"
	}
	p := warm.Plan(m.cfg, e, s, now)
	switch p.Action {
	case "wait":
		if p.PingAt.After(e.Until) {
			return kept, "none left"
		}
		return kept, countdown(p.PingAt.Sub(now))
	case "ping":
		return kept, "now"
	case "skip":
		return kept, "busy"
	default:
		return kept, "stopping"
	}
}

func (m Model) warmLong(s *monitor.Session, now time.Time) string {
	e, ok := m.warmList[s.ID]
	if !ok {
		return "no · press w to keep this session's cache warm while you're away"
	}
	stats := ""
	if e.Pings > 0 {
		stats = fmt.Sprintf(" · %d pings so far, $%.2f API-equivalent", e.Pings, e.CostUSD)
	}
	if !e.Active() {
		return fmt.Sprintf("no, stopped at %s: %s%s", e.Stopped.Local().Format("15:04"), e.StopReason, stats)
	}
	pad := "\n" + strings.Repeat(" ", 10)
	out := fmt.Sprintf("yes, until %s (%s left)%s", e.Until.Local().Format("15:04"), shortDur(e.Until.Sub(now)), stats)
	p := warm.Plan(m.cfg, e, s, now)
	switch p.Action {
	case "wait", "ping":
		if p.Remaining == 0 {
			out += pad + fmt.Sprintf("No more pings: the cache lasts until %s, past the time limit.", p.ExpiresAt.Local().Format("15:04"))
		} else {
			when := fmt.Sprintf("in %s (at %s)", countdown(p.PingAt.Sub(now)), p.PingAt.Local().Format("15:04:05"))
			if p.Action == "ping" {
				when = "now"
			}
			out += pad + fmt.Sprintf("Next ping %s, %s before the cache expires, then every %s while idle (about %d more before %s).",
				when, countdown(time.Duration(m.cfg.Lead)), exactDur(p.Interval), p.Remaining, e.Until.Local().Format("15:04"))
		}
	case "skip":
		out += pad + "Claude is working, so its own requests keep the cache warm. Pings resume when it stops."
	}
	if !m.warmer {
		out += pad + warnSt.Render("The warmer isn't running: press s and turn on the background warmer.")
	}
	if !m.idleOff && s.Conv.CacheTTL == "1h" && s.Conv.LastUsage.Context() >= 100_000 {
		out += pad + dim.Render("Claude Code may compact this conversation after about an hour idle. Set \"idleCompaction\": false to keep its full history.")
	}
	return out
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func shortDur(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	h := int(d.Hours())
	mnt := int(d.Minutes()) % 60
	if h > 0 && mnt == 0 {
		return fmt.Sprintf("%dh", h)
	}
	if h > 0 {
		return fmt.Sprintf("%dh%02dm", h, mnt)
	}
	return fmt.Sprintf("%dm", mnt)
}

// countdown formats a duration as "1h02m", "41m" or "4m12s".
func countdown(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	d = d.Round(time.Second)
	h, mnt, sec := int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60
	switch {
	case h > 0:
		return fmt.Sprintf("%dh%02dm", h, mnt)
	case mnt >= 10:
		return fmt.Sprintf("%dm", mnt)
	case mnt > 0:
		return fmt.Sprintf("%dm%02ds", mnt, sec)
	default:
		return fmt.Sprintf("%ds", sec)
	}
}

// exactDur formats a duration without dropping seconds, like "59m50s".
func exactDur(d time.Duration) string {
	d = d.Round(time.Second)
	h, mnt, sec := int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60
	out := ""
	if h > 0 {
		out += fmt.Sprintf("%dh", h)
	}
	if mnt > 0 {
		out += fmt.Sprintf("%dm", mnt)
	}
	if sec > 0 || out == "" {
		out += fmt.Sprintf("%ds", sec)
	}
	return out
}

// section renders a section title followed by a rule across the screen.
func (m Model) section(title string) string {
	w := m.width
	if w <= 0 {
		w = 100
	}
	rule := w - lipgloss.Width(title) - 4
	if rule < 0 {
		rule = 0
	}
	return heading.Render(title) + " " + dim.Render(strings.Repeat("─", rule))
}
