package tui

import (
	"os"
	"strings"
	"sync"

	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/lipgloss"
)

// Claude writes Markdown. Rendering it (headings, lists, code blocks with
// highlighting, tables) is far easier to read than the raw text.

var (
	mdMu     sync.Mutex
	mdStyle  string
	mdRender = map[int]*glamour.TermRenderer{}
	mdCache  = map[string]string{}
)

// markdownStyle picks the glamour style once, before the UI takes over the
// terminal (asking the terminal for its background later would garble it).
func markdownStyle() string {
	if s := os.Getenv("GLAMOUR_STYLE"); s != "" {
		return s
	}
	if os.Getenv("NO_COLOR") != "" {
		return "notty"
	}
	if lipgloss.HasDarkBackground() {
		return "dark"
	}
	return "light"
}

// InitMarkdown fixes the Markdown style. Call it before starting the UI.
func InitMarkdown() {
	mdMu.Lock()
	defer mdMu.Unlock()
	if mdStyle == "" {
		mdStyle = markdownStyle()
	}
}

// markdown renders s for a terminal of the given width. It falls back to
// plain wrapped text if rendering fails.
func markdown(s string, width int) string {
	if width <= 20 {
		width = 100
	}
	s = strings.TrimSpace(s)
	key := string(rune(width)) + s
	mdMu.Lock()
	defer mdMu.Unlock()
	if out, ok := mdCache[key]; ok {
		return out
	}
	if mdStyle == "" {
		mdStyle = "dark"
	}
	r := mdRender[width]
	if r == nil {
		var err error
		r, err = glamour.NewTermRenderer(glamour.WithStandardStyle(mdStyle), glamour.WithWordWrap(width-4), glamour.WithEmoji())
		if err != nil {
			return wrap(s, width)
		}
		mdRender[width] = r
	}
	out, err := r.Render(s)
	if err != nil {
		return wrap(s, width)
	}
	out = strings.Trim(out, "\n")
	if len(mdCache) > 200 {
		mdCache = map[string]string{}
	}
	mdCache[key] = out
	return out
}
