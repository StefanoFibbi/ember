package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/StefanoFibbi/ember/internal/warm"
)

// Actions change things outside ember's own config: Claude Code's settings
// and the background service. main wires them up; tests leave them nil.
type Actions struct {
	HooksInstalled    func() bool
	SetHooks          func(on bool) error
	IdleCompactionOff func() bool
	SetIdleCompaction func(off bool) error
	// ServiceSupported is false where there is no background service
	// (anything but macOS and Windows).
	ServiceSupported bool
	ServiceInstalled func() bool
	SetService       func(on bool) error
	// CheckUpdate asks for a newer ember release. A zero UpdateInfo means
	// ember is up to date (or the check failed).
	CheckUpdate func() UpdateInfo
	// Version is ember's version as the header shows it, like v0.4.0 or
	// "dev 1a2b3c4". Empty shows none.
	Version string
}

// UpdateInfo describes a newer ember release.
type UpdateInfo struct {
	Latest string // the new version, like v0.3.0
	// Note is the line the session list shows.
	Note string
	// CanUpgrade is true when ember can install it itself (press u).
	CanUpgrade bool
}

func call(f func() bool) bool { return f != nil && f() }

// setting is one row of the settings screen.
type setting struct {
	section  string
	label    string
	help     string
	options  []string
	current  func(m *Model) int
	apply    func(m *Model, i int) error
	disabled string // why it can't be changed here, if it can't
	finish   bool   // the "Done" row of the first-run setup
}

var (
	leadOptions  = []time.Duration{5 * time.Second, 10 * time.Second, 15 * time.Second, 30 * time.Second, time.Minute}
	shareOptions = []float64{0.8, 0.9, 0.95, 0.99}
	// hideOptions are the choices for hiding idle sessions; 0 is "never".
	hideOptions = []time.Duration{12 * time.Hour, 24 * time.Hour, 3 * 24 * time.Hour, 7 * 24 * time.Hour, 0}
	onOff       = []string{"on", "off"}
	yesNo       = []string{"yes", "no"}
)

func boolIdx(b bool) int {
	if b {
		return 0
	}
	return 1
}

// updateConfig loads the config, changes it and saves it, so changes made
// elsewhere (like the claude path saved by the service) are kept.
func (m *Model) updateConfig(f func(c *warm.Config)) error {
	c, err := warm.LoadConfig()
	if err != nil {
		return err
	}
	f(&c)
	if err := warm.SaveConfig(c); err != nil {
		return err
	}
	m.cfg = c
	return nil
}

func (m *Model) settingsRows() []setting {
	a := m.act
	rows := []setting{
		{
			section: "Claude Code",
			label:   "Live status",
			help:    "Adds ember's hooks to ~/.claude/settings.json, so approvals, questions and finished turns show up right away. Your settings are backed up first. Recommended: on.",
			options: onOff,
			current: func(m *Model) int { return boolIdx(call(m.act.HooksInstalled)) },
			apply: func(m *Model, i int) error {
				if m.act.SetHooks == nil {
					return fmt.Errorf("not available")
				}
				return m.act.SetHooks(i == 0)
			},
		},
		{
			section: "Claude Code",
			label:   "Idle compaction",
			help:    "Claude Code summarises long conversations left idle for about an hour, which throws away the cache ember keeps warm. Off keeps their full history. This is a global Claude Code setting. Recommended: off.",
			options: onOff,
			current: func(m *Model) int { return boolIdx(!call(m.act.IdleCompactionOff)) },
			apply: func(m *Model, i int) error {
				if m.act.SetIdleCompaction == nil {
					return fmt.Errorf("not available")
				}
				return m.act.SetIdleCompaction(i == 1)
			},
		},
		{
			section: "Warmer",
			label:   "Background warmer",
			help:    "Runs ember's warmer in the background, starting at login, so sessions stay warm without a terminal open for it. Recommended: on.",
			options: onOff,
			current: func(m *Model) int { return boolIdx(call(m.act.ServiceInstalled)) },
			apply: func(m *Model, i int) error {
				if m.act.SetService == nil {
					return fmt.Errorf("not available")
				}
				return m.act.SetService(i == 0)
			},
		},
		{
			section: "Warmer",
			label:   "Keep warm for",
			help:    "How long a session stays warm when you press w (the option highlighted first). Warming always stops after this, so forgotten sessions don't cost forever.",
			options: durLabels(warm.Durations),
			current: func(m *Model) int { return defaultPick(time.Duration(m.cfg.MaxWarm)) },
			apply: func(m *Model, i int) error {
				return m.updateConfig(func(c *warm.Config) { c.MaxWarm = warm.Duration(warm.Durations[i]) })
			},
		},
		{
			section: "Warmer",
			label:   "Ping before expiry",
			help:    "How long before the cache expires ember pings it. Claude Code takes a few seconds to start, so if pings miss the cache, raise this.",
			options: durLabels(leadOptions),
			current: func(m *Model) int { return nearestDur(leadOptions, time.Duration(m.cfg.Lead)) },
			apply: func(m *Model, i int) error {
				return m.updateConfig(func(c *warm.Config) { c.Lead = warm.Duration(leadOptions[i]) })
			},
		},
		{
			section: "Warmer",
			label:   "Minimum cache hit",
			help:    "A ping that reads less than this share of its input from the cache missed it and paid for a rebuild. Warming then stops for that session.",
			options: []string{"80%", "90%", "95%", "99%"},
			current: func(m *Model) int { return nearestShare(m.cfg.MinReadShare) },
			apply: func(m *Model, i int) error {
				return m.updateConfig(func(c *warm.Config) { c.MinReadShare = shareOptions[i] })
			},
		},
		{
			section: "Warmer",
			label:   "Keep warm after ember closes",
			help:    "No: closing ember stops warming every session. Yes: sessions stay warm until their time runs out, as long as the background warmer runs.",
			options: yesNo,
			current: func(m *Model) int { return boolIdx(m.cfg.KeepWarmAfterQuit) },
			apply: func(m *Model, i int) error {
				return m.updateConfig(func(c *warm.Config) { c.KeepWarmAfterQuit = i == 0 })
			},
		},
		{
			section: "Warmer",
			label:   "Stop when Claude Code exits",
			help:    "Yes: stop warming a session as soon as you quit it in Claude Code. No: keep it warm, so you can resume it later cheaply.",
			options: yesNo,
			current: func(m *Model) int { return boolIdx(m.cfg.StopOnExit) },
			apply: func(m *Model, i int) error {
				return m.updateConfig(func(c *warm.Config) { c.StopOnExit = i == 0 })
			},
		},
		{
			section: "Look",
			label:   "Logo",
			help:    "The logo in the header. Animated: the flame flickers and the word shimmers. Still: the same logo, not moving. Hidden: no logo, which leaves more room for the status and keys.",
			options: logoModes,
			current: func(m *Model) int {
				for i, v := range logoModes {
					if v == m.cfg.Logo {
						return i
					}
				}
				return 0
			},
			apply: func(m *Model, i int) error {
				return m.updateConfig(func(c *warm.Config) { c.Logo = logoModes[i] })
			},
		},
		{
			section: "Look",
			label:   "Flame",
			help:    "Show: the flame sits next to the word and follows the Logo setting. Hidden: only the word \"ember\" shows.",
			options: []string{"show", "hidden"},
			current: func(m *Model) int { return boolIdx(!m.cfg.HideFlame) },
			apply: func(m *Model, i int) error {
				return m.updateConfig(func(c *warm.Config) { c.HideFlame = i == 1 })
			},
		},
		{
			section: "Session list",
			label:   "Hide sessions idle for",
			help:    "Sessions whose last activity is older than this are left out of the list (a session started a week ago but active 30 minutes ago still shows). Sessions being kept warm or waiting on you always show. Press a on the list to show or hide them. ember only looks back 7 days (ember --days N to change).",
			options: hideLabels(),
			current: func(m *Model) int { return hideIdx(time.Duration(m.cfg.HideAfter)) },
			apply: func(m *Model, i int) error {
				return m.updateConfig(func(c *warm.Config) { c.HideAfter = warm.Duration(hideOptions[i]) })
			},
		},
		{
			section: "Session list",
			label:   "Show ended sessions",
			help:    "No: sessions whose Claude Code process exited (you quit them, or ended them with x) are left out of the list. Press a on the list to show them. Sessions being kept warm always show. Needs live status.",
			options: yesNo,
			current: func(m *Model) int { return boolIdx(!m.cfg.HideEnded) },
			apply: func(m *Model, i int) error {
				return m.updateConfig(func(c *warm.Config) { c.HideEnded = i == 1 })
			},
		},
		{
			section: "Updates",
			label:   "Check for updates",
			help:    "When ember starts, it asks GitHub (in the background, for at most 3 seconds) whether a newer release is out, and shows a line on the session list if so. Nothing about you or your sessions is sent.",
			options: onOff,
			current: func(m *Model) int { return boolIdx(!m.cfg.NoUpdateCheck) },
			apply: func(m *Model, i int) error {
				if i == 1 {
					m.update = UpdateInfo{}
				}
				return m.updateConfig(func(c *warm.Config) { c.NoUpdateCheck = i == 1 })
			},
		},
	}
	if !a.ServiceSupported {
		rows[2].disabled = "macOS and Windows only for now: run `ember warmer` in a terminal instead"
	}
	if m.setup {
		rows = append(rows, setting{section: "", label: "Done", help: "Save and go to your sessions. Press s any time to change these.", finish: true})
	}
	return rows
}

var logoModes = []string{warm.LogoAnimated, warm.LogoStill, warm.LogoHidden}

func durLabels(ds []time.Duration) []string {
	out := make([]string, len(ds))
	for i, d := range ds {
		if d < time.Minute {
			out[i] = fmt.Sprintf("%ds", int(d.Seconds()))
		} else {
			out[i] = shortDur(d)
		}
	}
	return out
}

func hideLabels() []string {
	out := make([]string, len(hideOptions))
	for i, d := range hideOptions {
		switch {
		case d == 0:
			out[i] = "never"
		case d%(24*time.Hour) == 0:
			out[i] = fmt.Sprintf("%dd", d/(24*time.Hour))
		default:
			out[i] = shortDur(d)
		}
	}
	return out
}

// hideIdx picks the option for d: "never" for 0, else the nearest time.
func hideIdx(d time.Duration) int {
	if d <= 0 {
		return len(hideOptions) - 1
	}
	return nearestDur(hideOptions[:len(hideOptions)-1], d)
}

func nearestDur(ds []time.Duration, d time.Duration) int {
	best := 0
	for i, x := range ds {
		if abs(x-d) < abs(ds[best]-d) {
			best = i
		}
	}
	return best
}

func nearestShare(v float64) int {
	best := 0
	for i, x := range shareOptions {
		if absF(x-v) < absF(shareOptions[best]-v) {
			best = i
		}
	}
	return best
}

func abs(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

func absF(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

// openSettings shows the settings screen; setup marks the first run.
func (m *Model) openSettings(setup bool) {
	m.setup = setup
	m.prevView = m.view
	m.view = settingsView
	m.setRow = 0
	m.flash = ""
}

func (m *Model) closeSettings() tea.Cmd {
	if m.setup {
		if err := m.updateConfig(func(c *warm.Config) { c.SetupDone = true }); err != nil {
			m.flash = "Couldn't save settings: " + err.Error()
		} else {
			m.flash = "Setup saved. Press s to change settings any time."
		}
		m.setup = false
		m.view = listView
	} else {
		m.view = m.prevView
		if m.view == settingsView {
			m.view = listView
		}
	}
	m.refreshStatus()
	m.refreshDetail(false)
	return m.scan()
}

// refreshStatus re-reads the Claude Code settings ember shows warnings for.
func (m *Model) refreshStatus() {
	m.hooksOK = call(m.act.HooksInstalled)
	m.idleOff = call(m.act.IdleCompactionOff)
}

func (m Model) settingsKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	rows := m.settingsRows()
	row := rows[m.setRow]
	move := func(delta int) (tea.Model, tea.Cmd) {
		if row.finish || row.disabled != "" || len(row.options) == 0 {
			return m, nil
		}
		cur := row.current(&m)
		next := cur + delta
		if delta == 0 { // enter/space: cycle
			next = (cur + 1) % len(row.options)
		}
		if next < 0 || next >= len(row.options) || next == cur {
			return m, nil
		}
		if err := row.apply(&m, next); err != nil {
			m.flash = row.label + ": " + err.Error()
		} else {
			m.flash = fmt.Sprintf("%s: %s", row.label, row.options[next])
		}
		m.refreshStatus()
		return m, nil
	}
	switch k.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc", "s", "q":
		return m, m.closeSettings()
	case "up", "k", "shift+tab":
		if m.setRow > 0 {
			m.setRow--
		}
	case "down", "j", "tab":
		if m.setRow < len(rows)-1 {
			m.setRow++
		}
	case "left", "h":
		return move(-1)
	case "right", "l":
		return move(1)
	case "enter", " ":
		if row.finish {
			return m, m.closeSettings()
		}
		return move(0)
	}
	return m, nil
}

func (m Model) settingsView() string {
	var b strings.Builder
	if m.setup {
		b.WriteString(heading.Render("Welcome to ember") + "\n")
		b.WriteString(wrap("Set ember up once. Each change is saved right away, and you can come back here with s.", m.width) + "\n")
	} else {
		b.WriteString(heading.Render("Settings") + "\n")
		b.WriteString(dim.Render("  Changes are saved right away.") + "\n")
	}
	rows := m.settingsRows()
	section := "-"
	labelW := 30
	for i, r := range rows {
		if r.section != section {
			section = r.section
			b.WriteString("\n")
			if section != "" {
				b.WriteString(m.section(section) + "\n")
			}
		}
		cursor := "  "
		label := fmt.Sprintf("%-*s", labelW, r.label)
		if i == m.setRow {
			cursor = heading.Render("> ")
			label = bold.Render(label)
		}
		var value string
		switch {
		case r.finish:
			value = ""
			if i == m.setRow {
				label = selected.Render(" Done ")
			} else {
				label = " Done "
			}
		case r.disabled != "":
			value = dim.Render(" " + r.disabled)
		default:
			cur := r.current(&m)
			var opts []string
			for j, o := range r.options {
				o = " " + o + " "
				if j == cur {
					o = selected.Render(o)
				} else {
					o = dim.Render(o)
				}
				opts = append(opts, o)
			}
			value = strings.Join(opts, " ")
		}
		b.WriteString(cursor + label + value + "\n")
		if i == m.setRow && r.help != "" {
			b.WriteString(dim.Render(wrapIndent(r.help, m.width, 4)) + "\n")
		}
	}
	if m.flash != "" {
		b.WriteString("\n" + heading.Render(m.flash) + "\n")
	}
	return b.String()
}

// wrapIndent wraps s to width with an indent, as plain text.
func wrapIndent(s string, width, indent int) string {
	if width <= 20 {
		width = 100
	}
	max := width - indent - 2
	var lines []string
	line := ""
	for _, w := range strings.Fields(s) {
		if line != "" && len(line)+1+len(w) > max {
			lines = append(lines, line)
			line = w
			continue
		}
		if line == "" {
			line = w
		} else {
			line += " " + w
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	pad := strings.Repeat(" ", indent)
	return pad + strings.Join(lines, "\n"+pad)
}
