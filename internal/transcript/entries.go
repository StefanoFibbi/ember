package transcript

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"strings"
	"time"
)

// EntryKind is what one item of a conversation is.
type EntryKind int

const (
	EntryPrompt    EntryKind = iota // a prompt you typed
	EntryText                       // text Claude wrote
	EntryThinking                   // Claude's reasoning (shown collapsed)
	EntryTool                       // a tool call, with its result once recorded
	EntryCompacted                  // the conversation was compacted here
	EntryInterrupt                  // you interrupted Claude
)

// Entry is one item of a conversation, in the order it happened.
type Entry struct {
	Kind EntryKind
	At   time.Time
	Text string // prompt, text or thinking; for a tool, a one-line summary

	// Tool calls only.
	Tool    string
	ToolID  string
	Input   map[string]any
	Result  string // the tool's output, as text (may be long)
	Done    bool
	IsError bool
}

// maxResult caps how much of each tool result is kept in memory.
const maxResult = 8 << 10

// ReadEntries reads the whole conversation of a transcript file.
func ReadEntries(path string) ([]Entry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Entries(f)
}

// Entries reads the conversation of a transcript: your prompts, Claude's
// text, its reasoning, its tool calls with their results, and compactions.
// Records Claude Code writes for itself (reminders, command output, sub-agent
// side chains) are left out.
func Entries(r io.Reader) ([]Entry, error) {
	var out []Entry
	tools := map[string]int{} // tool_use id -> index in out
	seen := map[string]bool{} // record uuids, in case a record is repeated

	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var rec struct {
			record
			Subtype          string `json:"subtype"`
			IsCompactSummary bool   `json:"isCompactSummary"`
		}
		if json.Unmarshal(line, &rec) != nil || rec.IsSidechain {
			continue
		}
		if rec.UUID != "" {
			if seen[rec.UUID] {
				continue
			}
			seen[rec.UUID] = true
		}
		ts, _ := time.Parse(time.RFC3339Nano, rec.Timestamp)

		if rec.Type == "system" && rec.Subtype == "compact_boundary" {
			out = append(out, Entry{Kind: EntryCompacted, At: ts})
			continue
		}
		if rec.Type != "user" && rec.Type != "assistant" {
			continue
		}
		var msg message
		if json.Unmarshal(rec.Message, &msg) != nil {
			continue
		}
		blocks, text := decodeContent(msg.Content)

		if rec.Type == "user" {
			if rec.IsMeta || rec.IsCompactSummary {
				continue
			}
			for _, b := range blocks {
				switch b.Type {
				case "tool_result":
					if i, ok := tools[b.ToolUseID]; ok {
						out[i].Done = true
						out[i].IsError = b.IsError
						out[i].Result = clipResult(resultText(b.Content))
					}
				case "text":
					if text == "" {
						text = b.Text
					}
				}
			}
			t := strings.TrimSpace(text)
			switch {
			case t == "":
			case strings.HasPrefix(t, "[Request interrupted"):
				out = append(out, Entry{Kind: EntryInterrupt, At: ts, Text: t})
			case isSyntheticPrompt(t):
			default:
				out = append(out, Entry{Kind: EntryPrompt, At: ts, Text: text})
			}
			continue
		}

		for _, b := range blocks {
			switch b.Type {
			case "text":
				if strings.TrimSpace(b.Text) != "" {
					out = append(out, Entry{Kind: EntryText, At: ts, Text: b.Text})
				}
			case "thinking", "redacted_thinking":
				// Several thinking blocks in a row read as one.
				if n := len(out); n > 0 && out[n-1].Kind == EntryThinking {
					out[n-1].Text += b.Thinking
					continue
				}
				out = append(out, Entry{Kind: EntryThinking, At: ts, Text: b.Thinking})
			case "tool_use":
				if _, dup := tools[b.ID]; dup {
					continue
				}
				tools[b.ID] = len(out)
				out = append(out, Entry{Kind: EntryTool, At: ts, Tool: b.Name, ToolID: b.ID, Input: b.Input, Text: summarizeTool(b.Name, b.Input)})
			}
		}
	}
	return out, sc.Err()
}

// resultText flattens a tool_result's content (a string or a list of
// blocks) to text. Images and other non-text blocks are named, not shown.
func resultText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	if raw[0] == '"' {
		var s string
		_ = json.Unmarshal(raw, &s)
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	var b strings.Builder
	for _, p := range parts {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		if p.Type == "text" {
			b.WriteString(p.Text)
		} else {
			b.WriteString("[" + p.Type + "]")
		}
	}
	return b.String()
}

func clipResult(s string) string {
	if len(s) <= maxResult {
		return s
	}
	cut := maxResult
	for cut > 0 && !utf8Start(s[cut]) {
		cut--
	}
	return s[:cut] + "\n…"
}

func utf8Start(c byte) bool { return c&0xC0 != 0x80 }
