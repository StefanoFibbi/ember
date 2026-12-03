package tui

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/StefanoFibbi/ember/internal/transcript"
)

// The conversation page shows a session's whole transcript: your prompts,
// Claude's replies as Markdown, each tool call on one line (t shows their
// input and output) and Claude's reasoning folded into a single line.

// conv is the state of the conversation page. It is a pointer in the model
// so the background loader can fill its render cache.
type conv struct {
	mu        sync.Mutex
	path      string
	title     string
	size      int64 // file size last loaded, to reload only on change
	width     int
	tools     bool // show tool input and output
	loading   bool
	entries   int
	content   string
	cache     map[string]string // rendered entry by key
	from      view              // the page it was opened from
	loadedAny bool
}

// convMsg carries a freshly rendered conversation.
type convMsg struct {
	path    string
	size    int64
	entries int
	content string
	err     error
}

var (
	youStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "25", Dark: "75"})
	claudeMark = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "130", Dark: "214"})
	okMark     = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "28", Dark: "114"})
)

// openConversation shows the conversation of the session with the given
// transcript, starting at its end.
func (m *Model) openConversation(path, title string) tea.Cmd {
	from := m.view
	if m.conv == nil || m.conv.path != path {
		m.conv = &conv{path: path, cache: map[string]string{}}
	}
	m.conv.from, m.conv.title = from, title
	m.conv.size = -1
	m.view = convView
	m.vp.SetContent(dim.Render("  Reading the conversation…"))
	m.vp.GotoBottom()
	return m.loadConversation(true)
}

// loadConversation re-reads and renders the conversation in the background
// when its file changed (or always, when force is set).
func (m *Model) loadConversation(force bool) tea.Cmd {
	c := m.conv
	if c == nil {
		return nil
	}
	fi, err := os.Stat(c.path)
	if err != nil {
		return func() tea.Msg { return convMsg{path: c.path, err: err} }
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.loading || (!force && fi.Size() == c.size && c.width == m.width) {
		return nil
	}
	c.loading = true
	width, tools := m.width, c.tools
	return func() tea.Msg {
		entries, err := transcript.ReadEntries(c.path)
		if err != nil && len(entries) == 0 {
			return convMsg{path: c.path, err: err}
		}
		return convMsg{path: c.path, size: fi.Size(), entries: len(entries), content: c.render(entries, width, tools)}
	}
}

// gotConversation shows a loaded conversation, staying at the bottom if you
// were there (so new messages scroll in), or where you were otherwise.
func (m *Model) gotConversation(msg convMsg) {
	c := m.conv
	if c == nil || c.path != msg.path {
		return
	}
	c.mu.Lock()
	c.loading = false
	c.mu.Unlock()
	if msg.err != nil {
		m.vp.SetContent(warnSt.Render("  Can't read the conversation: " + msg.err.Error()))
		return
	}
	atBottom := m.vp.AtBottom() || !c.loadedAny
	c.size, c.width, c.entries, c.content, c.loadedAny = msg.size, m.width, msg.entries, msg.content, true
	if m.view != convView {
		return
	}
	m.vp.SetContent(heading.Render(c.title) + "\n" + dim.Render("Whole conversation · reasoning folded · t shows tool output") + "\n\n" + c.content)
	if atBottom {
		m.vp.GotoBottom()
	}
}

// render draws every entry, reusing entries already drawn at this width.
func (c *conv) render(entries []transcript.Entry, width int, tools bool) string {
	if width <= 20 {
		width = 100
	}
	if len(entries) == 0 {
		return dim.Render("  No messages yet.")
	}
	used := map[string]bool{}
	var b strings.Builder
	for i, e := range entries {
		key := entryKey(e, width, tools)
		c.mu.Lock()
		out, ok := c.cache[key]
		c.mu.Unlock()
		if !ok {
			out = renderEntry(e, width, tools)
			c.mu.Lock()
			c.cache[key] = out
			c.mu.Unlock()
		}
		used[key] = true
		if i > 0 {
			// Tool calls and reasoning sit together; prompts and replies get
			// a blank line around them.
			if !(compact(e) && compact(entries[i-1])) {
				b.WriteString("\n")
			}
		}
		b.WriteString(out)
		b.WriteString("\n")
	}
	// Forget entries no longer shown, so the cache doesn't grow forever.
	c.mu.Lock()
	for k := range c.cache {
		if !used[k] {
			delete(c.cache, k)
		}
	}
	c.mu.Unlock()
	return b.String()
}

func compact(e transcript.Entry) bool {
	return e.Kind == transcript.EntryTool || e.Kind == transcript.EntryThinking
}

func entryKey(e transcript.Entry, width int, tools bool) string {
	k := fmt.Sprintf("%d|%d|%s|%s|%t|%t", width, e.Kind, e.ToolID, e.Text, e.Done, e.IsError)
	if e.Kind == transcript.EntryTool && tools {
		k += "|" + e.Result
	}
	return k
}

func renderEntry(e transcript.Entry, width int, tools bool) string {
	when := dim.Render(e.At.Local().Format("15:04"))
	switch e.Kind {
	case transcript.EntryPrompt:
		return youStyle.Render("› You") + "  " + when + "\n" + wrap(e.Text, width)
	case transcript.EntryText:
		return claudeMark.Render("⏺ Claude") + "  " + when + "\n" + markdown(e.Text, width)
	case transcript.EntryThinking:
		label := "∴ Thinking"
		if n := len(strings.Fields(e.Text)); n > 0 {
			label += fmt.Sprintf(" (%d words)", n)
		}
		return "  " + dim.Render(label)
	case transcript.EntryCompacted:
		rule := max(0, width-28)
		return dim.Render("  ── conversation compacted " + strings.Repeat("─", rule))
	case transcript.EntryInterrupt:
		return "  " + warnSt.Render("⏹ "+e.Text)
	case transcript.EntryTool:
		return renderTool(e, width, tools)
	}
	return ""
}

func renderTool(e transcript.Entry, width int, tools bool) string {
	mark := okMark.Render("✓")
	switch {
	case !e.Done:
		mark = claudeMark.Render("…")
	case e.IsError:
		mark = warnSt.Render("x")
	}
	line := "  " + mark + " " + bold.Render(toolName(e.Tool))
	if e.Text != "" {
		line += "  " + dim.Render(e.Text)
	}
	line = ansi.Truncate(line, max(10, width-1), "…")
	if !tools {
		return line
	}
	var b strings.Builder
	b.WriteString(line)
	if in := toolInput(e); in != "" {
		b.WriteString("\n" + indentBlock(in, width, 12))
	}
	if e.Result != "" {
		b.WriteString("\n" + indentBlock("→ "+strings.ReplaceAll(e.Result, "\n", "\n  "), width, 12))
	}
	return b.String()
}

// toolName shortens MCP tool names (mcp__server__tool) to server:tool.
func toolName(n string) string {
	if strings.HasPrefix(n, "mcp__") {
		parts := strings.SplitN(strings.TrimPrefix(n, "mcp__"), "__", 2)
		if len(parts) == 2 {
			return parts[0] + ":" + parts[1]
		}
	}
	return n
}

// toolInput is the part of a tool's input worth showing: the command, the
// edit, the question; for other tools, each field on its own line.
func toolInput(e transcript.Entry) string {
	str := func(k string) string { s, _ := e.Input[k].(string); return s }
	switch e.Tool {
	case "Bash":
		return "$ " + str("command")
	case "Edit":
		return "- " + str("old_string") + "\n+ " + str("new_string")
	case "Write":
		return str("content")
	case "Read", "Glob", "Grep", "WebFetch", "WebSearch":
		return "" // the one-line summary already says it all
	}
	keys := make([]string, 0, len(e.Input))
	for k := range e.Input {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		v := e.Input[k]
		s, ok := v.(string)
		if !ok {
			s = fmt.Sprint(v)
		}
		b.WriteString(k + ": " + s + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// indentBlock indents s under a tool line, keeping at most maxLines lines,
// each cut to the screen width.
func indentBlock(s string, width, maxLines int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	more := 0
	if len(lines) > maxLines {
		more = len(lines) - maxLines
		lines = lines[:maxLines]
	}
	for i, l := range lines {
		lines[i] = "      " + dim.Render(clip(strings.ReplaceAll(l, "\t", "  "), max(10, width-8)))
	}
	if more > 0 {
		lines = append(lines, "      "+dim.Render(fmt.Sprintf("… %d more lines", more)))
	}
	return strings.Join(lines, "\n")
}
