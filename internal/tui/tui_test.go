package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/StefanoFibbi/ember/internal/events"
	"github.com/StefanoFibbi/ember/internal/monitor"
	"github.com/StefanoFibbi/ember/internal/term"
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
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "shift+tab":
		return tea.KeyMsg{Type: tea.KeyShiftTab}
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
	m := New(nil, Actions{})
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
	m := New(nil, Actions{})
	m.cfg = warm.DefaultConfig()
	m.sessions = []*monitor.Session{s}
	out, _ := m.Update(key("w"))
	m = out.(Model)
	if m.picking != "" || !strings.Contains(m.flash, "already expired") {
		t.Errorf("picking=%q flash=%q, want a refusal", m.picking, m.flash)
	}
}

func press(m Model, keys ...string) Model {
	for _, k := range keys {
		var km tea.KeyMsg
		switch k {
		case "up":
			km = tea.KeyMsg{Type: tea.KeyUp}
		case "down":
			km = tea.KeyMsg{Type: tea.KeyDown}
		default:
			km = key(k)
		}
		out, _ := m.Update(km)
		m = out.(Model)
	}
	return m
}

func TestFirstRunSetup(t *testing.T) {
	t.Setenv("EMBER_HOME", t.TempDir())
	hooksOn := false
	act := Actions{
		HooksInstalled: func() bool { return hooksOn },
		SetHooks:       func(on bool) error { hooksOn = on; return nil },
	}
	m := New(nil, act).Setup()
	if m.view != settingsView || !strings.Contains(m.View(), "Welcome to ember") {
		t.Fatal("setup screen not shown")
	}
	// Row 0 is live status: left turns it on.
	m = press(m, "left")
	if !hooksOn || !m.hooksOK {
		t.Fatal("hooks not installed from the setup screen")
	}
	// Row 3 is "Keep warm for": move from 4h to 8h.
	m = press(m, "down", "down", "down", "right")
	if cfg, _ := warm.LoadConfig(); time.Duration(cfg.MaxWarm) != 8*time.Hour || cfg.SetupDone {
		t.Fatalf("config = %+v", cfg)
	}
	// The background warmer row can't be changed where there's no service.
	if !strings.Contains(m.View(), "macOS and Windows only") {
		t.Error("service row should say where it's available")
	}
	// Jump to Done and finish.
	for i := 0; i < 10; i++ {
		m = press(m, "down")
	}
	m = press(m, "enter")
	if m.view != listView {
		t.Fatal("setup not closed")
	}
	if cfg, _ := warm.LoadConfig(); !cfg.SetupDone || time.Duration(cfg.MaxWarm) != 8*time.Hour {
		t.Fatalf("config after setup = %+v", cfg)
	}
}

func TestSettingsFromList(t *testing.T) {
	t.Setenv("EMBER_HOME", t.TempDir())
	m := New(nil, Actions{})
	m = press(m, "s")
	if m.view != settingsView || m.setup {
		t.Fatal("s should open settings")
	}
	// Keep warm after ember closes: row 6, enter toggles it to yes.
	m = press(m, "down", "down", "down", "down", "down", "down", "enter")
	if cfg, _ := warm.LoadConfig(); !cfg.KeepWarmAfterQuit {
		t.Error("keep_warm_after_quit not saved")
	}
	m = press(m, "esc")
	if m.view != listView {
		t.Error("esc should go back")
	}
}

func TestHeaderKeepsHelpAndQuit(t *testing.T) {
	t.Setenv("EMBER_HOME", t.TempDir())
	m := New(nil, Actions{})
	m.width, m.height = 200, 20
	wide := m.header()
	for _, want := range []string{"Sessions", "Warmer", "<w>", "open tab", "<?>", "quit"} {
		if !strings.Contains(wide, want) {
			t.Errorf("wide header lacks %q", want)
		}
	}
	m.width = 60
	narrow := m.header()
	if !strings.Contains(narrow, "help") || !strings.Contains(narrow, "quit") || !strings.Contains(narrow, "need you") {
		t.Errorf("narrow header = %q", narrow)
	}
	for _, l := range strings.Split(narrow, "\n") {
		if w := lipgloss.Width(l); w > 60 {
			t.Errorf("header line is %d wide", w)
		}
	}
	if lines := strings.Count(m.View(), "\n") + 1; lines != 20 {
		t.Errorf("view is %d lines, want 20", lines)
	}
	m = press(m, "?")
	if m.view != helpView || !strings.Contains(m.helpText(), "EXPIRES IN") {
		t.Fatal("? should open help")
	}
	m = press(m, "esc")
	if m.view != listView {
		t.Error("esc should close help")
	}
}

func TestUpdateNotice(t *testing.T) {
	t.Setenv("EMBER_HOME", t.TempDir())
	info := UpdateInfo{Latest: "v9.9.9", Note: "ember v9.9.9 is out (you have 0.1.0). Press u to update.", CanUpgrade: true}
	m := New(nil, Actions{CheckUpdate: func() UpdateInfo { return info }})
	m.width, m.height = 120, 40
	cmd := m.checkUpdate()
	if cmd == nil {
		t.Fatal("no update check on start")
	}
	out, _ := m.Update(cmd())
	m = out.(Model)
	if !strings.Contains(m.listView(), "Press u to update") {
		t.Errorf("the session list doesn't show the update notice:\n%s", m.listView())
	}
	// u asks first; any key but y cancels.
	out, _ = m.Update(key("u"))
	m = out.(Model)
	if !strings.Contains(m.listView(), "Update ember to v9.9.9 now?") {
		t.Fatalf("u didn't ask to confirm:\n%s", m.listView())
	}
	out, _ = m.Update(key("n"))
	m = out.(Model)
	if m.confirmUpdate || m.WantsUpdate() {
		t.Fatal("n should cancel the update")
	}
	out, _ = m.Update(key("u"))
	m = out.(Model)
	out, cmd = m.Update(key("y"))
	m = out.(Model)
	if !m.WantsUpdate() || cmd == nil {
		t.Fatal("y should quit to update")
	}
	m.cfg.NoUpdateCheck = true
	if m.checkUpdate() != nil {
		t.Error("checks for updates although no_update_check is set")
	}
}

func TestOldSessionsHidden(t *testing.T) {
	t.Setenv("EMBER_HOME", t.TempDir())
	now := time.Now()
	sess := func(id string, active time.Duration, st monitor.State) *monitor.Session {
		return &monitor.Session{ID: id, Title: id, State: st, Conv: &transcript.Conversation{LastActive: now.Add(-active)}}
	}
	m := New(nil, Actions{})
	m.cfg = warm.DefaultConfig()
	m.warmList = map[string]warm.Entry{"warm": {SessionID: "warm", Until: now.Add(time.Hour)}}
	// "started" began long ago but was active 30 minutes ago: only the last activity counts.
	m.all = []*monitor.Session{
		sess("started", 30*time.Minute, monitor.Idle),
		sess("old", 4*24*time.Hour, monitor.Idle),
		sess("warm", 5*24*time.Hour, monitor.Idle),
		sess("asks", 6*24*time.Hour, monitor.NeedsApproval),
	}
	m.filter(now)
	ids := func() string {
		var out []string
		for _, s := range m.sessions {
			out = append(out, s.ID)
		}
		return strings.Join(out, ",")
	}
	if got := ids(); got != "started,warm,asks" || m.hidden != 1 {
		t.Fatalf("listed %q, hidden %d", got, m.hidden)
	}
	if !strings.Contains(m.listView(), "1 session hidden") {
		t.Error("list doesn't say a session is hidden")
	}
	out, _ := m.Update(key("a"))
	m = out.(Model)
	if got := ids(); got != "started,old,warm,asks" {
		t.Fatalf("after a: listed %q", got)
	}
	m.showOld = false
	m.cfg.HideAfter = 0 // never hide
	m.filter(now)
	if m.hidden != 0 || len(m.sessions) != 4 {
		t.Fatalf("hide_after 0: hidden %d, listed %d", m.hidden, len(m.sessions))
	}
}

func TestLogoParts(t *testing.T) {
	t.Setenv("EMBER_HOME", t.TempDir())
	m := New(nil, Actions{})
	m.width, m.height = 120, 20
	width := func() int { return blockWidth(m.logo(true)) }
	m.cfg.Logo = warm.LogoAnimated
	both := width()
	if !m.animated() {
		t.Error("animated logo isn't animated")
	}
	m.cfg.HideFlame = true
	wordOnly := width()
	if wordOnly <= 0 || wordOnly >= both {
		t.Fatalf("widths: logo %d, word only %d", both, wordOnly)
	}
	m.cfg.Logo = warm.LogoStill
	if m.animated() || width() != wordOnly {
		t.Error("still logo without flame: animated or wrong width")
	}
	m.cfg.HideFlame = false
	m.cfg.Logo = warm.LogoHidden
	if m.logo(true) != nil {
		t.Fatal("logo drawn while hidden")
	}
	if !strings.Contains(m.header(), "Sessions") {
		t.Error("header lost the status when the logo is hidden")
	}
	// Colours aren't rendered in tests, so check the frame times instead.
	if partTime(warm.LogoStill, 2.9) != stillT || partTime(warm.LogoAnimated, 2.9) != 2.9 {
		t.Error("partTime doesn't fix a still logo to one frame")
	}
}

func TestWarmMark(t *testing.T) {
	t.Setenv("EMBER_HOME", t.TempDir())
	now := time.Now()
	m := New(nil, Actions{})
	m.cfg = warm.DefaultConfig()
	m.width, m.height = 160, 30
	m.warmer = true
	m.warmList = map[string]warm.Entry{
		"warm": {SessionID: "warm", Until: now.Add(time.Hour)},
		"busy": {SessionID: "busy", Until: now.Add(time.Hour)},
	}
	sess := func(id string, st monitor.State) *monitor.Session {
		return &monitor.Session{ID: id, Title: id, State: st, Conv: &transcript.Conversation{LastActive: now}}
	}
	m.all = []*monitor.Session{sess("warm", monitor.Idle), sess("busy", monitor.Working), sess("cold", monitor.Idle)}
	m.filter(now)
	marked := func() []string {
		var out []string
		for _, l := range strings.Split(m.listView(), "\n") {
			if strings.Contains(l, warmMark()) {
				out = append(out, l)
			}
		}
		return out
	}
	if got := marked(); len(got) != 1 || !strings.Contains(got[0], "warm") {
		t.Fatalf("marked lines: %q", got)
	}
	m.warmer = false
	if got := marked(); len(got) != 0 {
		t.Fatalf("marked with the warmer off: %q", got)
	}
}

func TestEndedSessionsHidden(t *testing.T) {
	t.Setenv("EMBER_HOME", t.TempDir())
	now := time.Now()
	sess := func(id string, active time.Duration, st monitor.State) *monitor.Session {
		return &monitor.Session{ID: id, Title: id, State: st, Conv: &transcript.Conversation{LastActive: now.Add(-active)}}
	}
	m := New(nil, Actions{})
	m.cfg = warm.DefaultConfig()
	m.warmList = map[string]warm.Entry{"warm-ended": {SessionID: "warm-ended", Until: now.Add(time.Hour)}}
	m.all = []*monitor.Session{
		sess("live", time.Minute, monitor.Idle),
		sess("ended", time.Minute, monitor.Ended),
		sess("warm-ended", time.Minute, monitor.Ended),
		sess("old", 4*24*time.Hour, monitor.Idle),
	}
	ids := func() string {
		var out []string
		for _, s := range m.sessions {
			out = append(out, s.ID)
		}
		return strings.Join(out, ",")
	}
	// Ended sessions show by default.
	m.filter(now)
	if got := ids(); got != "live,ended,warm-ended" || m.hidden != 1 {
		t.Fatalf("default: listed %q, hidden %d", got, m.hidden)
	}
	m.cfg.HideEnded = true
	m.filter(now)
	if got := ids(); got != "live,warm-ended" || m.hiddenEnded != 1 || m.hiddenOld != 1 {
		t.Fatalf("hide ended: listed %q, old %d, ended %d", got, m.hiddenOld, m.hiddenEnded)
	}
	if !strings.Contains(m.listView(), "2 sessions hidden (1 idle for over 3 days, 1 ended)") {
		t.Error("list doesn't explain what is hidden")
	}
	out, _ := m.Update(key("a"))
	m = out.(Model)
	if got := ids(); got != "live,ended,warm-ended,old" {
		t.Fatalf("after a: listed %q", got)
	}
}

func TestEndSession(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("EMBER_HOME", dir)
	var ended []term.Info
	terminate = func(in term.Info) error { ended = append(ended, in); return nil }
	defer func() { terminate = term.Terminate }()

	now := time.Now()
	m := New(nil, Actions{})
	m.cfg = warm.DefaultConfig()
	m.all = []*monitor.Session{
		{ID: "busy", Title: "busy", State: monitor.Working, Conv: &transcript.Conversation{LastActive: now}},
		{ID: "asks", Title: "asks", State: monitor.NeedsApproval, Conv: &transcript.Conversation{LastActive: now}},
		{ID: "idle", Title: "idle", State: monitor.Idle, Conv: &transcript.Conversation{LastActive: now}},
	}
	m.filter(now)
	press := func(k string) tea.Cmd {
		out, cmd := m.Update(key(k))
		m = out.(Model)
		return cmd
	}

	// Busy sessions are refused.
	for i := range 2 {
		m.cursor = i
		press("x")
		if m.confirmEnd != "" || m.flash == "" {
			t.Fatalf("%s: confirm %q, flash %q", m.sessions[i].ID, m.confirmEnd, m.flash)
		}
	}
	// An idle session ember doesn't know the process of is refused too.
	m.cursor = 2
	press("x")
	if m.confirmEnd != "" || !strings.Contains(m.flash, "doesn't know") {
		t.Fatalf("unknown process: confirm %q, flash %q", m.confirmEnd, m.flash)
	}

	if err := term.Save(dir, "idle", term.Info{PID: 4242}); err != nil {
		t.Fatal(err)
	}
	press("x")
	if m.confirmEnd != "idle" || !strings.Contains(m.listView(), "End idle?") {
		t.Fatalf("confirm %q", m.confirmEnd)
	}
	// Any key but y cancels.
	if cmd := press("n"); cmd != nil || m.confirmEnd != "" {
		t.Fatal("n didn't cancel")
	}
	press("x")
	cmd := press("y")
	if cmd == nil {
		t.Fatal("y did nothing")
	}
	msg := cmd().(jumpMsg)
	if len(ended) != 1 || ended[0].PID != 4242 || !strings.Contains(msg.text, "Ended idle") {
		t.Fatalf("ended %v, msg %q", ended, msg.text)
	}
	evs, _ := events.Latest(now.Add(-time.Minute))
	if ev := evs["idle"]; ev.HookEventName != "SessionEnd" {
		t.Fatalf("no SessionEnd recorded: %+v", evs)
	}
}
