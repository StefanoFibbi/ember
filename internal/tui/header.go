package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/StefanoFibbi/ember/internal/monitor"
	"github.com/StefanoFibbi/ember/internal/warm"
)

// The header sits at the top of every screen: the animated logo, then a
// short status, then the keys for the current screen in columns.

// headerRows is the header's height in lines: a blank line, three lines of
// logo, status and keys, and another blank line, so they sit centred above
// the rule.
const headerRows = 5

var (
	hintKey   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "130", Dark: "214"})
	hintLabel = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "238", Dark: "250"})
	okSt      = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "28", Dark: "114"})
	ruleSt    = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "250", Dark: "238"})
)

// logo renders the logo for the current frame, or nil when it's hidden.
// withWord false leaves the word out, to save room.
func (m Model) logo(withWord bool) []string {
	shown := m.cfg.Logo != warm.LogoHidden
	showFlame := shown && !m.cfg.HideFlame
	showWord := withWord && shown
	if plainLogo() {
		if !showWord {
			return nil
		}
		lines := make([]string, headerRows)
		lines[1] = heading.Render(" ember")
		if v := m.act.Version; v != "" {
			lines[2] = dim.Render(" " + v)
		}
		return lines
	}
	t := partTime(m.cfg.Logo, m.animT)
	lines := logoLines(t, t, showFlame, showWord, darkBackground())
	if showWord {
		lines = withVersion(lines, m.act.Version)
	}
	return lines
}

// withVersion writes the version on the logo's last line, which is empty
// under the word, ending where the word ends.
func withVersion(lines []string, v string) []string {
	if v == "" || len(lines) < headerRows {
		return lines
	}
	last := headerRows - 1
	w := lipgloss.Width(lines[last])
	room := len(wordMask[0])
	if lipgloss.Width(v) > room {
		v = ansi.Truncate(v, room, "…")
	}
	keep := w - 1 - lipgloss.Width(v)
	lines[last] = ansi.Truncate(lines[last], keep, "") + dim.Render(v) + " "
	return lines
}

// stillT is the fixed, good-looking frame a still logo is drawn at.
const stillT = 1.3

func partTime(mode string, t float64) float64 {
	if mode == warm.LogoAnimated {
		return t
	}
	return stillT
}

// animated reports whether the logo moves. The rule under the header
// moves with it.
func (m Model) animated() bool {
	return !plainLogo() && m.cfg.Logo == warm.LogoAnimated
}

// logoTime is the time the rule under the header is drawn at.
func (m Model) logoTime() float64 {
	if !m.animated() {
		return stillT
	}
	return m.animT
}

func (m Model) statusBlock(compact bool) []string {
	counts := map[string]int{}
	for _, s := range m.sessions {
		switch {
		case s.State.NeedsYou():
			counts["need"]++
		case s.State == monitor.Working:
			counts["working"]++
		default:
			counts["idle"]++
		}
	}
	need := dim.Render("0 need you")
	if n := counts["need"]; n > 0 {
		need = warnSt.Bold(true).Render(fmt.Sprintf("%d need you", n))
	}
	sessions := need + dim.Render(fmt.Sprintf(" · %d working · %d idle", counts["working"], counts["idle"]))

	warmer := okSt.Render("● running")
	n := m.activeWarm()
	switch {
	case !m.warmer && n > 0:
		warmer = warnSt.Render("○ not running")
	case !m.warmer:
		warmer = dim.Render("○ off")
	}
	warmer += dim.Render(fmt.Sprintf(" · %d warm", n))

	live := okSt.Render("● on")
	if !m.hooksOK {
		live = warnSt.Render("○ off")
	}
	if compact {
		w, l := okSt.Render("●"), okSt.Render("●")
		if !m.warmer {
			w = dim.Render("○")
			if n > 0 {
				w = warnSt.Render("○")
			}
		}
		if !m.hooksOK {
			l = warnSt.Render("○")
		}
		return []string{"", need, w + dim.Render(fmt.Sprintf(" warmer (%d)", n)), l + dim.Render(" live status")}
	}
	label := func(s string) string { return dim.Render(fmt.Sprintf("%-10s", s)) }
	lines := []string{
		"",
		label("Sessions") + sessions,
		label("Warmer") + warmer,
		label("Live") + live,
	}
	// With the logo hidden, the version goes under the status instead.
	if v := m.act.Version; v != "" && m.cfg.Logo == warm.LogoHidden {
		lines = append(lines, label("Version")+dim.Render(v))
	}
	return lines
}

// hintGrid lays the hints out in columns of three rows, on the same lines
// as the status (the header's first line stays empty).
func hintGrid(hints []hint) []string {
	const per, top = 3, 1
	rows := make([]string, headerRows)
	for c := 0; c*per < len(hints); c++ {
		col := hints[c*per : min(len(hints), (c+1)*per)]
		keyW, labW := 0, 0
		for _, h := range col {
			keyW = max(keyW, lipgloss.Width(h.key)+2)
			labW = max(labW, lipgloss.Width(h.label))
		}
		for r := 0; r < headerRows; r++ {
			cell := strings.Repeat(" ", keyW+1+labW)
			if i := r - top; i >= 0 && i < len(col) {
				h := col[i]
				k := hintKey.Render("<" + h.key + ">")
				lab := hintLabel.Render(h.label)
				if strings.HasPrefix(h.label, "quit (stops") {
					lab = warnSt.Render(h.label)
				}
				cell = k + strings.Repeat(" ", keyW-lipgloss.Width(h.key)-2+1) + lab + strings.Repeat(" ", labW-lipgloss.Width(h.label))
			}
			if c > 0 {
				cell = "   " + cell
			}
			rows[r] += cell
		}
	}
	return rows
}

func blockWidth(lines []string) int {
	w := 0
	for _, l := range lines {
		w = max(w, lipgloss.Width(l))
	}
	return w
}

// header renders the header and the rule under it. Everything is laid out
// from the left: logo, status, keys.
func (m Model) header() string {
	w := m.width
	if w <= 0 {
		w = 100
	}
	keep := func(h hint) bool { return h.key == "?" || h.key == "q" || h.key == "esc" }
	hints := append([]hint(nil), m.hints()...)
	logo := m.logo(true)
	status := m.statusBlock(false)
	const gap = 4
	blocks := func() [][]string {
		var bs [][]string
		for _, b := range [][]string{logo, status} {
			if b != nil {
				bs = append(bs, b)
			}
		}
		return append(bs, hintGrid(hints))
	}
	fits := func() bool {
		total := 1
		for i, b := range blocks() {
			if i > 0 {
				total += gap
			}
			total += blockWidth(b)
		}
		return total <= w
	}
	minor := func(h hint) bool {
		return h.key == "ctrl+r" || h.key == "s" || h.key == "a" || h.key == "1-5" || h.key == "pgup/pgdn"
	}
	dropHints := func(droppable func(hint) bool) {
		for !fits() {
			i := len(hints) - 1
			for i >= 0 && !droppable(hints[i]) {
				i--
			}
			if i < 0 {
				return
			}
			hints = append(hints[:i], hints[i+1:]...)
		}
	}
	// Make room, least useful first: shorten the status, drop minor keys,
	// keep only the flame, drop other keys, drop the status, drop the logo.
	if !fits() {
		status = m.statusBlock(true)
	}
	dropHints(minor)
	if !fits() && logo != nil {
		logo = m.logo(false)
	}
	dropHints(func(h hint) bool { return !keep(h) })
	if !fits() {
		status = nil
	}
	if !fits() {
		logo = nil
	}
	bs := blocks()
	lines := make([]string, headerRows)
	for r := 0; r < headerRows; r++ {
		l := " "
		for i, b := range bs {
			if i > 0 {
				l += strings.Repeat(" ", gap)
			}
			cellText := ""
			if r < len(b) {
				cellText = b[r]
			}
			l += cellText
			if i < len(bs)-1 {
				l += strings.Repeat(" ", blockWidth(b)-lipgloss.Width(cellText))
			}
		}
		lines[r] = l
	}
	return strings.Join(lines, "\n") + "\n" + emberRule(w, darkBackground() && !plainLogo(), m.logoTime())
}

// headerHeight is the number of lines the header takes, rule included.
const headerHeight = headerRows + 1
