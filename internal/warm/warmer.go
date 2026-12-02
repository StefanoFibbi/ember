package warm

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/StefanoFibbi/ember/internal/events"
	"github.com/StefanoFibbi/ember/internal/monitor"
	"github.com/StefanoFibbi/ember/internal/transcript"
)

// Warmer pings the sessions on the warm list shortly before their caches expire.
type Warmer struct {
	Store   *Store
	Monitor *monitor.Monitor
	Ping    Pinger
	Now     func() time.Time
	Log     *log.Logger
	// MaxFailures is how many failed pings in a row stop warming a session.
	MaxFailures int

	failures map[string]int
}

// Heartbeat is written every tick so the UI can tell the warmer is running.
type Heartbeat struct {
	PID     int       `json:"pid"`
	At      time.Time `json:"at"`
	Warming int       `json:"warming"`
}

func heartbeatPath() string { return filepath.Join(events.Dir(), "warmer.json") }
func pingLogPath() string   { return filepath.Join(events.Dir(), "pings.jsonl") }

// ReadHeartbeat returns the warmer's last heartbeat, if any.
func ReadHeartbeat() (Heartbeat, bool) {
	var hb Heartbeat
	raw, err := os.ReadFile(heartbeatPath())
	if err != nil || json.Unmarshal(raw, &hb) != nil {
		return hb, false
	}
	return hb, true
}

// Running reports whether a warmer wrote a heartbeat in the last 90 seconds.
func Running() bool {
	hb, ok := ReadHeartbeat()
	return ok && time.Since(hb.At) < 90*time.Second
}

// Run ticks until ctx is cancelled.
func (w *Warmer) Run(ctx context.Context, every time.Duration) error {
	if hb, ok := ReadHeartbeat(); ok && hb.PID != os.Getpid() && time.Since(hb.At) < 90*time.Second && processAlive(hb.PID) {
		return fmt.Errorf("another ember warmer is already running (pid %d)", hb.PID)
	}
	for {
		next := w.Tick(ctx)
		// Wake up exactly when the next ping is due, and at least every
		// `every` to pick up changes to the warm list.
		wait := every
		if !next.IsZero() {
			if d := time.Until(next); d < wait {
				wait = d
			}
		}
		if wait < 200*time.Millisecond {
			wait = 200 * time.Millisecond
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			_ = os.Remove(heartbeatPath())
			return nil
		case <-t.C:
		}
	}
}

func (w *Warmer) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

func (w *Warmer) logf(format string, args ...any) {
	if w.Log != nil {
		w.Log.Printf(format, args...)
	}
}

// Decision is what the warmer will do for one session at this moment.
type Decision struct {
	Action    string // "wait", "ping", "stop", "skip"
	Reason    string
	ExpiresAt time.Time
	PingAt    time.Time
}

// Decide works out the next step for a warm entry. It is pure, for testing.
func Decide(cfg Config, e Entry, s *monitor.Session, now time.Time) Decision {
	if s == nil {
		return Decision{Action: "stop", Reason: "session not found"}
	}
	if now.After(e.Until) {
		return Decision{Action: "stop", Reason: "max warm time reached"}
	}
	if ev := s.Event; ev != nil && ev.HookEventName == "SessionEnd" && ev.At.After(e.Since) {
		if ev.Reason == "clear" {
			return Decision{Action: "stop", Reason: "conversation was cleared"}
		}
		if cfg.StopOnExit {
			return Decision{Action: "stop", Reason: "session exited"}
		}
	}
	c := s.Conv
	exp, _ := expiry(c, e)
	if exp.IsZero() {
		return Decision{Action: "stop", Reason: "no prompt cache recorded for this session"}
	}
	pingAt := exp.Add(-time.Duration(cfg.Lead))
	d := Decision{ExpiresAt: exp, PingAt: pingAt}
	if s.State == monitor.Working {
		// Real requests keep the cache warm while Claude works.
		d.Action, d.Reason = "skip", "session is working"
		return d
	}
	if !now.Before(exp) {
		// Pinging now would pay for a full rebuild instead of a cheap read.
		d.Action, d.Reason = "stop", "cache expired before ember pinged it (was the warmer running?)"
		return d
	}
	if now.Before(pingAt) {
		d.Action = "wait"
		return d
	}
	d.Action = "ping"
	return d
}

// Expiry returns when the cache expires, counting ember's own pings, and its TTL.
func Expiry(c *transcript.Conversation, e Entry) (time.Time, string) { return expiry(c, e) }

// expiry returns when the cache expires, counting ember's own pings, and its TTL.
func expiry(c *transcript.Conversation, e Entry) (time.Time, string) {
	exp := c.CacheExpiresAt()
	ttl := c.CacheTTL
	if ttl == "" {
		ttl = "5m"
	}
	if !e.LastPing.IsZero() {
		// A ping's read refreshes the session's cache entries with their
		// own TTL, so the session's TTL applies, whatever the fork wrote.
		if pe := e.LastPing.Add(transcript.TTLDuration(ttl)); pe.After(exp) && !exp.IsZero() {
			exp = pe
		}
	}
	return exp, ttl
}

// Tick checks every warm entry once, pings the ones that are due, and
// returns when the next ping is due (zero if none is scheduled).
func (w *Warmer) Tick(ctx context.Context) (next time.Time) {
	if w.failures == nil {
		w.failures = map[string]int{}
	}
	maxFail := w.MaxFailures
	if maxFail == 0 {
		maxFail = 3
	}
	cfg, err := LoadConfig()
	if err != nil {
		w.logf("config: %v (using defaults)", err)
	}
	entries, err := w.Store.Load()
	if err != nil {
		w.logf("warm list: %v", err)
		return next
	}
	active := 0
	for _, e := range entries {
		if e.Active() {
			active++
		}
	}
	w.heartbeat(active)
	if active == 0 {
		return next
	}
	sessions, err := w.Monitor.Scan()
	if err != nil {
		w.logf("scan: %v", err)
		return next
	}
	byID := map[string]*monitor.Session{}
	for _, s := range sessions {
		byID[s.ID] = s
	}

	for id, e := range entries {
		if !e.Active() {
			continue
		}
		now := w.now()
		s := byID[id]
		d := Decide(cfg, e, s, now)
		switch d.Action {
		case "stop":
			w.stop(id, d.Reason)
		case "ping":
			if ctx.Err() != nil {
				return next
			}
			w.ping(ctx, cfg, id, s, maxFail)
		case "wait":
			if next.IsZero() || d.PingAt.Before(next) {
				next = d.PingAt
			}
		}
	}
	return next
}

func (w *Warmer) ping(ctx context.Context, cfg Config, id string, s *monitor.Session, maxFail int) {
	start := w.now()
	pctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	ttl := s.Conv.CacheTTL
	res, err := w.Ping(pctx, cfg.Claude, s.Project, id, ttl)
	cancel()
	if res.ForkID != "" {
		if rerr := RemoveFork(s.Conv.Path, id, res.ForkID); rerr != nil {
			w.logf("%s: removing fork %s: %v", id, res.ForkID, rerr)
		}
	}
	res.At = start.UTC()
	res.CostUSD = pingCost(res.CostUSD, s.Conv.SavedCostUSD)
	appendPingLog(res)
	if err != nil {
		w.failures[id]++
		w.logf("%s: ping failed (%d/%d): %v", id, w.failures[id], maxFail, err)
		if w.failures[id] >= maxFail {
			w.stop(id, "ping failed: "+clip(err.Error(), 200))
			delete(w.failures, id)
		}
		return
	}
	delete(w.failures, id)
	share := res.ReadShare()
	w.logf("%s: ping read %d tokens (%.0f%%), wrote %d, cost $%.4f", id, res.CacheRead, share*100, res.CacheWrite, res.CostUSD)
	_ = w.Store.Update(func(m map[string]Entry) {
		e := m[id]
		e.Pings++
		e.CostUSD += res.CostUSD
		if share >= cfg.MinReadShare {
			e.LastPing = start
			e.LastPingTTL = ttl
		} else {
			e.Stopped = w.now()
			e.StopReason = fmt.Sprintf("ping missed the cache (read %.0f%%), stopped to avoid paying for rebuilds", share*100)
		}
		m[id] = e
	})
}

func (w *Warmer) stop(id, reason string) {
	w.logf("%s: stopped warming: %s", id, reason)
	_ = w.Store.Update(func(m map[string]Entry) {
		if e, ok := m[id]; ok && e.Active() {
			e.Stopped, e.StopReason = w.now(), reason
			m[id] = e
		}
	})
}

func (w *Warmer) heartbeat(active int) {
	_ = writeJSON(heartbeatPath(), Heartbeat{PID: os.Getpid(), At: time.Now(), Warming: active})
}

func appendPingLog(r PingResult) {
	line, err := json.Marshal(r)
	if err != nil {
		return
	}
	_ = os.MkdirAll(events.Dir(), 0o700)
	f, err := os.OpenFile(pingLogPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(line, '\n'))
}

// Schedule describes when a warmed session will be pinged.
type Schedule struct {
	Decision
	TTL       string
	Interval  time.Duration // time between pings once idle
	Remaining int           // pings left before the time limit, including the next one
}

// Plan returns the ping schedule for a warm entry, for display.
func Plan(cfg Config, e Entry, s *monitor.Session, now time.Time) Schedule {
	sc := Schedule{Decision: Decide(cfg, e, s, now)}
	if s == nil {
		return sc
	}
	_, ttl := expiry(s.Conv, e)
	sc.TTL = ttl
	sc.Interval = transcript.TTLDuration(ttl) - time.Duration(cfg.Lead)
	if sc.PingAt.IsZero() || sc.Interval <= 0 {
		return sc
	}
	next := sc.PingAt
	if next.Before(now) {
		next = now
	}
	if !next.After(e.Until) {
		sc.Remaining = 1 + int(e.Until.Sub(next)/sc.Interval)
	}
	return sc
}

// Durations offered when you turn warming on.
var Durations = []time.Duration{time.Hour, 2 * time.Hour, 4 * time.Hour, 8 * time.Hour, 24 * time.Hour}
