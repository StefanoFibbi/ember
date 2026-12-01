# ember

Keeps your Claude Code sessions' prompt caches warm while you're away, and shows which sessions need your attention.

Status: early spike. See `spike/` for experiments.

## Spike 1: does a forked resume refresh the cache?

```bash
spike/warm-test.sh                # your most recently active session
spike/warm-test.sh <session-id>   # a specific session
```

Run it against a session with real context (a few thousand tokens or more) while its cache is still warm:
within an hour of its last reply on a Claude subscription, or within 5 minutes with an API key.
It pings a throwaway copy of the session, reports how much was read from the cache, then deletes the copy.
