package ask

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// The hook keeps a short log of what it did, so ember can tell why it has
// no prompt to answer (and so can you: ~/.ember/ask.log).

// LogEntry is one run of the waiting hook.
type LogEntry struct {
	At        time.Time `json:"at"`
	SessionID string    `json:"session_id"`
	Tool      string    `json:"tool"`
	Outcome   string    `json:"outcome"`
}

func logPath(stateDir string) string { return filepath.Join(stateDir, "ask.log") }

const maxLog = 256 << 10

func logHook(stateDir string, r Request, outcome string) {
	b, err := json.Marshal(LogEntry{At: time.Now().UTC(), SessionID: r.SessionID, Tool: r.Tool, Outcome: outcome})
	if err != nil {
		return
	}
	p := logPath(stateDir)
	if fi, err := os.Stat(p); err == nil && fi.Size() > maxLog {
		_ = os.Rename(p, p+".1")
	}
	_ = os.MkdirAll(stateDir, 0o700)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

// LastRun is the waiting hook's latest run for a session, if any.
func LastRun(stateDir, sessionID string) (LogEntry, bool) {
	f, err := os.Open(logPath(stateDir))
	if err != nil {
		return LogEntry{}, false
	}
	defer f.Close()
	var last LogEntry
	found := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e LogEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.SessionID == sessionID {
			last, found = e, true
		}
	}
	return last, found
}
