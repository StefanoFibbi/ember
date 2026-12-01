# ember

See your Claude Code sessions in one place: which ones need you, what their sub-agents did, and whether their prompt cache is still warm. Keeping caches warm automatically is the next step.

## Install (from source)

Needs Go 1.24 or later.

```bash
git clone https://github.com/StefanoFibbi/ember && cd ember
go install ./cmd/ember   # puts ember in $(go env GOPATH)/bin
ember install   # optional, recommended: adds ember's hooks to ~/.claude/settings.json
ember           # open the session list
```

`ember install` backs up your settings file first and only adds its own hook entries. `ember uninstall` removes them again. Sessions pick up the hooks when they start or resume.

## Commands

| Command | What it does |
| --- | --- |
| `ember` | Terminal UI. Enter opens a session, Enter on a sub-agent opens its work, Esc goes back. |
| `ember ls [--json]` | The same list as plain text or JSON. |
| `ember install` / `ember uninstall` | Add or remove the hooks that give live status. |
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

## Spikes

`spike/warm-test.sh` checks that pinging a forked copy of a session refreshes its cache. See the script header.
