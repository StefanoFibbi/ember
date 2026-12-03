package term

import (
	"fmt"
	"os/exec"
	"strings"
)

// The scripts take the target as their first argument, so no session data
// is ever spliced into AppleScript source.

const terminalScript = `on run argv
	set target to item 1 of argv
	tell application "Terminal"
		repeat with w in windows
			repeat with t in tabs of w
				if tty of t is target then
					set selected of t to true
					set index of w to 1
					activate
					return "ok"
				end if
			end repeat
		end repeat
	end tell
	return "missing"
end run`

const itermScript = `on run argv
	set target to item 1 of argv
	set wantID to item 2 of argv
	tell application "iTerm2"
		repeat with w in windows
			repeat with t in tabs of w
				repeat with s in sessions of t
					if (wantID is not "" and unique id of s is wantID) or (target is not "" and tty of s is target) then
						select w
						select t
						select s
						activate
						return "ok"
					end if
				end repeat
			end repeat
		end repeat
	end tell
	return "missing"
end run`

// Ghostty (1.3+) has no tty in its AppleScript dictionary, so the session
// is found by its working directory; with several tabs in the same folder,
// the first one wins.
const ghosttyScript = `on run argv
	set target to item 1 of argv
	tell application "Ghostty"
		set matches to every terminal whose working directory is target
		if (count of matches) is 0 then return "missing"
		focus (item 1 of matches)
		activate
		if (count of matches) > 1 then return "several"
	end tell
	return "ok"
end run`

func focusNative(in Info) error {
	switch in.Program {
	case "Apple_Terminal":
		return osa(terminalScript, in.TTY)
	case "iTerm.app":
		return osa(itermScript, in.TTY, in.ItermID)
	case "ghostty":
		if in.Cwd == "" {
			return activateApp(in)
		}
		err := osa(ghosttyScript, in.Cwd)
		if err != nil && strings.Contains(err.Error(), "several") {
			return nil
		}
		return err
	}
	// Anything else (VS Code, Cursor, Warp…): bring the app forward; it has
	// no way to pick the tab from outside.
	if err := activateApp(in); err != nil {
		return err
	}
	return fmt.Errorf("%w: opened %s, but it can't be told which tab", ErrUnsupported, nameOr(in, "the app"))
}

// activateApp brings the session's terminal app to the front.
func activateApp(in Info) error {
	if in.Bundle != "" {
		return run("open", "-b", in.Bundle)
	}
	return ErrUnsupported
}

func osa(script string, args ...string) error {
	cmd := exec.Command("osascript", append([]string{"-e", script}, args...)...)
	out, err := cmd.CombinedOutput()
	res := strings.TrimSpace(string(out))
	if err != nil {
		if res == "" {
			res = err.Error()
		}
		return fmt.Errorf("osascript: %s", res)
	}
	switch res {
	case "ok":
		return nil
	case "missing":
		return fmt.Errorf("the tab is gone: it was closed, or the session moved")
	case "several":
		return fmt.Errorf("several")
	}
	return nil
}

const terminalTypeScript = `on run argv
	set target to item 1 of argv
	set txt to item 2 of argv
	tell application "Terminal"
		repeat with w in windows
			repeat with t in tabs of w
				if tty of t is target then
					do script txt in t
					return "ok"
				end if
			end repeat
		end repeat
	end tell
	return "missing"
end run`

const itermTypeScript = `on run argv
	set target to item 1 of argv
	set wantID to item 2 of argv
	set txt to item 3 of argv
	tell application "iTerm2"
		repeat with w in windows
			repeat with t in tabs of w
				repeat with s in sessions of t
					if (wantID is not "" and unique id of s is wantID) or (target is not "" and tty of s is target) then
						tell s to write text txt newline no
						delay 0.15
						tell s to write text (ASCII character 13) newline no
						return "ok"
					end if
				end repeat
			end repeat
		end repeat
	end tell
	return "missing"
end run`

const ghosttyTypeScript = `on run argv
	set target to item 1 of argv
	set txt to item 2 of argv
	tell application "Ghostty"
		set matches to every terminal whose working directory is target
		if (count of matches) is 0 then return "missing"
		if (count of matches) > 1 then return "several"
		set t to item 1 of matches
		input text txt to t
		delay 0.15
		send key "enter" to t
	end tell
	return "ok"
end run`

func typeNative(in Info, text string) error {
	switch in.Program {
	case "Apple_Terminal":
		if in.TTY == "" {
			return ErrUnsupported
		}
		return osa(terminalTypeScript, in.TTY, text)
	case "iTerm.app":
		return osa(itermTypeScript, in.TTY, in.ItermID, text)
	case "ghostty":
		if in.Cwd == "" {
			return ErrUnsupported
		}
		err := osa(ghosttyTypeScript, in.Cwd, text)
		if err != nil && strings.Contains(err.Error(), "several") {
			return fmt.Errorf("several Ghostty tabs are open in %s, so ember can't tell which one to type into", in.Cwd)
		}
		return err
	}
	return ErrUnsupported
}
