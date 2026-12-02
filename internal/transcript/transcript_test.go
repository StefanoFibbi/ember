package transcript

import (
	"strings"
	"testing"
)

func TestTTLFromCacheWrites(t *testing.T) {
	line := func(id, ttl string, w5, w1 int) string {
		return `{"type":"assistant","uuid":"` + id + `","timestamp":"2026-12-01T10:00:00Z","promptCacheRequested":"` + ttl + `","message":{"id":"` + id + `","role":"assistant","stop_reason":"end_turn","usage":{"input_tokens":1,"cache_read_input_tokens":100,"cache_creation_input_tokens":` + itoa(w5+w1) + `,"cache_creation":{"ephemeral_5m_input_tokens":` + itoa(w5) + `,"ephemeral_1h_input_tokens":` + itoa(w1) + `}},"content":[{"type":"text","text":"x"}]}}`
	}
	user := `{"type":"user","uuid":"u","timestamp":"2026-12-01T09:59:00Z","message":{"role":"user","content":"hi"}}`
	cases := []struct {
		name, body, want string
	}{
		{"requested only", user + "\n" + line("a", "1h", 0, 0), "1h"},
		{"1h writes", user + "\n" + line("a", "1h", 0, 500), "1h"},
		// Over the plan limit Claude Code drops to 5m even though an earlier turn asked for 1h.
		{"5m writes win", user + "\n" + line("a", "1h", 0, 500) + "\n" + line("b", "1h", 300, 0), "5m"},
		{"read-only turn keeps last write's TTL", user + "\n" + line("a", "1h", 300, 0) + "\n" + line("b", "1h", 0, 0), "5m"},
		{"nothing recorded", user, ""},
		// Resumed with CLAUDE_CODE_PROMPT_CACHE_TTL=5m: reads the old 1h prefix and writes nothing new at 5m yet.
		{"5m requested on resume", user + "\n" + line("a", "1h", 0, 500) + "\n" + line("b", "5m", 0, 0), "5m"},
		{"5m requested, only 1h writes seen", user + "\n" + line("a", "5m", 0, 500), "5m"},
		{"back to 1h after a 5m turn", user + "\n" + line("a", "5m", 300, 0) + "\n" + line("b", "1h", 0, 400), "1h"},
	}
	for _, c := range cases {
		conv, err := Parse(strings.NewReader(c.body))
		if err != nil {
			t.Fatal(err)
		}
		if conv.CacheTTL != c.want {
			t.Errorf("%s: TTL %q, want %q", c.name, conv.CacheTTL, c.want)
		}
	}
}

func TestSavedCost(t *testing.T) {
	body := `{"type":"cost-state","sessionId":"s","totalCostUSD":0.8891294}
{"type":"user","uuid":"u","timestamp":"2026-12-01T09:59:00Z","message":{"role":"user","content":"hi"}}
{"type":"cost-state","sessionId":"s","totalCostUSD":0.9874022}
`
	conv, err := Parse(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if conv.SavedCostUSD != 0.9874022 {
		t.Errorf("saved cost = %v, want the latest, 0.9874022", conv.SavedCostUSD)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}

func TestPlainLine(t *testing.T) {
	cases := map[string]string{
		"## Session scanner done\n\nmore": "Session scanner done",
		"\n```go\nx := 1\n```":            "x := 1",
		"**Done.** The `scan` works":      "Done. The scan works",
		"> quoted":                        "quoted",
		"---\nAfter the rule":             "After the rule",
	}
	for in, want := range cases {
		if got := PlainLine(in, 80); got != want {
			t.Errorf("PlainLine(%q) = %q, want %q", in, got, want)
		}
	}
}
