---
id: "00015"
title: 'Server lifecycle: detached single-instance, idle-timeout self-kill, config'
state: done
priority: 1
parent: "00004"
blocked-by:
    - "00014"
domains:
    - braille-architecture
files:
    - server/braille_server/daemon.py
    - server/braille_server/app.py
    - server/pyproject.toml
history:
    - at: 2026-06-07T21:39:50.264071301-03:00
      commit: 7b3db63
      change:
        - created
      editor: 74391f6c-6f06-47dd-a682-65c318b8aea2
    - at: 2026-06-07T21:48:23.796701666-03:00
      commit: e0ea1af
      change:
        - domains
      editor: 74391f6c-6f06-47dd-a682-65c318b8aea2
    - at: 2026-06-07T22:24:52.937856176-03:00
      commit: b8a0412
      change:
        - claimed
      editor: 25e8fd12-2df9-46e4-831c-d9887a6b7d6d
    - at: 2026-06-07T22:32:28.150943163-03:00
      commit: "9077e04"
      change:
        - state:done
      editor: 25e8fd12-2df9-46e4-831c-d9887a6b7d6d
completion-summary: |-
    Implemented braille_server/daemon.py as the lifecycle owner (PROTOCOL.md §8), wiring 00014's pure pieces (state/app/nvim_client) into a running process. main() returns the exit code.

    CONFIG (§3): argparse with precedence flag > env > default — argparse defaults are seeded from BRAILLE_HOST/BRAILLE_PORT so an explicit flag always wins. --idle-timeout (default 300) and --log-level are flag-only (no documented env). Verified end-to-end that BRAILLE_PORT drives the bind and --port overrides it.

    SINGLE INSTANCE (§8): two guards. (1) A /health probe before binding — if a server already answers on host:port we exit 0 WITHOUT binding (this is the common 'second :Braille' path; the plugin only spawns when /health fails, so this catches the race). (2) A per-PORT flock pidfile (braille-server-<port>.pid under $XDG_CACHE_HOME/braille) held for process life; if another live process holds it we exit 0 quietly. EADDRINUSE on bind is the final race backstop. Per-port keying means two servers on different ports coexist.

    IDLE SELF-KILL (§8): a daemon-thread watcher samples every min(10, idle/2)s and shuts the server down once _should_self_terminate(state, timeout) — i.e. state.active is None AND state.idle_seconds() >= timeout. KEY DESIGN DECISION: a registered instance (even a stub whose socket is unreachable) keeps the daemon alive; dead sockets are cleared REACTIVELY by app.py's /tools|/call on the next request, after which active is None and the idle clock (last reset at the instance's last reach) runs out. This satisfies 'register a stub and it stays alive' without proactively pinging nvim from the watcher. Re-registration resets the clock via state.register()'s existing touch.

    SHUTDOWN: SIGTERM/SIGINT handled (dispatched to a helper thread because the signal fires inside serve_forever on the main thread); signal registration is try/except ValueError so main() works when run off-thread (tests). run()'s finally closes nvim conns + the socket.

    DIVERGENCES FROM TASK BODY: (1) Did NOT modify state.py (not in my files; 00014 built idle_seconds/touch/active exactly for this) — used those hooks as-is, so the kill predicate keys on state.active rather than an independent idle baseline. (2) Did NOT add daemon.py to pyproject [project.scripts] — 00014 already declared braille-server = daemon:main, which now resolves. No new deps (all stdlib: argparse/fcntl/signal/urllib/threading). (3) Updated server/README.md (was 'skeleton only', now stale) to document the lifecycle + config precedence + logfile path. (4) Logfile is a single braille-server.log (not per-port) under the cache dir.

    VERIFIED: 33 tests pass (23 prior + 10 new in tests/test_daemon.py). End-to-end CLI smoke: --idle-timeout 2 exits 0 in ~2.1s with no registration; second launch on a served port exits 0 in ~0.08s without binding and leaves the original up; BRAILLE_PORT honored, --port beats it; SIGTERM clean exit 0.
---
Make braille-server a well-behaved auto-started daemon per PROTOCOL.md (daemon lifecycle + config/env).

## Single instance
- On startup, acquire a pidfile/lockfile (e.g. ~/.cache/braille/braille-server.pid or under XDG runtime dir). If another live instance holds it on the same port, exit 0 quietly (the plugin's auto-start must be idempotent — two `:Braille` calls must not spawn two servers).
- Handle port-in-use gracefully: if /health on the port already answers ok, exit 0.

## Idle-timeout self-termination
- Track `last_active_at`: updated on every /register and every successful /call. While NO instance is registered (or the registered socket is unreachable), run an idle clock.
- If idle (no active instance) for longer than `--idle-timeout` (default 300s), the process exits cleanly. A background thread/async task checks this every ~10s.
- Re-registration resets the clock. This is transparent: the plugin auto-starts it again next time `:Braille` runs.

## Config & flags
- `--host` (default from BRAILLE_HOST or 127.0.0.1), `--port` (default from BRAILLE_PORT or 8801), `--idle-timeout` (default 300), `--log-level`. Env overrides documented; flags beat env.
- Logging to stderr and/or a logfile under the cache dir (the plugin spawns it detached, so a logfile aids debugging).

## Acceptance
- Start with `--idle-timeout 2`; with no registration the process exits within ~3s. Register an instance (or stub) and it stays alive; deregister and it exits after the timeout.
- Launching a second `braille-server` on the same port exits 0 without binding (single instance).
- `--host/--port` and BRAILLE_HOST/BRAILLE_PORT honored with correct precedence.
