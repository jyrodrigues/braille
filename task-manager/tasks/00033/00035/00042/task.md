---
id: "00042"
title: 'braille-server: daemon lifecycle — flags, pidfile, idle-watch, signals, main (internal/server/daemon.go)'
state: done
priority: 1
parent: "00035"
blocked-by:
    - "00041"
domains:
    - braille-architecture
files:
    - internal/server/daemon.go
    - internal/server/pidfile.go
    - internal/server/daemon_test.go
    - cmd/braille-server/main.go
    - server/braille_server/daemon.py
    - PROTOCOL.md
history:
    - at: 2026-06-10T03:47:33.213663298-03:00
      commit: 522479a
      change:
        - created
      editor: ff38ed9a-a22a-401d-88da-2e44ca7caa56
    - at: 2026-06-10T04:41:01.296749544-03:00
      commit: cc1e26c
      change:
        - claimed
      editor: 64105f7d-ed04-4fe0-bcb7-597e7257e31e
    - at: 2026-06-10T04:52:10.734780289-03:00
      commit: 58d2767
      change:
        - state:done
      editor: 64105f7d-ed04-4fe0-bcb7-597e7257e31e
completion-summary: |-
    Ported the lifecycle half of daemon.py to Go across internal/server/daemon.go (config flags with flag>env>default precedence via config.FromEnv-seeded defaults; --status parsed and reserved as a no-op exit-0 for S4; cache dir + best-effort slog logfile to <cache>/braille-server.log; pre-bind GET /health redundancy probe; raw AF_UNIX net.Dial liveness probe that clears a silently-dead slot without touching the idle clock; idle-watch goroutine on a min(10s,max(0.5s,idle/2)) ticker; SIGTERM/SIGINT graceful net/http Shutdown; Main returning the exit code with EADDRINUSE as the bind-race backstop) and internal/server/pidfile.go (per-port flock-guarded PidFileLock: Acquire returns false on contention, WritePid, Release unlinks+unlocks). cmd/braille-server/main.go now calls server.Main(os.Args[1:]).

    Divergences from the task body, all intentional: (1) used net/http with an explicitly-bound net.Listener instead of binding inside create_server, so EADDRINUSE is caught before Serve rather than at construction; (2) dropped the Python single-thread/main-thread/set_wakeup_fd contortions and signal-dispatch-to-helper-thread — Go uses plain goroutines + context cancellation (no asyncio); (3) reused the existing State.WithOnChange seam rather than adding new plumbing — Main constructs NewState() with a comment marking where S4 plugs in the status-file writer; (4) slog has no 'critical' level so it folds into Error. The host-only --status diagnostics + status-file mirror remain S4 (not implemented here). daemon_test.go ports the relevant test_daemon.py cases (config precedence, exclusive/per-port lock, health_ok live/down, should-self-terminate with injected clock, the four liveness-probe behaviours, socket-reachable, and the three end-to-end Main() behaviours); status-file tests deferred to S4. go build/vet/test all green incl. -race; smoke-tested the real binary (serves /health, second launch exits 0 without binding, self-terminates after idle).
---
Port the lifecycle half of `server/braille_server/daemon.py` to Go and wire
`cmd/braille-server/main.go`. Read the source + `task-manager/tasks/00021/00030/
go-migration-findings.md`. (The host-only `--status` diagnostics + status-file mirror are a
SEPARATE task — S4 — but expose the `onChange` hook here so S4 can plug in.)

## Config & flags (PROTOCOL.md §3) — precedence flag > env > default
Flags: `--host` (env `BRAILLE_HOST` else 127.0.0.1), `--port` (env `BRAILLE_PORT` else 8801),
`--idle-timeout` (default 300s, flag-only), `--log-level` (default info, flag-only), `--status`
(bool; handled in S4 — for now parse it and reserve). Use `internal/config` for the env layer.
argparse-style: seed flag defaults from env so an explicit flag always wins. Empty env ==
unset.

## Cache dir + logging
- Cache dir: `$XDG_CACHE_HOME/braille` else `~/.cache/braille`. Holds the per-port pidfile and
  the logfile (the daemon is spawned detached, no terminal).
- Logging: `log/slog` to stderr always, plus a best-effort file handler at
  `<cache>/braille-server.log`. A read-only cache dir must NOT stop the daemon (best-effort).

## Single-instance guard (PROTOCOL.md §8) — `internal/server/pidfile.go`
- Per-port pidfile `<cache>/braille-server-<port>.pid`, held with an exclusive
  `flock(LOCK_EX|LOCK_NB)` (`golang.org/x/sys/unix.Flock` or `syscall.Flock`) for process
  lifetime. `Acquire()` returns false (not error) when another live process holds it, so the
  caller exits 0 quietly. Kernel drops the flock on death (stale file is re-locked + overwritten).
- `WritePid()` records our pid (diagnostics only — the lock is the guard). `Release()` unlinks +
  unlocks.
- Before binding: `GET /health` probe (`_health_ok` equivalent) — if a server already answers
  `200 {"ok":true}` on this port, exit 0 WITHOUT binding (the common second-`:Braille` path).
  Probe `127.0.0.1` when host is `0.0.0.0`/`::`/empty.
- `EADDRINUSE` on bind -> exit 0 (race backstop).

## Idle self-termination (PROTOCOL.md §8)
Background goroutine, ticks every `min(10s, max(0.5s, idle/2))`:
1. Liveness probe: if an instance is registered, raw `net.Dial("unix", servername)` (NOT the
   connector / not on the serving path) — if it fails, `state.Clear()` + log. (Why raw dial: a
   crashed instance leaves a stale socket FILE; a connect attempt is authoritative. In Go there
   is no main-thread constraint, but a cheap raw dial is still the right, side-effect-free
   probe.) Do NOT `Touch()` on a successful probe (a probe is not user activity).
2. If `state.Active()==nil && state.IdleSeconds() >= idleTimeout` -> graceful
   `server.Shutdown(ctx)` and return.

## Signals + run
- Handle SIGTERM/SIGINT -> graceful shutdown (context cancel + `server.Shutdown`).
- `Run`: start the idle-watch goroutine, `server.ListenAndServe`, on exit stop the watcher and
  `nvim.CloseAll()`.
- `main()` returns an exit code: 0 on clean run or a no-op duplicate launch. Wire
  `cmd/braille-server/main.go` to call into `internal/server`.

## Acceptance criteria (mirror server/tests/test_daemon.py)
- [ ] arg defaults / env-overrides-default / flag-beats-env / empty-env-unset / `--status`
      parses (no-op until S4).
- [ ] pidfile lock is exclusive (second Acquire on the same path -> false) and per-port.
- [ ] `health_ok` true vs a live server, false when down.
- [ ] should-self-terminate only when no active + idle expired (injected clock).
- [ ] liveness probe clears a dead registered socket; keeps a live one; no-op when none; does
      NOT reset the idle clock for a live instance.
- [ ] `main` self-terminates when idle; self-terminates after a registered instance dies (probe
      path); exits 0 when the port is already served.

## Tests (`internal/server/daemon_test.go`)
Use `t.TempDir()` for the cache dir (set `XDG_CACHE_HOME`), free-port helper, injected monotonic
clock, and live/dead temp unix sockets for the probe tests — direct ports of the Python cases.
