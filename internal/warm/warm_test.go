package warm

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/StefanoFibbi/ember/internal/events"
	"github.com/StefanoFibbi/ember/internal/monitor"
	"github.com/StefanoFibbi/ember/internal/transcript"
)

func session(state monitor.State, lastReq time.Time, ttl string) *monitor.Session {
	return &monitor.Session{ID: "s1", State: state, Project: "/p", Conv: &transcript.Conversation{
		LastRequestStart: lastReq, CacheTTL: ttl, LastActive: lastReq,
		LastUsage: transcript.Usage{CacheRead: 70000, CacheCreation: 500},
	}}
}

func TestDecide(t *testing.T) {
	cfg := DefaultConfig()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	entry := Entry{SessionID: "s1", Since: now.Add(-time.Hour), Until: now.Add(time.Hour)}

	cases := []struct {
		name   string
		e      Entry
		s      *monitor.Session
		action string
	}{
		{"fresh cache waits", entry, session(monitor.Idle, now.Add(-10*time.Minute), "1h"), "wait"},
		{"11s before expiry waits", entry, session(monitor.Completed, now.Add(-time.Hour+11*time.Second), "1h"), "wait"},
		{"10s before expiry pings", entry, session(monitor.Completed, now.Add(-time.Hour+10*time.Second), "1h"), "ping"},
		{"expired stops", entry, session(monitor.Idle, now.Add(-61*time.Minute), "1h"), "stop"},
		{"working skips", entry, session(monitor.Working, now.Add(-50*time.Minute), "1h"), "skip"},
		{"5m ttl pings near expiry", entry, session(monitor.Idle, now.Add(-5*time.Minute+5*time.Second), "5m"), "ping"},
		{"5m ttl waits early", entry, session(monitor.Idle, now.Add(-4*time.Minute), "5m"), "wait"},
		{"past max warm time stops", Entry{Since: now.Add(-5 * time.Hour), Until: now.Add(-time.Minute)}, session(monitor.Idle, now.Add(-10*time.Minute), "1h"), "stop"},
		{"missing session stops", entry, nil, "stop"},
		{"recent ping extends expiry", Entry{Since: entry.Since, Until: entry.Until, LastPing: now.Add(-50 * time.Minute), LastPingTTL: "1h"},
			session(monitor.Idle, now.Add(-70*time.Minute), "1h"), "wait"},
	}
	for _, c := range cases {
		if got := Decide(cfg, c.e, c.s, now); got.Action != c.action {
			t.Errorf("%s: got %s (%s), want %s", c.name, got.Action, got.Reason, c.action)
		}
	}

	// A ping on a 5m session counts for 5 minutes even if the fork wrote 1h.
	pinged := Entry{Since: entry.Since, Until: entry.Until, LastPing: now.Add(-6 * time.Minute), LastPingTTL: "1h"}
	if got := Decide(cfg, pinged, session(monitor.Idle, now.Add(-7*time.Minute), "5m"), now); got.Action != "stop" {
		t.Errorf("5m session pinged 6m ago: got %s, want stop (expired)", got.Action)
	}
	pinged.LastPing = now.Add(-4*time.Minute - 55*time.Second)
	if got := Decide(cfg, pinged, session(monitor.Idle, now.Add(-7*time.Minute), "5m"), now); got.Action != "ping" || !got.ExpiresAt.Equal(pinged.LastPing.Add(5*time.Minute)) {
		t.Errorf("5m session pinged 4m55s ago: got %+v", got)
	}

	// A cleared conversation stops even with StopOnExit off.
	s := session(monitor.Ended, now.Add(-10*time.Minute), "1h")
	s.Event = &events.Event{HookEventName: "SessionEnd", Reason: "clear", At: now.Add(-time.Minute)}
	if got := Decide(cfg, entry, s, now); got.Action != "stop" {
		t.Errorf("cleared: got %s", got.Action)
	}
	s.Event.Reason = "prompt_input_exit"
	if got := Decide(cfg, entry, s, now); got.Action != "wait" {
		t.Errorf("exited, StopOnExit off: got %s", got.Action)
	}
	cfg.StopOnExit = true
	if got := Decide(cfg, entry, s, now); got.Action != "stop" {
		t.Errorf("exited, StopOnExit on: got %s", got.Action)
	}
}

// writeSession writes a transcript whose last request started at `at`.
func writeSession(t *testing.T, projects, id string, at time.Time) string {
	t.Helper()
	dir := filepath.Join(projects, "-p")
	os.MkdirAll(dir, 0o700)
	path := filepath.Join(dir, id+".jsonl")
	u := `{"type":"user","uuid":"u1","sessionId":"` + id + `","timestamp":"` + at.UTC().Format(time.RFC3339Nano) + `","cwd":"/p","message":{"role":"user","content":"hi"}}`
	a := `{"type":"assistant","uuid":"a1","parentUuid":"u1","sessionId":"` + id + `","timestamp":"` + at.Add(time.Minute).UTC().Format(time.RFC3339Nano) + `","cwd":"/p","promptCacheRequested":"1h","message":{"id":"m1","role":"assistant","stop_reason":"end_turn","usage":{"input_tokens":2,"cache_read_input_tokens":70000,"cache_creation_input_tokens":500,"output_tokens":5},"content":[{"type":"text","text":"hello"}]}}`
	if err := os.WriteFile(path, []byte(u+"\n"+a+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTickPingsAndRecords(t *testing.T) {
	t.Setenv("EMBER_HOME", t.TempDir())
	projects := t.TempDir()
	path := writeSession(t, projects, "sess-0001", time.Now().Add(-time.Hour+5*time.Second))
	// A fork transcript that the warmer must delete.
	fork := filepath.Join(filepath.Dir(path), "fork-0001.jsonl")
	os.WriteFile(fork, []byte("{}\n"), 0o600)

	store := &Store{}
	if err := store.Enable("sess-0001", 2*time.Hour); err != nil {
		t.Fatal(err)
	}
	calls := 0
	w := &Warmer{
		Store:   store,
		Monitor: monitor.New(monitor.Options{ProjectsDir: projects}),
		Ping: func(ctx context.Context, claude, cwd, id, ttl string) (PingResult, error) {
			calls++
			return PingResult{SessionID: id, ForkID: "fork-0001", CacheRead: 70500, CacheWrite: 300, Uncached: 2, CostUSD: 0.015, TTL: "1h"}, nil
		},
	}
	w.Tick(context.Background())
	if calls != 1 {
		t.Fatalf("pings = %d, want 1", calls)
	}
	if _, err := os.Stat(fork); !os.IsNotExist(err) {
		t.Error("fork transcript not removed")
	}
	if _, err := os.Stat(path); err != nil {
		t.Error("original transcript removed!")
	}
	m, _ := store.Load()
	e := m["sess-0001"]
	if e.Pings != 1 || e.LastPing.IsZero() || !e.Active() {
		t.Errorf("entry after ping = %+v", e)
	}
	// Right after a successful ping, nothing is due.
	w.Tick(context.Background())
	if calls != 1 {
		t.Errorf("pinged again too soon (calls = %d)", calls)
	}
	if !Running() {
		t.Error("heartbeat not written")
	}
}

// Claude Code's reported total includes the resumed session's saved cost.
func TestPingCostExcludesSavedCost(t *testing.T) {
	t.Setenv("EMBER_HOME", t.TempDir())
	projects := t.TempDir()
	path := writeSession(t, projects, "sess-cost", time.Now().Add(-time.Hour+5*time.Second))
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"type":"cost-state","sessionId":"sess-cost","totalCostUSD":0.9874022}` + "\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	store := &Store{}
	if err := store.Enable("sess-cost", 2*time.Hour); err != nil {
		t.Fatal(err)
	}
	w := &Warmer{Store: store, Monitor: monitor.New(monitor.Options{ProjectsDir: projects}),
		Ping: func(ctx context.Context, claude, cwd, id, ttl string) (PingResult, error) {
			return PingResult{CacheRead: 93664, CacheWrite: 706, Uncached: 2, CostUSD: 1.009753}, nil
		}}
	w.Tick(context.Background())
	m, _ := store.Load()
	e := m["sess-cost"]
	if d := e.CostUSD - 0.0223508; e.Pings != 1 || d > 1e-9 || d < -1e-9 {
		t.Errorf("pings = %d, cost = %v, want 1 ping at 0.0223508", e.Pings, e.CostUSD)
	}
	// An older Claude Code that doesn't restore the cost.
	if got := pingCost(0.02, 0.98); got != 0.02 {
		t.Errorf("pingCost without restore = %v, want 0.02", got)
	}
}

func TestTickStopsOnMiss(t *testing.T) {
	t.Setenv("EMBER_HOME", t.TempDir())
	projects := t.TempDir()
	writeSession(t, projects, "sess-0002", time.Now().Add(-time.Hour+5*time.Second))
	store := &Store{}
	store.Enable("sess-0002", time.Hour)
	w := &Warmer{Store: store, Monitor: monitor.New(monitor.Options{ProjectsDir: projects}),
		Ping: func(ctx context.Context, claude, cwd, id, ttl string) (PingResult, error) {
			return PingResult{ForkID: "fork-0002", CacheRead: 11000, CacheWrite: 60000}, nil
		}}
	w.Tick(context.Background())
	e := (func() Entry { m, _ := store.Load(); return m["sess-0002"] })()
	if e.Active() {
		t.Fatal("still warming after a cache miss")
	}
}

func TestTickStopsAfterRepeatedFailures(t *testing.T) {
	t.Setenv("EMBER_HOME", t.TempDir())
	projects := t.TempDir()
	writeSession(t, projects, "sess-0003", time.Now().Add(-time.Hour+5*time.Second))
	store := &Store{}
	store.Enable("sess-0003", time.Hour)
	w := &Warmer{Store: store, Monitor: monitor.New(monitor.Options{ProjectsDir: projects}), MaxFailures: 2,
		Ping: func(ctx context.Context, claude, cwd, id, ttl string) (PingResult, error) {
			return PingResult{}, errors.New("network down")
		}}
	w.Tick(context.Background())
	if m, _ := store.Load(); !m["sess-0003"].Active() {
		t.Fatal("stopped after one failure")
	}
	w.Tick(context.Background())
	if m, _ := store.Load(); m["sess-0003"].Active() {
		t.Fatal("still warming after repeated failures")
	}
}

func TestRemoveForkRefusesOriginal(t *testing.T) {
	dir := t.TempDir()
	orig := filepath.Join(dir, "abcdef12.jsonl")
	os.WriteFile(orig, []byte("{}"), 0o600)
	for _, bad := range []string{"", "abcdef12", "../x", "*", "a/b"} {
		if err := RemoveFork(orig, "abcdef12", bad); err == nil {
			t.Errorf("RemoveFork(%q) should refuse", bad)
		}
	}
	if _, err := os.Stat(orig); err != nil {
		t.Fatal("original removed")
	}
}

func TestConfigDefaults(t *testing.T) {
	t.Setenv("EMBER_HOME", t.TempDir())
	os.WriteFile(filepath.Join(events.Dir(), "config.json"), []byte(`{"max_warm":"90m"}`), 0o600)
	c, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if time.Duration(c.MaxWarm) != 90*time.Minute || time.Duration(c.Lead) != 10*time.Second || c.MinReadShare != 0.9 {
		t.Errorf("config = %+v", c)
	}
}

func TestPlan(t *testing.T) {
	cfg := DefaultConfig()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	e := Entry{Since: now, Until: now.Add(4 * time.Hour)}
	// Last request 10 minutes ago on a 1h TTL: next ping 10s before 12:50, then every 59m50s.
	p := Plan(cfg, e, session(monitor.Idle, now.Add(-10*time.Minute), "1h"), now)
	if p.Action != "wait" || !p.PingAt.Equal(now.Add(50*time.Minute-10*time.Second)) || p.Interval != time.Hour-10*time.Second {
		t.Fatalf("plan = %+v", p)
	}
	// 12:49:50, 13:49:40, 14:49:30, 15:49:20 → 4 pings before 16:00.
	if p.Remaining != 4 {
		t.Errorf("remaining = %d, want 4", p.Remaining)
	}
	p = Plan(cfg, e, session(monitor.Idle, now.Add(-1*time.Minute), "5m"), now)
	if p.Interval != 5*time.Minute-10*time.Second || !p.PingAt.Equal(now.Add(4*time.Minute-10*time.Second)) {
		t.Errorf("5m plan = %+v", p)
	}
}

// Turning warming off and on again keeps ember's last ping, so a cache that
// only ember kept warm is not mistaken for an expired one.
func TestReEnableKeepsLastPing(t *testing.T) {
	t.Setenv("EMBER_HOME", t.TempDir())
	store := &Store{}
	if err := store.Enable("s1", time.Hour); err != nil {
		t.Fatal(err)
	}
	ping := time.Now().Add(-2 * time.Minute).Truncate(time.Second)
	store.Update(func(m map[string]Entry) {
		e := m["s1"]
		e.LastPing, e.LastPingTTL, e.Pings = ping, "5m", 3
		m["s1"] = e
	})
	if err := store.Disable("s1"); err != nil {
		t.Fatal(err)
	}
	if err := store.Enable("s1", 2*time.Hour); err != nil {
		t.Fatal(err)
	}
	m, _ := store.Load()
	e := m["s1"]
	if !e.Active() || e.StopReason != "" || !e.LastPing.Equal(ping) {
		t.Fatalf("re-enabled entry = %+v", e)
	}
	// The transcript's last request is 20 minutes old (cold on its own), but
	// ember pinged 2 minutes ago, so the warmer waits instead of stopping.
	now := time.Now()
	if got := Decide(DefaultConfig(), e, session(monitor.Idle, now.Add(-20*time.Minute), "5m"), now); got.Action != "wait" {
		t.Errorf("after re-enable: got %s (%s), want wait", got.Action, got.Reason)
	}
}

func TestDisableAll(t *testing.T) {
	t.Setenv("EMBER_HOME", t.TempDir())
	store := &Store{}
	store.Enable("a", time.Hour)
	store.Enable("b", time.Hour)
	store.Enable("c", time.Hour)
	store.Disable("c")
	n, err := store.DisableAll("ember was closed")
	if err != nil || n != 2 {
		t.Fatalf("DisableAll = %d, %v; want 2", n, err)
	}
	m, _ := store.Load()
	for id, e := range m {
		if e.Active() {
			t.Errorf("%s still active", id)
		}
	}
	if m["a"].StopReason != "ember was closed" || m["c"].StopReason != "turned off" {
		t.Errorf("reasons: %q, %q", m["a"].StopReason, m["c"].StopReason)
	}
}
