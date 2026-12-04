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
  <a href="#what-ember-saves">What ember saves</a> ·
  <a href="#troubleshooting">Troubleshooting</a>
</p>

---

## Why

Claude Code caches your conversation so each new message only pays a small cache-read price for everything before it. That cache expires: after **1 hour** on a Claude subscription, after **5 minutes** by default with an API key. Come back after lunch and the next message rebuilds the cache from scratch, which costs up to 40 times as much as reading it.

ember watches all your sessions in one terminal and, for the sessions you pick, sends a tiny ping just before the cache expires. Each ping costs a cache read plus a few output tokens, about $0.015 for a 75k-token session on Opus 5.5, instead of about $0.60 to rebuild it.

## Features

- **One list of every session** across all your projects, sorted by what needs you: approvals, questions, finished turns, failures.
- **Live status** through Claude Code hooks, so an approval or a finished turn shows up the moment it happens.
- **Answer Claude without leaving ember**: approve or deny a tool call, answer Claude's questions, accept a plan or send it back with feedback, and send your next prompt. Claude Code still shows its own prompt in the terminal, and whichever you answer first wins.
- **Jump to the session's tab**: ember selects the tab and brings its window forward in Terminal, iTerm2, Ghostty (1.3+), tmux, WezTerm and kitty. Background sessions (`claude --bg`) open right inside ember.
- **A chat page per session**: the whole conversation (tool calls on one line each, reasoning folded away), whatever Claude is asking with its options right under it, and a box to type your reply.
- **Session details**: your last prompt, Claude's last message rendered as Markdown (tables included), cache state, and the exact command to resume it.
- **Sub-agents**: see what each one was asked and what it found.
- **`/ember 1h` inside Claude Code** keeps the session you are in warm for an hour, without opening ember.
- **Cache warming per session**, for a time limit you choose (1h to 24h), with safety stops: a ping that misses the cache, an expired cache or closing ember all stop warming.
- **Cost report**: what the pings cost against the rebuilds they saved, per session.
- **Runs everywhere**: macOS, Linux and Windows, with a background warmer that starts at login on macOS and Windows.

## Install

You need [Claude Code](https://code.claude.com/docs) (`claude --version`). ember is a single program with no other dependencies: you don't need Go.

ember works in any modern terminal. It looks best in one with true colour, such as iTerm2, Ghostty, kitty, WezTerm or Windows Terminal. macOS Terminal works too, with slightly flatter colours.

### macOS and Linux: Homebrew

```bash
brew install stefanofibbi/tap/ember
ember
```

The first run opens the [setup screen](#first-run). On macOS, turn on **Background warmer** there and the warmer starts at login as a launchd agent (`dev.ember.warmer`), logging to `~/.ember/warmer.log`. On Linux, see [a background warmer on Linux](#a-background-warmer-on-linux).

### Windows: Scoop

```powershell
scoop bucket add ember https://github.com/StefanoFibbi/homebrew-tap
scoop install ember
ember
```

Turn on **Background warmer** in the setup screen and ember adds itself to your login items (the `Run` key in the registry, for your user only, no administrator rights needed). At login a console window may flash for a moment; after that the warmer runs without a window and logs to `%USERPROFILE%\.ember\warmer.log`.

Good to know on Windows:

- `~/.claude` and `~/.ember` in this README mean `%USERPROFILE%\.claude` and `%USERPROFILE%\.ember`.
- ember's hooks run `ember.exe` directly, with no shell in between, so they work whether Claude Code uses Git Bash or PowerShell.

### Without a package manager

Every [release](https://github.com/StefanoFibbi/ember/releases/latest) has ready-made downloads for macOS, Linux and Windows (Intel/AMD and ARM):

| File | For |
| --- | --- |
| `ember_<version>_darwin_arm64.tar.gz` / `_darwin_amd64` | macOS (Apple silicon / Intel) |
| `ember_<version>_linux_amd64.tar.gz` / `_linux_arm64` | Linux, any distribution |
| `ember_<version>_linux_amd64.deb` / `.rpm` | Debian, Ubuntu / Fedora, RHEL: `sudo apt install ./ember_*.deb` or `sudo dnf install ./ember_*.rpm` |
| `ember_<version>_windows_amd64.zip` / `_windows_arm64` | Windows |

Unpack the archive and put `ember` (`ember.exe` on Windows) in a folder on your PATH, such as `/usr/local/bin` or `~/.local/bin`. On macOS, a file downloaded with a browser is blocked the first time you run it because ember isn't signed by Apple yet; clear that with `xattr -d com.apple.quarantine ember` (Homebrew does this for you). `checksums.txt` lists each file's SHA-256.

### A background warmer on Linux

ember doesn't install a background service on Linux yet. You can run `ember warmer` in a spare terminal, or let systemd run it for your user. Set `ExecStart` to where ember is (`command -v ember` shows it):

```bash
mkdir -p ~/.config/systemd/user
cat > ~/.config/systemd/user/ember-warmer.service <<'EOF'
[Unit]
Description=ember warmer: keeps Claude Code prompt caches warm

[Service]
ExecStart=/home/linuxbrew/.linuxbrew/bin/ember warmer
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

### Building from source

Only needed to work on ember, or for a version that isn't released yet. You need [Go](https://go.dev/dl/) 1.24.7 or later (Go 1.21 or later downloads the right version by itself) and Git.

<details>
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

For a background warmer, see [a background warmer on Linux](#a-background-warmer-on-linux), with `ExecStart=%h/go/bin/ember warmer`.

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

</details>

#### Installing with `go install` only

You can also skip the clone:

```bash
go install github.com/StefanoFibbi/ember/cmd/ember@latest
```

A build from source reports its version as `dev` and doesn't check for updates.

## First run

The first time you start `ember`, it opens a setup screen. Move with ↑/↓, change a value with ←/→ or Enter. Each change is saved right away.

| Setting | What it does | Recommended |
| --- | --- | --- |
| **Live status** | Adds ember's hooks to `~/.claude/settings.json`, so approvals, questions and finished turns show up instantly, and the [`/ember` command](#from-inside-claude-code-ember-1h) to Claude Code. Your settings file is backed up first. | on |
| **Idle compaction** | Claude Code summarises long conversations left idle for about an hour, which throws away the cache ember keeps warm. Off keeps their full history. This is a global Claude Code setting. | off |
| **Background warmer** | Runs the warmer at login, so sessions stay warm without ember open. macOS and Windows. | on |
| **Keep warm for** | The time limit highlighted first when you press `w`. | 4h |
| **Ping before expiry** | How early ember pings before the cache expires. Raise it if pings miss the cache. | 10s |
| **Minimum cache hit** | A ping that reads less than this share from the cache counts as a miss, and warming stops. | 90% |
| **Keep warm after ember closes** | No: closing ember stops all warming. Yes: sessions stay warm until their time runs out. | no |
| **Stop when Claude Code exits** | Stop warming a session as soon as you quit it in Claude Code. | no |
| **Logo** | Animated: the flame flickers and the word shimmers. Still: the same logo, not moving. Hidden: no logo, for more room in the header. | animated |
| **Flame** | Show: the flame sits next to the word and follows *Logo*. Hidden: only the word "ember" shows. | show |
| **Hide sessions idle for** | Sessions whose last activity is older than this are left out of the list (12h, 1d, 3d, 7d or never). Sessions kept warm or waiting on you always show; press `a` to show the hidden ones. | 3d |
| **Show ended sessions** | No: sessions whose Claude Code process exited are left out of the list, like old ones; press `a` to show them. Sessions kept warm always show. Needs live status. | yes |
| **Check for updates** | When ember starts, ask GitHub in the background whether a newer release is out. See [Updating](#updating). | on |

Press `s` any time to come back here, or run `ember setup`. Sessions pick up the hooks when they start or resume.

## Using ember

The header shows how many sessions need you, whether the warmer and live status are on, and the keys for the current screen.

| Key | Session list | Chat | Details / sub-agent |
| --- | --- | --- | --- |
| ↑/↓ or j/k | move | choose an answer, or scroll | pick a sub-agent |
| Enter | open the chat | send what you typed, or the chosen answer | open the sub-agent |
| ←/→ or Tab | | move between Claude's questions and Submit | |
| typing | | your reply | |
| `o` / `ctrl+o` | switch to its tab | switch to its tab (`ctrl+o`) | |
| `w` / `ctrl+w` | keep warm on/off | keep warm on/off (`ctrl+w`) | keep warm on/off |
| `d` / `ctrl+d` | details | details and sub-agents (`ctrl+d`) | |
| `x` | end an idle session | | end the session (details) |
| `ctrl+t` | | show tool input and output | |
| PgUp/PgDn | | scroll | scroll |
| Esc | | clear the box, then back | back |
| `s` / `?` | settings / help | | help (`?`) |
| `ctrl+r` | refresh | | |
| `a` | show or hide old (and ended) sessions | | |
| `u` | update ember, when a newer version is out | | |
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

Press `x` on an idle or completed session to end it: ember asks you to confirm, then quits its Claude Code process (as closing its tab would) and the row turns `-` ended. Resume it later with `claude --resume`. ember needs live status to know the session's process (it learns it the first time the session does something), and it can't end background sessions (`claude --bg`) or sessions on Windows yet.

A 🔥 after the state marks a session ember is keeping warm right now: warming is on for it, the warmer is running, and the session isn't working.

### Columns

| Column | Meaning |
| --- | --- |
| TTL | The cache lifetime, from the cache writes Claude Code actually made: `5m` if any write used 5 minutes, otherwise `1h` |
| EXPIRES IN | Time until the cache goes cold, counting ember's own pings |
| KEPT WARM | Whether ember keeps it warm, and until when |
| NEXT PING | Time until ember's next ping |

## Keeping caches warm

Select a session and press `w`. Pick how long to keep it warm with ←/→ or the keys 1 to 5 (1h, 2h, 4h, 8h or 24h) and press Enter. Press `w` again to stop. A session whose cache has already expired can't be warmed: send it a message first.

### From inside Claude Code: `/ember 1h`

You don't have to switch to ember. In any Claude Code session, type:

| Command | What it does |
| --- | --- |
| `/ember 1h` | Keep this session's cache warm for an hour. Any length works: `30m`, `2h`, `1h30m`, `1d`, and a bare number is hours (`/ember 3`) |
| `/ember` | The same, for your **max warm** time (4h by default) |
| `/ember off` | Stop keeping it warm |
| `/ember status` | Whether ember keeps it warm, until when, and what the pings cost so far |

Claude Code answers on the spot, for example `ember keeps this session's cache warm for 1h, until 16:30.`, under a line saying the prompt was blocked by a hook. That is how it should look: ember's hook handles the command and stops it before it reaches Claude, so it uses no tokens and leaves nothing in the conversation.

It works with ember open or closed, as long as a warmer runs (the **Background warmer** setting, or `ember warmer`); the answer tells you when none does. The session shows as kept warm in ember's list like any other.

`/ember` comes with **Live status**: turning it on (or `ember install`) adds the hook and the command file `~/.claude/commands/ember.md`. Sessions that were already open pick it up when you restart or resume them. Until then `/ember` still works there, but Claude runs it as a shell command and asks you to approve it.

### What a ping is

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

## What ember saves

These projections come from a simple model, not from measurements of your own use. `ember cost` shows what warming actually saved you.

### One break

What coming back after a break costs on top of a warm resume, for a 100k-token session on Claude Opus 5.5:

<p align="center">
  <img src="docs/savings-subscription.svg" alt="1-hour cache: without ember a break over 1 hour costs a $0.78 rebuild; with ember each hour of break costs one $0.02 ping, $0.09 for 4 hours" width="760">
</p>

With a 1-hour cache (every Claude subscription, or an API key with `CLAUDE_CODE_PROMPT_CACHE_TTL=1h`), a rebuild costs as much as about 34 pings, so warming stays cheaper for any break up to ember's 24-hour limit.

<p align="center">
  <img src="docs/savings-api-key.svg" alt="5-minute cache: without ember any break over 5 minutes costs a $0.48 rebuild; with ember pings cost about $0.27 an hour and pass the rebuild after 1h46m" width="760">
</p>

With the 5-minute cache an API key uses by default, ember pings every 4m50s, which adds up to about $0.27 an hour. Warming wins for breaks shorter than about 1h45m; for longer ones, a rebuild or a 1-hour TTL is cheaper.

### A month

One session over 20 working days, each with breaks of 20m, 20m, 45m and 1h30m kept warm, and one night that isn't, because ember was closed or its time limit ran out. Only the cost of the breaks is counted, not the work itself.

<p align="center">
  <img src="docs/savings-monthly-cost.svg" alt="Monthly cost of breaks: subscription $31 without ember and $16 with; API key 5m $48 and $25; API key with 1h TTL $49 and $34" width="760">
</p>

<p align="center">
  <img src="docs/savings-monthly-tokens.svg" alt="Tokens rebuilt per month: subscription 4M without ember and 2M with; API key 5m 10M and 2M; API key with 1h TTL 4M and 2M" width="760">
</p>

| Setup | Without ember | With ember | Saved | Tokens rebuilt (without / with) | Pings a day | Tokens read by pings |
| --- | --- | --- | --- | --- | --- | --- |
| Subscription (1h) | $31 | $16 | $15 (49%) | 4M / 2M | 1 | 2M |
| API key (5m) | $48 | $25 | $23 (48%) | 10M / 2M | 35 | 70M |
| API key (1h TTL) | $49 | $34 | $15 (31%) | 4M / 2M | 1 | 2M |

The remaining 2M tokens with ember are the morning rebuild after each night. The pings read many tokens, but a cache read costs 1/25 of a 5-minute cache write and 1/40 of a 1-hour one on Opus 5.5. Costs and tokens grow in proportion to the session's size and the number of sessions you keep warm.

On a subscription you don't pay these prices: read them as usage of your plan's limits, priced at API rates.

### Assumptions

- **Prices:** Claude Opus 5.5 API list prices per million tokens: $4 input, $0.20 cache read, $5 cache write with a 5-minute TTL (1.25x input), $8 with a 1-hour TTL (2x), $20 output. They are the prices `ember cost` uses.
- **Session:** 100k tokens cached. A cold resume writes all of them again; a warm one reads them. The charts show the difference, $0.78 with a 1-hour TTL and $0.48 with 5 minutes.
- **Ping:** a cache read of the whole session plus about 300 new tokens written and 20 output tokens, about $0.022. That matches the $0.015 to $0.02 measured for a 75k-token session on Max.
- **Timing:** ember pings 10 seconds before the cache expires, then every TTL minus 10 seconds, as described in [Keeping caches warm](#keeping-caches-warm). Every ping is assumed to hit the cache.
- **1-hour TTL on an API key:** makes every normal cache write cost 2x instead of 1.25x. The monthly figures count 300k tokens of normal writes a day, which adds $0.90 a day with or without ember.
- **Untested:** warming has been measured on a Max subscription. The API-key numbers follow the same pricing but haven't been measured yet.

The charts and these numbers come from [`tools/savingscharts`](tools/savingscharts/main.go). Change its constants and run `go run ./tools/savingscharts` to redraw them for your own sessions.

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
| `ember update [--check] [-y]` | Update ember to the latest release. `--check` only checks; `-y` doesn't ask first |
| `ember install` / `ember uninstall` | Add or remove the live status hooks and the `/ember` command |
| `ember -h`, `ember --help` | Help: commands, keys, states and columns |
| `ember --version` | The version |

`ember` and `ember ls` take `--days N` to include sessions active in the last N days (default 7). In `ember`, sessions idle for over 3 days are then hidden too (`hide_after`, or **Hide sessions idle for** in the settings); press `a` to show them. `ember` also takes `--no-update-check` to skip the update check once.

## Configuration

Settings live in `~/.ember/config.json`. The setup screen (`s`) changes them for you; you can also edit the file. Durations look like `"90s"`, `"4h"` or `"3d"`.

| Key | Default | Meaning |
| --- | --- | --- |
| `max_warm` | `"4h"` | Default time limit when you press `w` |
| `lead` | `"10s"` | How long before expiry ember pings |
| `min_read_share` | `0.9` | A ping reading less than this share from the cache is a miss |
| `keep_warm_after_quit` | `false` | Keep warming after the ember window closes |
| `stop_on_exit` | `false` | Stop warming when the Claude Code process exits |
| `logo` | `"animated"` | The header's logo: `"animated"`, `"still"` or `"hidden"` |
| `hide_flame` | `false` | Leave the flame out and show only the word (it follows `logo`) |
| `hide_after` | `"3d"` | Hide sessions whose last activity is older than this (`"12h"`, `"1d"`, `"7d"`…; `"0s"` never hides). A session started a week ago but active 30 minutes ago still shows. Sessions being kept warm or waiting on you always show. Press `a` to show hidden ones |
| `no_update_check` | `false` | Don't check GitHub for a newer ember when it starts |
| `claude` | | Path to the `claude` command, if the warmer can't find it on its PATH |

Environment variables:

| Variable | Effect |
| --- | --- |
| `CLAUDE_CONFIG_DIR` | Where Claude Code keeps its settings and sessions (default `~/.claude`); ember follows it |
| `EMBER_HOME` | Where ember keeps its own files (default `~/.ember`) |
| `NO_COLOR` | Plain output with no colours or animation |
| `EMBER_NO_UPDATE_CHECK` | Set to `1` to never check for updates |

Files ember writes, all in `~/.ember`: `config.json` (settings), `warm.json` (which sessions are kept warm), `events.jsonl` (hook events), `pings.jsonl` (every ping and its cost), `warmer.log` (the background warmer's log), `update.json` (the last update check) and `seen.json` (which finished turns you've opened).

## Updating

Each time it starts, ember asks GitHub whether a newer release is out. The check runs in the background with a 3-second limit, so it never slows ember down or fails when you're offline, and it sends nothing about you or your sessions. When there is one, the session list shows:

```
ember v0.3.0 is out (you have 0.2.0). Press u to update.
```

**From the session list:** press `u`, then `y`. ember closes, updates, restarts the background warmer and opens again. Sessions you keep warm stay warm.

**From the command line:**

```bash
ember update            # asks, then updates
ember update -y         # updates without asking
ember update --check    # only checks
```

ember updates itself the way you installed it:

| Installed with | What `ember update` does |
| --- | --- |
| Homebrew | Runs `brew upgrade stefanofibbi/tap/ember` |
| Scoop | Runs `scoop update ember` in a new window, once ember has closed (Scoop can't replace a program that is running) |
| A downloaded archive | Downloads the new release for your platform, checks it against `checksums.txt` and replaces the `ember` file. If the folder needs admin rights, run it with `sudo` |
| .deb / .rpm | Can't update itself: download the new package and install it the same way |
| Built from source | Can't tell its version: `git pull && go install ./cmd/ember` |

Afterwards ember restarts the background warmer (macOS and Windows) so it runs the new version. With the systemd warmer on Linux, run `systemctl --user restart ember-warmer`.

Turn the check off in the settings (`s`, **Check for updates**), with `"no_update_check": true` in `~/.ember/config.json`, or with `EMBER_NO_UPDATE_CHECK=1`.

ember's hooks and background warmer point at Homebrew's or Scoop's stable link to ember, not at the versioned folder, so they keep working after an upgrade. If you set them up with an ember built from source and then switch to Homebrew or Scoop, turn **Live status** and **Background warmer** off and on again in the settings once.

## Uninstalling

Remove the background warmer and the hooks first, then the program and its files.

**macOS and Linux:**

```bash
ember service uninstall      # macOS: the launchd agent
systemctl --user disable --now ember-warmer && rm ~/.config/systemd/user/ember-warmer.service   # Linux, if you set it up
ember uninstall              # the hooks in ~/.claude/settings.json and the /ember command
rm "$(command -v ember)"     # or: brew uninstall ember
rm -rf ~/.ember
```

**Windows (PowerShell):**

```powershell
ember service uninstall
ember uninstall
Remove-Item (Get-Command ember).Source      # or: scoop uninstall ember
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
Your terminal's font or line spacing may draw block characters with gaps. Set *Logo* to still or hidden, or set `NO_COLOR=1` for plain output. For the full effect, use a terminal with true colour.

**Is a warmer running?**
`ember service status` shows whether one runs and how many sessions it keeps warm.

### Replying from ember

Press Enter on a session to open its chat: the whole conversation, and at the bottom a box to type in.

- **When Claude has finished**, type your next prompt and press Enter. ember types it into the session's tab and presses Return. In a terminal ember can't type into, it sends the prompt to the session's inbox instead (Claude Code 2.1.224 or later), where Claude reads it as a message from another session.
- **When Claude asks something**, the question, plan or tool call shows under the conversation with its options. Pick one with ↑/↓ and Enter, or its number, or just type to answer in your own words: a custom answer to a question, what Claude should do instead of a tool call, or what to change in a plan. When Claude asks several questions at once, a tab bar shows them like Claude Code does: ←/→ (or Tab) moves between them, you can go back and change an answer, and the last tab reviews your answers before you submit them.

ember can answer prompts that appear while it is open: its hook only waits while ember's window is open, and stops waiting as soon as you answer in the terminal. Press `ctrl+o` to switch to the session's tab instead.

On macOS, the first time ember switches tabs or types into Terminal, iTerm2 or Ghostty, macOS may ask whether your terminal can control that app. Allow it, or switching and typing won't work.

## How it works

- **Transcripts** in `~/.claude/projects/<project>/<session>.jsonl` give each session's title, last messages, tool calls, sub-agents (`<session>/subagents/agent-*.jsonl`) and the cache usage of every request.
- **Hooks** append Claude Code events to `~/.ember/events.jsonl`. They tell ember when a session waits for a permission, asks a question, finishes, fails or exits, which a transcript alone can't show. ember's own pings set `EMBER_INTERNAL=1`, so the hooks ignore them.
- **Answering** uses a second `PermissionRequest` hook (`ember hook --ember-ask`) that is not async. It writes the request to `~/.ember/asks/` and waits for your answer there, which it passes back to Claude Code as the hook's decision. It keeps waiting while ember is closed, so you can open ember later and answer there. That never holds a session up, because Claude Code shows the same prompt in the terminal at once and takes whichever answer comes first; the hook stops as soon as the prompt is answered in the terminal or the session ends.
- **`/ember`** is a third hook, on `UserPromptSubmit` (`ember hook --ember-prompt`), also not async. For a prompt that is the `/ember` command it updates `~/.ember/warm.json` and blocks the prompt with its answer as the reason; for every other prompt it prints nothing. The command file `~/.claude/commands/ember.md` exists so Claude Code knows the command (an unknown one never reaches the hooks), and tells Claude to run `ember slash <session> <arguments>` in a session that doesn't run the hook yet. ember never replaces or removes an `ember.md` it didn't write.
- **Tabs**: when a session starts, the hook notes its terminal (tty, tmux, WezTerm or kitty pane, background-session id) in `~/.ember/terms/`.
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

## Releasing

Push a version tag and GitHub Actions does the rest:

```bash
git tag v0.1.0
git push origin v0.1.0
```

`.github/workflows/release.yml` runs only on `v*` tags. It runs the tests, builds ember for macOS, Linux and Windows with [GoReleaser](https://goreleaser.com) (`.goreleaser.yaml`), publishes a GitHub release with the archives, `.deb`/`.rpm` packages and checksums, and updates the Homebrew cask and Scoop manifest in [StefanoFibbi/homebrew-tap](https://github.com/StefanoFibbi/homebrew-tap). The tag sets the version that `ember --version` prints and the update check compares.

One-time setup:

1. Create a **public** repository named `homebrew-tap` under StefanoFibbi, with a README so it has a `main` branch.
2. Create a [fine-grained personal access token](https://github.com/settings/personal-access-tokens/new) with access to only `StefanoFibbi/homebrew-tap` and the permission **Contents: Read and write**.
3. Add it to this repository as an Actions secret named `HOMEBREW_TAP_TOKEN` (*Settings > Secrets and variables > Actions > New repository secret*).

Try a release locally without publishing anything: `goreleaser release --snapshot --clean` (the files land in `dist/`).
