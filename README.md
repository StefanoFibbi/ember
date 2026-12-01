<h1 align="center">ember</h1>

<p align="center">
  <b>Keep your Claude Code sessions warm.</b><br>
  See which sessions need you, what their sub-agents did, and keep the prompt cache alive<br>
  on the ones you'll come back to, so resuming them stays cheap.
</p>

<p align="center">
  <img src="docs/demo.gif" alt="ember: the session list, a session's details, and turning on warming for 8 hours" width="900">
</p>

<p align="center">
  <a href="#install">Install</a> ·
  <a href="#first-run">First run</a> ·
  <a href="#using-ember">Using ember</a> ·
  <a href="#keeping-caches-warm">Keeping caches warm</a> ·
  <a href="#cost-report">Cost report</a> ·
  <a href="#troubleshooting">Troubleshooting</a>
</p>

---

## Why

Claude Code caches your conversation so each new message only pays a small cache-read price for everything before it. That cache expires: after **1 hour** on a Claude subscription, after **5 minutes** by default with an API key. Come back after lunch and the next message rebuilds the cache from scratch, which costs up to 40 times as much as reading it.

ember watches all your sessions in one terminal and, for the sessions you pick, sends a tiny ping just before the cache expires. Each ping costs a cache read plus a few output tokens, about $0.015 for a 75k-token session on Opus 5.5, instead of about $0.60 to rebuild it.

## Features

- **One list of every session** across all your projects, sorted by what needs you: approvals, questions, finished turns, failures.
- **Live status** through Claude Code hooks, so an approval or a finished turn shows up the moment it happens.
- **Session details**: your last prompt, Claude's last message rendered as Markdown (tables included), cache state, and the exact command to resume it.
- **Sub-agents**: see what each one was asked and what it found.
- **Cache warming per session**, for a time limit you choose (1h to 24h), with safety stops: a ping that misses the cache, an expired cache or closing ember all stop warming.
- **Cost report**: what the pings cost against the rebuilds they saved, per session.
- **Runs everywhere**: macOS, Linux and Windows, with a background warmer that starts at login on macOS and Windows.

## Install

You need three things:

| | Why | Check |
| --- | --- | --- |
| [Claude Code](https://code.claude.com/docs) | ember reads its sessions and uses it to ping them | `claude --version` |
| [Go](https://go.dev/dl/) 1.24.7 or later | to build ember (Go 1.21 or later downloads the right version by itself) | `go version` |
| Git, with access to this repository | to download the code | `git --version` |

ember works in any modern terminal. It looks best in one with true colour, such as iTerm2, Ghostty, kitty, WezTerm or Windows Terminal. macOS Terminal works too, with slightly flatter colours.

> This repository is private, so Git needs to be signed in to GitHub. The easiest way is the GitHub CLI: `gh auth login`, then `gh auth setup-git`. SSH keys work too: clone with `git@github.com:StefanoFibbi/ember.git` instead.

Pick your platform:

<details open>
<summary><b>macOS</b></summary>

**1. Install Go and Git.** With [Homebrew](https://brew.sh):

```bash
brew install go git
```

Or use the macOS installer from [go.dev/dl](https://go.dev/dl/). Git also comes with the Xcode command line tools (`xcode-select --install`).

**2. Build and install ember:**

```bash
git clone https://github.com/StefanoFibbi/ember.git
cd ember
go install ./cmd/ember
```

This puts `ember` in `~/go/bin`.

**3. Put `~/go/bin` on your PATH**, if it isn't already. For zsh, the macOS default:

```bash
echo 'export PATH="$PATH:$(go env GOPATH)/bin"' >> ~/.zshrc
source ~/.zshrc
```

**4. Run it:**

```bash
ember
```

The first run opens the [setup screen](#first-run). Turn on **Background warmer** there and macOS starts the warmer at login as a launchd agent (`dev.ember.warmer`). It logs to `~/.ember/warmer.log`.

</details>

<details>
<summary><b>Linux</b></summary>

**1. Install Go and Git.** Distribution packages are often older than Go 1.24.7, so the official build is the safest choice:

```bash
# Pick the latest version from https://go.dev/dl/ (use arm64 instead of amd64 on ARM)
curl -LO https://go.dev/dl/go1.24.7.linux-amd64.tar.gz
sudo rm -rf /usr/local/go && sudo tar -C /usr/local -xzf go1.24.7.linux-amd64.tar.gz
echo 'export PATH="$PATH:/usr/local/go/bin"' >> ~/.bashrc

sudo apt install git      # Debian, Ubuntu
sudo dnf install git      # Fedora
```

**2. Build and install ember:**

```bash
git clone https://github.com/StefanoFibbi/ember.git
cd ember
go install ./cmd/ember
```

**3. Put `~/go/bin` on your PATH** (use `~/.zshrc` if you use zsh):

```bash
echo 'export PATH="$PATH:$HOME/go/bin"' >> ~/.bashrc
source ~/.bashrc
```

**4. Run it:**

```bash
ember
```

**5. Optional: a background warmer.** ember doesn't install a background service on Linux yet. You can run `ember warmer` in a spare terminal, or let systemd run it for your user:

```bash
mkdir -p ~/.config/systemd/user
cat > ~/.config/systemd/user/ember-warmer.service <<'EOF'
[Unit]
Description=ember warmer: keeps Claude Code prompt caches warm

[Service]
ExecStart=%h/go/bin/ember warmer
Restart=on-failure
# Where claude lives: ~/.local/bin for the native installer
Environment=PATH=%h/.local/bin:/usr/local/bin:/usr/bin:/bin

[Install]
WantedBy=default.target
EOF
systemctl --user daemon-reload
systemctl --user enable --now ember-warmer
```

ember shows the warmer as running as soon as it starts. Its log is in `journalctl --user -u ember-warmer`.

</details>

<details>
<summary><b>Windows</b></summary>

**1. Install Go and Git.** In PowerShell or Windows Terminal:

```powershell
winget install GoLang.Go
winget install Git.Git
```

Or use the installers from [go.dev/dl](https://go.dev/dl/) and [git-scm.com](https://git-scm.com/download/win). Open a **new** terminal afterwards, so it picks up the new PATH.

**2. Build and install ember:**

```powershell
git clone https://github.com/StefanoFibbi/ember.git
cd ember
go install ./cmd/ember
```

This puts `ember.exe` in `%USERPROFILE%\go\bin`. The Go installer adds that folder to your PATH; if `ember` isn't found, add it under *Settings > System > About > Advanced system settings > Environment Variables*.

**3. Run it**, preferably in [Windows Terminal](https://aka.ms/terminal):

```powershell
ember
```

Turn on **Background warmer** in the setup screen and ember adds itself to your login items (the `Run` key in the registry, for your user only, no administrator rights needed). At login a console window may flash for a moment; after that the warmer runs without a window and logs to `%USERPROFILE%\.ember\warmer.log`.

Good to know on Windows:

- `~/.claude` and `~/.ember` in this README mean `%USERPROFILE%\.claude` and `%USERPROFILE%\.ember`.
- ember's hooks run `ember.exe` directly, with no shell in between, so they work whether Claude Code uses Git Bash or PowerShell.

</details>

### Installing with `go install` only

If Git can reach the repository, you can skip the clone:

```bash
go env -w GOPRIVATE=github.com/StefanoFibbi/*   # the repository is private
go install github.com/StefanoFibbi/ember/cmd/ember@latest
```

## First run

The first time you start `ember`, it opens a setup screen. Move with ↑/↓, change a value with ←/→ or Enter. Each change is saved right away.

| Setting | What it does | Recommended |
| --- | --- | --- |
| **Live status** | Adds ember's hooks to `~/.claude/settings.json`, so approvals, questions and finished turns show up instantly. Your settings file is backed up first. | on |
| **Idle compaction** | Claude Code summarises long conversations left idle for about an hour, which throws away the cache ember keeps warm. Off keeps their full history. This is a global Claude Code setting. | off |
| **Background warmer** | Runs the warmer at login, so sessions stay warm without ember open. macOS and Windows. | on |
| **Keep warm for** | The time limit highlighted first when you press `w`. | 4h |
| **Ping before expiry** | How early ember pings before the cache expires. Raise it if pings miss the cache. | 10s |
| **Minimum cache hit** | A ping that reads less than this share from the cache counts as a miss, and warming stops. | 90% |
| **Keep warm after ember closes** | No: closing ember stops all warming. Yes: sessions stay warm until their time runs out. | no |
| **Stop when Claude Code exits** | Stop warming a session as soon as you quit it in Claude Code. | no |
| **Animated logo** | The flame flickers and the word shimmers. | on |

Press `s` any time to come back here, or run `ember setup`. Sessions pick up the hooks when they start or resume.

## Using ember

The header shows how many sessions need you, whether the warmer and live status are on, and the keys for the current screen.

| Key | Session list | Session | Sub-agent |
| --- | --- | --- | --- |
| ↑/↓ or j/k | move | pick a sub-agent | |
| Enter | open the session | open the sub-agent | |
| `w` | keep warm on/off | keep warm on/off | |
| PgUp/PgDn | | scroll | scroll |
| Esc | | back | back |
| `s` / `?` | settings / help | settings / help | help (`?`) |
| `r` | refresh | | |
| `q` | quit | quit | quit |

### States

| State | Meaning |
| --- | --- |
| `!` needs approval | Claude waits for you to allow a tool call (needs live status) |
| `?` question | Claude asked you something |
| `x` failed | The turn ended with an API error (needs live status) |
| `✓` completed | Finished a turn you haven't opened in ember yet |
| `●` working | Claude is working |
| `·` idle | Finished and seen, or older than a day |
| `-` ended | The Claude Code process exited (needs live status) |

### Columns

| Column | Meaning |
| --- | --- |
| TTL | The cache lifetime, from the cache writes Claude Code actually made: `5m` if any write used 5 minutes, otherwise `1h` |
| EXPIRES IN | Time until the cache goes cold, counting ember's own pings |
| KEPT WARM | Whether ember keeps it warm, and until when |
| NEXT PING | Time until ember's next ping |

## Keeping caches warm

Select a session and press `w`. Pick how long to keep it warm with ←/→ or the keys 1 to 5 (1h, 2h, 4h, 8h or 24h) and press Enter. Press `w` again to stop. A session whose cache has already expired can't be warmed: send it a message first.

Just before the cache would expire, the warmer runs:

```
claude -p --resume <session> --fork-session --max-turns 1 "Reply with only the word: ok"
```

on a throwaway copy of the session. That request reads the whole cached conversation, which restarts the cache timer. Your conversation itself is never written to, and ember deletes the copy right after.

ember pings `lead` (default 10 seconds) before expiry, then once every TTL minus 10 seconds: every 59m50s on a 1-hour cache, every 4m50s on a 5-minute cache. While Claude is working, its own requests keep the cache warm, so ember doesn't ping.

Warming stops on its own when:

- the time limit runs out;
- a ping reads less than 90% from the cache (`min_read_share`), because a miss costs as much as a rebuild;
- the cache expired before ember could ping, for example because the warmer wasn't running;
- three pings in a row fail, or the conversation is cleared with `/clear`;
- the Claude Code process exits, if you turned on *Stop when Claude Code exits*;
- you close ember (`q`, Ctrl+C or closing the window), unless you turned on *Keep warm after ember closes*. The background warmer stays installed but has nothing to do, so it costs nothing.

**API key with a 5-minute TTL:** ember pings about every 5 minutes. For long breaks it's usually cheaper to start Claude Code with `CLAUDE_CODE_PROMPT_CACHE_TTL=1h`, so ember only pings about once an hour. The [cost report](#cost-report) shows how long warming stays cheaper than a rebuild for each session.

## Cost report

```bash
ember cost              # or: ember --cost-report
ember cost --days 30 --json
```

For each session ember kept warm:

| Column | Meaning |
| --- | --- |
| PINGS / MISSES | Pings sent, and how many missed the cache or failed |
| PING COST | What the pings cost, misses included |
| WARM RESUMES | Times you came back after the cache would have expired on its own, within one TTL of a ping that hit it |
| REBUILDS AVOIDED | For those requests, the cost of writing the cached tokens again (1.25x the input price for 5m, 2x for 1h) minus the cost of reading them |
| NET SAVED | Rebuilds avoided minus ping cost. Warming a session you never come back to only costs |

Below the table, ember shows for each session what an hour of warming costs, what one rebuild costs, and so how long warming stays the cheaper choice. For a 5-minute cache it also says how long that would be with a 1-hour cache. Prices are API list prices per model. On a Pro or Max subscription you don't pay them; read them as usage saved.

## Commands

| Command | What it does |
| --- | --- |
| `ember` | Open the terminal UI |
| `ember setup` | Open the setup screen |
| `ember ls [--json]` | Print the session list as text or JSON |
| `ember warm <id> [--for 2h]` | Keep a session warm. A unique prefix of the id is enough |
| `ember unwarm <id>` | Stop keeping a session warm |
| `ember warmer` | Run the warmer in this terminal |
| `ember service install` / `uninstall` / `status` | Run the warmer in the background, starting at login (macOS and Windows) |
| `ember cost [--json] [--days N]` | The cost report. Also `ember --cost-report` |
| `ember config` | Show the settings and where they live |
| `ember install` / `ember uninstall` | Add or remove the live status hooks |
| `ember -h`, `ember --help` | Help: commands, keys, states and columns |
| `ember --version` | The version |

`ember` and `ember ls` take `--days N` to include sessions active in the last N days (default 7).

## Configuration

Settings live in `~/.ember/config.json`. The setup screen (`s`) changes them for you; you can also edit the file.

| Key | Default | Meaning |
| --- | --- | --- |
| `max_warm` | `"4h"` | Default time limit when you press `w` |
| `lead` | `"10s"` | How long before expiry ember pings |
| `min_read_share` | `0.9` | A ping reading less than this share from the cache is a miss |
| `keep_warm_after_quit` | `false` | Keep warming after the ember window closes |
| `stop_on_exit` | `false` | Stop warming when the Claude Code process exits |
| `still_logo` | `false` | Show a still logo instead of the animation |
| `claude` | | Path to the `claude` command, if the warmer can't find it on its PATH |

Environment variables:

| Variable | Effect |
| --- | --- |
| `CLAUDE_CONFIG_DIR` | Where Claude Code keeps its settings and sessions (default `~/.claude`); ember follows it |
| `EMBER_HOME` | Where ember keeps its own files (default `~/.ember`) |
| `NO_COLOR` | Plain output with no colours or animation |

Files ember writes, all in `~/.ember`: `config.json` (settings), `warm.json` (which sessions are kept warm), `events.jsonl` (hook events), `pings.jsonl` (every ping and its cost), `warmer.log` (the background warmer's log) and `seen.json` (which finished turns you've opened).

## Updating

```bash
cd ember
git pull
go install ./cmd/ember
```

Then restart the background warmer so it runs the new version:

| Platform | Restart |
| --- | --- |
| macOS | `ember service install` |
| Linux (systemd) | `systemctl --user restart ember-warmer` |
| Windows | Windows can't replace a program that is running, so stop the warmer first: `ember service uninstall`, then `go install ./cmd/ember`, then `ember service install` |

## Uninstalling

Remove the background warmer and the hooks first, then the program and its files.

**macOS and Linux:**

```bash
ember service uninstall      # macOS: the launchd agent
systemctl --user disable --now ember-warmer && rm ~/.config/systemd/user/ember-warmer.service   # Linux, if you set it up
ember uninstall              # the hooks in ~/.claude/settings.json
rm "$(command -v ember)"
rm -rf ~/.ember
```

**Windows (PowerShell):**

```powershell
ember service uninstall
ember uninstall
Remove-Item (Get-Command ember).Source
Remove-Item -Recurse "$env:USERPROFILE\.ember"
```

If you turned idle compaction off and want it back, remove `"idleCompaction": false` from `~/.claude/settings.json` (or turn it on in ember before uninstalling).

## Troubleshooting

**`ember: command not found`**
Go's bin folder isn't on your PATH. See step 3 for your platform, then open a new terminal.

**Approvals and questions don't show up right away**
Turn on *Live status* (`s`). Hooks only reach sessions that start or resume after you turn it on, so restart or resume running sessions once.

**The warmer says it can't find `claude`**
The background warmer runs with a minimal PATH. Run `ember service install` again from a terminal where `claude` works (ember saves its path), or set `"claude"` in `~/.ember/config.json` to the output of `command -v claude` (`(Get-Command claude).Source` on Windows).

**Pings miss the cache and warming stops**
Claude Code takes a few seconds to start, and a slow start can make the ping arrive after the cache expired. Raise *Ping before expiry* (`lead`) to 15 or 30 seconds. `~/.ember/pings.jsonl` shows how much each ping read from the cache.

**The logo or lines look broken**
Your terminal's font or line spacing may draw block characters with gaps. Turn off *Animated logo*, or set `NO_COLOR=1` for plain output. For the full effect, use a terminal with true colour.

**Is a warmer running?**
`ember service status` shows whether one runs and how many sessions it keeps warm.

## How it works

- **Transcripts** in `~/.claude/projects/<project>/<session>.jsonl` give each session's title, last messages, tool calls, sub-agents (`<session>/subagents/agent-*.jsonl`) and the cache usage of every request.
- **Hooks** append Claude Code events to `~/.ember/events.jsonl`. They tell ember when a session waits for a permission, asks a question, finishes, fails or exits, which a transcript alone can't show. ember's own pings set `EMBER_INTERNAL=1`, so the hooks ignore them.
- **Cache timers** run from when the last request was sent, with the TTL Claude Code requested.
- **The warmer** sleeps until the next ping is due rather than polling, and only one warmer runs at a time.

Everything stays on your machine. ember reads Claude Code's local files, and the only requests it causes are the pings, which go through your own `claude` command and account.

## Development

```bash
go vet ./...
go test ./...
go build ./cmd/ember
```

`spike/warm-test.sh` checks by hand that pinging a forked copy of a session refreshes its cache; see the script header.
