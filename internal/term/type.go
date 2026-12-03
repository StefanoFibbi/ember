package term

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
)

// Sent says how a prompt reached the session.
type Sent int

const (
	Typed   Sent = iota // typed into the session's tab, like you typing it
	Message             // sent to the session's inbox as a message from another session
)

// Type sends a prompt to the session: it types text into the session's tab
// and presses Return, where the terminal allows that, and otherwise posts
// it to the session's message inbox (Claude Code 2.1.224+), where it reads
// as a message from another session rather than from you.
//
// Only use it while the session waits for a prompt: typed into an open
// dialog, the keys would pick its options.
func Type(in Info, text string) (Sent, error) {
	text = strings.Join(strings.Fields(strings.ReplaceAll(text, "\r", " ")), " ")
	if text == "" {
		return Typed, errors.New("nothing to send")
	}
	err := typeText(in, text)
	if err == nil {
		return Typed, nil
	}
	if !errors.Is(err, ErrUnsupported) {
		return Typed, err
	}
	if in.Socket == "" {
		return Typed, fmt.Errorf("%w: ember can't type into %s, and the session has no message inbox (Claude Code 2.1.224 or later has one)", ErrUnsupported, nameOr(in, "this terminal"))
	}
	return Message, SendMessage(in, text)
}

func typeText(in Info, text string) error {
	switch {
	case in.TmuxPane != "":
		tmux := func(args ...string) error {
			if in.TmuxSocket != "" {
				args = append([]string{"-S", in.TmuxSocket}, args...)
			}
			return run("tmux", args...)
		}
		if err := tmux("send-keys", "-t", in.TmuxPane, "-l", text); err != nil {
			return err
		}
		// Return on its own, so Claude Code doesn't read it as part of a paste.
		time.Sleep(150 * time.Millisecond)
		return tmux("send-keys", "-t", in.TmuxPane, "Enter")
	case in.WeztermPane != "":
		if err := run("wezterm", "cli", "send-text", "--pane-id", in.WeztermPane, "--no-paste", text); err != nil {
			return err
		}
		time.Sleep(150 * time.Millisecond)
		return run("wezterm", "cli", "send-text", "--pane-id", in.WeztermPane, "--no-paste", "\r")
	case in.KittyWindow != "":
		base := []string{"@"}
		if in.KittyListen != "" {
			base = append(base, "--to", in.KittyListen)
		}
		if err := run("kitty", append(base, "send-text", "--match", "id:"+in.KittyWindow, text)...); err != nil {
			return err
		}
		time.Sleep(150 * time.Millisecond)
		return run("kitty", append(base, "send-text", "--match", "id:"+in.KittyWindow, "\r")...)
	}
	return typeNative(in, text)
}

// SendMessage posts text to the session's inbox socket. Claude reads it as
// a message from another session: it can't approve anything, and slash
// commands in it don't run.
func SendMessage(in Info, text string) error {
	network := "unix"
	if strings.HasPrefix(in.Socket, `\\.\pipe\`) {
		return fmt.Errorf("%w: messages to Windows sessions aren't supported yet", ErrUnsupported)
	}
	conn, err := net.DialTimeout(network, in.Socket, 3*time.Second)
	if err != nil {
		return fmt.Errorf("the session's inbox isn't answering (is the session still open?): %w", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	enc := json.NewEncoder(conn)
	if in.Token != "" {
		if err := enc.Encode(map[string]string{"type": "auth", "token": in.Token}); err != nil {
			return err
		}
	}
	return enc.Encode(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": text}})
}
