package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func TestSplitTables(t *testing.T) {
	md := "Intro\n\n| File | Lines |\n|---|--:|\n| a.go | 12 |\n| b.go | 7 |\n\nAfter\n\n```\n| not | a table |\n|---|---|\n```"
	segs := splitTables(md)
	if len(segs) != 3 || segs[1].table == nil {
		t.Fatalf("segments = %+v", segs)
	}
	tb := segs[1].table
	if len(tb.rows) != 2 || tb.header[1] != "Lines" || tb.align[1] != lipgloss.Right {
		t.Errorf("table = %+v", tb)
	}
	if !strings.Contains(segs[2].text, "| not | a table |") {
		t.Error("table inside a code fence was parsed")
	}
}

func TestTableFitsWidth(t *testing.T) {
	long := strings.Repeat("word ", 40)
	md := "| A | B |\n|---|---|\n| x | " + long + " |"
	out := markdown(md, 80)
	for _, l := range strings.Split(out, "\n") {
		if w := lipgloss.Width(l); w > 80 {
			t.Fatalf("line is %d wide: %q", w, l)
		}
	}
	short := markdown("| A | B |\n|---|---|\n| x | y |", 120)
	if w := lipgloss.Width(strings.Split(short, "\n")[0]); w > 20 {
		t.Errorf("small table stretched to %d columns", w)
	}
}

func TestLayoutDropsColumnsWhenNarrow(t *testing.T) {
	rows := [][]string{{"! needs approval", "A fairly long session title here", "project", "2m", "1h", "39m", "no", "in 4m", "3 (1 running)"}}
	wide := layoutColumns(sessionColumns, rows, 200)
	if !strings.Contains(wide.header(), "AGENTS") || !strings.Contains(wide.row(rows[0]), "A fairly long session title here") {
		t.Errorf("wide: %q", wide.header())
	}
	narrow := layoutColumns(sessionColumns, rows, 80)
	h := narrow.header()
	if strings.Contains(h, "AGENTS") || strings.Contains(h, "NEXT PING") || !strings.Contains(h, "EXPIRES IN") {
		t.Errorf("narrow header: %q", h)
	}
	if w := lipgloss.Width(narrow.row(rows[0])); w > 80 {
		t.Errorf("narrow row is %d wide", w)
	}
}
