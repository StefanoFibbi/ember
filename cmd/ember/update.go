package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/term"

	"github.com/StefanoFibbi/ember/internal/hooks"
	"github.com/StefanoFibbi/ember/internal/service"
	"github.com/StefanoFibbi/ember/internal/tui"
	"github.com/StefanoFibbi/ember/internal/update"
	"github.com/StefanoFibbi/ember/internal/warm"
)

// realExe is the running binary with symlinks resolved: the file an
// upgrade replaces, and where ember judges how it was installed.
func realExe() string {
	bin, err := os.Executable()
	if err != nil {
		return ""
	}
	if r, err := filepath.EvalSymlinks(bin); err == nil {
		return r
	}
	return bin
}

// updateInfo checks for a newer release, for the session list.
func updateInfo() tui.UpdateInfo {
	r, err := update.Check(context.Background(), version)
	if err != nil || !r.Newer() {
		return tui.UpdateInfo{}
	}
	m := update.Detect(realExe())
	info := tui.UpdateInfo{Latest: r.Latest, CanUpgrade: m.CanUpgrade()}
	if info.CanUpgrade {
		info.Note = fmt.Sprintf("ember %s is out (you have %s). Press u to update.", r.Latest, version)
	} else {
		info.Note = fmt.Sprintf("ember %s is out (you have %s). To upgrade: %s", r.Latest, version, update.HowToUpgrade(realExe(), r.URL))
	}
	return info
}

func runUpdate(args []string) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	fs.Usage = func() {} // main prints ember's own help
	checkOnly := fs.Bool("check", false, "only check, don't install")
	yes := fs.Bool("y", false, "don't ask before updating")
	fs.BoolVar(yes, "yes", false, "don't ask before updating")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !update.IsRelease(version) {
		fmt.Printf("This ember was built from source (version %q), so it can't tell whether it's out of date.\n", version)
		fmt.Println("Update it with `git pull && go install ./cmd/ember`, or install a release: https://github.com/" + update.Repo + "#install")
		return nil
	}
	r, err := update.Check(context.Background(), version)
	if err != nil {
		return fmt.Errorf("couldn't reach GitHub: %w", err)
	}
	if !r.Newer() {
		fmt.Printf("ember %s is the latest release.\n", version)
		return nil
	}
	exe := realExe()
	m := update.Detect(exe)
	fmt.Printf("ember %s is out (you have %s). What's new: %s\n", r.Latest, version, r.URL)
	if !m.CanUpgrade() {
		fmt.Printf("ember was installed as a %s, so it can't update itself. To upgrade: %s\n", m, update.HowToUpgrade(exe, r.URL))
		return nil
	}
	if *checkOnly {
		fmt.Println("Run `ember update` to install it.")
		return nil
	}
	if !*yes {
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			fmt.Println("Run `ember update -y` to install it without being asked.")
			return nil
		}
		fmt.Printf("Update now (%s)? [Y/n] ", m)
		answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "" && a != "y" && a != "yes" {
			fmt.Println("Not updated.")
			return nil
		}
	}
	return upgradeNow(false)
}

// upgradeNow installs the latest release the way ember was installed and
// restarts the background warmer so it runs the new version. With reopen
// (from the session list), it then opens the new ember with the same
// arguments, and only returns if that fails to start.
func upgradeNow(reopen bool) error {
	r, err := update.Check(context.Background(), version)
	if err != nil {
		return fmt.Errorf("couldn't reach GitHub: %w", err)
	}
	exe := realExe()
	m := update.Detect(exe)
	if runtime.GOOS == "windows" && m == update.Scoop {
		// Scoop won't replace a program that is running, and this is
		// one: hand over to a new window that waits for ember to exit.
		restart := service.Installed()
		if hb, ok := warm.ReadHeartbeat(); ok && warm.Running() {
			_ = warm.StopProcess(hb.PID)
		}
		if err := scoopUpdateAfterExit(restart, reopen); err != nil {
			return err
		}
		fmt.Println("ember is updating with Scoop in a new window.")
		if reopen {
			os.Exit(0)
		}
		return nil
	}
	if err := update.Upgrade(context.Background(), m, r.Latest, exe, os.Stdout); err != nil {
		return err
	}
	fmt.Printf("ember is updated to %s.\n", r.Latest)
	restartWarmer()
	if !reopen {
		return nil
	}
	bin := exe
	if m == update.Homebrew || m == update.Scoop {
		// The old version's folder is gone: start the one on PATH.
		if p, err := exec.LookPath("ember"); err == nil {
			bin = p
		}
	}
	cmd := exec.Command(bin, os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err = cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		os.Exit(exit.ExitCode())
	}
	if err != nil {
		return fmt.Errorf("updated, but couldn't start the new ember: %w", err)
	}
	os.Exit(0)
	return nil
}

// restartWarmer makes a running background warmer pick up the new binary.
func restartWarmer() {
	if service.Supported() && service.Installed() {
		if runtime.GOOS == "windows" {
			// Windows: the warmer is a plain process, still running the
			// old binary. Stop it; installing starts the new one.
			if hb, ok := warm.ReadHeartbeat(); ok && warm.Running() {
				_ = warm.StopProcess(hb.PID)
			}
		}
		if err := installService(); err != nil {
			fmt.Fprintln(os.Stderr, "ember: couldn't restart the background warmer:", err, "(run `ember service install`)")
			return
		}
		fmt.Println("Restarted the background warmer so it runs the new version.")
		return
	}
	if warm.Running() {
		fmt.Println("A warmer is still running the old version: restart it (systemctl --user restart ember-warmer, or stop and start `ember warmer`).")
	}
}

// repairBackground points ember's hooks and background warmer at this
// ember when they run another one that is gone (say, a build from source
// you removed after installing with Homebrew), or another install when
// this is a release build. It also restarts an installed warmer that
// isn't running. It returns what it changed, one line each.
func repairBackground() []string {
	cur, err := emberBinary()
	if err != nil || cur == "" {
		return nil
	}
	stale := func(old string) bool {
		if old == "" || old == cur {
			return false
		}
		if _, err := os.Stat(old); err != nil {
			return true
		}
		return update.IsRelease(version)
	}
	var did []string
	settings := hooks.SettingsPath()
	switch {
	case hooks.Installed(settings):
		if old := hooks.InstalledBinary(settings); stale(old) {
			if _, err := hooks.Install(settings, cur); err == nil {
				did = append(did, fmt.Sprintf("Live status hooks now run %s (they ran %s).", cur, old))
			}
		}
	case hooks.Present(settings):
		// Hooks from an older ember: add the ones this version brings.
		if _, err := hooks.Install(settings, cur); err == nil {
			did = append(did, "Updated ember's hooks: you can answer Claude's prompts from ember, and type /ember 1h in Claude Code to keep that session warm. Restart sessions that were already open so they pick up the new hooks.")
		}
	}
	if service.Supported() && service.Installed() {
		old := service.Binary()
		switch {
		case stale(old):
			if runtime.GOOS == "windows" && warm.Running() {
				if hb, ok := warm.ReadHeartbeat(); ok {
					_ = warm.StopProcess(hb.PID)
				}
			}
			if err := installService(); err == nil {
				did = append(did, fmt.Sprintf("The background warmer now runs %s (it ran %s).", cur, old))
			}
		case !warm.Running():
			if err := installService(); err == nil {
				did = append(did, "Restarted the background warmer, which wasn't running.")
			}
		}
	}
	return did
}
