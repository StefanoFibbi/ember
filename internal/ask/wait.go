package ask

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/StefanoFibbi/ember/internal/transcript"
)

// maxWait is the longest a hook waits for an answer from ember.
const maxWait = 12 * time.Hour

// poll is how often the hook looks for an answer.
var poll = 200 * time.Millisecond

// Wait runs ember's PermissionRequest hook: it reads the request from in,
// waits for an answer from ember's UI and writes the decision to out. It
// waits even while ember is closed, so you can open ember later and answer
// there; Claude Code shows its own prompt in the terminal meanwhile, so the
// wait never holds the session up. It writes nothing (so the terminal
// prompt decides) when the prompt is answered in the terminal, when the
// session ends, or when anything goes wrong.
func Wait(stateDir string, in io.Reader, out io.Writer) {
	raw, err := io.ReadAll(io.LimitReader(in, 4<<20))
	if err != nil {
		return
	}
	var r Request
	if json.Unmarshal(raw, &r) != nil || r.SessionID == "" || r.Tool == "" {
		return
	}
	outcome := "gave up"
	defer func() { logHook(stateDir, r, outcome) }()
	r.ID, r.At, r.PID = newID(), time.Now().UTC(), os.Getpid()
	if writeJSON(reqPath(stateDir, r.ID), r) != nil {
		return
	}
	defer func() {
		_ = os.Remove(reqPath(stateDir, r.ID))
		_ = os.Remove(ansPath(stateDir, r.ID))
	}()

	watch := conversationPath(r)
	lastSize := fileSize(watch)
	lastCheck := time.Now()
	for time.Since(r.At) < maxWait {
		if b, err := os.ReadFile(ansPath(stateDir, r.ID)); err == nil {
			var a Answer
			if json.Unmarshal(b, &a) == nil {
				_ = json.NewEncoder(out).Encode(a.Decision())
				outcome = "answered in ember"
			}
			return
		}
		if time.Since(lastCheck) >= time.Second {
			lastCheck = time.Now()
			if os.Getppid() == 1 {
				outcome = "session gone"
				return
			}
			if size := fileSize(watch); size != lastSize {
				lastSize = size
				if answeredElsewhere(watch, r.Tool) {
					outcome = "answered in the terminal"
					return
				}
			}
		}
		// Look less often while ember is closed: nobody can answer quickly.
		if UIOpen(stateDir) {
			time.Sleep(poll)
		} else {
			time.Sleep(10 * poll)
		}
	}
}

// conversationPath is the transcript the prompt's tool call is in: the
// sub-agent's own transcript when a sub-agent asked.
func conversationPath(r Request) string {
	if r.AgentID != "" && r.TranscriptPath != "" && !strings.ContainsAny(r.AgentID, `/\`) {
		p := filepath.Join(strings.TrimSuffix(r.TranscriptPath, ".jsonl"), "subagents", "agent-"+r.AgentID+".jsonl")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return r.TranscriptPath
}

func fileSize(path string) int64 {
	if path == "" {
		return 0
	}
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return fi.Size()
}

// answeredElsewhere reports whether the conversation moved past the prompt:
// no call of the tool is waiting for a result any more, so the prompt was
// answered in the terminal (or the turn was interrupted).
func answeredElsewhere(path, tool string) bool {
	if path == "" {
		return false
	}
	c, err := transcript.ParseFile(path)
	if err != nil {
		return false
	}
	for _, p := range c.Pending {
		if p.Name == tool {
			return false
		}
	}
	return true
}
