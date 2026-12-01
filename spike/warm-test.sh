#!/usr/bin/env bash
# ember spike: does a forked resume refresh a session's prompt cache?
#
# Usage:
#   spike/warm-test.sh                 # uses your most recently active session
#   spike/warm-test.sh <session-id>    # tests a specific session
#
# It sends one tiny turn to a *copy* of the session (--fork-session), so the
# original conversation is never changed. It then reports how many input
# tokens were read from the cache vs written to it, and deletes the copy.
# Needs: claude (Claude Code) and jq (built into macOS 15+, or `brew install jq`).
set -euo pipefail

command -v claude >/dev/null || { echo "claude not found on PATH"; exit 1; }
command -v jq >/dev/null || { echo "jq not found: brew install jq"; exit 1; }

PROJECTS="${CLAUDE_CONFIG_DIR:-$HOME/.claude}/projects"
SID="${1:-}"
if [[ -z "$SID" ]]; then
  latest=$(ls -t "$PROJECTS"/*/*.jsonl 2>/dev/null | head -1 || true)
  [[ -n "$latest" ]] || { echo "No transcripts found in $PROJECTS"; exit 1; }
  SID=$(basename "$latest" .jsonl)
fi
transcript=$(ls "$PROJECTS"/*/"$SID".jsonl 2>/dev/null | head -1 || true)
[[ -n "$transcript" ]] || { echo "No transcript for session $SID"; exit 1; }

# Run from the session's original directory so project settings match.
cwd=$(jq -r 'select(.cwd != null) | .cwd' "$transcript" | tail -1)
[[ -d "$cwd" ]] || cwd="$PWD"

idle_s=$(( $(date +%s) - $(stat -f %m "$transcript" 2>/dev/null || stat -c %Y "$transcript") ))
echo "Session:   $SID"
echo "Directory: $cwd"
echo "Idle for:  $((idle_s / 60)) min (the cache can only be refreshed while still warm: 1h on Max, 5m on API key by default)"
echo "Sending one ping to a forked copy..."

out=$(cd "$cwd" && claude -p --resume "$SID" --fork-session --max-turns 1 \
        --output-format json "Reply with only the word: ok" 2>&1) || {
  echo "claude failed:"; echo "$out"; exit 1; }

fork_id=$(jq -r '.session_id // empty' <<<"$out")
read_t=$(jq -r '.usage.cache_read_input_tokens // 0' <<<"$out")
write_t=$(jq -r '.usage.cache_creation_input_tokens // 0' <<<"$out")
plain_t=$(jq -r '.usage.input_tokens // 0' <<<"$out")
cost=$(jq -r '.total_cost_usd // "n/a"' <<<"$out")
w5=$(jq -r '.usage.cache_creation.ephemeral_5m_input_tokens // 0' <<<"$out")
w1=$(jq -r '.usage.cache_creation.ephemeral_1h_input_tokens // 0' <<<"$out")

total=$(( read_t + write_t + plain_t ))
pct=0; (( total > 0 )) && pct=$(( 100 * read_t / total ))
echo
echo "Cache read:    $read_t tokens"
echo "Cache written: $write_t tokens (5m: $w5, 1h: $w1)"
echo "Uncached:      $plain_t tokens"
echo "Cost (API-equivalent): $cost"
echo "Read share:    ${pct}%"
if (( pct >= 90 )); then
  echo "RESULT: PASS - the ping read the existing cache and refreshed it."
elif (( read_t == 0 )); then
  echo "RESULT: COLD or MISMATCH - nothing was read. Either the cache had already expired, or the fork's prefix differs."
else
  echo "RESULT: PARTIAL - part of the prefix differed. Share this output so we can see which part."
fi

# Clean up the forked copy so it doesn't clutter /resume.
if [[ -n "$fork_id" && "$fork_id" != "$SID" ]]; then
  fork_file=$(ls "$PROJECTS"/*/"$fork_id".jsonl 2>/dev/null | head -1 || true)
  if [[ "$fork_file" == "$PROJECTS"/*/"$fork_id".jsonl && -f "$fork_file" ]]; then
    rm -f -- "$fork_file" && echo "(Deleted the forked copy $fork_id)"
  fi
fi
