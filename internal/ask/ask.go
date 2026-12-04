// Package ask lets you answer Claude Code's prompts from ember.
//
// ember installs a PermissionRequest hook that runs `ember hook --ember-ask`.
// Claude Code shows its own prompt in the terminal while the hook runs, and
// takes whichever answer comes first. The hook writes the request to
// ~/.ember/asks/<id>.json and waits; ember's UI shows it, and writes your
// answer to <id>.answer.json, which the hook prints as its decision.
//
// The hook waits even while ember is closed, so a prompt that appeared
// before you opened ember can still be answered there. It never holds a
// session up: Claude Code shows the prompt in the terminal at the same
// time, and the hook stops waiting once it is answered there.
package ask

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Request is one prompt Claude Code is showing.
type Request struct {
	ID             string           `json:"id"`
	SessionID      string           `json:"session_id"`
	AgentID        string           `json:"agent_id,omitempty"`
	AgentType      string           `json:"agent_type,omitempty"`
	Tool           string           `json:"tool_name"`
	Input          map[string]any   `json:"tool_input"`
	Suggestions    []map[string]any `json:"permission_suggestions,omitempty"`
	Cwd            string           `json:"cwd,omitempty"`
	TranscriptPath string           `json:"transcript_path,omitempty"`
	PermissionMode string           `json:"permission_mode,omitempty"`
	At             time.Time        `json:"at"`
	PID            int              `json:"pid"` // the waiting hook
}

// Kind is what the prompt asks for.
type Kind int

const (
	Permission Kind = iota // allow a tool call
	Question               // AskUserQuestion: pick options or type an answer
	Plan                   // ExitPlanMode: accept the plan or keep planning
)

// Kind tells what the request asks for.
func (r Request) Kind() Kind {
	switch r.Tool {
	case "AskUserQuestion":
		return Question
	case "ExitPlanMode":
		return Plan
	}
	return Permission
}

// Questions returns an AskUserQuestion request's questions.
func (r Request) Questions() []QuestionItem {
	raw, err := json.Marshal(r.Input["questions"])
	if err != nil {
		return nil
	}
	var qs []QuestionItem
	_ = json.Unmarshal(raw, &qs)
	return qs
}

// QuestionItem is one question of an AskUserQuestion call.
type QuestionItem struct {
	Question    string `json:"question"`
	Header      string `json:"header"`
	MultiSelect bool   `json:"multiSelect"`
	Options     []struct {
		Label       string `json:"label"`
		Description string `json:"description"`
	} `json:"options"`
}

// Answer is your reply to a request.
type Answer struct {
	Allow bool `json:"allow"`
	// UpdatedInput replaces the tool's input (AskUserQuestion answers,
	// ExitPlanMode's plan).
	UpdatedInput map[string]any `json:"updated_input,omitempty"`
	// UpdatedPermissions are permission updates to apply with an allow, such
	// as "don't ask again" rules or a new permission mode.
	UpdatedPermissions []map[string]any `json:"updated_permissions,omitempty"`
	// Message tells Claude why it was denied, or what to do instead.
	Message string `json:"message,omitempty"`
	// Interrupt stops Claude after a deny.
	Interrupt bool `json:"interrupt,omitempty"`
}

// Decision is the hook output Claude Code reads for an answer.
func (a Answer) Decision() map[string]any {
	d := map[string]any{}
	if a.Allow {
		d["behavior"] = "allow"
		if a.UpdatedInput != nil {
			d["updatedInput"] = a.UpdatedInput
		}
		if len(a.UpdatedPermissions) > 0 {
			d["updatedPermissions"] = a.UpdatedPermissions
		}
	} else {
		d["behavior"] = "deny"
		if a.Message != "" {
			d["message"] = a.Message
		}
		if a.Interrupt {
			d["interrupt"] = true
		}
	}
	return map[string]any{"hookSpecificOutput": map[string]any{"hookEventName": "PermissionRequest", "decision": d}}
}

// Dir holds pending requests and their answers.
func Dir(stateDir string) string { return filepath.Join(stateDir, "asks") }

func reqPath(stateDir, id string) string { return filepath.Join(Dir(stateDir), id+".json") }
func ansPath(stateDir, id string) string { return filepath.Join(Dir(stateDir), id+".answer.json") }

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return time.Now().UTC().Format("20060102T150405") + "-" + hex.EncodeToString(b)
}

func validID(id string) bool {
	return id != "" && !strings.ContainsAny(id, `/\.`)
}

func writeJSON(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// List returns the requests waiting for an answer, oldest first. Requests
// whose hook is gone are removed.
func List(stateDir string) []Request {
	files, _ := filepath.Glob(filepath.Join(Dir(stateDir), "*.json"))
	var out []Request
	for _, f := range files {
		if strings.HasSuffix(f, ".answer.json") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var r Request
		if json.Unmarshal(b, &r) != nil || !validID(r.ID) {
			continue
		}
		if !alive(r.PID) || time.Since(r.At) > maxWait+time.Minute {
			_ = os.Remove(f)
			_ = os.Remove(ansPath(stateDir, r.ID))
			continue
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}

// Reply answers a waiting request.
func Reply(stateDir, id string, a Answer) error {
	if !validID(id) {
		return errors.New("bad request id")
	}
	if _, err := os.Stat(reqPath(stateDir, id)); err != nil {
		return errors.New("Claude no longer waits for this answer: it was answered in the terminal, or the session moved on")
	}
	return writeJSON(ansPath(stateDir, id), a)
}

// ---- the UI's heartbeat ----

// uiPath is touched every second while ember's UI is open.
func uiPath(stateDir string) string { return filepath.Join(stateDir, "ui.alive") }

// Heartbeat tells waiting hooks that ember's UI is open, so they look for
// answers more often.
func Heartbeat(stateDir string) {
	p := uiPath(stateDir)
	now := time.Now()
	if err := os.Chtimes(p, now, now); err != nil {
		_ = os.MkdirAll(stateDir, 0o700)
		_ = os.WriteFile(p, nil, 0o600)
	}
}

// UIOpen reports whether ember's UI touched its heartbeat recently.
func UIOpen(stateDir string) bool {
	fi, err := os.Stat(uiPath(stateDir))
	return err == nil && time.Since(fi.ModTime()) < uiGrace
}

const uiGrace = 5 * time.Second
