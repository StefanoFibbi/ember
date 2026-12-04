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

// A lit pixel alone in the top half of a cell, under another lit pixel,
// shows a stripe of line spacing between them on some terminals. No
// frame of the logo may have one.
func TestLogoHasNoStripes(t *testing.T) {
	stripes := func(px [][]pixel) (out [][2]int) {
		for y := 2; y+1 < len(px); y += 2 {
			for x := range px[y] {
				if px[y][x].set && px[y-1][x].set && !px[y+1][x].set {
					out = append(out, [2]int{x, y})
				}
			}
		}
		return out
	}
	for _, tm := range []float64{0, 0.4, 1.3, 2.2, 3.7, 5.1, 8.8} {
		for _, halo := range []bool{true, false} {
			if s := stripes(logoPixels(tm, tm, true, true, halo)); len(s) > 0 {
				t.Errorf("t=%v halo=%v: stripes above %v", tm, halo, s)
			}
		}
	}
	// The letters must need no filling, which would thicken their strokes.
	px := make([][]pixel, logoPxH)
	for y := range px {
		px[y] = make([]pixel, len(wordMask[0]))
	}
	word(px, 0, 0)
	if s := stripes(px); len(s) > 0 {
		t.Errorf("the word has stripes above %v", s)
	}
}
