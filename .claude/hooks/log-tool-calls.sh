#!/usr/bin/env bash
# Logging hook: record tool calls to task-manager/tool-calls.log
# Installed by "tm init". Do not edit manually.

# Resolve the repo root from this script's own location so the log lands in the
# right place no matter what directory the hook is run from. This script lives
# at <repo>/.claude/hooks/log-tool-calls.sh, so the repo root is two levels up.
script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
repo_root="$(cd "$script_dir/../.." >/dev/null 2>&1 && pwd)"

# Wrap everything so logging never blocks the agent
(
  input=$(cat)

  # Build JSONL line: truncate string values > 600 chars in tool_response
  line=$(echo "$input" | jq -c '{
    ts: (now | strftime("%Y-%m-%dT%H:%M:%SZ")),
    session: (.session_id // ""),
    transcript: (.transcript_path // ""),
    tool: (.tool_name // ""),
    input: (.tool_input // {}),
    response: (
      (.tool_response // {}) | walk(
        if type == "string" and length > 600
        then .[0:300] + "..." + .[-300:]
        else .
        end
      )
    )
  }')

  echo "$line" >> "$repo_root/task-manager/tool-calls.log"
) 2>/dev/null
exit 0
