package tui

import (
	"os"
	"regexp"
	"strings"
	"sync"

	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/lipgloss/table"
	"github.com/charmbracelet/x/ansi"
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
	darkBG = mdStyle != "light"
	if mdStyle != "notty" {
		initTermBG()
	}
}

// darkBG is whether the terminal background is dark (assumed until
// InitMarkdown checks).
var darkBG = true

func darkBackground() bool { return darkBG }

// plainLogo is true where colours are off.
func plainLogo() bool { return os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" }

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
	// Glamour stretches tables across the whole screen with no borders
	// between rows, so ember draws tables itself and lets glamour render the
	// text between them.
	var parts []string
	for _, seg := range splitTables(s) {
		if seg.table != nil {
			parts = append(parts, renderTable(seg.table, width))
			continue
		}
		if strings.TrimSpace(seg.text) == "" {
			continue
		}
		out, err := r.Render(seg.text)
		if err != nil {
			out = wrap(seg.text, width)
		}
		parts = append(parts, trimBlankLines(out))
	}
	out := strings.Join(parts, "\n\n")
	if len(mdCache) > 200 {
		mdCache = map[string]string{}
	}
	mdCache[key] = out
	return out
}

// mdTable is a parsed Markdown table.
type mdTable struct {
	header []string
	align  []lipgloss.Position
	rows   [][]string
}

type mdSegment struct {
	text  string
	table *mdTable
}

var sepCell = regexp.MustCompile(`^:?-{1,}:?$`)

// splitTables splits Markdown into text and table segments. Tables inside
// code fences are left alone.
func splitTables(s string) []mdSegment {
	lines := strings.Split(s, "\n")
	var segs []mdSegment
	var text []string
	flush := func() {
		if len(text) > 0 {
			segs = append(segs, mdSegment{text: strings.Join(text, "\n")})
			text = nil
		}
	}
	inFence := false
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			inFence = !inFence
		}
		if !inFence && i+1 < len(lines) && isTableRow(l) {
			if align, ok := separator(lines[i+1]); ok {
				header := cells(l)
				if len(header) == len(align) {
					t := &mdTable{header: header, align: align}
					j := i + 2
					for ; j < len(lines) && isTableRow(lines[j]); j++ {
						row := cells(lines[j])
						for len(row) < len(header) {
							row = append(row, "")
						}
						t.rows = append(t.rows, row[:len(header)])
					}
					flush()
					segs = append(segs, mdSegment{table: t})
					i = j - 1
					continue
				}
			}
		}
		text = append(text, l)
	}
	flush()
	return segs
}

func isTableRow(l string) bool {
	l = strings.TrimSpace(l)
	return strings.Contains(l, "|") && len(l) > 1
}

func cells(l string) []string {
	l = strings.TrimSpace(l)
	l = strings.TrimPrefix(l, "|")
	l = strings.TrimSuffix(l, "|")
	// Split on | that is not escaped.
	var out []string
	var cur strings.Builder
	for i := 0; i < len(l); i++ {
		if l[i] == '\\' && i+1 < len(l) && l[i+1] == '|' {
			cur.WriteByte('|')
			i++
			continue
		}
		if l[i] == '|' {
			out = append(out, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteByte(l[i])
	}
	return append(out, strings.TrimSpace(cur.String()))
}

func separator(l string) ([]lipgloss.Position, bool) {
	if !isTableRow(l) {
		return nil, false
	}
	var align []lipgloss.Position
	for _, c := range cells(l) {
		if !sepCell.MatchString(c) {
			return nil, false
		}
		switch {
		case strings.HasPrefix(c, ":") && strings.HasSuffix(c, ":"):
			align = append(align, lipgloss.Center)
		case strings.HasSuffix(c, ":"):
			align = append(align, lipgloss.Right)
		default:
			align = append(align, lipgloss.Left)
		}
	}
	return align, true
}

var (
	inlineBold = regexp.MustCompile(`\*\*([^*]+)\*\*|__([^_]+)__`)
	inlineCode = regexp.MustCompile("`([^`]+)`")
	codeStyle  = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "161", Dark: "210"})
)

// inline renders bold and code spans inside a table cell.
func inline(s string) string {
	s = inlineCode.ReplaceAllStringFunc(s, func(m string) string { return codeStyle.Render(strings.Trim(m, "`")) })
	return inlineBold.ReplaceAllStringFunc(s, func(m string) string {
		return lipgloss.NewStyle().Bold(true).Render(strings.Trim(m, "*_"))
	})
}

// renderTable draws a table sized to its content, with borders, a bold
// header and wrapped cells when it is wider than the screen.
func renderTable(t *mdTable, width int) string {
	head := make([]string, len(t.header))
	for i, h := range t.header {
		head[i] = inline(h)
	}
	rows := make([][]string, len(t.rows))
	for i, r := range t.rows {
		rows[i] = make([]string, len(r))
		for j, c := range r {
			rows[i][j] = inline(c)
		}
	}
	border := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "250", Dark: "240"})
	tb := table.New().
		Border(lipgloss.RoundedBorder()).
		BorderStyle(border).
		BorderRow(false).
		Headers(head...).
		Rows(rows...).
		StyleFunc(func(row, col int) lipgloss.Style {
			st := lipgloss.NewStyle().Padding(0, 1)
			if col < len(t.align) {
				st = st.Align(t.align[col])
			}
			if row == table.HeaderRow {
				st = st.Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "130", Dark: "214"})
			}
			return st
		})
	out := tb.String()
	if max := width - 4; lipgloss.Width(out) > max && max > 20 {
		out = tb.Width(max).Wrap(true).String()
	}
	return lipgloss.NewStyle().PaddingLeft(2).Render(out)
}

// trimBlankLines drops leading and trailing lines that are only spaces.
func trimBlankLines(s string) string {
	lines := strings.Split(s, "\n")
	for len(lines) > 0 && strings.TrimSpace(ansi.Strip(lines[0])) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(ansi.Strip(lines[len(lines)-1])) == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}
