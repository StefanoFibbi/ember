//go:build !windows

package term

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestTerminateRefuses(t *testing.T) {
	if err := Terminate(Info{}); !errors.Is(err, ErrUnsupported) {
		t.Errorf("no pid: got %v", err)
	}
	if err := Terminate(Info{PID: 123, Job: "abc"}); !errors.Is(err, ErrBackground) {
		t.Errorf("background: got %v", err)
	}
	// A pid that isn't claude (as after pid reuse) is never signalled.
	cmd := exec.Command("sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Skip(err)
	}
	defer cmd.Process.Kill()
	if err := Terminate(Info{PID: cmd.Process.Pid}); !errors.Is(err, ErrGone) {
		t.Errorf("not claude: got %v", err)
	}
	if !alive(cmd.Process.Pid) {
		t.Error("a non-claude process was killed")
	}
}

func TestTerminateEndsClaude(t *testing.T) {
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip(err)
	}
	// A process whose command line says claude.
	fake := filepath.Join(t.TempDir(), "claude")
	if err := os.Symlink(sleep, fake); err != nil {
		t.Skip(err)
	}
	cmd := exec.Command(fake, "60")
	if err := cmd.Start(); err != nil {
		t.Skip(err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }() // reap it, so it doesn't linger as a zombie
	if err := Terminate(Info{PID: cmd.Process.Pid}); err != nil {
		cmd.Process.Kill()
		t.Fatal(err)
	}
	<-done
}
