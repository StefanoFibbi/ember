package term

import (
	"fmt"
	"os/exec"
	"strings"
)

// Focus brings the session's tab to the front. It returns ErrUnsupported
// (possibly wrapped) when ember doesn't know how to reach the terminal.
func Focus(in Info) error {
	// Multiplexers first: the pane lives inside whatever terminal runs them.
	if in.TmuxPane != "" {
		if err := focusTmux(in); err != nil {
			return err
		}
		// Bring the terminal showing tmux forward too, where we can.
		_ = activateApp(in)
		return nil
	}
	if in.WeztermPane != "" {
		if err := run("wezterm", "cli", "activate-pane", "--pane-id", in.WeztermPane); err != nil {
			return err
		}
		_ = activateApp(in)
		return nil
	}
	if in.KittyWindow != "" {
		args := []string{"@"}
		if in.KittyListen != "" {
			args = append(args, "--to", in.KittyListen)
		}
		args = append(args, "focus-window", "--match", "id:"+in.KittyWindow)
		if err := run("kitty", args...); err != nil {
			return fmt.Errorf("%w (kitty needs allow_remote_control and listen_on set)", err)
		}
		_ = activateApp(in)
		return nil
	}
	return focusNative(in)
}

func focusTmux(in Info) error {
	tmux := func(args ...string) error {
		if in.TmuxSocket != "" {
			args = append([]string{"-S", in.TmuxSocket}, args...)
		}
		return run("tmux", args...)
	}
	// switch-client moves an attached client to the pane's session; it
	// fails harmlessly when the pane is already in the client's session.
	_ = tmux("switch-client", "-t", in.TmuxPane)
	if err := tmux("select-window", "-t", in.TmuxPane); err != nil {
		return err
	}
	return tmux("select-pane", "-t", in.TmuxPane)
}

func run(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("%s: %s", name, msg)
	}
	return nil
}
