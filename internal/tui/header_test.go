package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/StefanoFibbi/ember/internal/warm"
)

func TestHeaderWidthSweep(t *testing.T) {
	t.Setenv("EMBER_HOME", t.TempDir())
	m := New(nil, Actions{})
	m.warmList = map[string]warm.Entry{"a": {SessionID: "a", Until: time.Now().Add(time.Hour)}}
	for w := 40; w <= 220; w++ {
		m.width, m.height = w, 20
		for _, v := range []view{listView, sessionView} {
			m.view = v
			for i, l := range strings.Split(m.header(), "\n") {
				if lw := lipgloss.Width(l); lw > w {
					t.Errorf("width %d view %d line %d is %d wide", w, v, i, lw)
				}
			}
		}
	}
}

// Every logo line is the same width, and each pixel is a whole cell pair
// painted with a background colour, so no line spacing can cut it.
func TestLogoIsWholeCells(t *testing.T) {
	for _, tm := range []float64{0, 0.4, 1.3, 2.2, 3.7} {
		lines := logoLines(tm, tm, true, true)
		if len(lines) != headerRows {
			t.Fatalf("%d logo lines, want %d", len(lines), headerRows)
		}
		for i, l := range lines {
			if strings.ContainsAny(l, "▀▄█") {
				t.Errorf("line %d uses block glyphs", i)
			}
			if lipgloss.Width(l) != lipgloss.Width(lines[0]) {
				t.Errorf("line %d is %d wide, line 0 is %d", i, lipgloss.Width(l), lipgloss.Width(lines[0]))
			}
		}
	}
}
