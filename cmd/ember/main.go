// Command ember shows your Claude Code sessions and what each one needs
// from you. Later steps add keeping their prompt caches warm.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"text/tabwriter"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/StefanoFibbi/ember/internal/events"
	"github.com/StefanoFibbi/ember/internal/hooks"
	"github.com/StefanoFibbi/ember/internal/monitor"
	"github.com/StefanoFibbi/ember/internal/tui"
)

var version = "dev"

const usage = `ember: see your Claude Code sessions and what they need from you.

Usage:
  ember               open the session list (terminal UI)
  ember ls [--json]   print the session list
  ember install       add ember's hooks to ~/.claude/settings.json (live status)
  ember uninstall     remove ember's hooks
  ember version

Options for ember and ember ls:
  --days N            include sessions active in the last N days (default 7)
`

func main() {
	args := os.Args[1:]
	cmd := ""
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "":
		err = runTUI(args)
	case "ls", "list":
		err = runList(args)
	case "install":
		err = runInstall()
	case "uninstall":
		err = runUninstall()
	case "hook":
		// Called by Claude Code. Never fail: a hook error must not disturb a session.
		_ = events.Record(os.Stdin)
		return
	case "version", "--version":
		fmt.Println("ember", version)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", cmd, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "ember:", err)
		os.Exit(1)
	}
}

func monitorFlags(name string, args []string) (*monitor.Monitor, *flag.FlagSet, *bool, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	days := fs.Int("days", 7, "include sessions active in the last N days")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return nil, nil, nil, err
	}
	return monitor.New(monitor.Options{MaxAge: time.Duration(*days) * 24 * time.Hour}), fs, asJSON, nil
}

func runTUI(args []string) error {
	mon, _, _, err := monitorFlags("ember", args)
	if err != nil {
		return err
	}
	p := tea.NewProgram(tui.New(mon, hooks.Installed(hooks.SettingsPath())), tea.WithAltScreen(), tea.WithMouseCellMotion())
	_, err = p.Run()
	return err
}

type jsonSession struct {
	ID             string    `json:"id"`
	Title          string    `json:"title"`
	Project        string    `json:"project"`
	State          string    `json:"state"`
	NeedsYou       bool      `json:"needs_you"`
	Detail         string    `json:"detail,omitempty"`
	LastActive     time.Time `json:"last_active"`
	Model          string    `json:"model,omitempty"`
	CacheTTL       string    `json:"cache_ttl,omitempty"`
	CacheExpiresAt time.Time `json:"cache_expires_at,omitempty"`
	ContextTokens  int       `json:"context_tokens"`
	Subagents      int       `json:"subagents"`
	Transcript     string    `json:"transcript"`
}

func runList(args []string) error {
	mon, _, asJSON, err := monitorFlags("ls", args)
	if err != nil {
		return err
	}
	sessions, err := mon.Scan()
	if err != nil {
		return err
	}
	if *asJSON {
		out := make([]jsonSession, 0, len(sessions))
		for _, s := range sessions {
			out = append(out, jsonSession{
				ID: s.ID, Title: s.Title, Project: s.Project, State: s.State.String(),
				NeedsYou: s.State.NeedsYou(), Detail: s.Detail, LastActive: s.LastActive(),
				Model: s.Conv.Model, CacheTTL: s.Conv.CacheTTL, CacheExpiresAt: s.Conv.CacheExpiresAt(),
				ContextTokens: s.Conv.LastUsage.Context(), Subagents: len(s.Subagents), Transcript: s.Conv.Path,
			})
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(out)
	}
	now := time.Now()
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "STATE\tSESSION\tPROJECT\tACTIVE\tAGENTS\tID")
	for _, s := range sessions {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\t%s\n", s.State, clip(s.Title, 50), filepath.Base(s.Project),
			monitor.Ago(now, s.LastActive()), len(s.Subagents), s.ID)
	}
	return tw.Flush()
}

func runInstall() error {
	bin, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(bin); err == nil {
		bin = resolved
	}
	path := hooks.SettingsPath()
	backup, err := hooks.Install(path, bin)
	if err != nil {
		return err
	}
	fmt.Printf("Added ember's hooks to %s.\n", path)
	if backup != "" {
		fmt.Printf("Your previous settings are saved at %s.\n", backup)
	}
	fmt.Println("Sessions you start or resume from now on report their status to ember. Undo with `ember uninstall`.")
	return nil
}

func runUninstall() error {
	path := hooks.SettingsPath()
	backup, err := hooks.Uninstall(path)
	if err != nil {
		return err
	}
	fmt.Printf("Removed ember's hooks from %s.\n", path)
	if backup != "" {
		fmt.Printf("Your previous settings are saved at %s.\n", backup)
	}
	return nil
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
