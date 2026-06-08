#!/usr/bin/env bash
# Braille end-to-end integration harness — drives the whole system headless on localhost.
#
# It wires all three components together and proves the full flow without a real VM: the
# VM↔host boundary is stood in with 127.0.0.1 (see TESTING.md for how that maps to the
# real VM). The path exercised on every tool call is the real one:
#
#   fake_mcp_client.py → braille-mcp (stdio/MCP) → HTTP → braille-server → pynvim → nvim
#
# Phases:
#   A. Happy path: auto-start the daemon via :Braille, then exercise every tool THROUGH
#      the MCP layer (list/toggle, get_state, open, goto, select, <C-l>, reload conflict),
#      then the two reachability error paths (no_active_instance, server_unreachable).
#   B. Idle self-termination: a daemon with --idle-timeout 2 and no instance exits itself.
#   C. Single active instance: a second :Braille revokes the first and retargets /tools.
#
# Exit 0 iff every assertion passes. Spawned nvims/daemons and temp dirs are always
# cleaned up on exit. Run from anywhere: `test/e2e.sh`.
set -uo pipefail

# ── Paths & tooling ────────────────────────────────────────────────────────────────
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO="$(cd "$SCRIPT_DIR/.." && pwd)"
PLUGIN_ROOT="$REPO/plugin"
SERVER_BIN="$REPO/server/.venv/bin/braille-server"
MCP_PY="$REPO/mcp/.venv/bin/python"
CLIENT="$SCRIPT_DIR/fake_mcp_client.py"

for need in "$SERVER_BIN" "$MCP_PY" "$CLIENT"; do
  [ -e "$need" ] || { echo "FATAL: missing $need (did the server/mcp venvs get created?)" >&2; exit 2; }
done
command -v nvim >/dev/null || { echo "FATAL: nvim not on PATH" >&2; exit 2; }
command -v curl >/dev/null || { echo "FATAL: curl not on PATH" >&2; exit 2; }

# Isolate the daemon's cache (pidfile + log) so we never touch the user's ~/.cache and
# can find/kill auto-started daemons deterministically.
TMP="$(mktemp -d)"
export XDG_CACHE_HOME="$TMP/cache"
mkdir -p "$XDG_CACHE_HOME/braille"

export BRAILLE_PLUGIN_ROOT="$PLUGIN_ROOT"
export BRAILLE_SERVER_BIN="$SERVER_BIN"

# ── Bookkeeping & cleanup ───────────────────────────────────────────────────────────
declare -a KILL_PIDS=()
PASS=0
FAILN=0

cleanup() {
  set +e
  # Kill any auto-started (detached) daemons via their pidfiles.
  for f in "$XDG_CACHE_HOME"/braille/braille-server-*.pid; do
    [ -f "$f" ] && kill -TERM "$(cat "$f" 2>/dev/null)" 2>/dev/null
  done
  for p in "${KILL_PIDS[@]}"; do kill -TERM "$p" 2>/dev/null; done
  sleep 0.4
  for p in "${KILL_PIDS[@]}"; do kill -KILL "$p" 2>/dev/null; done
  rm -rf "$TMP"
}
trap cleanup EXIT

ok()  { PASS=$((PASS + 1)); printf '  PASS  %s\n' "$1"; }
bad() { FAILN=$((FAILN + 1)); printf '  FAIL  %s\n' "$1" >&2; }
die() { echo "FATAL: $*" >&2; exit 2; }
phase() { printf '\n=== %s ===\n' "$1"; }

check_contains()     { case "$1" in *"$2"*) ok "$3";; *) bad "$3 — wanted [$2] in: $1";; esac; }
check_not_contains() { case "$1" in *"$2"*) bad "$3 — unwanted [$2] in: $1";; *) ok "$3";; esac; }
check_eq()           { if [ "$1" = "$2" ]; then ok "$3"; else bad "$3 — got [$1] want [$2]"; fi; }

# ── Helpers ─────────────────────────────────────────────────────────────────────────

free_port() {
  python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1]);s.close()'
}

# Drive the running nvim at $1 via a remote Vimscript/luaeval expression $2; print result.
nvexpr() { nvim --server "$1" --remote-expr "$2" 2>/dev/null; }

# Run one MCP op against port $1 through the real braille-mcp shim. Prints the JSON line.
mcp() {
  local port="$1"; shift
  BRAILLE_HOST=127.0.0.1 BRAILLE_PORT="$port" "$MCP_PY" "$CLIENT" "$@" 2>>"$TMP/mcp.stderr"
}

# Extract a value from a JSON object on stdin by dotted path (list indices supported).
# NB: pass the program via `python3 -c` (not `python3 - <<HEREDOC`): with `-` the
# interpreter reads its *program* from stdin, which the heredoc then shadows, leaving
# `json.load(sys.stdin)` an empty stream. Using -c keeps stdin bound to the piped JSON.
jget() {
  python3 -c '
import sys, json
data = json.load(sys.stdin)
cur, path = data, sys.argv[1]
if path:
    for seg in path.split("."):
        if isinstance(cur, list):
            try: cur = cur[int(seg)]
            except (ValueError, IndexError): cur = None
        elif isinstance(cur, dict):
            cur = cur.get(seg)
        else:
            cur = None
        if cur is None:
            break
print("" if cur is None else (json.dumps(cur) if isinstance(cur, (dict, list)) else cur))
' "$1"
}

# Space-separated tool names from a list-tools JSON line on stdin.
tool_names() {
  python3 -c 'import sys,json; print(" ".join(t["name"] for t in json.load(sys.stdin).get("tools",[])))'
}

wait_health() { # port want_active(true|false|any) [timeout_s]
  local port="$1" want="$2" to="${3:-10}" i=0 out
  while [ "$i" -lt $((to * 5)) ]; do
    out="$(curl -s -m 1 "http://127.0.0.1:$port/health" 2>/dev/null || true)"
    if printf '%s' "$out" | grep -Eq '"ok":[[:space:]]*true'; then
      [ "$want" = any ] && return 0
      printf '%s' "$out" | grep -Eq "\"active\":[[:space:]]*$want" && return 0
    fi
    i=$((i + 1)); sleep 0.2
  done
  return 1
}

wait_pid_gone() { # pid [timeout_s]
  local pid="$1" to="${2:-12}" i=0
  while [ "$i" -lt $((to * 5)) ]; do
    kill -0 "$pid" 2>/dev/null || return 0
    i=$((i + 1)); sleep 0.2
  done
  return 1
}

wait_nvim() { # sock [timeout_s]
  local sock="$1" to="${2:-10}" i=0
  while [ "$i" -lt $((to * 5)) ]; do
    [ "$(nvexpr "$sock" '1')" = "1" ] && return 0
    i=$((i + 1)); sleep 0.2
  done
  return 1
}

# Write the headless-nvim init: plugin on the rtp, setup() pointed at the real daemon
# binary, plus an `_G.E2E` table of helpers the harness drives over --remote-expr.
write_init() {
  cat > "$TMP/e2e_init.lua" <<'LUA'
vim.opt.runtimepath:append(vim.env.BRAILLE_PLUGIN_ROOT)
-- host/port come from BRAILLE_HOST/BRAILLE_PORT (read by braille.config); server_cmd is
-- the real braille-server console script so :Braille auto-starts the actual daemon.
require('braille').setup({ server_cmd = vim.env.BRAILLE_SERVER_BIN })

_G.E2E = {}

function _G.E2E.enter()
  return require('braille.register').enter() and 'ok' or 'fail'
end

function _G.E2E.set_enabled(name, on)
  require('braille.tools').set_enabled(name, on)
  return 'ok'
end

function _G.E2E.winheight()
  return vim.api.nvim_win_get_height(0)
end

function _G.E2E.count_select_marks()
  local hl = require('braille.highlight')
  local n = 0
  for _, b in ipairs(vim.api.nvim_list_bufs()) do
    if vim.api.nvim_buf_is_loaded(b) then
      n = n + #vim.api.nvim_buf_get_extmarks(b, hl.ns_select, 0, -1, {})
    end
  end
  return n
end

-- Wait (briefly) for the deferred <C-l> clear to land, then report the mark count.
function _G.E2E.wait_clear()
  vim.wait(1000, function() return _G.E2E.count_select_marks() == 0 end, 20)
  return _G.E2E.count_select_marks()
end

-- Dirty the current buffer in memory (no write to disk), mimicking an unsaved edit.
function _G.E2E.dirty_edit()
  vim.api.nvim_buf_set_lines(0, 0, 1, false, { 'EDITED BY E2E' })
  return vim.bo.modified and 'true' or 'false'
end

function _G.E2E.messages()
  return vim.fn.execute('messages')
end
LUA
}

# Launch a headless nvim that stays alive serving RPC on socket $2, rooted at dir $1,
# editing src/main.py. Sets $LAST_NVIM_PID and records it for cleanup. Must be called
# DIRECTLY (not via $(...)): a command-substitution subshell would discard the KILL_PIDS
# append and leak the process. Returns once the instance is reachable.
LAST_NVIM_PID=""
launch_nvim() { # rootdir sock port
  local root="$1" sock="$2" port="$3"
  ( cd "$root" && BRAILLE_HOST=127.0.0.1 BRAILLE_PORT="$port" \
      exec nvim --headless --listen "$sock" -u "$TMP/e2e_init.lua" "src/main.py" \
      >"$TMP/$(basename "$sock").log" 2>&1 ) &
  LAST_NVIM_PID=$!
  KILL_PIDS+=("$LAST_NVIM_PID")
  wait_nvim "$sock" 10 || die "nvim never became reachable on $sock"
}

mkfix() { # dir
  mkdir -p "$1/src"
  { for i in $(seq 1 200); do printf 'def line_%03d():  # source line %d\n' "$i" "$i"; done; } > "$1/src/main.py"
  printf 'readme A\nreadme B\nreadme C\n' > "$1/README.md"
}

daemon_pid_for() { # port
  local pf="$XDG_CACHE_HOME/braille/braille-server-$1.pid"
  if [ -f "$pf" ]; then cat "$pf"; else pgrep -f "braille-server.*--port $1" 2>/dev/null | head -1; fi
}

write_init

# ════════════════════════════════════════════════════════════════════════════════════
# PHASE A — happy path: auto-start, full tool path through MCP, then error paths.
# ════════════════════════════════════════════════════════════════════════════════════
phase "PHASE A — happy path through the MCP layer"

PORT_A="$(free_port)"
FIX_A="$TMP/fixA"; mkfix "$FIX_A"; FIX_A="$(cd "$FIX_A" && pwd)"
SOCK_A="$TMP/nvimA.sock"

launch_nvim "$FIX_A" "$SOCK_A" "$PORT_A"; NVIM_A="$LAST_NVIM_PID"

# A0. :Braille handoff → daemon auto-starts (PROTOCOL.md §8, §9).
check_eq "$(nvexpr "$SOCK_A" 'luaeval("_G.E2E.enter()")')" "ok" "A0 :Braille (enter) succeeds and auto-starts the daemon"
wait_health "$PORT_A" true 6 || bad "A1 /health never reported active after register"
HEALTH_A="$(curl -s -m 2 "http://127.0.0.1:$PORT_A/health")"
check_contains "$HEALTH_A" '"ok"'     "A1a /health ok"
check_contains "$HEALTH_A" '"active"' "A1b /health reports active slot"
check_contains "$HEALTH_A" 'true'     "A1c /health active:true"
DAEMON_A="$(daemon_pid_for "$PORT_A")"
[ -n "$DAEMON_A" ] || bad "A1d could not locate auto-started daemon pid"

# A2. list_tools reflects the plugin manifest (the full enabled catalog).
TOOLS="$(mcp "$PORT_A" list-tools)"
NAMES="$(printf '%s' "$TOOLS" | tool_names)"
for t in get_state open goto highlight select clear reload; do
  check_contains "$NAMES" "$t" "A2 list_tools advertises '$t'"
done

# A3. get_state returns the fixture's open file + root (PROTOCOL.md §6.0).
ST="$(mcp "$PORT_A" call get_state '{}')"
check_eq "$(printf '%s' "$ST" | jget isError)" "False" "A3a get_state is not an error"
check_eq "$(printf '%s' "$ST" | jget state.root)" "$FIX_A" "A3b get_state.root == fixture root"
check_eq "$(printf '%s' "$ST" | jget state.file)" "src/main.py" "A3c get_state.file == src/main.py"

# A4. Toggling a tool off in nvim removes it from list_tools; toggling back restores it.
nvexpr "$SOCK_A" 'luaeval("_G.E2E.set_enabled([[open]], false)")' >/dev/null
NAMES_OFF="$(mcp "$PORT_A" list-tools | tool_names)"
check_not_contains "$NAMES_OFF" "open" "A4a disabled 'open' disappears from list_tools"
check_contains "$NAMES_OFF" "get_state" "A4b other tools remain after disabling 'open'"
nvexpr "$SOCK_A" 'luaeval("_G.E2E.set_enabled([[open]], true)")' >/dev/null
check_contains "$(mcp "$PORT_A" list-tools | tool_names)" "open" "A4c re-enabled 'open' reappears in list_tools"

# A5. open focuses another file (reload-if-clean; never clobbers).
OP="$(mcp "$PORT_A" call open '{"path":"README.md"}')"
check_eq "$(printf '%s' "$OP" | jget state.file)" "README.md" "A5 open switches the current file to README.md"

# Window height drives the too-tall thresholds (headless height is whatever nvim picks).
H="$(nvexpr "$SOCK_A" 'luaeval("_G.E2E.winheight()")')"
[ -n "$H" ] || die "could not read window height"
BIG=$((H + 20))

# A6. goto moves the viewport; a within-window span does not warn.
G1="$(mcp "$PORT_A" call goto "{\"path\":\"src/main.py\",\"line_start\":20}")"
check_eq "$(printf '%s' "$G1" | jget state.cursor.line)" "20" "A6a goto places the cursor on line 20"
check_eq "$(printf '%s' "$G1" | jget state.file)" "src/main.py" "A6b goto opened src/main.py"
check_not_contains "$(printf '%s' "$G1" | jget text)" "taller than the NeoVim window" "A6c within-window goto does not warn"

# A7. A goto span taller than the window warns selection_exceeds_window.
G2="$(mcp "$PORT_A" call goto "{\"path\":\"src/main.py\",\"line_start\":5,\"line_end\":$((5 + BIG))}")"
check_contains "$(printf '%s' "$G2" | jget text)" "taller than the NeoVim window" "A7 too-tall goto warns selection_exceeds_window"

# A8. select multiple blocks → cursor at the top of the top-most block, no warning.
S1="$(mcp "$PORT_A" call select '{"blocks":[{"start":8,"end":9},{"start":3,"end":4}]}')"
check_eq "$(printf '%s' "$S1" | jget state.cursor.line)" "3" "A8a select puts the cursor at the top of the first block"
check_not_contains "$(printf '%s' "$S1" | jget text)" "taller than the NeoVim window" "A8b within-window select does not warn"

# A9. A too-tall select warns selection_exceeds_window.
S2="$(mcp "$PORT_A" call select "{\"blocks\":[{\"start\":2,\"end\":2},{\"start\":$BIG,\"end\":$((BIG + 1))}]}")"
check_contains "$(printf '%s' "$S2" | jget text)" "taller than the NeoVim window" "A9 too-tall select warns selection_exceeds_window"

# A10. <C-l> clears persistent highlights passively (vim.on_key observer, never a mapping).
MARKS_BEFORE="$(nvexpr "$SOCK_A" 'luaeval("_G.E2E.count_select_marks()")')"
check_eq "$MARKS_BEFORE" "2" "A10a select left 2 persistent extmarks before <C-l>"
nvim --server "$SOCK_A" --remote-send '<C-l>' 2>/dev/null
check_eq "$(nvexpr "$SOCK_A" 'luaeval("_G.E2E.wait_clear()")')" "0" "A10b <C-l> clears persistent highlights"

# A11. An unsaved edit makes reload refuse with edit_conflict + diff; force=true reloads.
mcp "$PORT_A" call open '{"path":"src/main.py"}' >/dev/null
check_eq "$(nvexpr "$SOCK_A" 'luaeval("_G.E2E.dirty_edit()")')" "true" "A11a buffer dirtied in memory"
RC="$(mcp "$PORT_A" call reload '{}')"
RC_TEXT="$(printf '%s' "$RC" | jget text)"
check_contains "$RC_TEXT" "unsaved" "A11b reload reports the unsaved-edit conflict"
check_contains "$RC_TEXT" "force=true" "A11c conflict tells Claude about force=true"
check_contains "$RC_TEXT" "EDITED BY E2E" "A11d conflict carries the buffer-vs-disk diff"
RF="$(mcp "$PORT_A" call reload '{"force":true}')"
check_eq "$(printf '%s' "$RF" | jget isError)" "False" "A11e reload force=true succeeds"
check_eq "$(printf '%s' "$RF" | jget state.modified)" "False" "A11f buffer is clean again after forced reload"

# A12. Dead instance → no_active_instance (server clears the dead socket; never a 500).
kill -TERM "$NVIM_A" 2>/dev/null; wait "$NVIM_A" 2>/dev/null; rm -f "$SOCK_A"
NA="$(mcp "$PORT_A" call get_state '{}')"
check_eq "$(printf '%s' "$NA" | jget isError)" "True" "A12a tool call with a dead instance is an error"
check_contains "$(printf '%s' "$NA" | jget text)" "No NeoVim instance is currently connected" "A12b reported as no_active_instance"

# A13. Daemon down → server_unreachable.
kill -TERM "$DAEMON_A" 2>/dev/null
wait_pid_gone "$DAEMON_A" 6 || bad "A13a daemon did not exit after SIGTERM"
SU="$(mcp "$PORT_A" call get_state '{}')"
check_eq "$(printf '%s' "$SU" | jget isError)" "True" "A13b tool call with the daemon down is an error"
check_contains "$(printf '%s' "$SU" | jget text)" "not reachable" "A13c reported as server_unreachable"

# ════════════════════════════════════════════════════════════════════════════════════
# PHASE B — idle self-termination (PROTOCOL.md §8).
# ════════════════════════════════════════════════════════════════════════════════════
phase "PHASE B — idle self-termination"

PORT_B="$(free_port)"
"$SERVER_BIN" --host 127.0.0.1 --port "$PORT_B" --idle-timeout 2 --log-level debug \
  >"$TMP/serverB.log" 2>&1 &
PID_B=$!
KILL_PIDS+=("$PID_B")
# wait_health asserts ok:true AND active:false, so it doubles as the "idle, no instance"
# check without a second, race-prone curl (the daemon may self-terminate at any moment).
if wait_health "$PORT_B" false 6; then
  ok "B1 directly-launched daemon is healthy and idle (active:false)"
else
  bad "B1 directly-launched daemon never reported healthy+idle"
fi
if wait_pid_gone "$PID_B" 12; then
  ok "B2 daemon self-terminated after --idle-timeout with no instance"
else
  bad "B2 daemon did NOT self-terminate within the idle window"
fi

# ════════════════════════════════════════════════════════════════════════════════════
# PHASE C — single active instance: a second :Braille revokes the first.
# ════════════════════════════════════════════════════════════════════════════════════
phase "PHASE C — single active instance"

PORT_C="$(free_port)"
FIX_C1="$TMP/fixC1"; mkfix "$FIX_C1"; FIX_C1="$(cd "$FIX_C1" && pwd)"
FIX_C2="$TMP/fixC2"; mkfix "$FIX_C2"; FIX_C2="$(cd "$FIX_C2" && pwd)"
SOCK_C1="$TMP/nvimC1.sock"
SOCK_C2="$TMP/nvimC2.sock"

launch_nvim "$FIX_C1" "$SOCK_C1" "$PORT_C"; NVIM_C1="$LAST_NVIM_PID"
check_eq "$(nvexpr "$SOCK_C1" 'luaeval("_G.E2E.enter()")')" "ok" "C0 first instance registers (auto-starts daemon)"
ST_C1="$(mcp "$PORT_C" call get_state '{}')"
check_eq "$(printf '%s' "$ST_C1" | jget state.root)" "$FIX_C1" "C1 /call targets the first instance (root == fixC1)"

launch_nvim "$FIX_C2" "$SOCK_C2" "$PORT_C"; NVIM_C2="$LAST_NVIM_PID"
check_eq "$(nvexpr "$SOCK_C2" 'luaeval("_G.E2E.enter()")')" "ok" "C2 second :Braille succeeds"
# The revoke message names the previous instance's cwd (PROTOCOL.md §4.2 `previous`).
MSGS_C2="$(nvexpr "$SOCK_C2" 'luaeval("_G.E2E.messages()")')"
check_contains "$MSGS_C2" "switched" "C3a second instance reports a control switch"
check_contains "$MSGS_C2" "$(basename "$FIX_C1")" "C3b switch revokes the first instance (names its cwd)"
# /tools and /call now target the SECOND instance.
ST_C2="$(mcp "$PORT_C" call get_state '{}')"
check_eq "$(printf '%s' "$ST_C2" | jget state.root)" "$FIX_C2" "C4 /call now targets the second instance (root == fixC2)"
check_contains "$(mcp "$PORT_C" list-tools | tool_names)" "get_state" "C5 list_tools still served via the active (second) instance"

# ── Summary ─────────────────────────────────────────────────────────────────────────
printf '\n=== SUMMARY: %d passed, %d failed ===\n' "$PASS" "$FAILN"
[ "$FAILN" -eq 0 ] || { echo "e2e FAILED" >&2; exit 1; }
echo "e2e PASSED"
exit 0
