---
id: "00024"
title: Host-side 'who is connected' diagnostic (braille-server --status + register logging)
state: done
priority: 1
parent: "00021"
blocked-by:
    - "00023"
domains:
    - braille-architecture
files:
    - server/braille_server/daemon.py
    - server/braille_server/app.py
    - server/braille_server/state.py
    - server/tests/test_daemon.py
    - server/tests/test_app.py
    - PROTOCOL.md
history:
    - at: 2026-06-10T01:13:58.892711754-03:00
      commit: fce80cf
      change:
        - created
      editor: 1c87fb18-8f4f-4cc9-b226-95168bac86e5
    - at: 2026-06-10T02:44:36.456084388-03:00
      commit: 677fa51
      change:
        - claimed
      editor: d25e911a-26a2-4eb5-8b64-72de1ef9077f
    - at: 2026-06-10T02:52:55.69619158-03:00
      commit: 548a55b
      change:
        - state:done
      editor: d25e911a-26a2-4eb5-8b64-72de1ef9077f
completion-summary: 'Added host-only ''who is connected'' diagnostic. Chose the FILE-BASED mechanism over a /status HTTP endpoint: the daemon binds the host gateway IP (so the VM could reach a /status route without a fragile source-address guard), and a file side channel adds zero VM-facing surface — keeping invariant #3 (Claude never sees socket/instance IDs) intact. Implementation: (1) new ServerState.on_change(active) callback fires on register/deregister/clear (outside the lock; single request-thread writer); (2) daemon mirrors {servername,cwd,registered_at} to a per-port file ~/.cache/braille/braille-server-<port>.status (atomic tmp+replace, removed on clear and on clean daemon shutdown); (3) ''braille-server --status'' short-circuits before any logging/lock/bind, reads that file, probes the socket via a raw AF_UNIX connect (no pynvim import) for live/dead status, and prints servername/cwd/registered-time/idle-seconds/reachable, or ''no active instance'', exit 0; (4) INFO logs added in app.py for register (servername+cwd+previous), deregister (only on actual clear), and dead-socket clear in /tools and /call. Divergence from task body: idle is reported as ''seconds since register'' (the persisted figure) since the live idle clock is in-memory monotonic and the task specified writing the file only on register/clear, not on every touch — labeled honestly in the output. PROTOCOL.md §3 + §8 document --status, the status file, and the log lines as host-only and explicitly NOT part of the VM contract. Tests: 11 new (8 in test_daemon.py, 3 in test_app.py); full suite 47 passed incl. live-nvim integration. Manual end-to-end check confirmed all acceptance criteria.'
---
# Host-side "who is connected" diagnostic (operator visibility)

## Problem
The server tracks the active instance's identity (`servername` + `cwd`) in
`ActiveInstance` (`server/braille_server/state.py`), but never exposes it to the host
operator:
- `GET /health` returns only `{"ok":true,"active":<bool>}`.
- `GET /tools` returns only `{"connected":<bool>,"tools":[...]}`.
- `handle_register` logs nothing.

So a person on the host cannot easily answer "which NeoVim instance / project is Braille
currently driving?" without calling `get_state` (which only reveals `root`).

## Important constraint (security)
Do NOT expose instance identity (`servername` socket path, `cwd`) over the VM-facing
endpoints (`/tools`, `/call`). Invariant #3 (PROTOCOL.md §1, §7) says Claude must never see
socket/instance IDs — that's the "no socket discovery" boundary. This diagnostic is for the
HOST OPERATOR only.

## Goal
Give the host operator a way to see the active instance identity, via mechanisms that are
NOT reachable/meaningful from the VM:
1. **`braille-server --status` subcommand** (primary): a short-lived CLI invocation that
   queries the already-running daemon and prints the active instance `{servername, cwd}`,
   idle seconds, and whether the socket is currently reachable. Since the daemon holds the
   state in-process, `--status` needs to ask it. Implement via a localhost-only admin
   query — EITHER:
   - add a `GET /status` endpoint that returns identity but bind/guard it so it is only
     served to loopback (the VM reaches the server via the host gateway IP, not loopback,
     so loopback-only is a natural operator/VM split — VERIFY this assumption for the
     deployment and document it); OR
   - have the daemon write its current `ActiveInstance` to a file under the cache dir
     (`~/.cache/braille/`, see `_cache_dir()` in `daemon.py`) on each register/clear, and
     have `--status` read that file (no new network surface at all — preferred if the
     loopback split can't be guaranteed).
2. **Register log line** (secondary, cheap): add an `INFO` log in `handle_register`
   (`app.py`) like `logger.info("registered instance servername=%s cwd=%s (previous=%s)", ...)`.
   The daemon already logs to `~/.cache/braille/braille-server.log` (see `setup_logging`).
   Also log on deregister/clear.

Pick the `--status` mechanism that does NOT widen the VM-visible attack surface; justify
the choice in the completion summary. The file-based approach is the safest default.

## Changes
- `server/braille_server/daemon.py`: add `--status` handling in `parse_args`/`main`
  (print + exit 0). If file-based: write the state file on register/clear (may need a hook
  from `state.py`/`app.py`).
- `server/braille_server/state.py`: if file-based, add a callback or expose data for the
  writer; `ActiveInstance.registered_at` is already wall-clock for display.
- `server/braille_server/app.py`: add the register/deregister INFO logs; if endpoint-based,
  add the loopback-guarded `/status` handler (and update PROTOCOL.md to mark it
  host/loopback-only, explicitly NOT part of the VM contract).

## Acceptance criteria
- With an instance registered, `braille-server --status` prints its `servername`, `cwd`,
  idle seconds, and live/dead socket status; with none registered it says so. Exit 0.
- The identity is NOT obtainable from `/tools` or `/call` (VM-facing) — unchanged.
- A register produces an INFO log line containing `servername` + `cwd` in
  `~/.cache/braille/braille-server.log`.
- `server/tests/test_daemon.py` / `test_app.py` updated for the new behavior.

## Test
`cd server && uv run pytest`. Plus a manual check: register an instance, run
`braille-server --status`, confirm output.
