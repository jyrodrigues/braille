#!/usr/bin/env bash
# Boot headless NeoVim against a throwaway fixture dir and run the plugin's spec
# files. Exits nonzero if any spec fails (specs call `:cq` on failure). Later plugin
# tasks add more *_spec.lua files; pass a spec name as $1 to run just one.
#
# Usage: plugin/test/run.sh [spec_basename]   (default: all *_spec.lua)
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PLUGIN_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

FIXTURE="$(mktemp -d)"
trap 'rm -rf "$FIXTURE"' EXIT
mkdir -p "$FIXTURE/src"
printf 'line one\nline two\nline three\n' > "$FIXTURE/src/a.lua"
# A 100-line file for the navigation/viewport specs (open/goto).
for i in $(seq 1 100); do printf 'line %d\n' "$i"; done > "$FIXTURE/src/big.lua"

export BRAILLE_PLUGIN_ROOT="$PLUGIN_ROOT"
export BRAILLE_TEST=1

if [[ $# -ge 1 ]]; then
  specs=("$SCRIPT_DIR/$1")
else
  specs=("$SCRIPT_DIR"/*_spec.lua)
fi

status=0
for spec in "${specs[@]}"; do
  echo "=== running $(basename "$spec") ==="
  # Open src/a.lua so get_state has a real buffer; cwd = fixture so paths are rooted there.
  if ( cd "$FIXTURE" && nvim --headless -n -u "$SCRIPT_DIR/min_init.lua" \
        "src/a.lua" -c "luafile $spec" ); then
    echo "=== $(basename "$spec") PASS ==="
  else
    echo "=== $(basename "$spec") FAIL ==="
    status=1
  fi
done

exit "$status"
