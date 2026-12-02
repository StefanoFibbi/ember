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

// A flame pixel in the top half of a cell under a lit pixel, with the
// bottom half empty, shows a stripe of line spacing on some terminals.
func TestFlameHasNoStripes(t *testing.T) {
	for _, tm := range []float64{0, 0.4, 1.3, 2.2, 3.7, 5.1, 8.8} {
		for _, halo := range []bool{true, false} {
			px := make([][]pixel, logoPxH)
			for y := range px {
				px[y] = make([]pixel, flameW+2)
			}
			flame(px, 1, tm, halo)
			for y := 2; y < logoPxH; y += 2 {
				for x := range px[y] {
					if px[y][x].set && px[y-1][x].set && !px[y+1][x].set {
						t.Errorf("t=%v halo=%v: stripe above pixel %d,%d", tm, halo, x, y)
					}
				}
			}
		}
	}
}

// With the terminal's background known, a lone top pixel is drawn with
// its colour in the cell background, which covers the line spacing.
func TestTopPixelUsesBackground(t *testing.T) {
	top := pixel{c: hex("#ff7a1c"), set: true}
	bare := cell(top, pixel{})
	bg := hex("#252d3a")
	termBG = &bg
	defer func() { termBG = nil }()
	if got := cell(top, pixel{}); !strings.Contains(got, "▄") || got == bare {
		t.Errorf("lone top pixel drawn as %q", got)
	}
}
