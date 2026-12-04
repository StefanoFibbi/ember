#!/usr/bin/env bash
# ember spike: can ember answer Claude Code's prompts through hooks, and what
# does the terminal show while ember is holding a prompt?
#
# Result on Claude Code 2.1.335 (Linux, 2026-12-03): yes to all four. The
# terminal shows the prompt at once while the hook waits; whichever answers
# first (terminal or hook) wins. PermissionRequest covers tool approvals,
# AskUserQuestion and ExitPlanMode. Run this on macOS to confirm there.
#
# Usage:
#   spike/hub-test.sh
#
# It makes a throwaway folder (~/ember-hub-test) with hooks that only apply
# there, then tells you what to type in Claude Code and what to watch for.
# Nothing outside that folder changes. Delete the folder when you're done.
# Needs: claude (Claude Code) and jq (built into macOS 15+, or `brew install jq`).
set -euo pipefail

command -v claude >/dev/null || { echo "claude not found on PATH"; exit 1; }
command -v jq >/dev/null || { echo "jq not found: brew install jq"; exit 1; }

DIR="$HOME/ember-hub-test"
mkdir -p "$DIR/.claude"
LOG="$DIR/hook.log"
: > "$LOG"

# The hook: logs when it starts and ends, so we can see whether Claude Code
# waited for it.
#  perm: waits 20 seconds (as if ember were waiting for you), then allows the
#        command if the file $DIR/allow exists, or says nothing otherwise.
#  ask:  after 10 seconds, answers every AskUserQuestion with each
#        question's first option.
#  plan: accepts the plan right away.
cat > "$DIR/hook.sh" <<'HOOK'
#!/usr/bin/env bash
DIR="$(cd "$(dirname "$0")" && pwd)"
LOG="$DIR/hook.log"
input=$(cat)
ts() { date +%H:%M:%S; }
case "$1" in
perm)
  echo "$(ts) PermissionRequest started: $(echo "$input" | jq -c '.tool_input')" >> "$LOG"
  sleep 20
  if [[ -f "$DIR/allow" ]]; then
    echo "$(ts) PermissionRequest: hook answered ALLOW" >> "$LOG"
    jq -n '{hookSpecificOutput:{hookEventName:"PermissionRequest",decision:{behavior:"allow"}}}'
  else
    echo "$(ts) PermissionRequest: hook gave no answer" >> "$LOG"
  fi
  ;;
ask)
  echo "$(ts) AskUserQuestion: hook answers with the first option" >> "$LOG"
  sleep 10
  echo "$input" | jq '.tool_input as $i | {hookSpecificOutput:{hookEventName:"PermissionRequest",decision:{behavior:"allow",
    updatedInput:($i + {answers:($i.questions | map({key:.question, value:.options[0].label}) | from_entries)})}}}'
  ;;
plan)
  echo "$(ts) ExitPlanMode: hook accepts the plan" >> "$LOG"
  echo "$input" | jq '{hookSpecificOutput:{hookEventName:"PermissionRequest",decision:{behavior:"allow",updatedInput:.tool_input}}}'
  ;;
esac
HOOK
chmod +x "$DIR/hook.sh"

cat > "$DIR/.claude/settings.local.json" <<JSON
{
  "hooks": {
    "PermissionRequest": [
      { "matcher": "Bash", "hooks": [ { "type": "command", "command": "\"$DIR/hook.sh\" perm", "timeout": 60 } ] },
      { "matcher": "ExitPlanMode", "hooks": [ { "type": "command", "command": "\"$DIR/hook.sh\" plan", "timeout": 60 } ] },
      { "matcher": "AskUserQuestion", "hooks": [ { "type": "command", "command": "\"$DIR/hook.sh\" ask", "timeout": 60 } ] }
    ]
  }
}
JSON
rm -f "$DIR/allow"

cat <<EOF
Test folder ready: $DIR
Its hooks log to $LOG. Keep a second tab open on it:

  tail -f $LOG

Then, in another tab:

  cd $DIR && claude

Test 1 (does the terminal show a permission prompt while ember holds it?)
  Type:  Run this shell command: date > out.txt
  Watch for 20 seconds. Note whether the "Do you want to proceed?" prompt
  appears right away, or only after the log says "hook gave no answer".
  If it appears right away, answer "Yes" in the terminal before the 20 seconds
  are up, and note whether Claude carries on at once.

Test 2 (can the hook approve?)
  Run:   touch $DIR/allow
  Type:  Run this shell command: date >> out.txt
  After 20 seconds the log should say "hook answered ALLOW". Note whether the
  command ran without you answering, and whether a prompt flashed first.

Test 3 (can the hook answer a question?)
  Type:  Use the AskUserQuestion tool to ask me whether I prefer red or blue.
  The question should show in the terminal at once, and after 10 seconds
  Claude should go on with "red" by itself.

Test 4 (can the hook accept a plan?)
  Press shift+tab until the footer says plan mode, then type:
         Plan how to add a README to this folder. Keep it to two steps.
  Note whether the plan is accepted without you answering.

Send ember the notes, plus the contents of $LOG and \`claude --version\`.
When done: rm -rf $DIR
EOF
