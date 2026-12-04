//go:build !windows

package term

import (
	"errors"
	"os"
	"os/exec"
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

// TestHelperClaude is not a real test: TestTerminateEndsClaude runs the test
// binary with it as a stand-in claude process, which blocks until signalled.
func TestHelperClaude(t *testing.T) {
	if os.Getenv("EMBER_FAKE_CLAUDE") != "1" {
		t.Skip("helper process")
	}
	select {}
}

func TestTerminateEndsClaude(t *testing.T) {
	// A process whose command line says claude. It re-runs this test binary
	// rather than a symlink named claude, since multicall coreutils (uutils)
	// dispatch on argv[0] and wouldn't start under that name.
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperClaude$", "--", "claude")
	cmd.Env = append(os.Environ(), "EMBER_FAKE_CLAUDE=1")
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
