package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// column describes one column of the session list.
type column struct {
	name  string
	right bool // right-aligned
	max   int  // widest it gets (0: no limit)
	flex  bool // takes the space left over (the session title)
	drop  int  // when the screen is too narrow, higher numbers go first (0: never)
}

var sessionColumns = []column{
	{name: "STATE"},
	{name: "SESSION", flex: true},
	{name: "PROJECT", max: 18, drop: 2},
	{name: "ACTIVE", right: true},
	{name: "TTL", drop: 1},
	{name: "EXPIRES IN"},
	{name: "KEPT WARM"},
	{name: "NEXT PING", drop: 3},
	{name: "AGENTS", max: 14, drop: 4},
}

const colGap = 2

type layout struct {
	cols   []column
	widths []int // 0 for a dropped column
}

// layoutColumns sizes each column to its content, gives the flexible column
// what is left, and drops low-priority columns when the screen is narrow.
func layoutColumns(cols []column, rows [][]string, width int) layout {
	widths := make([]int, len(cols))
	flexWant := 0
	for i, c := range cols {
		w := lipgloss.Width(c.name)
		for _, r := range rows {
			if i < len(r) {
				w = max(w, lipgloss.Width(r[i]))
			}
		}
		if c.max > 0 {
			w = min(w, c.max)
		}
		if c.flex {
			flexWant = w
			w = 0
		}
		widths[i] = w
	}
	used := func() int {
		n, total := 0, 0
		for i, w := range widths {
			if w > 0 || cols[i].flex {
				n++
				total += w
			}
		}
		return total + colGap*(n-1)
	}
	const minFlex = 24
	// Drop columns, highest drop number first, until the title has room.
	for width-used() < minFlex {
		worst := -1
		for i, c := range cols {
			if widths[i] > 0 && c.drop > 0 && (worst < 0 || c.drop > cols[worst].drop) {
				worst = i
			}
		}
		if worst < 0 {
			break
		}
		widths[worst] = 0
	}
	for i, c := range cols {
		if c.flex {
			widths[i] = max(10, min(flexWant, width-used()))
		}
	}
	return layout{cols: cols, widths: widths}
}

func (l layout) render(vals []string, style func(int, string) string) string {
	var parts []string
	for i, w := range l.widths {
		if w == 0 {
			continue
		}
		v := ""
		if i < len(vals) {
			v = clip(vals[i], w)
		}
		pad := strings.Repeat(" ", max(0, w-lipgloss.Width(v)))
		if l.cols[i].right {
			v = pad + v
		} else {
			v += pad
		}
		if style != nil {
			v = style(i, v)
		}
		parts = append(parts, v)
	}
	return strings.Join(parts, strings.Repeat(" ", colGap))
}

func (l layout) header() string {
	names := make([]string, len(l.cols))
	for i, c := range l.cols {
		names[i] = c.name
	}
	return l.render(names, nil)
}

func (l layout) row(vals []string) string { return l.render(vals, nil) }
