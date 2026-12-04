// Command ember shows your Claude Code sessions and what each one needs
// from you. Later steps add keeping their prompt caches warm.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/StefanoFibbi/ember/internal/ask"
	"github.com/StefanoFibbi/ember/internal/events"
	"github.com/StefanoFibbi/ember/internal/hooks"
	"github.com/StefanoFibbi/ember/internal/monitor"
	"github.com/StefanoFibbi/ember/internal/service"
	"github.com/StefanoFibbi/ember/internal/slash"
	"github.com/StefanoFibbi/ember/internal/term"
	"github.com/StefanoFibbi/ember/internal/transcript"
	"github.com/StefanoFibbi/ember/internal/tui"
	"github.com/StefanoFibbi/ember/internal/update"
	"github.com/StefanoFibbi/ember/internal/warm"
)

var version = "dev"

const usage = `ember: see your Claude Code sessions, what they need from you, and keep their caches warm.

Usage:
  ember                         open the session list (terminal UI)
  ember setup                   open the setup screen (in ember, press s)
  ember ls [--json]             print the session list
  ember warm <id> [--for 2h]    keep a session's prompt cache warm (default: max_warm)
  ember unwarm <id>             stop keeping a session warm
  ember warmer                  run the warmer in this terminal
  ember service install         run the warmer in the background (macOS and Windows; starts at login)
  ember service uninstall       stop and remove the background warmer
  ember service status          show whether the background warmer runs
  ember cost [--json] [--days N]  what keeping caches warm cost and saved (also --cost-report)
  ember config                  show settings and where to change them
  ember update [--check] [-y]   update ember to the latest release (--check: only check; -y: don't ask)
  ember install | uninstall     add or remove ember's hooks in ~/.claude/settings.json and the /ember command
  ember -h | --help             this help
  ember --version

Inside Claude Code (needs ember's hooks: ember install, or Live status in the settings):
  /ember 1h           keep this session's prompt cache warm for an hour (30m, 2h, 1d...)
  /ember              the same, for max_warm
  /ember off          stop keeping it warm
  /ember status       show whether ember keeps it warm, and until when

Options for ember and ember ls:
  --days N            include sessions active in the last N days (default 7)
  --no-update-check   don't ask GitHub for a newer release on start (also: no_update_check
                      in config.json, or EMBER_NO_UPDATE_CHECK=1)

Keys in the terminal UI (the header shows the ones that work on each screen):
  up/down, j/k   move            enter   open a session or sub-agent
  w              keep warm on/off (left/right picks for how long, enter confirms)
  s              settings        ?       help: keys, states and columns
  u              update ember (when the list says a newer version is out)
  esc            back            r       refresh
  a              show or hide sessions idle for longer than hide_after (default 3d)
  q              quit (stops all warming unless keep_warm_after_quit is set)

States:
  ! needs approval   Claude waits for you to approve a tool call
  ? question         Claude asked you a question
  x failed           the last turn ended with an error
  ✓ completed        Claude finished and you haven't looked yet
  ● working          Claude is working
  · idle             nothing to do
  - ended            the Claude Code session was closed

Columns:
  TTL          how long the prompt cache lasts after each request (5m or 1h)
  EXPIRES IN   time until the cache goes cold, counting ember's pings
  KEPT WARM    whether ember keeps it warm, and until when
  NEXT PING    time until ember's next keep-warm ping
`

func main() {
	args := os.Args[1:]
	for _, a := range args {
		switch a {
		case "-h", "--help", "-help", "help":
			fmt.Print(usage)
			return
		case "--version", "-version", "version":
			fmt.Println("ember", version)
			return
		}
		if a == "--" || (len(a) > 0 && a[0] != '-' && a != args[0]) {
			break // only look at ember's own flags, not arguments like ids
		}
	}
	cmd := ""
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		cmd, args = args[0], args[1:]
	} else if len(args) > 0 && (args[0] == "--cost-report" || args[0] == "-cost-report") {
		cmd, args = "cost", args[1:]
	}
	var err error
	switch cmd {
	case "":
		err = runTUI(args, false)
	case "setup", "settings":
		err = runTUI(args, true)
	case "ls", "list":
		err = runList(args)
	case "install":
		err = runInstall()
	case "uninstall":
		err = runUninstall()
	case "warm":
		err = runWarm(args)
	case "unwarm":
		err = runUnwarm(args)
	case "warmer":
		err = runWarmer(args)
	case "service":
		err = runService(args)
	case "cost", "cost-report":
		err = runCost(args)
	case "config":
		err = runConfig()
	case "update", "upgrade", "check-update":
		err = runUpdate(args)
	case "hook":
		if len(args) > 0 && args[0] == "--ember-ask" {
			// Waits for your answer in ember's UI; prints nothing otherwise.
			ask.Wait(events.Dir(), os.Stdin, os.Stdout)
			return
		}
		if len(args) > 0 && args[0] == "--ember-prompt" {
			// Answers "/ember 1h" typed in Claude Code; prints nothing otherwise.
			slash.Hook(os.Stdin, os.Stdout)
			return
		}
		// Called by Claude Code. Never fail: a hook error must not disturb a session.
		ev, _ := events.RecordEvent(os.Stdin)
		recordTerminal(ev)
		return
	case "slash":
		// What the /ember command file has Claude run in a session that
		// doesn't run ember's hook yet: ember slash <session-id> [1h|off|status]
		if len(args) == 0 {
			err = fmt.Errorf("usage: ember slash <session-id> [1h | off | status]")
			break
		}
		in := strings.Join(args[1:], " ")
		msg := slash.Run(args[0], "", in, time.Now())
		slash.Log("command", args[0], in, msg)
		fmt.Println(msg)
	case "version", "--version":
		fmt.Println("ember", version)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", cmd, usage)
		os.Exit(2)
	}
	if errors.Is(err, flag.ErrHelp) {
		fmt.Print(usage)
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "ember:", err)
		os.Exit(1)
	}
}

func monitorFlags(name string, args []string) (*monitor.Monitor, *flag.FlagSet, *bool, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.Usage = func() {} // main prints ember's own help
	days := fs.Int("days", 7, "include sessions active in the last N days")
	asJSON := fs.Bool("json", false, "print JSON")
	fs.Bool("no-update-check", false, "don't check for a newer release")
	if err := fs.Parse(args); err != nil {
		return nil, nil, nil, err
	}
	return monitor.New(monitor.Options{MaxAge: time.Duration(*days) * 24 * time.Hour}), fs, asJSON, nil
}

func runTUI(args []string, setup bool) error {
	mon, fs, _, err := monitorFlags("ember", args)
	if err != nil {
		return err
	}
	checkUpdates := !update.Disabled() && update.IsRelease(version)
	if f := fs.Lookup("no-update-check"); f != nil && f.Value.String() == "true" {
		checkUpdates = false
	}
	repaired := repairBackground()
	settings := hooks.SettingsPath()
	tui.InitMarkdown()
	act := tui.Actions{
		HooksInstalled:    func() bool { return hooks.Installed(settings) },
		IdleCompactionOff: func() bool { return hooks.IdleCompactionOff(settings) },
		SetHooks: func(on bool) error {
			if on {
				bin, err := emberBinary()
				if err != nil {
					return err
				}
				_, err = hooks.Install(settings, bin)
				return err
			}
			_, err := hooks.Uninstall(settings)
			return err
		},
		SetIdleCompaction: func(off bool) error {
			_, err := hooks.SetIdleCompaction(settings, off)
			return err
		},
		ServiceSupported: service.Supported(),
		ServiceInstalled: service.Installed,
		SetService: func(on bool) error {
			if on {
				return installService()
			}
			return uninstallService()
		},
	}
	if checkUpdates {
		act.CheckUpdate = updateInfo
	}
	act.Version = shownVersion()
	model := tui.New(mon, act)
	if len(repaired) > 0 {
		model = model.WithNotice(strings.Join(repaired, " "))
	}
	if cfg, _ := warm.LoadConfig(); !cfg.SetupDone || setup {
		model = model.Setup()
	}
	p := tea.NewProgram(model, tea.WithAltScreen(), tea.WithMouseCellMotion())
	// Closing the terminal window sends SIGHUP (SIGTERM on Windows): quit
	// cleanly so warming still stops.
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP, syscall.SIGTERM)
	go func() {
		if _, ok := <-hup; ok {
			p.Quit()
		}
	}()
	final, err := p.Run()
	signal.Stop(hup)
	close(hup)
	if fm, ok := final.(tui.Model); ok && err == nil && fm.WantsUpdate() {
		// Warming carries on: the updated ember opens straight away.
		uerr := upgradeNow(true)
		if uerr == nil {
			return nil
		}
		fmt.Fprintln(os.Stderr, "ember: update failed:", uerr)
	}
	if cfg, _ := warm.LoadConfig(); !cfg.KeepWarmAfterQuit {
		if n, serr := (&warm.Store{}).DisableAll("ember was closed"); serr != nil {
			fmt.Fprintln(os.Stderr, "ember: couldn't stop warming:", serr)
		} else if n > 0 {
			fmt.Printf("Stopped keeping %d session(s) warm. Set keep_warm_after_quit in %s to keep them warm after ember closes.\n", n, filepath.Join(events.Dir(), "config.json"))
		}
	}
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
	bin, err := emberBinary()
	if err != nil {
		return err
	}
	path := hooks.SettingsPath()
	backup, err := hooks.Install(path, bin)
	if err != nil {
		return err
	}
	fmt.Printf("Added ember's hooks to %s.\n", path)
	fmt.Printf("Added the /ember command (%s): type /ember 1h in Claude Code to keep that session warm.\n", hooks.CommandPath(path))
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
	fmt.Printf("Removed ember's hooks and the /ember command from %s.\n", filepath.Dir(path))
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

// resolveSession accepts a full session id or a unique prefix of one.
func resolveSession(arg string) (*monitor.Session, error) {
	sessions, err := monitor.New(monitor.Options{}).Scan()
	if err != nil {
		return nil, err
	}
	var found *monitor.Session
	for _, s := range sessions {
		if s.ID == arg {
			return s, nil
		}
		if len(arg) >= 4 && len(s.ID) > len(arg) && s.ID[:len(arg)] == arg {
			if found != nil {
				return nil, fmt.Errorf("%q matches more than one session", arg)
			}
			found = s
		}
	}
	if found == nil {
		return nil, fmt.Errorf("no recent session matches %q (see `ember ls`)", arg)
	}
	return found, nil
}

func runWarm(args []string) error {
	fs := flag.NewFlagSet("warm", flag.ContinueOnError)
	fs.Usage = func() {} // main prints ember's own help
	dur := fs.Duration("for", 0, "how long to keep it warm (default: max_warm from config)")
	id := ""
	if len(args) > 0 && args[0] != "" && args[0][0] != '-' {
		id, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if id == "" && fs.NArg() > 0 {
		id = fs.Arg(0)
	}
	if id == "" {
		return fmt.Errorf("usage: ember warm <session-id> [--for 2h]")
	}
	s, err := resolveSession(id)
	if err != nil {
		return err
	}
	cfg, _ := warm.LoadConfig()
	d := time.Duration(cfg.MaxWarm)
	if *dur > 0 {
		d = *dur
	}
	if err := (&warm.Store{}).Enable(s.ID, d); err != nil {
		return err
	}
	fmt.Printf("Keeping %q warm until %s.\n", s.Title, time.Now().Add(d).Format("15:04"))
	if !warm.Running() {
		fmt.Println("The warmer isn't running yet: start it with `ember service install`, or `ember warmer` in another terminal.")
	}
	return nil
}

func runUnwarm(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: ember unwarm <session-id>")
	}
	id := args[0]
	if s, err := resolveSession(id); err == nil {
		id = s.ID
	}
	if err := (&warm.Store{}).Disable(id); err != nil {
		return err
	}
	fmt.Println("Stopped warming", id)
	return nil
}

func runWarmer(args []string) error {
	fs := flag.NewFlagSet("warmer", flag.ContinueOnError)
	background := fs.Bool("background", false, "run without a terminal, logging to "+service.LogPath())
	if err := fs.Parse(args); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger := log.New(os.Stderr, "", log.LstdFlags)
	if *background {
		// Started at login (Windows): let go of the console window, and log
		// to a file instead.
		detachConsole()
		if err := os.MkdirAll(events.Dir(), 0o700); err != nil {
			return err
		}
		f, err := os.OpenFile(service.LogPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return err
		}
		defer f.Close()
		logger.SetOutput(f)
	}
	cfg, err := warm.LoadConfig()
	if err != nil {
		logger.Printf("config: %v (using defaults)", err)
	}
	claude := cfg.Claude
	if claude == "" {
		claude, _ = exec.LookPath("claude")
	}
	if claude == "" {
		return fmt.Errorf("can't find the claude command; set \"claude\" in %s", filepath.Join(events.Dir(), "config.json"))
	}
	logger.Printf("ember warmer started (claude: %s, max warm %s)", claude, time.Duration(cfg.MaxWarm))
	w := &warm.Warmer{
		Store:   &warm.Store{},
		Monitor: monitor.New(monitor.Options{}),
		Ping: func(ctx context.Context, _, cwd, id, ttl string) (warm.PingResult, error) {
			return warm.ClaudePing(ctx, claude, cwd, id, ttl)
		},
		Log: logger,
	}
	err = w.Run(ctx, 20*time.Second)
	if err != nil && *background {
		logger.Printf("ember warmer stopped: %v", err)
	}
	return err
}

func runService(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: ember service install|uninstall|status")
	}
	switch args[0] {
	case "install":
		if err := installService(); err != nil {
			return err
		}
		fmt.Printf("The warmer now runs in the background and starts at login.\nLog: %s\nStop it with `ember service uninstall`.\n", service.LogPath())
	case "uninstall":
		if err := uninstallService(); err != nil {
			return err
		}
		fmt.Println("Stopped and removed the background warmer.")
	case "status":
		for _, line := range repairBackground() {
			fmt.Println(line)
		}
		hb, ok := warm.ReadHeartbeat()
		switch {
		case warm.Running():
			fmt.Printf("Running (pid %d), keeping %d session(s) warm.\n", hb.PID, hb.Warming)
		case ok:
			fmt.Printf("Not running. Last seen %s.\n", hb.At.Format(time.RFC1123))
		default:
			fmt.Println("Not running.")
		}
		fmt.Println("Installed as a background service:", service.Installed())
		if b := service.Binary(); b != "" {
			fmt.Println("It runs:", b)
		}
		fmt.Println("Log:", service.LogPath())
	default:
		return fmt.Errorf("usage: ember service install|uninstall|status")
	}
	return nil
}

func runConfig() error {
	cfg, err := warm.LoadConfig()
	if err != nil {
		fmt.Println("warning:", err)
	}
	raw, _ := json.MarshalIndent(cfg, "", "  ")
	fmt.Println(string(raw))
	fmt.Printf("\nChange these in ember (press s), or edit %s. Durations look like \"4h\", \"90s\" or \"3d\".\n", filepath.Join(events.Dir(), "config.json"))
	fmt.Println("max_warm: how long a session stays warm after you turn warming on.")
	fmt.Println("lead: how long before the cache expires ember pings (default 10s). Claude Code needs a few seconds to start, so a lead that's too short makes pings miss.")
	fmt.Println("min_read_share: a ping that reads less than this share from the cache stops warming.")
	fmt.Println("stop_on_exit: stop warming when the Claude Code process for the session exits.")
	fmt.Println("keep_warm_after_quit: keep sessions warm after you close ember (default false: closing ember stops all warming).")
	fmt.Println("logo: how the header's logo is drawn: animated, still or hidden. hide_flame: show only the word, without the flame. (Older logo settings are read into these.)")
	fmt.Println("hide_after: hide sessions whose last activity is older than this (default 3d; \"0s\" never hides). Sessions kept warm or waiting on you always show; press a in ember to show hidden ones.")
	fmt.Println("no_update_check: don't ask GitHub for a newer ember when it starts (default false: ember checks, in the background).")
	if !hooks.IdleCompactionOff(hooks.SettingsPath()) {
		fmt.Println("\nTip: Claude Code compacts long conversations after about an hour idle. Add \"idleCompaction\": false to ~/.claude/settings.json so warmed sessions keep their full history.")
	}
	return nil
}

func runCost(args []string) error {
	fs := flag.NewFlagSet("cost", flag.ContinueOnError)
	fs.Usage = func() {} // main prints ember's own help
	asJSON := fs.Bool("json", false, "print JSON")
	days := fs.Int("days", 0, "only pings from the last N days (default: all)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	pings, err := warm.ReadPingLog()
	if err != nil {
		return err
	}
	if *days > 0 {
		cut := time.Now().AddDate(0, 0, -*days)
		kept := pings[:0]
		for _, p := range pings {
			if p.At.After(cut) {
				kept = append(kept, p)
			}
		}
		pings = kept
	}
	convs := map[string]*transcript.Conversation{}
	for _, p := range pings {
		if _, done := convs[p.SessionID]; done {
			continue
		}
		convs[p.SessionID] = nil
		matches, _ := filepath.Glob(filepath.Join(monitor.ProjectsDir(), "*", p.SessionID+".jsonl"))
		if len(matches) > 0 {
			if c, perr := transcript.ParseFile(matches[0]); perr == nil {
				convs[p.SessionID] = c
			}
		}
	}
	cfg, _ := warm.LoadConfig()
	rows := warm.CostReport(pings, convs, cfg.MinReadShare)
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(rows)
	}
	if len(rows) == 0 {
		fmt.Println("ember hasn't kept any session warm yet, so there is nothing to report.")
		return nil
	}
	var t warm.SessionCost
	estimated := false
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "SESSION\tPINGS\tMISSES\tPING COST\tPER PING\tWARM RESUMES\tREBUILDS AVOIDED\tNET SAVED\t")
	for _, r := range rows {
		title := r.Title
		if title == "" {
			title = r.SessionID
		}
		mark := ""
		if r.Estimated {
			mark, estimated = "*", true
		}
		fmt.Fprintf(tw, "%s\t%d\t%d\t%s\t%s\t%d\t%s\t%s%s\t\n", clip(title, 44), r.Pings, r.Misses, usd(r.PingCost), perPing(r.PingCost, r.Pings), r.Resumes, usd(r.Avoided), signedUSD(r.Net), mark)
		t.Pings += r.Pings
		t.Misses += r.Misses
		t.PingCost += r.PingCost
		t.Resumes += r.Resumes
		t.Avoided += r.Avoided
		t.Net += r.Net
	}
	fmt.Fprintf(tw, "Total\t%d\t%d\t%s\t%s\t%d\t%s\t%s\t\n", t.Pings, t.Misses, usd(t.PingCost), perPing(t.PingCost, t.Pings), t.Resumes, usd(t.Avoided), signedUSD(t.Net))
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Println()
	fmt.Println("MISSES are pings that failed or read too little from the cache (each one pays for a rebuild).")
	fmt.Println("PING COST is what ember's pings cost. A WARM RESUME is when you came back to a session after its cache")
	fmt.Println("would have expired, but ember had kept it warm. REBUILDS AVOIDED is what re-caching that context would")
	fmt.Println("have cost on those resumes. NET SAVED = rebuilds avoided - ping cost.")
	fmt.Println("Prices are API list prices. On a Claude subscription (Pro/Max) you don't pay these; they show the usage saved.")
	corrected := 0
	for _, r := range rows {
		corrected += r.Corrected
	}
	if corrected > 0 {
		fmt.Printf("%d ping cost(s) were logged with the session's earlier spend included (before ember fixed that) and were recomputed from their tokens.\n", corrected)
	}
	fmt.Println()
	fmt.Println("Is warming worth it? Pings cost a little every interval; a rebuild costs once, when you come back to a cold cache.")
	for _, r := range rows {
		if r.HourlyPingCost == 0 {
			continue
		}
		title := r.Title
		if title == "" {
			title = r.SessionID
		}
		fmt.Printf("- %s (%s cache, %s tokens): pings cost about %s an hour, a rebuild about %s, so warming pays off if you come back within about %s.",
			clip(title, 44), r.TTL, kTok(r.Context), usd(r.HourlyPingCost), usd(r.RebuildUSD), roughDur(r.BreakEven))
		if r.TTL == "5m" && r.BreakEven1h > r.BreakEven {
			fmt.Printf(" With a 1h cache (CLAUDE_CODE_PROMPT_CACHE_TTL=1h) that would be about %s.", roughDur(r.BreakEven1h))
		}
		fmt.Println()
	}
	if t.Misses > 0 {
		fmt.Printf("%d ping(s) missed the cache or failed; their cost is included.\n", t.Misses)
	}
	if estimated {
		fmt.Println("* model price unknown to ember: estimated with Claude Opus 5.5 prices.")
	}
	return nil
}

func usd(v float64) string { return fmt.Sprintf("$%.2f", v) }

func kTok(n int) string {
	if n >= 1000 {
		return fmt.Sprintf("%dk", (n+500)/1000)
	}
	return fmt.Sprintf("%d", n)
}

// roughDur formats a duration like "2h", "45m" or "1.6 days".
func roughDur(d time.Duration) string {
	switch {
	case d >= 48*time.Hour:
		return fmt.Sprintf("%.1f days", d.Hours()/24)
	case d >= 2*time.Hour:
		return fmt.Sprintf("%.0fh", d.Hours())
	case d >= time.Hour:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
}

func perPing(cost float64, n int) string {
	if n == 0 {
		return "-"
	}
	return fmt.Sprintf("$%.3f", cost/float64(n))
}

func signedUSD(v float64) string {
	if v < 0 {
		return fmt.Sprintf("-$%.2f", -v)
	}
	return fmt.Sprintf("+$%.2f", v)
}

// emberBinary is the path of the running ember binary, symlinks resolved,
// for hooks and the background service to run. A package manager keeps
// each version in its own folder and deletes it on upgrade, so for those
// it returns the stable link the package manager puts on PATH instead.
func emberBinary() (string, error) {
	bin, err := os.Executable()
	if err != nil {
		return "", err
	}
	resolved := bin
	if r, err := filepath.EvalSymlinks(bin); err == nil {
		resolved = r
	}
	return stableBinary(bin, resolved, exec.LookPath), nil
}

// stableBinary picks the path that survives upgrades: see emberBinary.
func stableBinary(bin, resolved string, lookPath func(string) (string, error)) string {
	slash := strings.ReplaceAll(resolved, `\`, "/")
	versioned := strings.Contains(slash, "/Caskroom/") || strings.Contains(slash, "/Cellar/")
	if !versioned {
		// Scoop: ...\scoop\apps\ember\<version>\ember.exe -> ...\current\ember.exe
		parts := strings.Split(slash, "/")
		if n := len(parts); n >= 5 && strings.EqualFold(parts[n-5], "scoop") && strings.EqualFold(parts[n-4], "apps") && parts[n-2] != "current" {
			parts[n-2] = "current"
			return filepath.FromSlash(strings.Join(parts, "/"))
		}
		return resolved
	}
	if p, err := lookPath("ember"); err == nil {
		// The link on PATH, if it leads into the package manager's
		// versioned folders too (after an upgrade, to the new version).
		if r, err := filepath.EvalSymlinks(p); err == nil {
			rs := strings.ReplaceAll(r, `\`, "/")
			if r == resolved || strings.Contains(rs, "/Caskroom/") || strings.Contains(rs, "/Cellar/") {
				return p
			}
		}
	}
	if bin != resolved {
		return bin
	}
	return resolved
}

// installService installs and starts the background warmer.
func installService() error {
	bin, err := emberBinary()
	if err != nil {
		return err
	}
	claude, err := exec.LookPath("claude")
	if err != nil {
		return fmt.Errorf("can't find the claude command on your PATH")
	}
	// Remember where claude lives: launchd starts with a minimal PATH.
	cfg, _ := warm.LoadConfig()
	cfg.Claude = claude
	if err := warm.SaveConfig(cfg); err != nil {
		return err
	}
	return service.Install(bin, filepath.Dir(claude))
}

// uninstallService removes the background warmer. launchd stops it on
// macOS; on Windows, ember stops the warmer the login item started.
func uninstallService() error {
	wasInstalled := service.Installed()
	if err := service.Uninstall(); err != nil {
		return err
	}
	if runtime.GOOS == "windows" && wasInstalled && warm.Running() {
		if hb, ok := warm.ReadHeartbeat(); ok {
			return warm.StopProcess(hb.PID)
		}
	}
	return nil
}

// recordTerminal notes which terminal tab a session runs in, so the UI can
// switch to it. It runs when a session starts, and once for sessions that
// started before ember's hooks were installed.
func recordTerminal(ev events.Event) {
	if ev.SessionID == "" || ev.AgentID != "" {
		return
	}
	if ev.HookEventName != "SessionStart" && term.Known(events.Dir(), ev.SessionID) {
		return
	}
	_ = term.Save(events.Dir(), ev.SessionID, term.Capture(ev.Cwd))
}
