package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/StefanoFibbi/ember/internal/monitor"
	"github.com/StefanoFibbi/ember/internal/transcript"
	"github.com/StefanoFibbi/ember/internal/warm"
)

func key(s string) tea.KeyMsg {
	switch s {
	case "left":
		return tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		return tea.KeyMsg{Type: tea.KeyRight}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func TestDefaultPick(t *testing.T) {
	for max, want := range map[time.Duration]int{4 * time.Hour: 2, time.Hour: 0, 3 * time.Hour: 1, 48 * time.Hour: 4, time.Minute: 0} {
		if got := defaultPick(max); got != want {
			t.Errorf("defaultPick(%s) = %d, want %d", max, got, want)
		}
	}
}

func TestPickerArrowsAndEnter(t *testing.T) {
	t.Setenv("EMBER_HOME", t.TempDir())
	now := time.Now()
	s := &monitor.Session{ID: "s1", Title: "demo", State: monitor.Idle, Conv: &transcript.Conversation{
		LastRequestStart: now.Add(-time.Minute), CacheTTL: "1h", LastUsage: transcript.Usage{CacheRead: 70000}}}
	m := New(nil, true, false)
	m.cfg = warm.DefaultConfig()
	m.sessions = []*monitor.Session{s}
	m.warmList = map[string]warm.Entry{}

	out, _ := m.Update(key("w"))
	m = out.(Model)
	if m.picking != "s1" || m.pickIdx != 2 {
		t.Fatalf("after w: picking=%q idx=%d", m.picking, m.pickIdx)
	}
	for _, k := range []string{"right", "right", "right", "left"} { // clamps at the last option
		out, _ = m.Update(key(k))
		m = out.(Model)
	}
	if m.pickIdx != 3 || !strings.Contains(m.pickerLine(), "until") {
		t.Fatalf("idx = %d, want 3; line %q", m.pickIdx, m.pickerLine())
	}
	out, _ = m.Update(key("enter"))
	m = out.(Model)
	if m.picking != "" {
		t.Fatal("picker still open after enter")
	}
	list, _ := m.store.Load()
	if e := list["s1"]; !e.Active() || e.Until.Sub(now) < 8*time.Hour-time.Minute {
		t.Errorf("entry = %+v, want warm for 8h", e)
	}
}

func TestColdSessionIsRefused(t *testing.T) {
	t.Setenv("EMBER_HOME", t.TempDir())
	s := &monitor.Session{ID: "s1", Title: "demo", State: monitor.Idle, Conv: &transcript.Conversation{
		LastRequestStart: time.Now().Add(-10 * time.Minute), CacheTTL: "5m", LastUsage: transcript.Usage{CacheRead: 70000}}}
	m := New(nil, true, false)
	m.cfg = warm.DefaultConfig()
	m.sessions = []*monitor.Session{s}
	out, _ := m.Update(key("w"))
	m = out.(Model)
	if m.picking != "" || !strings.Contains(m.flash, "already expired") {
		t.Errorf("picking=%q flash=%q, want a refusal", m.picking, m.flash)
	}
}
