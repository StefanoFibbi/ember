package warm

import (
	"bufio"
	"encoding/json"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/StefanoFibbi/ember/internal/transcript"
)

// ReadPingLog returns every ping ember recorded in ~/.ember/pings.jsonl,
// oldest first. A missing log is an empty one.
func ReadPingLog() ([]PingResult, error) {
	f, err := os.Open(pingLogPath())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []PingResult
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		var r PingResult
		if json.Unmarshal(sc.Bytes(), &r) == nil && r.SessionID != "" {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out, sc.Err()
}

// Price is a model's API price in USD per million tokens.
type Price struct {
	Input     float64
	CacheRead float64
}

// prices by model id prefix, longest prefix first. Cache writes cost 1.25x
// the input price for a 5m TTL and 2x for 1h.
var prices = []struct {
	prefix string
	p      Price
}{
	{"claude-fable-5-2", Price{8, 0.20}},
	{"claude-mythos-5-2", Price{8, 0.20}},
	{"claude-fable-5-1", Price{10, 0.25}},
	{"claude-mythos-5-1", Price{10, 0.25}},
	{"claude-fable-5", Price{10, 1}},
	{"claude-mythos-5", Price{10, 1}},
	{"claude-opus-5-5", Price{4, 0.20}},
	{"claude-opus-5", Price{5, 0.50}},
	{"claude-opus-4", Price{5, 0.50}},
	{"claude-sonnet-5-5", Price{2, 0.10}},
	{"claude-sonnet-5", Price{2, 0.20}},
	{"claude-sonnet-4", Price{3, 0.30}},
	{"claude-haiku-5-5", Price{0.10, 0.01}},
	{"claude-haiku-4", Price{1, 0.10}},
}

// PriceOf returns the price for a model id, and false when the model is
// unknown (Claude Opus 5.5 prices are used then).
func PriceOf(model string) (Price, bool) {
	m := strings.ToLower(model)
	for _, e := range prices {
		if strings.HasPrefix(m, e.prefix) {
			return e.p, true
		}
	}
	return Price{4, 0.20}, false
}

// RebuildCost is what reading `tokens` from the cache would have cost
// extra had the cache been cold: writing them again instead of reading.
func RebuildCost(model, ttl string, tokens int) float64 {
	p, _ := PriceOf(model)
	mult := 1.25
	if ttl == "1h" {
		mult = 2
	}
	return float64(tokens) / 1e6 * (p.Input*mult - p.CacheRead)
}

// SessionCost is the cost report line for one session ember kept warm.
type SessionCost struct {
	SessionID string    `json:"session_id"`
	Title     string    `json:"title,omitempty"`
	Project   string    `json:"project,omitempty"`
	Model     string    `json:"model,omitempty"`
	Pings     int       `json:"pings"`
	Misses    int       `json:"misses"` // pings that failed or read too little
	PingCost  float64   `json:"ping_cost_usd"`
	Resumes   int       `json:"warm_resumes"` // times you came back to a cache only ember kept alive
	Avoided   float64   `json:"rebuild_avoided_usd"`
	Net       float64   `json:"net_saved_usd"`
	LastPing  time.Time `json:"last_ping"`
	Estimated bool      `json:"estimated,omitempty"` // model price unknown
}

// CostReport works out, per session, what ember's pings cost and what they
// saved. A ping saves money only when you come back: a request counts as a
// warm resume when it started more than one TTL after the previous real
// request (so the cache would have gone cold on its own), within one TTL of
// a ping that hit the cache, and read from the cache. What it saved is the
// price difference between writing those tokens again and reading them.
// convs maps session ids to their transcripts; sessions missing from it
// count their ping cost only.
func CostReport(pings []PingResult, convs map[string]*transcript.Conversation, minReadShare float64) []SessionCost {
	bySession := map[string][]PingResult{}
	var order []string
	for _, p := range pings {
		if _, ok := bySession[p.SessionID]; !ok {
			order = append(order, p.SessionID)
		}
		bySession[p.SessionID] = append(bySession[p.SessionID], p)
	}
	var out []SessionCost
	for _, id := range order {
		ps := bySession[id]
		sc := SessionCost{SessionID: id}
		var hits []time.Time
		for _, p := range ps {
			sc.Pings++
			sc.PingCost += p.CostUSD
			if p.Error != "" || p.ReadShare() < minReadShare {
				sc.Misses++
				continue
			}
			hits = append(hits, p.At)
			if p.At.After(sc.LastPing) {
				sc.LastPing = p.At
			}
		}
		if c := convs[id]; c != nil {
			sc.Title, sc.Project, sc.Model = c.Title, c.Cwd, c.Model
			if _, ok := PriceOf(c.Model); !ok {
				sc.Estimated = true
			}
			reqs := c.RequestLog
			for i := 1; i < len(reqs); i++ {
				prev, cur := reqs[i-1], reqs[i]
				ttl := prev.TTL
				if ttl == "" {
					ttl = c.CacheTTL
				}
				life := transcript.TTLDuration(ttl)
				if cur.Start.Sub(prev.Start) <= life || cur.Usage.CacheRead == 0 {
					continue // still warm on its own, or not read at all
				}
				// The last good ping before this request.
				var last time.Time
				for _, h := range hits {
					if h.After(prev.Start) && h.Before(cur.Start) {
						last = h
					}
				}
				if last.IsZero() || cur.Start.Sub(last) > life {
					continue
				}
				sc.Resumes++
				model := cur.Model
				if model == "" {
					model = c.Model
				}
				sc.Avoided += RebuildCost(model, ttl, cur.Usage.CacheRead)
			}
		}
		sc.Net = sc.Avoided - sc.PingCost
		out = append(out, sc)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].LastPing.After(out[j].LastPing) })
	return out
}
