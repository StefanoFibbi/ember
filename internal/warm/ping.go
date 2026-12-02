package warm

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/StefanoFibbi/ember/internal/events"
)

// PingPrompt is the one-line turn sent to the forked copy.
const PingPrompt = "Reply with only the word: ok"

// PingResult is what one ping cost and whether it hit the cache.
type PingResult struct {
	At         time.Time `json:"at"`
	SessionID  string    `json:"session_id"`
	ForkID     string    `json:"fork_id"`
	CacheRead  int       `json:"cache_read"`
	CacheWrite int       `json:"cache_write"`
	Uncached   int       `json:"uncached"`
	Output     int       `json:"output,omitempty"`
	CostUSD    float64   `json:"cost_usd"`
	// ReportedCostUSD is what Claude Code reported, before ember took out
	// the session's restored cost.
	ReportedCostUSD float64 `json:"reported_cost_usd,omitempty"`
	TTL             string  `json:"ttl"` // TTL of the cache entries the ping refreshed or wrote
	Error           string  `json:"error,omitempty"`
}

// ReadShare is the share of input tokens read from the cache.
func (r PingResult) ReadShare() float64 {
	total := r.CacheRead + r.CacheWrite + r.Uncached
	if total == 0 {
		return 0
	}
	return float64(r.CacheRead) / float64(total)
}

// Pinger sends one ping for a session. Tests replace it.
type Pinger func(ctx context.Context, claude, cwd, sessionID, ttl string) (PingResult, error)

type claudeJSON struct {
	SessionID string  `json:"session_id"`
	IsError   bool    `json:"is_error"`
	Result    string  `json:"result"`
	CostUSD   float64 `json:"total_cost_usd"`
	Usage     struct {
		Input         int `json:"input_tokens"`
		Output        int `json:"output_tokens"`
		CacheRead     int `json:"cache_read_input_tokens"`
		CacheCreation int `json:"cache_creation_input_tokens"`
		Detail        struct {
			FiveMin int `json:"ephemeral_5m_input_tokens"`
			OneHour int `json:"ephemeral_1h_input_tokens"`
		} `json:"cache_creation"`
	} `json:"usage"`
}

// ClaudePing resumes a forked copy of the session with Claude Code, sends a
// one-word turn, and reports the cache usage. The original conversation is
// never written to. The caller deletes the fork's transcript. ttl ("5m" or
// "1h") is the session's cache TTL; the fork requests the same one, so it
// sends the same request the session would.
func ClaudePing(ctx context.Context, claude, cwd, sessionID, ttl string) (PingResult, error) {
	res := PingResult{At: time.Now().UTC(), SessionID: sessionID}
	if claude == "" {
		claude = "claude"
	}
	cmd := exec.CommandContext(ctx, claude, "-p", "--resume", sessionID, "--fork-session",
		"--max-turns", "1", "--output-format", "json", PingPrompt)
	if cwd != "" {
		if fi, err := os.Stat(cwd); err == nil && fi.IsDir() {
			cmd.Dir = cwd
		}
	}
	hideWindow(cmd)
	// Mark the process so ember's hooks ignore it.
	cmd.Env = append(os.Environ(), events.SkipEnv+"=1")
	if ttl == "5m" || ttl == "1h" {
		cmd.Env = append(cmd.Env, "CLAUDE_CODE_PROMPT_CACHE_TTL="+ttl)
	}
	out, err := cmd.Output()
	var cj claudeJSON
	if jerr := json.Unmarshal(lastJSONLine(out), &cj); jerr != nil {
		msg := strings.TrimSpace(string(out))
		if ee, ok := err.(*exec.ExitError); ok {
			msg = strings.TrimSpace(msg + " " + string(ee.Stderr))
		}
		if err == nil {
			err = fmt.Errorf("unexpected output from claude: %w", jerr)
		}
		res.Error = clip(msg, 300)
		return res, fmt.Errorf("claude ping failed: %w: %s", err, res.Error)
	}
	res.ForkID = cj.SessionID
	res.CacheRead = cj.Usage.CacheRead
	res.CacheWrite = cj.Usage.CacheCreation
	res.Uncached = cj.Usage.Input
	res.Output = cj.Usage.Output
	res.CostUSD = cj.CostUSD
	res.ReportedCostUSD = cj.CostUSD
	switch {
	case cj.Usage.Detail.OneHour > 0:
		res.TTL = "1h"
	case cj.Usage.Detail.FiveMin > 0:
		res.TTL = "5m"
	}
	if cj.IsError {
		res.Error = clip(cj.Result, 300)
		return res, fmt.Errorf("claude reported an error: %s", res.Error)
	}
	return res, nil
}

// lastJSONLine returns the last line of out that looks like a JSON object.
func lastJSONLine(out []byte) []byte {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if strings.HasPrefix(l, "{") {
			return []byte(l)
		}
	}
	return out
}

// pingCost is what a ping itself cost. Claude Code restores the resumed
// session's saved cost, so the total it reports for the fork includes it.
func pingCost(total, saved float64) float64 {
	if total < saved {
		return total // the saved cost was not restored
	}
	return total - saved
}

var idPattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z_-]{7,}$`)

// RemoveFork deletes the forked copy's transcript (and its sub-folder, if
// any) next to the original transcript. It refuses anything that isn't a
// plain session id different from the original.
func RemoveFork(originalTranscript, originalID, forkID string) error {
	if forkID == "" || forkID == originalID || !idPattern.MatchString(forkID) {
		return fmt.Errorf("refusing to remove fork %q", forkID)
	}
	dir := filepath.Dir(originalTranscript)
	if dir == "." || dir == "/" || originalTranscript == "" {
		return fmt.Errorf("refusing to remove fork: no transcript directory")
	}
	file := filepath.Join(dir, forkID+".jsonl")
	err := os.Remove(file)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	sub := filepath.Join(dir, forkID)
	if fi, serr := os.Stat(sub); serr == nil && fi.IsDir() {
		return os.RemoveAll(sub)
	}
	if os.IsNotExist(err) {
		// The fork may have been written under another project folder if
		// Claude Code resolved the directory differently; look one level up.
		matches, _ := filepath.Glob(filepath.Join(filepath.Dir(dir), "*", forkID+".jsonl"))
		for _, m := range matches {
			_ = os.Remove(m)
		}
	}
	return nil
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
