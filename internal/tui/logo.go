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
// bottom one in its background colour. A flame flickers on the left, the
// word "ember" glows like hot metal with a heat shimmer passing over it,
// and on dark terminals a faint warm halo surrounds both.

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
	fireStops = []rgb{hex("#7a1208"), hex("#c42a0c"), hex("#f2581a"), hex("#ff9524"), hex("#ffc94a"), hex("#fff1b8")}
	// The word, from its bright top to its deep red base.
	wordStops = []rgb{hex("#ffe58a"), hex("#ffb22e"), hex("#ff7f1f"), hex("#f0501a"), hex("#c8301a")}
	glowNear  = hex("#36170b")
	white     = hex("#fff8e6")
)

// Lowercase letters, 5 pixels wide (r is 4), on a logoPxH-row grid with
// the x-height in the bottom six rows.
var glyphs = map[rune][]string{
	'e': {".....", ".....", ".###.", "#...#", "#####", "#....", "#...#", ".###."},
	'm': {".......", ".......", "######.", "#..#..#", "#..#..#", "#..#..#", "#..#..#", "#..#..#"},
	'b': {"#....", "#....", "####.", "#...#", "#...#", "#...#", "#...#", "####."},
	'r': {"....", "....", "#.##", "##..", "#...", "#...", "#...", "#..."},
}

// wordMask is the word "ember" as a pixel mask.
var wordMask = func() [][]bool {
	rows := make([][]bool, logoPxH)
	for i, ch := range "ember" {
		g := glyphs[ch]
		for y := 0; y < logoPxH; y++ {
			if i > 0 {
				rows[y] = append(rows[y], false)
			}
			for _, c := range g[y] {
				rows[y] = append(rows[y], c == '#')
			}
		}
	}
	return rows
}()

// pixel is one logo pixel: lit, or a glow, or empty.
type pixel struct {
	c   rgb
	set bool
}

// Flame frames, hand drawn: 0 is empty, 1 a dark red edge, 5 the white-hot
// core. The animation blends from one frame to the next.
var flameFrames = [][logoPxH]string{
	{
		"....1....",
		"...121...",
		"...232.1.",
		"..12431..",
		".1234321.",
		".2345432.",
		".2345542.",
		"..23432..",
	},
	{
		"...1.....",
		"...21....",
		"..1321...",
		"..2343.1.",
		".1244321.",
		".2345432.",
		".2355432.",
		"..23432..",
	},
	{
		".....1...",
		"....12...",
		"...1231..",
		".1.2342..",
		".1234421.",
		".2345432.",
		".2455432.",
		"..23432..",
	},
	{
		"....1....",
		"....21...",
		"...1331..",
		"..12432..",
		"..234431.",
		".2345432.",
		".2345542.",
		"..23432..",
	},
}

// The order frames play in, so the flame sways rather than loops.
var flameOrder = []int{0, 1, 0, 3, 2, 3, 0, 1, 3, 2}

func level(c byte) float64 {
	if c >= '1' && c <= '5' {
		return float64(c - '0')
	}
	return 0
}

// flame draws the flame at time t (seconds) into px, at column x0.
func flame(px [][]pixel, x0 int, t float64) {
	const fps = 7.0
	pos := t * fps
	a := flameFrames[flameOrder[int(pos)%len(flameOrder)]]
	b := flameFrames[flameOrder[(int(pos)+1)%len(flameOrder)]]
	f := pos - math.Floor(pos)
	f = f * f * (3 - 2*f) // ease
	for y := 0; y < logoPxH; y++ {
		for x := 0; x < flameW; x++ {
			v := level(a[y][x])*(1-f) + level(b[y][x])*f
			if v < 0.6 {
				continue
			}
			// A shimmer of heat moving up through the flame.
			v += 0.25 * math.Sin(t*11+float64(y)*1.3+float64(x)*0.7)
			px[y][x0+x] = pixel{gradient(fireStops, (v-0.6)/4.4), true}
		}
	}
	// Now and then a spark leaves the tip and cools as it rises.
	for i, sp := range []struct{ speed, phase, drift float64 }{{0.55, 0, 2.4}, {0.45, 0.5, -2.2}} {
		p := math.Mod(t*sp.speed+sp.phase, 1)
		if p > 0.55 {
			continue // only part of the time
		}
		y := int(math.Round(2.5 - p*6))
		x := int(math.Round(4 + sp.drift*p*1.6 + 0.5*math.Sin(t*3+float64(i))))
		if y < 0 || y >= logoPxH || x < 0 || x >= flameW || px[y][x0+x].set {
			continue
		}
		px[y][x0+x] = pixel{gradient(fireStops, 0.9-1.2*p), true}
	}
}

// word draws "ember" at column x0, hot at the top and deep red at the base,
// with a band of heat sweeping across it.
func word(px [][]pixel, x0 int, t float64) {
	w := len(wordMask[0])
	period := 5.0
	band := math.Mod(t, period)/period*float64(w+24) - 12
	for y := 0; y < logoPxH; y++ {
		for x := 0; x < w; x++ {
			if !wordMask[y][x] {
				continue
			}
			c := gradient(wordStops, float64(y-1)/float64(logoPxH-2))
			if boost := 1 - math.Abs(float64(x)+float64(y)*0.6-band)/5; boost > 0 {
				c = mix(c, white, 0.55*boost)
			}
			px[y][x0+x] = pixel{c, true}
		}
	}
}

// glow lights empty pixels near the flame (columns below maxX) with a
// faint warm halo.
func glow(px [][]pixel, maxX int) [][]pixel {
	out := make([][]pixel, len(px))
	for y := range px {
		out[y] = append([]pixel(nil), px[y]...)
		for x := range px[y] {
			if px[y][x].set {
				continue
			}
			if x >= maxX {
				continue
			}
			best := 9.0
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					if dx != 0 && dy != 0 {
						continue
					}
					yy, xx := y+dy, x+dx
					if yy >= 0 && yy < len(px) && xx >= 0 && xx < maxX && px[yy][xx].set {
						best = math.Min(best, math.Hypot(float64(dx), float64(dy)*1.0))
					}
				}
			}
			// Only beside and above the flame: a halo below the base would
			// make it look like a mound.
			if best <= 1.01 && !(y > 0 && px[y-1][x].set && y == len(px)-1) {
				out[y][x] = pixel{glowNear, true}
			}
		}
	}
	return out
}

var cellStyles sync.Map // "fg bg" -> lipgloss.Style

func cell(top, bottom pixel) string {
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
	flame(px, 1, t)
	if withWord {
		word(px, 1+flameW+logoGap, t)
	}
	if halo {
		px = glow(px, flameW+2)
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
