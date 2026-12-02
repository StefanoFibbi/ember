// Command savingscharts draws the cost and token projection charts in the
// README (docs/savings-*.svg) and prints the numbers behind them as Markdown.
//
//	go run ./tools/savingscharts
//
// The model is deliberately simple; every assumption is a constant below and
// is repeated in the README's "What ember saves" section.
package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/StefanoFibbi/ember/internal/warm"
)

// Assumptions.
const (
	model       = "claude-opus-5-5"
	contextTok  = 100_000   // cached conversation size
	pingWrite   = 300       // new tokens a ping writes (its prompt and reply land in the fork)
	pingOutput  = 20        // output tokens per ping
	lead        = 10.0 / 60 // ember pings 10 seconds before expiry, in minutes
	workDays    = 20        // working days per month
	dailyWrites = 300_000   // new tokens a day of normal work writes to the cache
)

// A working day: breaks ember keeps warm, plus one overnight break it doesn't
// (warming has a time limit; ember is closed overnight).
var breaks = []float64{20, 20, 45, 90} // minutes

type ttl struct {
	name    string
	minutes float64
	write   float64 // cache write multiplier on the input price
}

var (
	ttl1h = ttl{"1h", 60, 2}
	ttl5m = ttl{"5m", 5, 1.25}
)

var price, _ = warm.PriceOf(model)

func usd(tokens float64, perMTok float64) float64 { return tokens * perMTok / 1e6 }

// pingCost is one warming ping: a read of the whole context, a few new tokens
// written and a short reply.
func pingCost(t ttl) float64 {
	return usd(contextTok, price.CacheRead) + usd(pingWrite, price.Input*t.write) + usd(pingOutput, price.Input*5)
}

// rebuildExtra is what a cold resume costs on top of a warm one: the context is
// written again instead of read.
func rebuildExtra(t ttl) float64 {
	return usd(contextTok, price.Input*t.write-price.CacheRead)
}

// pings is how many pings ember sends during a break of g minutes: the first
// lead before expiry, then one every TTL minus lead.
func pings(t ttl, g float64) int {
	step := t.minutes - lead
	n := 0
	for at := step; at < g; at += step {
		n++
	}
	return n
}

func withoutEmber(t ttl, g float64) float64 {
	if g >= t.minutes {
		return rebuildExtra(t)
	}
	return 0
}

func withEmber(t ttl, g float64) float64 { return float64(pings(t, g)) * pingCost(t) }

type month struct {
	label                       string
	costWithout, costWith       float64
	rebuiltWithout, rebuiltWith float64 // tokens written again
	pingReads                   float64 // tokens read by pings
	pingsPerDay                 int
}

func monthly(label string, t ttl, premium bool) month {
	m := month{label: label}
	for _, g := range breaks {
		m.costWithout += withoutEmber(t, g)
		m.costWith += withEmber(t, g)
		if g >= t.minutes {
			m.rebuiltWithout += contextTok
		}
		m.pingsPerDay += pings(t, g)
	}
	m.pingReads = float64(m.pingsPerDay) * contextTok
	// Overnight: a rebuild either way.
	m.costWithout += rebuildExtra(t)
	m.costWith += rebuildExtra(t)
	m.rebuiltWithout += contextTok
	m.rebuiltWith += contextTok
	if premium {
		// Choosing a 1h TTL on an API key makes every normal write 2x instead of 1.25x.
		p := usd(dailyWrites, price.Input*(ttl1h.write-ttl5m.write))
		m.costWithout += p
		m.costWith += p
	}
	m.costWithout *= workDays
	m.costWith *= workDays
	m.rebuiltWithout *= workDays
	m.rebuiltWith *= workDays
	m.pingReads *= workDays
	return m
}

// ---- SVG ----

const style = `<style>
.bg{fill:#ffffff}.t1{fill:#1f2328}.t2{fill:#59636e}.grid{stroke:#d1d9e0}.axis{stroke:#818b98}
.s1{stroke:#257de0}.f1{fill:#257de0}.s2{stroke:#f47230}.f2{fill:#f47230}.ring{stroke:#ffffff}
text{font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Helvetica,Arial,sans-serif}
@media (prefers-color-scheme:dark){
.bg{fill:#0d1117}.t1{fill:#f0f6fc}.t2{fill:#9198a1}.grid{stroke:#3d444d}.axis{stroke:#656c76}
.s1{stroke:#338ced}.f1{fill:#338ced}.s2{stroke:#e76624}.f2{fill:#e76624}.ring{stroke:#0d1117}
}
</style>`

const (
	W, H                   = 760.0, 400.0
	padL, padR, padT, padB = 64.0, 24.0, 100.0, 52.0
	plotW, plotH           = W - padL - padR, H - padT - padB
)

type svg struct{ b strings.Builder }

func (s *svg) f(format string, a ...any) { fmt.Fprintf(&s.b, format, a...); s.b.WriteByte('\n') }

func open(title, subtitle string) *svg {
	s := &svg{}
	s.f(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %.0f %.0f" width="%.0f" height="%.0f" role="img" aria-label="%s">`, W, H, W, H, esc(title))
	s.f(`<title>%s</title>`, esc(title))
	s.f(style)
	s.f(`<rect class="bg" width="%.0f" height="%.0f" rx="8"/>`, W, H)
	s.f(`<text class="t1" x="%.0f" y="30" font-size="17" font-weight="600">%s</text>`, padL-40, esc(title))
	s.f(`<text class="t2" x="%.0f" y="52" font-size="13">%s</text>`, padL-40, esc(subtitle))
	return s
}

func (s *svg) legend() {
	x := padL - 40
	for _, it := range []struct {
		cls   int
		label string
	}{{2, "Without ember"}, {1, "With ember"}} {
		s.f(`<rect class="f%d" x="%.0f" y="64" width="12" height="12" rx="2"/>`, it.cls, x)
		s.f(`<text class="t2" x="%.0f" y="74" font-size="13">%s</text>`, x+18, it.label)
		x += 18 + float64(len(it.label))*7.2 + 24
	}
}

func (s *svg) save(name string) {
	s.f(`</svg>`)
	path := filepath.Join("docs", name)
	if err := os.WriteFile(path, []byte(s.b.String()), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func esc(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

func niceMax(v float64) (max, step float64) {
	raw := v / 4
	mag := math.Pow(10, math.Floor(math.Log10(raw)))
	for _, m := range []float64{1, 2, 2.5, 5, 10} {
		if m*mag >= raw {
			step = m * mag
			break
		}
	}
	return step * math.Ceil(v/step), step
}

func money(v float64) string {
	if v == 0 {
		return "$0"
	}
	if v < 1 {
		return fmt.Sprintf("$%.2f", v)
	}
	if v < 10 && v != math.Trunc(v) {
		return fmt.Sprintf("$%.2f", v)
	}
	return fmt.Sprintf("$%.0f", v)
}

func hm(min float64) string {
	h, m := int(min)/60, int(min)%60
	switch {
	case h == 0:
		return fmt.Sprintf("%dm", m)
	case m == 0:
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dh%02dm", h, m)
}

// breakChart draws the extra cost of coming back after a break of 0..4h.
func breakChart(file, title, subtitle string, t ttl) (breakEven float64) {
	const xMax = 240.0
	yTop := math.Max(rebuildExtra(t), withEmber(t, xMax))
	yMax, yStep := niceMax(yTop * 1.08)
	X := func(m float64) float64 { return padL + m/xMax*plotW }
	Y := func(v float64) float64 { return padT + plotH - v/yMax*plotH }

	s := open(title, subtitle)
	s.legend()
	for v := 0.0; v <= yMax+1e-9; v += yStep {
		s.f(`<line class="grid" x1="%.1f" x2="%.1f" y1="%.1f" y2="%.1f" stroke-width="1"/>`, padL, padL+plotW, Y(v), Y(v))
		s.f(`<text class="t2" x="%.1f" y="%.1f" font-size="12" text-anchor="end">%s</text>`, padL-8, Y(v)+4, money(v))
	}
	for m := 0.0; m <= xMax; m += 30 {
		s.f(`<text class="t2" x="%.1f" y="%.1f" font-size="12" text-anchor="middle">%s</text>`, X(m), padT+plotH+20, hm(m))
	}
	s.f(`<text class="t2" x="%.1f" y="%.1f" font-size="12" text-anchor="middle">Length of the break</text>`, padL+plotW/2, H-10)

	// Without ember: free until the cache expires, then one rebuild.
	s.f(`<path class="s2" fill="none" stroke-width="2.5" stroke-linejoin="round" d="M%.1f %.1f H%.1f V%.1f H%.1f"/>`,
		X(0), Y(0), X(t.minutes), Y(rebuildExtra(t)), X(xMax))
	// With ember: one ping every TTL minus lead.
	var d strings.Builder
	fmt.Fprintf(&d, "M%.1f %.1f", X(0), Y(0))
	step := t.minutes - lead
	cost := 0.0
	for at := step; at < xMax; at += step {
		cost += pingCost(t)
		fmt.Fprintf(&d, " H%.1f V%.1f", X(at), Y(cost))
		if breakEven == 0 && cost > rebuildExtra(t) {
			breakEven = at
		}
	}
	fmt.Fprintf(&d, " H%.1f", X(xMax))
	s.f(`<path class="s1" fill="none" stroke-width="2.5" stroke-linejoin="round" d="%s"/>`, d.String())

	// Direct labels.
	s.f(`<text class="t1" x="%.1f" y="%.1f" font-size="12" text-anchor="end">Rebuild: %s</text>`, X(xMax)-4, Y(rebuildExtra(t))-8, money(rebuildExtra(t)))
	s.f(`<text class="t1" x="%.1f" y="%.1f" font-size="12" text-anchor="end">%d pings: %s</text>`, X(xMax)-4, Y(withEmber(t, xMax))-8, pings(t, xMax), money(withEmber(t, xMax)))
	if breakEven > 0 {
		s.f(`<line class="axis" x1="%.1f" x2="%.1f" y1="%.1f" y2="%.1f" stroke-width="1" stroke-dasharray="3 3"/>`, X(breakEven), X(breakEven), padT, padT+plotH)
		s.f(`<text class="t2" x="%.1f" y="%.1f" font-size="12">Warming costs more than a rebuild after %s</text>`, X(breakEven)+6, padT+14, hm(breakEven))
	}
	s.f(`<line class="axis" x1="%.1f" x2="%.1f" y1="%.1f" y2="%.1f" stroke-width="1"/>`, padL, padL+plotW, Y(0), Y(0))
	s.save(file)
	return breakEven
}

// barChart draws grouped bars: without and with ember for each setup.
func barChart(file, title, subtitle string, ms []month, val func(month) (without, with float64), label func(float64) string) {
	top := 0.0
	for _, m := range ms {
		a, b := val(m)
		top = math.Max(top, math.Max(a, b))
	}
	yMax, yStep := niceMax(top * 1.1)
	Y := func(v float64) float64 { return padT + plotH - v/yMax*plotH }

	s := open(title, subtitle)
	s.legend()
	for v := 0.0; v <= yMax+1e-9; v += yStep {
		s.f(`<line class="grid" x1="%.1f" x2="%.1f" y1="%.1f" y2="%.1f" stroke-width="1"/>`, padL, padL+plotW, Y(v), Y(v))
		s.f(`<text class="t2" x="%.1f" y="%.1f" font-size="12" text-anchor="end">%s</text>`, padL-8, Y(v)+4, label(v))
	}
	group := plotW / float64(len(ms))
	const bw, gap = 56.0, 2.0
	for i, m := range ms {
		without, with := val(m)
		cx := padL + group*(float64(i)+0.5)
		bars := []struct {
			v   float64
			cls int
			x   float64
		}{{without, 2, cx - bw - gap/2}, {with, 1, cx + gap/2}}
		for _, b := range bars {
			y := Y(b.v)
			h := Y(0) - y
			if h > 0 {
				r := math.Min(4, h)
				// Rounded top, square base.
				s.f(`<path class="f%d" d="M%.1f %.1f V%.1f Q%.1f %.1f %.1f %.1f H%.1f Q%.1f %.1f %.1f %.1f V%.1f Z"/>`,
					b.cls, b.x, Y(0), y+r, b.x, y, b.x+r, y, b.x+bw-r, b.x+bw, y, b.x+bw, y+r, Y(0))
			}
			s.f(`<text class="t1" x="%.1f" y="%.1f" font-size="12" text-anchor="middle">%s</text>`, b.x+bw/2, y-6, label(b.v))
		}
		s.f(`<text class="t1" x="%.1f" y="%.1f" font-size="13" text-anchor="middle">%s</text>`, cx, padT+plotH+22, esc(m.label))
	}
	s.f(`<line class="axis" x1="%.1f" x2="%.1f" y1="%.1f" y2="%.1f" stroke-width="1"/>`, padL, padL+plotW, Y(0), Y(0))
	s.save(file)
}

func millions(v float64) string {
	if v == 0 {
		return "0"
	}
	if v == math.Trunc(v) {
		return fmt.Sprintf("%.0fM", v)
	}
	return fmt.Sprintf("%.1fM", v)
}

func main() {
	ctxK := contextTok / 1000
	breakChart("savings-subscription.svg",
		"Cost of coming back after a break: 1-hour cache",
		fmt.Sprintf("Claude subscription, or an API key with a 1h TTL. %dk-token session on Opus 5.5, API list prices.", ctxK), ttl1h)
	be := breakChart("savings-api-key.svg",
		"Cost of coming back after a break: 5-minute cache",
		fmt.Sprintf("API key with the default 5m TTL. %dk-token session on Opus 5.5, API list prices.", ctxK), ttl5m)

	ms := []month{
		monthly("Subscription (1h)", ttl1h, false),
		monthly("API key (5m)", ttl5m, false),
		monthly("API key (1h TTL)", ttl1h, true),
	}
	barChart("savings-monthly-cost.svg",
		"Monthly cost of breaks, one session",
		fmt.Sprintf("%d working days with breaks of 20m, 20m, 45m and 1h30m, plus one unwarmed night. %dk tokens, Opus 5.5.", workDays, ctxK),
		ms, func(m month) (float64, float64) { return m.costWithout, m.costWith }, money)
	barChart("savings-monthly-tokens.svg",
		"Tokens rebuilt from scratch per month, one session",
		fmt.Sprintf("Same month: every expired cache writes all %dk tokens again. Pings read the cache instead.", ctxK),
		ms, func(m month) (float64, float64) { return m.rebuiltWithout / 1e6, m.rebuiltWith / 1e6 }, millions)

	fmt.Printf("ping: 1h %.4f  5m %.4f\n", pingCost(ttl1h), pingCost(ttl5m))
	fmt.Printf("rebuild extra: 1h %.4f  5m %.4f\n", rebuildExtra(ttl1h), rebuildExtra(ttl5m))
	fmt.Printf("5m break-even: %s\n\n", hm(be))
	fmt.Println("| Setup | Without ember | With ember | Saved | Tokens rebuilt without / with | Pings a day | Tokens read by pings |")
	fmt.Println("| --- | --- | --- | --- | --- | --- | --- |")
	for _, m := range ms {
		fmt.Printf("| %s | %s | %s | %s (%.0f%%) | %s / %s | %d | %s |\n", m.label, money(m.costWithout), money(m.costWith),
			money(m.costWithout-m.costWith), 100*(m.costWithout-m.costWith)/m.costWithout,
			millions(m.rebuiltWithout/1e6), millions(m.rebuiltWith/1e6), m.pingsPerDay, millions(m.pingReads/1e6))
	}
}
