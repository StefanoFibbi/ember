package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/StefanoFibbi/ember/internal/monitor"
)

// The header sits at the top of every screen, like k9s: the logo on the
// left, then a short status, then the keys for the current screen in
// columns on the right.

const headerRows = 3

var logoRows = [headerRows][]string{
	{"█▀▀▀", "█▄ ▄█", "█▀▀▄", "█▀▀▀", "█▀▀▄"},
	{"█▀▀ ", "█ ▀ █", "█▀▀▄", "█▀▀ ", "█▄▄▀"},
	{"▀▀▀▀", "▀   ▀", "▀▀▀ ", "▀▀▀▀", "▀  ▀"},
}

// One colour per letter, from yellow to red, like embers.
var logoColors = []lipgloss.AdaptiveColor{
	{Light: "136", Dark: "220"},
	{Light: "130", Dark: "214"},
	{Light: "166", Dark: "208"},
	{Light: "160", Dark: "202"},
	{Light: "124", Dark: "196"},
}

var (
	hintKey   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "130", Dark: "214"})
	hintLabel = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "238", Dark: "250"})
	okSt      = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "28", Dark: "114"})
	ruleSt    = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "250", Dark: "238"})
)

func logo() []string {
	out := make([]string, headerRows)
	for r := 0; r < headerRows; r++ {
		var parts []string
		for i, l := range logoRows[r] {
			parts = append(parts, lipgloss.NewStyle().Foreground(logoColors[i]).Render(l))
		}
		out[r] = strings.Join(parts, " ")
	}
	return out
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
		return []string{need, w + dim.Render(fmt.Sprintf(" warmer (%d)", n)), l + dim.Render(" live status")}
	}
	label := func(s string) string { return dim.Render(fmt.Sprintf("%-10s", s)) }
	return []string{
		label("Sessions") + sessions,
		label("Warmer") + warmer,
		label("Live") + live,
	}
}

// hintGrid lays the hints out in columns of headerRows rows.
func hintGrid(hints []hint) []string {
	rows := make([]string, headerRows)
	for c := 0; c*headerRows < len(hints); c++ {
		col := hints[c*headerRows : min(len(hints), (c+1)*headerRows)]
		keyW, labW := 0, 0
		for _, h := range col {
			keyW = max(keyW, lipgloss.Width(h.key)+2)
			labW = max(labW, lipgloss.Width(h.label))
		}
		for r := 0; r < headerRows; r++ {
			cell := strings.Repeat(" ", keyW+1+labW)
			if r < len(col) {
				h := col[r]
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

// header renders the header and the rule under it.
func (m Model) header() string {
	w := m.width
	if w <= 0 {
		w = 100
	}
	keep := func(h hint) bool { return h.key == "?" || h.key == "q" || h.key == "esc" }
	hints := append([]hint(nil), m.hints()...)
	left := [][]string{logo(), m.statusBlock(false)}
	const gap = 4
	fits := func() bool {
		total := blockWidth(hintGrid(hints))
		for _, b := range left {
			total += blockWidth(b) + gap
		}
		return total <= w-2
	}
	// Make room, least useful first: shorten the status, drop minor keys,
	// drop the logo, drop other keys, drop the status.
	minor := func(h hint) bool { return h.key == "r" || h.key == "s" || h.key == "1-5" || h.key == "pgup/pgdn" }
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
	if !fits() {
		left[1] = m.statusBlock(true)
	}
	dropHints(minor)
	if !fits() {
		left = left[1:]
	}
	dropHints(func(h hint) bool { return !keep(h) })
	if !fits() {
		left = nil
	}
	grid := hintGrid(hints)
	lines := make([]string, headerRows)
	for r := 0; r < headerRows; r++ {
		var l string
		for _, b := range left {
			l += b[r] + strings.Repeat(" ", blockWidth(b)-lipgloss.Width(b[r])+gap)
		}
		pad := w - 1 - lipgloss.Width(l) - blockWidth(grid)
		if pad < 1 {
			pad = 1
		}
		lines[r] = " " + l + strings.Repeat(" ", pad) + grid[r]
	}
	return strings.Join(lines, "\n") + "\n" + ruleSt.Render(strings.Repeat("─", w))
}

// headerHeight is the number of lines the header takes, rule included.
const headerHeight = headerRows + 1
