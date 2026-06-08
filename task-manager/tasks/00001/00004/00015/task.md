---
id: "00015"
title: 'Server lifecycle: detached single-instance, idle-timeout self-kill, config'
state: in-progress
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
