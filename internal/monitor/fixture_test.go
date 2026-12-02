package monitor

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writeJSONL writes records as a transcript file.
func writeJSONL(t *testing.T, path string, recs ...map[string]any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, r := range recs {
		b, _ := json.Marshal(r)
		f.Write(append(b, '\n'))
	}
}

func ts(d time.Duration) string { return time.Now().Add(d).UTC().Format(time.RFC3339Nano) }

func user(uuid, parent, at string, content any) map[string]any {
	return map[string]any{"type": "user", "uuid": uuid, "parentUuid": parent, "sessionId": "s", "timestamp": at, "cwd": "/Users/ste/proj",
		"message": map[string]any{"role": "user", "content": content}}
}

func assistant(uuid, parent, at, msgID, stop string, blocks ...map[string]any) map[string]any {
	return map[string]any{"type": "assistant", "uuid": uuid, "parentUuid": parent, "sessionId": "s", "timestamp": at, "cwd": "/Users/ste/proj",
		"promptCacheRequested": "1h",
		"message": map[string]any{"id": msgID, "role": "assistant", "model": "claude-opus-5-5", "stop_reason": stop,
			"usage":   map[string]any{"input_tokens": 3, "cache_read_input_tokens": 70000, "cache_creation_input_tokens": 500, "output_tokens": 40},
			"content": blocks}}
}

func text(s string) map[string]any { return map[string]any{"type": "text", "text": s} }
func toolUse(id, name string, in map[string]any) map[string]any {
	return map[string]any{"type": "tool_use", "id": id, "name": name, "input": in}
}
func toolResult(id string) []map[string]any {
	return []map[string]any{{"type": "tool_result", "tool_use_id": id, "content": "ok"}}
}
