package warm

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/StefanoFibbi/ember/internal/transcript"
)

func TestCostReport(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	req := func(at time.Duration, read int) transcript.Request {
		return transcript.Request{Start: t0.Add(at), Model: "claude-opus-5-5", TTL: "5m", Usage: transcript.Usage{CacheRead: read}}
	}
	conv := &transcript.Conversation{Title: "demo", Model: "claude-opus-5-5", CacheTTL: "5m", RequestLog: []transcript.Request{
		req(0, 50_000),
		req(time.Minute, 60_000),     // warm on its own: no saving
		req(20*time.Minute, 100_000), // pinged at 5m50s, 10m40s, 15m30s: warm resume
		req(60*time.Minute, 0),       // cold after warming stopped: no saving
		req(61*time.Minute, 120_000), // warm on its own again
	}}
	ping := func(at time.Duration, read int, cost float64) PingResult {
		return PingResult{SessionID: "s1", At: t0.Add(at), CacheRead: read, Uncached: 3, CostUSD: cost}
	}
	pings := []PingResult{
		ping(5*time.Minute+50*time.Second, 60_000, 0.02),
		ping(10*time.Minute+40*time.Second, 60_000, 0.02),
		ping(15*time.Minute+30*time.Second, 60_000, 0.02),
		{SessionID: "s1", At: t0.Add(25 * time.Minute), CacheRead: 1_000, CacheWrite: 60_000, CostUSD: 0.40}, // a miss
		{SessionID: "gone", At: t0, CostUSD: 0.01, CacheRead: 1000},
	}
	rows := CostReport(pings, map[string]*transcript.Conversation{"s1": conv}, 0.9)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	var r SessionCost
	for _, x := range rows {
		if x.SessionID == "s1" {
			r = x
		}
	}
	if r.Pings != 4 || r.Misses != 1 || r.Resumes != 1 {
		t.Fatalf("got %+v", r)
	}
	// 100k tokens on Opus 5.5 with a 5m TTL: 0.1 * (4*1.25 - 0.20) = $0.48.
	if math.Abs(r.Avoided-0.48) > 1e-9 || math.Abs(r.PingCost-0.46) > 1e-9 || math.Abs(r.Net-0.02) > 1e-9 {
		t.Errorf("avoided %.4f ping %.4f net %.4f", r.Avoided, r.PingCost, r.Net)
	}
}

func TestCostReportNoResumeBeyondPingTTL(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	conv := &transcript.Conversation{CacheTTL: "1h", RequestLog: []transcript.Request{
		{Start: t0, TTL: "1h", Usage: transcript.Usage{CacheRead: 1000}},
		// Pinged at 59m50s, but came back 2h10m later: the cache had expired.
		{Start: t0.Add(3 * time.Hour), TTL: "1h", Usage: transcript.Usage{CacheRead: 1000}},
	}}
	pings := []PingResult{{SessionID: "s1", At: t0.Add(59*time.Minute + 50*time.Second), CacheRead: 9000}}
	if r := CostReport(pings, map[string]*transcript.Conversation{"s1": conv}, 0.9)[0]; r.Resumes != 0 {
		t.Errorf("resumes = %d, want 0", r.Resumes)
	}
}

func TestPriceOf(t *testing.T) {
	if p, ok := PriceOf("claude-opus-5-5[1m]"); !ok || p.Input != 4 {
		t.Errorf("opus 5.5: %+v %v", p, ok)
	}
	if p, ok := PriceOf("claude-opus-5"); !ok || p.Input != 5 {
		t.Errorf("opus 5: %+v %v", p, ok)
	}
	if _, ok := PriceOf("some-other-model"); ok {
		t.Error("unknown model reported as known")
	}
}

// Ste's log from 2026-12-01: the first pings were logged with the session's
// restored cost (about $1) included.
func TestCostReportCorrectsRestoredCost(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 11, 0, 0, 0, time.UTC)
	pings := []PingResult{
		{SessionID: "s1", At: t0, CacheRead: 83191, CacheWrite: 3264, Uncached: 2, CostUSD: 1.0302404, TTL: "1h"},
		{SessionID: "s1", At: t0.Add(30 * time.Minute), CacheRead: 90556, CacheWrite: 706, Uncached: 2, CostUSD: 1.0091314, TTL: "5m"},
		{SessionID: "s1", At: t0.Add(80 * time.Minute), CacheRead: 186904, Uncached: 2, CostUSD: 0.03746880000000008, ReportedCostUSD: 1.4},
	}
	conv := &transcript.Conversation{Model: "claude-opus-5-5", CacheTTL: "5m"}
	r := CostReport(pings, map[string]*transcript.Conversation{"s1": conv}, 0.9)[0]
	if r.Corrected != 2 {
		t.Fatalf("corrected = %d, want 2", r.Corrected)
	}
	// 0.0166+0.0261 + 0.0181+0.0035 + 0.0375 ≈ $0.10, not $2.08.
	if r.PingCost > 0.12 || r.PingCost < 0.09 {
		t.Errorf("ping cost = %.4f", r.PingCost)
	}
	// The last ping matches its logged cost to the cent.
	if got := TokenCost("claude-opus-5-5", pings[2]); math.Abs(got-0.0374) > 0.0005 {
		t.Errorf("token cost = %.4f", got)
	}
	// 5m cache at 187k: about $0.46 an hour of pings vs a $0.90 rebuild.
	if r.TTL != "5m" || math.Abs(r.HourlyPingCost-0.465) > 0.02 || math.Abs(r.RebuildUSD-0.897) > 0.02 {
		t.Errorf("break-even inputs: %+v", r)
	}
	if h := r.BreakEven.Hours(); h < 1.8 || h > 2.1 {
		t.Errorf("break even = %s", r.BreakEven)
	}
	if h := r.BreakEven1h.Hours(); h < 35 {
		t.Errorf("1h break even = %s", r.BreakEven1h)
	}
}

func TestDurationDays(t *testing.T) {
	var c struct {
		D Duration `json:"d"`
	}
	if err := json.Unmarshal([]byte(`{"d":"3d"}`), &c); err != nil || time.Duration(c.D) != 72*time.Hour {
		t.Fatalf("3d = %v, %v", time.Duration(c.D), err)
	}
	raw, _ := json.Marshal(Duration(48 * time.Hour))
	if string(raw) != `"2d"` {
		t.Errorf("48h marshals as %s", raw)
	}
	raw, _ = json.Marshal(Duration(90 * time.Minute))
	if string(raw) != `"1h30m0s"` {
		t.Errorf("90m marshals as %s", raw)
	}
	if err := json.Unmarshal([]byte(`{"d":"xd"}`), &c); err == nil {
		t.Error("xd parsed")
	}
}
