package term

import "testing"

func TestCaptureReadsTerminalVariables(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "iTerm.app")
	t.Setenv("ITERM_SESSION_ID", "w0t1p0:ABC-123")
	t.Setenv("TMUX", "/tmp/tmux-501/default,1234,0")
	t.Setenv("TMUX_PANE", "%7")
	t.Setenv("CLAUDE_JOB_DIR", "/Users/ste/.claude/jobs/7c5dcf5d")
	in := Capture("/work")
	if in.ItermID != "ABC-123" || in.TmuxSocket != "/tmp/tmux-501/default" || in.TmuxPane != "%7" || in.Job != "7c5dcf5d" || in.Cwd != "/work" {
		t.Errorf("Capture = %+v", in)
	}
}

func TestSaveLoad(t *testing.T) {
	dir := t.TempDir()
	want := Info{Program: "Apple_Terminal", TTY: "/dev/ttys003"}
	if err := Save(dir, "s1", want); err != nil {
		t.Fatal(err)
	}
	got, ok := Load(dir, "s1")
	if !ok || got.TTY != want.TTY || !Known(dir, "s1") {
		t.Errorf("Load = %+v %v", got, ok)
	}
	if err := Save(dir, "../evil", want); err == nil {
		t.Error("saved a session id with a path in it")
	}
	if got.Where() != "ttys003 in Terminal" {
		t.Errorf("Where = %q", got.Where())
	}
}
