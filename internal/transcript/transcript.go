// Package transcript reads Claude Code session transcripts
// (~/.claude/projects/<project>/<session-id>.jsonl) and their sub-agent
// transcripts (<session-id>/subagents/agent-<id>.jsonl).
//
// The format is not a public API, so parsing is deliberately lenient:
// unknown record types are skipped and missing fields are tolerated.
package transcript

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"strings"
	"time"
)

// Status is what the transcript alone says about where a conversation is.
type Status string

const (
	StatusWorking     Status = "working"      // a prompt or tool result is waiting for Claude's reply
	StatusToolPending Status = "tool_pending" // Claude asked for a tool and no result is recorded yet
	StatusQuestion    Status = "question"     // Claude asked the user a question (AskUserQuestion)
	StatusDone        Status = "done"         // Claude finished its turn and waits for the next prompt
	StatusEmpty       Status = "empty"        // no conversation yet
)

// Usage is the token usage of one API request.
type Usage struct {
	Input         int `json:"input_tokens"`
	CacheRead     int `json:"cache_read_input_tokens"`
	CacheCreation int `json:"cache_creation_input_tokens"`
	Output        int `json:"output_tokens"`
	// CacheWrites splits CacheCreation by TTL.
	CacheWrites struct {
		FiveMin int `json:"ephemeral_5m_input_tokens"`
		OneHour int `json:"ephemeral_1h_input_tokens"`
	} `json:"cache_creation"`
}

// Context is the number of input tokens the request carried, which is what
// would be re-cached if the cache went cold.
func (u Usage) Context() int { return u.Input + u.CacheRead + u.CacheCreation }

// Request is one API request of a conversation.
type Request struct {
	Start time.Time // when it was sent (its parent record's time)
	Model string
	TTL   string // cache TTL it asked for or wrote: "5m" or "1h"; "" if unknown
	Usage Usage
}

// ToolCall is one tool use recorded in a conversation.
type ToolCall struct {
	ID      string
	Name    string
	Input   map[string]any
	Done    bool // a tool_result was recorded for it
	IsError bool
	At      time.Time
	Summary string // short human description of the call
}

// Conversation is the parsed state of one transcript file.
type Conversation struct {
	SessionID   string
	Path        string
	Cwd         string
	GitBranch   string
	Title       string // AI title, custom title or summary, if any
	FirstPrompt string
	LastPrompt  string // last prompt typed by the user
	LastText    string // last assistant text block
	Model       string
	Version     string
	Status      Status
	Pending     []ToolCall // tool calls without a result yet
	Tools       []ToolCall // all tool calls, oldest first
	Started     time.Time
	LastActive  time.Time

	// Cache state of the most recent API request.
	LastRequestStart time.Time // best estimate of when the last request was sent
	LastUsage        Usage
	// CacheTTL is the cache lifetime of the conversation: "5m" or "1h", the
	// shorter of what the latest request asked for and what the latest cache
	// write actually used.
	CacheTTL     string
	RequestedTTL string
	Requests     int
	TotalUsage   Usage
	// RequestLog lists every API request of the main conversation, oldest
	// first, for cost accounting.
	RequestLog []Request

	// SavedCostUSD is the session cost Claude Code last saved when it exited.
	// Resuming the session, forked or not, starts its cost counter from here.
	SavedCostUSD float64
}

// CacheExpiresAt estimates when the cached prefix of the last request
// expires. The TTL runs from the start of the request that last read or
// wrote the cache. Zero when unknown.
func (c *Conversation) CacheExpiresAt() time.Time {
	if c.LastRequestStart.IsZero() || c.LastUsage.CacheRead+c.LastUsage.CacheCreation == 0 {
		return time.Time{}
	}
	return c.LastRequestStart.Add(TTLDuration(c.CacheTTL))
}

// TTLDuration converts a Claude Code TTL string to a duration, defaulting to 5m.
func TTLDuration(ttl string) time.Duration {
	if ttl == "1h" {
		return time.Hour
	}
	return 5 * time.Minute
}

type record struct {
	Type        string          `json:"type"`
	UUID        string          `json:"uuid"`
	ParentUUID  string          `json:"parentUuid"`
	SessionID   string          `json:"sessionId"`
	Timestamp   string          `json:"timestamp"`
	Cwd         string          `json:"cwd"`
	GitBranch   string          `json:"gitBranch"`
	Version     string          `json:"version"`
	IsSidechain bool            `json:"isSidechain"`
	IsMeta      bool            `json:"isMeta"`
	AITitle     string          `json:"aiTitle"`
	CustomTitle string          `json:"customTitle"`
	Summary     string          `json:"summary"`
	PromptCache string          `json:"promptCacheRequested"`
	TotalCost   float64         `json:"totalCostUSD"`
	Message     json.RawMessage `json:"message"`
}

type message struct {
	ID         string          `json:"id"`
	Role       string          `json:"role"`
	Model      string          `json:"model"`
	StopReason string          `json:"stop_reason"`
	Usage      *Usage          `json:"usage"`
	Content    json.RawMessage `json:"content"`
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     map[string]any  `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
	Content   json.RawMessage `json:"content"`
}

// ParseFile parses one transcript file.
func ParseFile(path string) (*Conversation, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	c, err := Parse(f)
	if err != nil {
		return nil, err
	}
	c.Path = path
	return c, nil
}

// Parse reads a transcript from r.
func Parse(r io.Reader) (*Conversation, error) {
	c := &Conversation{Status: StatusEmpty}
	times := map[string]time.Time{} // uuid -> timestamp, to find request start times
	tools := map[string]int{}       // tool_use id -> index in c.Tools
	seenMsg := map[string]bool{}    // assistant message ids already counted for usage
	lastKind := ""                  // "user_prompt", "tool_result", "assistant"
	lastStop := ""
	observedTTL := ""

	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var rec record
		if json.Unmarshal(line, &rec) != nil {
			continue
		}
		if rec.SessionID != "" && c.SessionID == "" {
			c.SessionID = rec.SessionID
		}
		switch rec.Type {
		case "ai-title":
			if rec.AITitle != "" {
				c.Title = rec.AITitle
			}
			continue
		case "custom-title":
			if rec.CustomTitle != "" {
				c.Title = rec.CustomTitle
			}
			continue
		case "summary":
			if rec.Summary != "" && c.Title == "" {
				c.Title = rec.Summary
			}
			continue
		case "cost-state":
			c.SavedCostUSD = rec.TotalCost
			continue
		case "user", "assistant":
		default:
			continue
		}

		ts, _ := time.Parse(time.RFC3339Nano, rec.Timestamp)
		if !ts.IsZero() {
			times[rec.UUID] = ts
			if c.Started.IsZero() {
				c.Started = ts
			}
			if ts.After(c.LastActive) {
				c.LastActive = ts
			}
		}
		if rec.Cwd != "" {
			c.Cwd = rec.Cwd
		}
		if rec.GitBranch != "" {
			c.GitBranch = rec.GitBranch
		}
		if rec.Version != "" {
			c.Version = rec.Version
		}

		var msg message
		if json.Unmarshal(rec.Message, &msg) != nil {
			continue
		}
		blocks, text := decodeContent(msg.Content)

		if rec.Type == "user" {
			if rec.IsMeta {
				continue
			}
			isResult := false
			for _, b := range blocks {
				if b.Type == "tool_result" {
					isResult = true
					if i, ok := tools[b.ToolUseID]; ok {
						c.Tools[i].Done = true
						c.Tools[i].IsError = b.IsError
					}
				}
			}
			if isResult {
				lastKind = "tool_result"
				continue
			}
			if text == "" {
				for _, b := range blocks {
					if b.Type == "text" {
						text = b.Text
						break
					}
				}
			}
			if text == "" || isSyntheticPrompt(text) {
				continue
			}
			if c.FirstPrompt == "" {
				c.FirstPrompt = text
			}
			c.LastPrompt = text
			lastKind = "user_prompt"
			continue
		}

		// assistant
		lastKind = "assistant"
		if msg.Model != "" && msg.Model != "<synthetic>" {
			c.Model = msg.Model
		}
		if msg.StopReason != "" {
			lastStop = msg.StopReason
		}
		if rec.PromptCache != "" {
			c.RequestedTTL = rec.PromptCache
		}
		if msg.Usage != nil && msg.ID != "" && !seenMsg[msg.ID] {
			seenMsg[msg.ID] = true
			c.Requests++
			c.LastUsage = *msg.Usage
			switch w := msg.Usage.CacheWrites; {
			case w.FiveMin > 0:
				observedTTL = "5m"
			case w.OneHour > 0:
				observedTTL = "1h"
			}
			c.TotalUsage.Input += msg.Usage.Input
			c.TotalUsage.CacheRead += msg.Usage.CacheRead
			c.TotalUsage.CacheCreation += msg.Usage.CacheCreation
			c.TotalUsage.Output += msg.Usage.Output
			// The request was sent right after its parent record (the prompt
			// or tool result) was written.
			if pt, ok := times[rec.ParentUUID]; ok {
				c.LastRequestStart = pt
			} else {
				c.LastRequestStart = ts
			}
			reqTTL := rec.PromptCache
			switch w := msg.Usage.CacheWrites; {
			case w.FiveMin > 0:
				reqTTL = "5m"
			case w.OneHour > 0 && reqTTL == "":
				reqTTL = "1h"
			}
			c.RequestLog = append(c.RequestLog, Request{Start: c.LastRequestStart, Model: msg.Model, TTL: reqTTL, Usage: *msg.Usage})
		}
		for _, b := range blocks {
			switch b.Type {
			case "text":
				if strings.TrimSpace(b.Text) != "" {
					c.LastText = b.Text
				}
			case "tool_use":
				if _, dup := tools[b.ID]; dup {
					continue
				}
				tools[b.ID] = len(c.Tools)
				c.Tools = append(c.Tools, ToolCall{ID: b.ID, Name: b.Name, Input: b.Input, At: ts, Summary: summarizeTool(b.Name, b.Input)})
			}
		}
	}
	if err := sc.Err(); err != nil {
		return c, err
	}

	// Use the shorter of the TTL the latest request asked for and the TTL of
	// the latest cache write: either one being 5m means the tail of the
	// conversation expires after 5 minutes. A session resumed with a 5m TTL
	// can still read older 1h entries, so its writes alone can say "1h".
	switch {
	case c.RequestedTTL == "5m" || observedTTL == "5m":
		c.CacheTTL = "5m"
	case c.RequestedTTL != "":
		c.CacheTTL = c.RequestedTTL
	default:
		c.CacheTTL = observedTTL
	}
	for _, t := range c.Tools {
		if !t.Done {
			c.Pending = append(c.Pending, t)
		}
	}
	switch {
	case lastKind == "":
		c.Status = StatusEmpty
	case lastKind == "user_prompt" || lastKind == "tool_result":
		c.Status = StatusWorking
	case len(c.Pending) > 0 && c.Pending[len(c.Pending)-1].Name == "AskUserQuestion":
		c.Status = StatusQuestion
	case len(c.Pending) > 0 && lastStop == "tool_use":
		c.Status = StatusToolPending
	default:
		c.Status = StatusDone
	}
	if c.Title == "" {
		c.Title = firstLine(c.FirstPrompt, 80)
	}
	return c, nil
}

func decodeContent(raw json.RawMessage) ([]block, string) {
	if len(raw) == 0 {
		return nil, ""
	}
	if raw[0] == '"' {
		var s string
		_ = json.Unmarshal(raw, &s)
		return nil, s
	}
	var blocks []block
	_ = json.Unmarshal(raw, &blocks)
	return blocks, ""
}

// isSyntheticPrompt reports user records that Claude Code writes itself,
// such as command output, interrupts and reminders, rather than typed prompts.
func isSyntheticPrompt(s string) bool {
	t := strings.TrimSpace(s)
	for _, p := range []string{"<command-", "<local-command-", "<system-reminder>", "[Request interrupted", "Caveat:", "<bash-"} {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return false
}

func summarizeTool(name string, in map[string]any) string {
	str := func(k string) string {
		if v, ok := in[k].(string); ok {
			return v
		}
		return ""
	}
	var s string
	switch name {
	case "Bash":
		s = str("description")
		if s == "" {
			s = str("command")
		}
	case "Read", "Write", "Edit", "NotebookEdit":
		s = str("file_path")
	case "Grep", "Glob":
		s = str("pattern")
	case "Agent", "Task":
		s = str("description")
	case "WebFetch":
		s = str("url")
	case "WebSearch":
		s = str("query")
	case "AskUserQuestion":
		if qs, ok := in["questions"].([]any); ok && len(qs) > 0 {
			if q, ok := qs[0].(map[string]any); ok {
				s, _ = q["question"].(string)
			}
		}
		if s == "" {
			s = str("question")
		}
	}
	return firstLine(s, 100)
}

func firstLine(s string, max int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	r := []rune(s)
	if len(r) > max {
		return string(r[:max-1]) + "…"
	}
	return s
}

// FirstLine returns the first line of s, shortened to max runes.
func FirstLine(s string, max int) string { return firstLine(s, max) }

// PlainLine returns the first line of Markdown text s with its markup
// removed (heading and quote markers, bold, inline code), shortened to max
// runes. Code fences and blank lines are skipped.
func PlainLine(s string, max int) string {
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "```") || strings.Trim(l, "-=*_ |:") == "" {
			continue
		}
		l = strings.TrimLeft(l, "#> ")
		l = strings.NewReplacer("**", "", "__", "", "`", "").Replace(l)
		if l = strings.TrimSpace(l); l != "" {
			return firstLine(l, max)
		}
	}
	return ""
}
