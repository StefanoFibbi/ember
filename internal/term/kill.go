package term

import "errors"

// ErrGone means the session's Claude Code process is no longer running.
var ErrGone = errors.New("its Claude Code process is no longer running")

// ErrBackground means the session runs in the background (claude --bg),
// which ember can't end itself.
var ErrBackground = errors.New("background sessions can't be ended from ember: open it with o, then type /exit")
