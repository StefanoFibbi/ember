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
