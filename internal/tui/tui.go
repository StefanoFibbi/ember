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

	"github.com/StefanoFibbi/ember/internal/ask"
	"github.com/StefanoFibbi/ember/internal/events"
	"github.com/StefanoFibbi/ember/internal/monitor"
	"github.com/StefanoFibbi/ember/internal/term"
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
	convView // a session's chat: its conversation, what it asks, a box to reply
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
	// update is a newer ember release, if one is out.
	update UpdateInfo
	// notice is a one-off message for the session list (cleared by any key).
	notice string
	// confirmUpdate is true while asking whether to update now.
	confirmUpdate bool
	// wantsUpdate is set when you chose to update: ember quits, updates and
	// starts again.
	wantsUpdate bool
	picking     string // session id while choosing how long to keep it warm
	act         Actions
	setup       bool // first-run setup is showing
	prevView    view
	setRow      int
	helpFrom    view      // the screen help was opened from
	animT       float64   // logo animation time, in seconds
	started     time.Time // when the UI started
	pickIdx     int       // highlighted option in warm.Durations
	cfg         warm.Config
	sessions    []*monitor.Session // the sessions listed
	all         []*monitor.Session // every session scanned, hidden ones included
	hidden      int                // sessions left out of the list: hiddenOld + hiddenEnded
	hiddenOld   int                // hidden as idle for too long
	hiddenEnded int                // hidden as ended
	showOld     bool               // a: list hidden sessions too
	// confirmEnd is the session id while asking whether to end it (x).
	confirmEnd string
	err        error
	cursor     int
	view       view
	open       string // session id shown in detail views
	agentIdx   int
	vp         viewport.Model
	conv       *conv                    // the conversation page, once opened
	reply      *reply                   // the chat page's prompt and text box, while open
	asks       map[string][]ask.Request // prompts ember can answer, by session
	width      int
	height     int
	lastScan   time.Time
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
	asks     []ask.Request
	sessions []*monitor.Session
	warm     map[string]warm.Entry
	warmer   bool
	err      error
}
type tickMsg time.Time

// frameMsg advances the logo animation.
type frameMsg time.Time

const frameEvery = 90 * time.Millisecond

func frame() tea.Cmd {
	return tea.Tick(frameEvery, func(t time.Time) tea.Msg { return frameMsg(t) })
}

func (m Model) scan() tea.Cmd {
	return func() tea.Msg {
		s, err := m.mon.Scan()
		w, _ := m.store.Load()
		return scanMsg{sessions: s, warm: w, warmer: warm.Running(), err: err, asks: ask.List(events.Dir())}
	}
}

func tick() tea.Cmd {
	return tea.Tick(refreshEvery, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// WithNotice shows msg at the top of the session list until a key is pressed.
func (m Model) WithNotice(msg string) Model {
	m.notice = msg
	return m
}

// WantsUpdate reports whether ember quit because you chose to update it.
func (m Model) WantsUpdate() bool { return m.wantsUpdate }

// Init starts the first scan and the refresh timer.
func (m Model) Init() tea.Cmd { return tea.Batch(m.scan(), tick(), frame(), m.checkUpdate()) }

// updateMsg carries the result of the startup update check.
type updateMsg UpdateInfo

// checkUpdate asks for a newer release in the background, once, when ember
// starts. It never blocks the UI.
func (m Model) checkUpdate() tea.Cmd {
	f := m.act.CheckUpdate
	if f == nil || m.cfg.NoUpdateCheck {
		return nil
	}
	return func() tea.Msg { return updateMsg(f()) }
}

// Update handles input and refreshes.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.vp.Width, m.vp.Height = msg.Width, max(3, msg.Height-headerHeight-2)
		if m.reply != nil {
			m.reply.input.Width = max(20, msg.Width-6)
		}
		m.refreshDetail(false)
		if m.view == convView {
			return m, m.loadConversation(false)
		}
	case convMsg:
		m.gotConversation(msg)
	case jumpMsg:
		m.flash = msg.text
		return m, m.scan()
	case tickMsg:
		// Tells ember's hook that you can answer prompts here.
		ask.Heartbeat(events.Dir())
		return m, tea.Batch(m.scan(), tick())
	case sentMsg:
		m.flash = msg.text
		return m, m.scan()
	case updateMsg:
		if !m.cfg.NoUpdateCheck {
			m.update = UpdateInfo(msg)
		}
	case frameMsg:
		if !m.animated() {
			// Check again later, in case the animation is turned back on.
			return m, tea.Tick(time.Second, func(t time.Time) tea.Msg { return frameMsg(t) })
		}
		if m.started.IsZero() {
			m.started = time.Time(msg)
		}
		m.animT = time.Time(msg).Sub(m.started).Seconds()
		return m, frame()
	case scanMsg:
		m.all, m.err, m.lastScan = msg.sessions, msg.err, time.Now()
		m.warmList, m.warmer = msg.warm, msg.warmer
		m.cfg, _ = warm.LoadConfig()
		m.asks = map[string][]ask.Request{}
		for _, a := range msg.asks {
			m.asks[a.SessionID] = append(m.asks[a.SessionID], a)
		}
		m.filter(time.Now())
		m.refreshDetail(false)
		if m.view == convView {
			m.syncPrompt()
			return m, m.loadConversation(false)
		}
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
	m.notice = ""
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
	if m.picking != "" {
		return m.pickKey(k)
	}
	if m.confirmEnd != "" {
		return m.endKey(k)
	}
	// The chat page takes every key first: its text box must be able to
	// type "?", "q" and the other shortcut letters.
	if m.view == convView && m.reply != nil {
		return m.chatKey(k)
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
	if m.confirmUpdate {
		m.confirmUpdate = false
		if k.String() == "y" || k.String() == "Y" {
			m.wantsUpdate = true
			return m, tea.Quit
		}
		return m, nil
	}
	switch k.String() {
	case "ctrl+c", "q":
		return m, tea.Quit
	case "u":
		if m.update.CanUpgrade && m.view == listView {
			m.confirmUpdate = true
		}
		return m, nil
	case "ctrl+r":
		return m, m.scan()
	case "s":
		m.openSettings(false)
		return m, nil
	case "o":
		if m.view == listView {
			return m, m.jump(m.current())
		}
		return m, m.jump(m.session())
	case "w":
		if m.view == listView {
			return m, m.toggleWarm(m.current())
		}
		return m, m.toggleWarm(m.session())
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
		case "a":
			if m.hidden == 0 && !m.showOld {
				m.flash = "No sessions are hidden."
				break
			}
			m.showOld = !m.showOld
			m.filter(time.Now())
			if m.showOld {
				m.flash = "Showing hidden sessions (" + m.hiddenWhat() + "). Press a to hide them again."
			} else {
				m.flash = ""
			}
		case "enter", "right", "l", "c", "r":
			return m, m.openChat(m.current())
		case "x":
			m.askEnd(m.current())
		case "d":
			if s := m.current(); s != nil {
				m.open, m.view, m.agentIdx, m.reply = s.ID, sessionView, 0, nil
				_ = monitor.MarkSeen(s.ID)
				m.refreshDetail(true)
			}
		}
	case sessionView:
		switch k.String() {
		case "esc", "left", "h", "backspace":
			if m.reply != nil {
				// Opened from the chat page: go back there.
				return m, m.openChat(m.session())
			}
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
		case "c", "r":
			return m, m.openChat(m.session())
		case "x":
			m.askEnd(m.session())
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
	for _, list := range [][]*monitor.Session{m.sessions, m.all} {
		for _, s := range list {
			if s.ID == m.open {
				return s
			}
		}
	}
	return nil
}

// Why a session is left out of the list.
const (
	shown = iota
	hiddenOld
	hiddenEnded
)

// hiddenWhy says whether s is left out of the list, and why: it ended and
// show-ended is off, or its last activity is older than hide_after and it
// isn't waiting on you. Sessions being kept warm always show.
func (m *Model) hiddenWhy(s *monitor.Session, now time.Time) int {
	if e, ok := m.warmList[s.ID]; ok && e.Active() {
		return shown
	}
	if m.cfg.HideEnded && s.State == monitor.Ended {
		return hiddenEnded
	}
	limit := time.Duration(m.cfg.HideAfter)
	if limit <= 0 || now.Sub(s.LastActive()) <= limit {
		return shown
	}
	if s.State.NeedsYou() || s.State == monitor.Working {
		return shown
	}
	return hiddenOld
}

// filter fills the list from every scanned session, leaving out old ones
// unless a was pressed, and keeps the cursor on the same session.
func (m *Model) filter(now time.Time) {
	var cur string
	if s := m.current(); s != nil {
		cur = s.ID
	}
	m.sessions, m.hiddenOld, m.hiddenEnded = m.sessions[:0:0], 0, 0
	for _, s := range m.all {
		switch m.hiddenWhy(s, now) {
		case hiddenOld:
			m.hiddenOld++
		case hiddenEnded:
			m.hiddenEnded++
		default:
			m.sessions = append(m.sessions, s)
			continue
		}
		if m.showOld {
			m.sessions = append(m.sessions, s)
		}
	}
	m.hidden = m.hiddenOld + m.hiddenEnded
	for i, s := range m.sessions {
		if s.ID == cur {
			m.cursor = i
		}
	}
	if m.cursor >= len(m.sessions) {
		m.cursor = max(0, len(m.sessions)-1)
	}
}

// hiddenWhat describes the hidden sessions, like "idle for over 3 days",
// "ended" or "2 idle for over 3 days, 1 ended".
func (m *Model) hiddenWhat() string {
	old := "idle for over " + hideLabel(time.Duration(m.cfg.HideAfter))
	switch {
	case m.hiddenEnded == 0:
		return old
	case m.hiddenOld == 0:
		return "ended"
	}
	return fmt.Sprintf("%d %s, %d ended", m.hiddenOld, old, m.hiddenEnded)
}

// hideLabel describes hide_after for messages, like "3 days".
func hideLabel(d time.Duration) string {
	if d > 0 && d%(24*time.Hour) == 0 {
		n := int(d / (24 * time.Hour))
		return fmt.Sprintf("%d day%s", n, plural(n))
	}
	return shortDur(d)
}

func (m *Model) refreshDetail(top bool) {
	if m.view == listView || m.view == settingsView || m.view == helpView || m.view == convView {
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
	head := m.header() + "\n"
	switch m.view {
	case settingsView:
		return head + m.fit(m.settingsView(), "")
	case helpView:
		return head + m.fit(m.vp.View(), "")
	case convView:
		return head + m.fit(m.vp.View(), m.chatFooter())
	case sessionView, agentView:
		foot := ""
		if m.picking != "" {
			foot = m.pickerLine()
		} else if m.confirmEnd != "" {
			foot = heading.Render(clip(m.confirmLine(), max(10, m.width-2)))
		} else if m.flash != "" {
			foot = heading.Render(clip(m.flash, max(10, m.width-2)))
		}
		return head + m.fit(m.vp.View(), foot)
	}
	return head + m.fit(m.listView(), "")
}

func (m Model) listView() string {
	var b strings.Builder
	now := time.Now()
	if m.notice != "" {
		b.WriteString(heading.Render(clip(m.notice, max(20, m.width-1))) + "\n")
	}
	switch {
	case m.confirmEnd != "":
		b.WriteString(heading.Render(clip(m.confirmLine(), max(20, m.width-1))) + "\n")
	case m.confirmUpdate:
		b.WriteString(heading.Render(clip(fmt.Sprintf("Update ember to %s now? ember closes, updates and opens again; warming carries on. y: update, any other key: cancel", m.update.Latest), max(20, m.width-1))) + "\n")
	case m.update.Note != "":
		b.WriteString(heading.Render(clip(m.update.Note, max(20, m.width-1))) + "\n")
	}
	if !m.hooksOK {
		b.WriteString(warnSt.Render(clip("Live status is off: press s and turn it on, so approvals and finished turns show up right away.", max(20, m.width-1))) + "\n")
	}
	if !m.warmer && m.activeWarm() > 0 {
		b.WriteString(warnSt.Render(clip("The warmer isn't running, so nothing is being kept warm: press s and turn on the background warmer, or run `ember warmer` in another terminal.", max(20, m.width-1))) + "\n")
	}
	if m.err != nil {
		b.WriteString(warnSt.Render(clip("Error: "+m.err.Error(), max(20, m.width-1))) + "\n")
	}
	b.WriteString("\n")

	w := m.width
	if w <= 0 {
		w = 100
	}
	// Lines that aren't session rows: what's above, the header, the
	// current session's detail, the message line, the picker
	// and a gap.
	fixed := strings.Count(b.String(), "\n") + 1 + 3 + 2
	if m.picking != "" {
		fixed++
	}
	if m.hidden > 0 && !m.showOld {
		fixed++
	}
	rows := max(1, m.height-headerHeight-fixed)
	start := 0
	if m.cursor >= rows {
		start = m.cursor - rows + 1
	}
	end := min(len(m.sessions), start+rows)

	cells := make([][]string, 0, end-start)
	for i := start; i < end; i++ {
		s := m.sessions[i]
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
		state := stateIcon(s.State) + " " + s.State.String()
		if m.warmingNow(s) {
			state += " " + warmMark()
		}
		cells = append(cells, []string{state, s.Title, projectName(s.Project),
			monitor.Ago(now, s.LastActive()), ttl, expires, kept, next, agents})
	}
	lay := layoutColumns(sessionColumns, cells, w-2)
	b.WriteString(dim.Render("  "+lay.header()) + "\n")
	for i := start; i < end; i++ {
		s := m.sessions[i]
		line := lay.row(cells[i-start])
		if i == m.cursor {
			b.WriteString(selected.Render("> " + line))
		} else {
			b.WriteString("  " + stateStyle(s.State).Render(line))
		}
		b.WriteString("\n")
	}
	if len(m.sessions) == 0 && m.hidden == 0 {
		b.WriteString(dim.Render("  No recent Claude Code sessions.") + "\n")
	}
	if m.hidden > 0 && !m.showOld {
		b.WriteString(dim.Render(fmt.Sprintf("  %d session%s hidden (%s). Press a to show.", m.hidden, plural(m.hidden), m.hiddenWhat())) + "\n")
	}
	if s := m.current(); s != nil && s.Detail != "" {
		b.WriteString("\n" + stateStyle(s.State).Render(clip(s.Detail, w-2)) + "\n")
	}
	if m.picking != "" {
		b.WriteString("\n" + m.pickerLine() + "\n")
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
	if in, ok := term.Load(events.Dir(), s.ID); ok && in.Where() != "" {
		kv("Runs in", in.Where())
	}
	kv("Resume", "cd "+shellPath(s.Project)+" && claude --resume "+s.ID)

	if c.LastPrompt != "" {
		b.WriteString("\n" + m.section("Your last prompt") + "\n" + wrap(transcript.FirstLine(c.LastPrompt, 400), m.width) + "\n")
	}
	if c.LastText != "" {
		b.WriteString("\n" + m.section("Claude's last message") + "\n" + markdown(c.LastText, m.width) + "\n")
	}
	if n := len(m.asks[s.ID]); n > 0 {
		b.WriteString("\n" + stateStyle(monitor.NeedsApproval).Render(fmt.Sprintf("Claude is waiting on you: press r to answer here (%d waiting)", n)) + "\n")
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

// warmingNow is true when ember is keeping an idle session's cache warm
// right now: warming is on for it and the warmer is running. A session
// that is working keeps its own cache warm, so it doesn't count.
func (m Model) warmingNow(s *monitor.Session) bool {
	e, ok := m.warmList[s.ID]
	return ok && e.Active() && m.warmer && s.State != monitor.Working
}

// warmMark is the small flame next to the state of a session being kept
// warm. Where colours are off it falls back to plain text.
func warmMark() string {
	if plainLogo() {
		return "(warm)"
	}
	return "🔥"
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

// toggleWarm stops warming s, or opens the picker to choose how long.
func (m *Model) toggleWarm(s *monitor.Session) tea.Cmd {
	if s == nil {
		return nil
	}
	if e, ok := m.warmList[s.ID]; ok && e.Active() {
		_ = m.store.Disable(s.ID)
		m.flash = "Stopped warming " + clip(s.Title, 40)
		return m.scan()
	}
	if msg := coldReason(*m, s, time.Now()); msg != "" {
		m.flash = msg
		return nil
	}
	m.picking, m.flash, m.pickIdx = s.ID, "", defaultPick(time.Duration(m.cfg.MaxWarm))
	m.refreshDetail(false)
	return nil
}
