package tui

import (
	"fmt"
	"math"
	"strings"
	"sync"

	"github.com/charmbracelet/lipgloss"
)

// The logo is pixel art drawn with half blocks: each terminal cell holds
// two square pixels, the top one in the foreground colour of "▀" and the
// bottom one in its background colour. A flame burns on the left, built
// from nested tongues of fire that sway and flicker, and the word "ember"
// in block letters glows like hot metal with a heat shimmer passing over it.

const (
	logoPxH = headerRows * 2 // pixel rows
	flameW  = 9
	logoGap = 2 // pixels between flame and word
)

type rgb struct{ r, g, b float64 }

func hex(s string) rgb {
	var r, g, b int
	fmt.Sscanf(strings.TrimPrefix(s, "#"), "%02x%02x%02x", &r, &g, &b)
	return rgb{float64(r), float64(g), float64(b)}
}

func (c rgb) String() string {
	cl := func(v float64) int { return int(math.Max(0, math.Min(255, math.Round(v)))) }
	return fmt.Sprintf("#%02x%02x%02x", cl(c.r), cl(c.g), cl(c.b))
}

func mix(a, b rgb, t float64) rgb {
	t = math.Max(0, math.Min(1, t))
	return rgb{a.r + (b.r-a.r)*t, a.g + (b.g-a.g)*t, a.b + (b.b-a.b)*t}
}

// gradient picks a colour along evenly spaced stops, t from 0 to 1.
func gradient(stops []rgb, t float64) rgb {
	t = math.Max(0, math.Min(1, t)) * float64(len(stops)-1)
	i := int(t)
	if i >= len(stops)-1 {
		return stops[len(stops)-1]
	}
	return mix(stops[i], stops[i+1], t-float64(i))
}

var (
	// From the coolest edge of the flame to its white-hot core.
	fireStops = []rgb{hex("#a61d0b"), hex("#e0401a"), hex("#ff7a1c"), hex("#ffb03a"), hex("#ffdc7a"), hex("#fff6d8")}
	// The word, from its bright top to its deep red base.
	wordStops = []rgb{hex("#ffe58a"), hex("#ffb22e"), hex("#ff7f1f"), hex("#f0501a"), hex("#c8301a")}
	// The faint halo around the flame on dark terminals.
	emberHalo = hex("#3a130a")
	hotWhite  = hex("#fff6d8")
)

// The word "ember" in block letters, three cells tall. Each half block is
// two pixels, so the letters become a pixel mask the glow is painted on.
var blockFont = [3]string{
	"█▀▀▀ █▄ ▄█ █▀▀▄ █▀▀▀ █▀▀▄",
	"█▀▀  █ ▀ █ █▀▀▄ █▀▀  █▄▄▀",
	"▀▀▀▀ ▀   ▀ ▀▀▀  ▀▀▀▀ ▀  ▀",
}

// wordTop is the pixel row the word starts on, so its three cells line up
// with the status lines beside it.
const wordTop = 2

// wordMask is the word as pixels, six rows tall.
var wordMask = func() [][]bool {
	rows := make([][]bool, 6)
	for r, line := range blockFont {
		for _, ch := range line {
			top := ch == '█' || ch == '▀'
			bottom := ch == '█' || ch == '▄'
			rows[2*r] = append(rows[2*r], top)
			rows[2*r+1] = append(rows[2*r+1], bottom)
		}
	}
	return rows
}()

// pixel is one logo pixel: lit, or a glow, or empty.
type pixel struct {
	c   rgb
	set bool
	// solid pixels are drawn in the foreground colour only, one colour per
	// cell: "█" when both pixels of the cell are lit. Terminals with extra
	// line spacing leave gaps around a background colour, so the word is
	// drawn this way to keep its letters solid there.
	solid bool
}

// tongue is one teardrop of flame: round at the base, pointed at the tip,
// with its tip swaying sideways and a ripple running up its length.
type tongue struct {
	base, tip float64 // pixel rows of the bottom and the tip (tip < base)
	r         float64 // half-width at the widest point
	cx        float64 // centre column at the base
	sway      float64 // how far the tip leans
	round     float64 // share of the height that is the round base
	heat      float64
	ripple    float64
	phase     float64
}

func (l tongue) covers(x, y, t float64) bool {
	u := (l.base - y) / (l.base - l.tip)
	if u < 0 || u > 1 {
		return false
	}
	var w float64
	if u < l.round {
		d := (l.round - u) / l.round
		w = math.Sqrt(math.Max(0, 1-d*d))
	} else {
		w = math.Pow((1-u)/(1-l.round), 1.35)
	}
	cx := l.cx + l.sway*u*u + l.ripple*u*math.Sin(u*4-t*7+l.phase)
	return math.Abs(x-cx) < l.r*w
}

// coverage is the share of pixel (x, y) a tongue covers, sampled 4x4.
func (l tongue) coverage(x, y int, t float64) float64 {
	const n = 4
	hit := 0
	for sy := 0; sy < n; sy++ {
		for sx := 0; sx < n; sx++ {
			if l.covers(float64(x)+(float64(sx)+0.5)/n, float64(y)+(float64(sy)+0.5)/n, t) {
				hit++
			}
		}
	}
	return float64(hit) / (n * n)
}

// flameColour maps heat (how many layers cover a pixel, 0 to 3) to a
// colour. The bands are kept distinct, as in pixel art, with a short blend
// between them so the edges of each layer stay soft as it moves.
func flameColour(h float64) rgb {
	bands := []struct {
		at float64
		c  rgb
	}{{0.5, fireStops[0]}, {1.0, fireStops[1]}, {1.5, fireStops[2]}, {2.1, fireStops[3]}, {2.6, fireStops[4]}, {2.9, fireStops[5]}}
	for i := len(bands) - 1; i > 0; i-- {
		if h >= bands[i].at {
			return bands[i].c
		}
		if h >= bands[i].at-0.15 {
			return mix(bands[i-1].c, bands[i].c, (h-bands[i].at+0.15)/0.15*0.5)
		}
	}
	return bands[0].c
}

// flame draws the flame at time t (seconds) into px, at column x0. Three
// nested tongues (red, orange, yellow) make the body, so it is hottest low
// in the middle; two small tongues lick up from its shoulders.
// On dark terminals (halo) its faint edge glows.
func flame(px [][]pixel, x0 int, t float64, halo bool) {
	const w = float64(flameW)
	c := w / 2
	lean := 0.8*math.Sin(t*2.1) + 0.45*math.Sin(t*4.7+1)
	jump := 0.35*math.Sin(t*6.3) + 0.25*math.Sin(t*10.7)
	body := []tongue{
		{base: 7.9, tip: -0.4 + jump, r: w * 0.40, cx: c, sway: lean * 1.5, round: 0.32, heat: 1, ripple: 0.6},
		{base: 7.9, tip: 2 + jump*0.6, r: w * 0.29, cx: c, sway: lean * 0.9, round: 0.35, heat: 1, ripple: 0.4},
		{base: 7.7, tip: 4.1 + jump*0.3, r: w * 0.17, cx: c, sway: lean * 0.4, round: 0.45, heat: 1, ripple: 0.2},
	}
	// A tongue on each shoulder, the left one taller, rising and falling
	// out of step with each other.
	licks := []tongue{
		{base: 5.8, tip: 1.2 + 0.7*math.Sin(t*3.1), r: w * 0.16, cx: c - w*0.17, sway: -0.6 - 0.3*math.Sin(t*2.3), round: 0.3, heat: 1, ripple: 0.25},
		{base: 5.8, tip: 2.3 + 0.6*math.Sin(t*3.7+2), r: w * 0.15, cx: c + w*0.17, sway: 0.5 + 0.3*math.Sin(t*2.9), round: 0.3, heat: 0.95, ripple: 0.25, phase: 2},
	}
	for y := 0; y < logoPxH; y++ {
		for x := 0; x < flameW; x++ {
			h := 0.0
			for _, l := range body {
				h += l.coverage(x, y, t) * l.heat
			}
			for _, l := range licks {
				h = math.Max(h, l.coverage(x, y, t)*l.heat)
			}
			switch {
			case h >= 0.5:
				px[y][x0+x] = pixel{c: flameColour(h), set: true}
			case halo && h >= 0.2:
				px[y][x0+x] = pixel{c: emberHalo, set: true}
			}
		}
	}
}

// word draws "ember" at column x0, hot at the top and deep red at the base,
// with a band of heat sweeping across it.
func word(px [][]pixel, x0 int, t float64) {
	w := len(wordMask[0])
	h := len(wordMask) - 1 // the last row is empty
	period := 5.0
	band := math.Mod(t, period)/period*float64(w+24) - 12
	for y := range wordMask {
		for x := 0; x < w; x++ {
			if !wordMask[y][x] {
				continue
			}
			pos := float64(y) / float64(h-1)
			// The shimmer heats the metal: it moves the colour up the
			// gradient towards white-hot rather than washing it out.
			boost := math.Max(0, 1-math.Abs(float64(x)+float64(y)*0.6-band)/4)
			c := gradient(wordStops, pos-1.1*boost)
			c = mix(c, hotWhite, 0.45*boost*boost)
			px[wordTop+y][x0+x] = pixel{c: c, set: true, solid: true}
		}
	}
}

var cellStyles sync.Map // "fg bg" -> lipgloss.Style

func cell(top, bottom pixel) string {
	if top.set && bottom.set && (top.solid || bottom.solid) {
		return styleFor(mix(top.c, bottom.c, 0.5).String(), "").Render("█")
	}
	switch {
	case !top.set && !bottom.set:
		return " "
	case top.set && !bottom.set:
		return styleFor(top.c.String(), "").Render("▀")
	case !top.set && bottom.set:
		return styleFor(bottom.c.String(), "").Render("▄")
	}
	return styleFor(top.c.String(), bottom.c.String()).Render("▀")
}

func styleFor(fg, bg string) lipgloss.Style {
	key := fg + " " + bg
	if s, ok := cellStyles.Load(key); ok {
		return s.(lipgloss.Style)
	}
	s := lipgloss.NewStyle().Foreground(lipgloss.Color(fg))
	if bg != "" {
		s = s.Background(lipgloss.Color(bg))
	}
	cellStyles.Store(key, s)
	return s
}

// logoLines renders the logo at time t. withWord false draws the flame only.
func logoLines(t float64, withWord, halo bool) []string {
	w := flameW + 2
	if withWord {
		w += logoGap + len(wordMask[0])
	}
	px := make([][]pixel, logoPxH)
	for y := range px {
		px[y] = make([]pixel, w)
	}
	flame(px, 1, t, halo)
	if withWord {
		word(px, 1+flameW+logoGap, t)
	}
	lines := make([]string, headerRows)
	for r := 0; r < headerRows; r++ {
		var b strings.Builder
		for x := 0; x < w; x++ {
			b.WriteString(cell(px[2*r][x], px[2*r+1][x]))
		}
		lines[r] = b.String()
	}
	return lines
}

// emberRule is the line under the header: a warm glow fading out.
func emberRule(w int, dark bool) string {
	if !dark {
		return ruleSt.Render(strings.Repeat("─", w))
	}
	var b strings.Builder
	start, end := hex("#ff8a1f"), hex("#2a1206")
	for x := 0; x < w; x++ {
		t := math.Pow(float64(x)/float64(max(1, w-1)), 0.5)
		b.WriteString(styleFor(mix(start, end, t).String(), "").Render("─"))
	}
	return b.String()
}
