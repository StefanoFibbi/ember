# ember

See your Claude Code sessions in one place: which ones need you, what their sub-agents did, and whether their prompt cache is still warm. Pick the sessions you'll come back to, and ember keeps their caches warm while you're away, for a time limit you set.

## Install (from source)

Needs Go 1.24 or later.

```bash
git clone https://github.com/StefanoFibbi/ember && cd ember
go install ./cmd/ember   # puts ember in $(go env GOPATH)/bin
ember           # first run: a setup screen, then your sessions; press w on one to keep it warm
```

The setup screen turns on live status (ember's hooks in `~/.claude/settings.json`), the background warmer (macOS and Windows, starts at login) and the warming defaults. Press `s` in ember to change them later. The same things are available as commands: `ember install` / `ember uninstall` for the hooks, `ember service install` / `uninstall` for the warmer. Changing Claude Code's settings backs up the file first and only touches ember's own hook entries and `idleCompaction`. Sessions pick up the hooks when they start or resume.

### Windows

ember runs in Windows Terminal, PowerShell or cmd (Go 1.24 or later; `go install` puts `ember.exe` in `%USERPROFILE%\go\bin`). Everything works as on macOS, with a few differences:

- Paths like `~/.claude` and `~/.ember` mean `%USERPROFILE%\.claude` and `%USERPROFILE%\.ember`.
- The hooks run `ember.exe` directly, with no shell in between, so they work whether Claude Code uses Git Bash or PowerShell.
- The background warmer is a login item for your user (no administrator rights needed). At login a console window may flash for a moment while it starts; after that it runs without a window and logs to `%USERPROFILE%\.ember\warmer.log`. Turning it off removes the login item and stops the warmer.

## Commands

| Command | What it does |
| --- | --- |
| `ember` | Terminal UI. Enter opens a session, Enter on a sub-agent opens its work, Esc goes back, `s` opens settings, `?` shows every key, state and column. The header shows an animated flame logo (turn the animation off in settings), the sessions that need you, whether the warmer and live status are on, and the keys for the current screen. The first time, it opens a setup screen. |
| `ember setup` | Open the setup screen again. |
| `ember ls [--json]` | The same list as plain text or JSON. |
| `ember install` / `ember uninstall` | Add or remove the hooks that give live status. |
| `ember warm <id> [--for 2h]` / `ember unwarm <id>` | Keep a session warm, or stop. A unique prefix of the id is enough. |
| `ember warmer` | Run the warmer in this terminal. |
| `ember service install` / `uninstall` / `status` | Run the warmer in the background, starting at login: a launchd agent on macOS, a login item (the registry's Run key) on Windows. |
| `ember cost [--json] [--days N]` | What keeping caches warm cost and saved. Also `ember --cost-report`. |
| `ember config` | Show the warmer's settings. |
| `--days N` | Include sessions active in the last N days (default 7). |

## How it knows what a session needs

- **Transcripts** in `~/.claude/projects/<project>/<session>.jsonl` give the title, last messages, tool calls, sub-agents (`<session>/subagents/agent-*.jsonl`) and the cache usage of the last request.
- **Hooks** (after `ember install`) append Claude Code events to `~/.ember/events.jsonl`. They tell ember when a session waits for a permission, asks a question, finishes, fails or exits, which a transcript alone can't show.
- A finished turn shows as **completed** until you open it in ember, then as **idle**.
- **Cache** shows time left before the prompt cache expires. The timer runs from when the last request was sent, using the TTL Claude Code requested (1h on a subscription, 5m by default with an API key).

## States

| State | Meaning |
| --- | --- |
| needs approval | Waiting for you to allow a tool (needs hooks) |
| question | Claude asked you something |
| failed | The turn ended with an API error (needs hooks) |
| completed | Finished a turn you haven't opened yet |
| working | Claude is working |
| idle | Finished and seen, or older than a day |
| ended | The Claude Code process exited (needs hooks) |

## Keeping caches warm

A cache entry expires after its TTL (1 hour on a Claude subscription, 5 minutes by default with an API key) unless a request reads it. For each session you mark as warm, the warmer waits until the cache is about to expire, then runs

```
claude -p --resume <session> --fork-session --max-turns 1 "Reply with only the word: ok"
```

on a throwaway copy of the session. That request reads the whole cached conversation, which restarts the cache timer, and costs a cache read plus a few output tokens: about $0.015 for a 75k-token session on Opus 5.5, against about $0.60 to rebuild it. Your conversation itself is never written to, and ember deletes the copy right after.

Pressing `w` asks how long to keep the session warm: 1h, 2h, 4h, 8h or 24h. Move with ←/→ (it starts on `max_warm`, default 4h) and press Enter; Esc cancels. Pressing `w` again turns warming off, and you can turn it back on later while the cache is still warm. A session whose cache has already expired can't be warmed: send it a message first.

The list shows, for every session:

| Column | Meaning |
| --- | --- |
| TTL | The session's cache lifetime, taken from the cache writes Claude Code actually made (`5m` if any write used 5 minutes, otherwise `1h`) |
| EXPIRES IN | Time until the cache goes cold, counting ember's own pings |
| KEPT WARM | Whether ember keeps it warm, and until when |
| NEXT PING | Time until ember's next ping |

Ember pings `lead` (default 10 seconds) before the cache would expire, then again one TTL minus 10 seconds later: every 59m50s on a 1-hour cache, every 4m50s on a 5-minute cache. The warmer sleeps until exactly that moment rather than polling.

Warming stops on its own when:

- the max warm time runs out (`max_warm`, default 4h),
- a ping reads less than 90% from the cache (`min_read_share`), because a miss costs as much as a rebuild. With a 10-second lead this can happen if Claude Code is slow to start; raise `lead` in the config if it does,
- the cache expired before ember could ping (for example the warmer wasn't running),
- three pings in a row fail, or the conversation is cleared with `/clear`,
- the Claude Code process exits, if you set `stop_on_exit`,
- you close ember (`q`, Ctrl+C or closing the terminal window). The background service stays installed but has nothing to do, so it costs nothing. Set `keep_warm_after_quit` to `true` to keep sessions warm after ember closes.

While Claude is working, its own requests keep the cache warm, so ember doesn't ping.

Settings live in `~/.ember/config.json` (`ember config` shows them). Pings are logged to `~/.ember/pings.jsonl`, and the background warmer logs to `~/.ember/warmer.log`.

**Idle compaction:** Claude Code compacts long conversations (200k+ tokens) after about an hour idle on the 1-hour TTL, replacing the history with a summary. That defeats warming, so if you warm long sessions, add `"idleCompaction": false` to `~/.claude/settings.json`. It's a global setting.

**API key with a 5-minute TTL:** ember pings about every 4 minutes. For long breaks it's usually cheaper to set `CLAUDE_CODE_PROMPT_CACHE_TTL=1h`, so ember only pings about once an hour.

## Cost report

`ember cost` (or `ember --cost-report`) shows, per session, what ember's pings cost and what they saved:

- **PING COST**: the pings' own cost, misses included.
- **WARM RESUMES**: times you came back to a session after its cache would have expired on its own (more than one TTL after the previous request), within one TTL of a ping that hit the cache, and the request read from the cache.
- **REBUILDS AVOIDED**: for those requests, the cost of writing the cached tokens again (1.25x the input price for 5m, 2x for 1h) minus the cost of reading them.
- **NET SAVED**: rebuilds avoided minus ping cost. Warming a session you never come back to only costs.

Prices are API list prices per model. On a Pro or Max subscription you don't pay them; read them as usage saved.

## Spikes

`spike/warm-test.sh` checks that pinging a forked copy of a session refreshes its cache. See the script header.
