package hooks

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
)

// commandMarker is in every command file ember writes, so ember never
// replaces or removes an /ember command of your own.
const commandMarker = "<!-- ember-command:"

// CommandPath is the Claude Code command file behind /ember, next to the
// settings file at settingsPath.
func CommandPath(settingsPath string) string {
	return filepath.Join(filepath.Dir(settingsPath), "commands", "ember.md")
}

// commandBody is the /ember command. ember's UserPromptSubmit hook answers
// it before Claude sees it; the text is for a session that doesn't run the
// hook yet, where Claude runs ember instead.
func commandBody(bin string) string {
	q := shellQuote(bin)
	if runtime.GOOS == "windows" {
		q = `"` + bin + `"`
	}
	return `---
description: Keep this session's prompt cache warm with ember (/ember 1h, /ember off, /ember status)
argument-hint: "[1h | off | status]"
disable-model-invocation: true
---
` + commandMarker + " written by `ember install`, removed by `ember uninstall` -->" + `
ember normally answers this command itself, before it reaches you. It didn't this time, most likely because this session started before ember's hook was installed.

Run this exact command with the Bash tool and reply with its output only, in one line:

` + "`" + q + ` slash ${CLAUDE_SESSION_ID} $ARGUMENTS` + "`\n"
}

// foreignCommand reports whether the command file exists and isn't ember's.
func foreignCommand(settingsPath string) bool {
	raw, err := os.ReadFile(CommandPath(settingsPath))
	return err == nil && !bytes.Contains(raw, []byte(commandMarker))
}

func writeCommand(settingsPath, bin string) error {
	if foreignCommand(settingsPath) {
		return nil
	}
	p := CommandPath(settingsPath)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(commandBody(bin)), 0o600)
}

func removeCommand(settingsPath string) error {
	if foreignCommand(settingsPath) {
		return nil
	}
	if err := os.Remove(CommandPath(settingsPath)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// commandOK reports whether /ember exists in Claude Code: ember's command
// file is there, or one of your own that ember leaves alone.
func commandOK(settingsPath string) bool {
	_, err := os.Stat(CommandPath(settingsPath))
	return err == nil
}
