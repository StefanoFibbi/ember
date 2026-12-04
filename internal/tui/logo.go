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
// bottom one in its background colour. A flame burns on the left, drawn
// by hand in a few frames whose tip sways and whose heat flickers, and the
// word "ember" in block letters glows like hot metal with a heat shimmer
// passing over it.

const (
	logoPxH = headerRows * 2 // pixel rows
	flameW  = 7
	flameH  = 5 // pixel rows, the same as the letters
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

// wordTop is the pixel row the word starts on, centred on the status
// lines beside it. It starts in the bottom half of a cell so the letters
// end at the bottom of one: then no letter has a pixel alone in the top
// half of a cell under another, which on terminals with extra line
// spacing shows as a stripe (see fillStripes). The flame is level with
// the letters, top and bottom.
const (
	wordTop  = 3
	flameTop = wordTop
)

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
}

// flameFrames are the flame's frames, drawn by hand: at five pixels tall
// a computed shape looks lumpy once the font is large. Digits are heat,
// from 1 (deep red edge) to 5 (white-hot core); "a" is a darker edge pixel
// that rounds off the base; "." is empty. Each frame keeps two rules: the
// bottom row is as wide as the row above it (a lit pixel alone in the top
// half of a cell under another shows a stripe, see fillStripes), and the
// tip sways while the body stays put.
var flameFrames = [][flameH]string{
	{
		"...1...",
		"..121..",
		".12321.",
		".23432.",
		".a343a.",
	},
	{
		"..1....",
		"..21...",
		".12321.",
		".23432.",
		".a353a.",
	},
	{
		"...1...",
		"..121..",
		".13321.",
		".23542.",
		".a343a.",
	},
	{
		"....1..",
		"...12..",
		".12331.",
		".23432.",
		".a353a.",
	},
	{
		"..1.1..",
		"..121..",
		".12321.",
		".24532.",
		".a343a.",
	},
}

// flameOrder is the order the frames play in, one step every flameStep
// seconds: mostly the upright frame, with the tip leaning either way. The
// still logo (stillT) lands on an upright one.
var flameOrder = []int{0, 1, 0, 2, 3, 0, 4, 0, 2, 1, 3, 4}

const flameStep = 0.18

// flame draws the flame at time t (seconds) into px, at column x0, level
// with the word. The tip sways between frames and the heat flickers. On
// dark terminals (halo) the base's edge pixels fade towards the dark.
func flame(px [][]pixel, x0 int, t float64, halo bool) {
	i := int(math.Floor(t/flameStep)) % len(flameOrder)
	if i < 0 {
		i += len(flameOrder)
	}
	f := flameFrames[flameOrder[i]]
	edge := fireStops[0]
	if halo {
		edge = mix(fireStops[0], emberHalo, 0.5)
	}
	for y, row := range f {
		for x, ch := range row {
			var c rgb
			switch {
			case ch == 'a':
				c = edge
			case ch >= '1' && ch <= '5':
				h := float64(ch-'1') / 4
				// Each pixel brightens and dims at its own pace.
				h += 0.06 * math.Sin(t*5.3+float64(x)*1.7+float64(y)*2.3)
				c = gradient(fireStops, h)
			default:
				continue
			}
			px[flameTop+y][x0+x] = pixel{c: c, set: true}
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
			px[wordTop+y][x0+x] = pixel{c: c, set: true}
		}
	}
}

// cellStyles caches styles by "fg bg". The animation makes new colours
// all the time, so the cache starts over once it grows large.
var (
	cellStylesMu sync.Mutex
	cellStyles   = map[string]lipgloss.Style{}
)

func cell(top, bottom pixel) string {
	switch {
	case !top.set && !bottom.set:
		return " "
	case top.set && !bottom.set:
		return styleFor(top.c.String(), "").Render("▀")
	case !top.set && bottom.set:
		return styleFor(bottom.c.String(), "").Render("▄")
	}
	// The cell background fills the whole cell, line spacing included,
	// while a half block covers only its half of the glyph. So the top
	// pixel goes in the background: the spacing above it takes its colour
	// rather than showing as a stripe.
	return styleFor(bottom.c.String(), top.c.String()).Render("▄")
}

// fillStripes fills the pixel under any lit pixel that sits alone in the
// top half of a cell below another lit pixel. Such a cell has no
// background, so on terminals with extra line spacing the empty spacing
// at the top of the cell shows as a stripe between the two lit pixels.
func fillStripes(px [][]pixel) {
	for y := 2; y+1 < len(px); y += 2 {
		for x := range px[y] {
			if px[y][x].set && px[y-1][x].set && !px[y+1][x].set {
				px[y+1][x] = px[y][x]
			}
		}
	}
}

func styleFor(fg, bg string) lipgloss.Style {
	key := fg + " " + bg
	cellStylesMu.Lock()
	defer cellStylesMu.Unlock()
	if s, ok := cellStyles[key]; ok {
		return s
	}
	s := lipgloss.NewStyle().Foreground(lipgloss.Color(fg))
	if bg != "" {
		s = s.Background(lipgloss.Color(bg))
	}
	if len(cellStyles) >= 4096 {
		cellStyles = map[string]lipgloss.Style{}
	}
	cellStyles[key] = s
	return s
}

// logoLines renders the logo: the flame drawn at time flameT and the word
// at wordT. A part that's off is left out; with both off it returns nil.
func logoLines(flameT, wordT float64, withFlame, withWord, halo bool) []string {
	if !withFlame && !withWord {
		return nil
	}
	px := logoPixels(flameT, wordT, withFlame, withWord, halo)
	lines := make([]string, headerRows)
	for r := 0; r < headerRows; r++ {
		var b strings.Builder
		for x := range px[2*r] {
			b.WriteString(cell(px[2*r][x], px[2*r+1][x]))
		}
		lines[r] = b.String()
	}
	return lines
}

// logoPixels draws the logo as pixels, ready to be put into cells.
func logoPixels(flameT, wordT float64, withFlame, withWord, halo bool) [][]pixel {
	// One pixel of margin each side, for the flame's halo.
	w, wordX := 1, 1
	if withFlame {
		w = flameW + 2
		wordX = 1 + flameW + logoGap
	}
	if withWord {
		w = wordX + len(wordMask[0]) + 1
	}
	px := make([][]pixel, logoPxH)
	for y := range px {
		px[y] = make([]pixel, w)
	}
	if withFlame {
		flame(px, 1, flameT, halo)
	}
	if withWord {
		word(px, wordX, wordT)
	}
	fillStripes(px)
	return px
}

// Colours of the line under the header, from its hot left end to its
// cooler right end: warm all the way, so it stays visible on dark
// terminals.
var ruleStops = []rgb{hex("#ffb43a"), hex("#ff8424"), hex("#ee5f1e"), hex("#c9481c"), hex("#a63f1f")}

// emberRule is the line under the header at time t. On dark terminals it
// glows like a strip of embers: hot on the left and cooling to the right,
// each stretch flickering, with a bright pulse of heat running along it.
func emberRule(w int, dark bool, t float64) string {
	if !dark {
		return ruleSt.Render(strings.Repeat("─", w))
	}
	const period = 4.0
	n := float64(max(1, w-1))
	pulse := math.Mod(t, period)/period*(n+30) - 15
	var b strings.Builder
	for x := 0; x < w; x++ {
		fx := float64(x)
		c := gradient(ruleStops, math.Pow(fx/n, 0.7))
		// Embers brighten and dim at their own pace.
		flicker := 0.5 + 0.5*math.Sin(fx*0.9+t*4.1)*math.Sin(fx*0.37-t*2.3)
		c = mix(c, ruleStops[0], 0.35*flicker)
		if boost := 1 - math.Abs(fx-pulse)/8; boost > 0 {
			c = mix(c, hotWhite, 0.85*boost*boost)
		}
		b.WriteString(styleFor(c.String(), "").Render("▔"))
	}
	return b.String()
}
