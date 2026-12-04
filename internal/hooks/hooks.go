// Package hooks adds and removes ember's hook entries in Claude Code's user
// settings (~/.claude/settings.json), leaving every other setting alone.
package hooks

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Events are the Claude Code hook events ember listens to.
var Events = []string{
	"SessionStart",
	"UserPromptSubmit",
	"PermissionRequest",
	"Notification",
	"PostToolUse",
	"Stop",
	"StopFailure",
	"SessionEnd",
}

// marker identifies ember's own hook commands.
const marker = " hook --ember"

// askMarker identifies ember's waiting PermissionRequest hook, which lets
// you answer Claude's prompts from ember (see package ask).
const askMarker = " hook --ember-ask"

// promptMarker identifies ember's UserPromptSubmit hook that answers the
// /ember command typed in Claude Code (see package slash). It is not
// async, so it can stop the prompt before it reaches Claude.
const promptMarker = " hook --ember-prompt"

// AskTimeout is the waiting hook's timeout in seconds. The hook itself
// gives up well before it.
var AskTimeout = 12*60*60 + 600

// SettingsPath is Claude Code's user settings file.
func SettingsPath() string {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return filepath.Join(d, "settings.json")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "settings.json")
}

// Command is the hook command line for the given ember binary.
func Command(bin string) string { return shellQuote(bin) + marker }

// execForm makes the hooks run ember directly, with no shell: "command" is
// the binary and "args" its arguments. Windows uses it, since hook commands
// there go to Git Bash or PowerShell, which quote paths differently.
var execForm = runtime.GOOS == "windows"

// hookArgs are the arguments ember's hooks run it with.
var hookArgs = []any{"hook", "--ember"}

var askArgs = []any{"hook", "--ember-ask"}

var promptArgs = []any{"hook", "--ember-prompt"}

func promptEntry(bin string) map[string]any {
	h := map[string]any{"type": "command", "command": shellQuote(bin) + promptMarker, "timeout": 10}
	if execForm {
		h["command"] = bin
		h["args"] = promptArgs
	}
	return h
}

// askEntry is the waiting hook. It is not async: Claude Code reads its
// decision. Claude Code still shows its own prompt meanwhile and takes
// whichever answer comes first.
func askEntry(bin string) map[string]any {
	h := map[string]any{"type": "command", "command": shellQuote(bin) + askMarker, "timeout": AskTimeout}
	if execForm {
		h["command"] = bin
		h["args"] = askArgs
	}
	return h
}

func entry(bin string) map[string]any {
	h := map[string]any{"type": "command", "command": Command(bin), "async": true, "timeout": 10}
	if execForm {
		h["command"] = bin
		h["args"] = hookArgs
	}
	return h
}

// Install adds ember's hooks to the settings file at path, replacing any
// earlier ember entries. It writes a timestamped backup first and returns
// the backup path ("" when the file did not exist).
func Install(path, bin string) (backup string, err error) {
	backup, err = install(path, bin)
	if err == nil {
		err = writeCommand(path, bin)
	}
	return backup, err
}

func install(path, bin string) (backup string, err error) {
	return rewrite(path, func(hooks map[string]any) {
		removeOurs(hooks)
		for _, ev := range Events {
			list, _ := hooks[ev].([]any)
			list = append(list, map[string]any{
				"hooks": []any{entry(bin)},
			})
			hooks[ev] = list
		}
		list, _ := hooks["PermissionRequest"].([]any)
		hooks["PermissionRequest"] = append(list, map[string]any{"hooks": []any{askEntry(bin)}})
		list, _ = hooks["UserPromptSubmit"].([]any)
		hooks["UserPromptSubmit"] = append(list, map[string]any{"hooks": []any{promptEntry(bin)}})
	})
}

// Uninstall removes ember's hooks from the settings file at path.
func Uninstall(path string) (backup string, err error) {
	backup, err = rewrite(path, removeOurs)
	if err == nil {
		err = removeCommand(path)
	}
	return backup, err
}

// Installed reports whether every ember hook is present in the settings file.
func Installed(path string) bool {
	settings, err := load(path)
	if err != nil {
		return false
	}
	hooks, _ := settings["hooks"].(map[string]any)
	for _, ev := range Events {
		if !hasOurs(hooks[ev]) {
			return false
		}
	}
	return hasAsk(hooks["PermissionRequest"]) && hasKind(hooks["UserPromptSubmit"], promptMarker, promptArgs) && commandOK(path)
}

// Present reports whether any of ember's hooks are in the settings file,
// even if some are missing (as after an update that added a hook).
func Present(path string) bool {
	settings, err := load(path)
	if err != nil {
		return false
	}
	hooks, _ := settings["hooks"].(map[string]any)
	for _, v := range hooks {
		if hasOurs(v) {
			return true
		}
	}
	return false
}

func hasAsk(v any) bool { return hasKind(v, askMarker, askArgs) }

// hasKind reports whether the hook groups hold one of ember's hooks of the
// given kind (its command suffix, or its arguments in exec form).
func hasKind(v any, suffix string, args []any) bool {
	groups, _ := v.([]any)
	for _, g := range groups {
		gm, _ := g.(map[string]any)
		inner, _ := gm["hooks"].([]any)
		for _, h := range inner {
			if isKind(h, suffix, args) {
				return true
			}
		}
	}
	return false
}

func isKind(h any, suffix string, want []any) bool {
	hm, _ := h.(map[string]any)
	cmd, _ := hm["command"].(string)
	if strings.HasSuffix(cmd, suffix) {
		return true
	}
	args, _ := hm["args"].([]any)
	return len(args) == 2 && args[0] == want[0] && args[1] == want[1]
}

func isAsk(h any) bool { return isKind(h, askMarker, askArgs) }

func isPrompt(h any) bool { return isKind(h, promptMarker, promptArgs) }

func rewrite(path string, edit func(map[string]any)) (string, error) {
	return rewriteSettings(path, func(settings map[string]any) {
		hooks, _ := settings["hooks"].(map[string]any)
		if hooks == nil {
			hooks = map[string]any{}
		}
		edit(hooks)
		if len(hooks) == 0 {
			delete(settings, "hooks")
		} else {
			settings["hooks"] = hooks
		}
	})
}

// SetIdleCompaction turns Claude Code's idle compaction off (adds
// "idleCompaction": false) or back to its default (removes the key). It
// backs up the settings file first, like Install.
func SetIdleCompaction(path string, off bool) (backup string, err error) {
	return rewriteSettings(path, func(settings map[string]any) {
		if off {
			settings["idleCompaction"] = false
		} else {
			delete(settings, "idleCompaction")
		}
	})
}

func rewriteSettings(path string, edit func(map[string]any)) (string, error) {
	settings, err := load(path)
	if err != nil {
		return "", err
	}
	edit(settings)

	backup := ""
	if orig, err := os.ReadFile(path); err == nil {
		backup = fmt.Sprintf("%s.ember-backup-%s", path, time.Now().Format("20060102-150405"))
		if err := os.WriteFile(backup, orig, 0o600); err != nil {
			return "", fmt.Errorf("writing backup: %w", err)
		}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(settings); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	tmp := path + ".ember-tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o600); err != nil {
		return "", err
	}
	return backup, os.Rename(tmp, path)
}

func load(path string) (map[string]any, error) {
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return map[string]any{}, nil
	}
	var settings map[string]any
	if err := json.Unmarshal(raw, &settings); err != nil {
		return nil, fmt.Errorf("%s is not valid JSON, so ember left it alone: %w", path, err)
	}
	return settings, nil
}

// removeOurs drops ember's hook commands, and any matcher groups left empty.
func removeOurs(hooks map[string]any) {
	for ev, v := range hooks {
		groups, ok := v.([]any)
		if !ok {
			continue
		}
		var keep []any
		for _, g := range groups {
			gm, ok := g.(map[string]any)
			if !ok {
				keep = append(keep, g)
				continue
			}
			inner, _ := gm["hooks"].([]any)
			var rest []any
			for _, h := range inner {
				if !isOurs(h) {
					rest = append(rest, h)
				}
			}
			if len(rest) == 0 && len(inner) > 0 {
				continue
			}
			gm["hooks"] = rest
			keep = append(keep, gm)
		}
		if len(keep) == 0 {
			delete(hooks, ev)
		} else {
			hooks[ev] = keep
		}
	}
}

func hasOurs(v any) bool {
	groups, _ := v.([]any)
	for _, g := range groups {
		gm, _ := g.(map[string]any)
		inner, _ := gm["hooks"].([]any)
		for _, h := range inner {
			if isOurs(h) {
				return true
			}
		}
	}
	return false
}

func isOurs(h any) bool {
	if isAsk(h) || isPrompt(h) {
		return true
	}
	hm, _ := h.(map[string]any)
	cmd, _ := hm["command"].(string)
	if strings.HasSuffix(cmd, marker) {
		return true
	}
	args, _ := hm["args"].([]any)
	return len(args) == 2 && args[0] == hookArgs[0] && args[1] == hookArgs[1]
}

func shellQuote(s string) string {
	if s != "" && !strings.ContainsAny(s, " '\"\\$`!*?[]{}()<>|&;#~") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// IdleCompactionOff reports whether "idleCompaction": false is set in the
// settings file. Idle compaction would summarise a warmed conversation after
// about an hour, which defeats keeping its cache warm.
func IdleCompactionOff(path string) bool {
	settings, err := load(path)
	if err != nil {
		return false
	}
	v, ok := settings["idleCompaction"].(bool)
	return ok && !v
}

// InstalledBinary is the ember binary that ember's hooks in the settings
// file at path run, or "" when there are none.
func InstalledBinary(path string) string {
	settings, err := load(path)
	if err != nil {
		return ""
	}
	hooks, _ := settings["hooks"].(map[string]any)
	for _, ev := range Events {
		groups, _ := hooks[ev].([]any)
		for _, g := range groups {
			gm, _ := g.(map[string]any)
			inner, _ := gm["hooks"].([]any)
			for _, h := range inner {
				if !isOurs(h) {
					continue
				}
				cmd, _ := h.(map[string]any)["command"].(string)
				for _, m := range []string{marker, askMarker, promptMarker} {
					if b, ok := strings.CutSuffix(cmd, m); ok {
						return shellUnquote(b)
					}
				}
				return cmd // exec form: the command is the binary
			}
		}
	}
	return ""
}

// shellUnquote undoes shellQuote.
func shellUnquote(s string) string {
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], `'\''`, "'")
	}
	return s
}
