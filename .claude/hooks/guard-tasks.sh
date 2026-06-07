#!/usr/bin/env bash
# Guard hook: block direct writes to task-manager/ directory.
# Allows: task-manager/config.yaml, task-manager/research/, task-manager/domain-knowledge/
# Installed by "tm init". Do not edit manually.

set -euo pipefail

# Resolve the repo root from this script's own location so the hook works no
# matter what directory it is run from. This script lives at
# <repo>/.claude/hooks/guard-tasks.sh, so the repo root is two levels up.
script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
repo_root="$(cd "$script_dir/../.." >/dev/null 2>&1 && pwd)"

input=$(cat)
file_path=$(echo "$input" | jq -r '.tool_input.file_path // empty')

if [ -z "$file_path" ]; then
  exit 0
fi

# Resolve absolute paths to repo-relative
if [[ "$file_path" = /* ]]; then
  file_path="${file_path#"$repo_root"/}"
  # Still absolute means file is outside this repo — allow
  if [[ "$file_path" = /* ]]; then
    exit 0
  fi
fi

# Normalize: strip leading ./ if present
file_path="${file_path#./}"

case "$file_path" in
  task-manager/config.yaml)        exit 0 ;;
  task-manager/research/*)         exit 0 ;;
  task-manager/domain-knowledge/*) exit 0 ;;
  task-manager/*)
    echo '{"decision":"block","reason":"Do not modify files in task-manager/ directly. Use the tm CLI instead: tm create, tm update, tm claim, etc."}'
    exit 2
    ;;
esac

exit 0
