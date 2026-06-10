---
id: "00043"
title: 'braille-server: host-only operator diagnostics — status file + --status (internal/server/status.go)'
state: done
priority: 1
parent: "00035"
blocked-by:
    - "00042"
domains:
    - braille-architecture
files:
    - internal/server/status.go
    - internal/server/status_test.go
    - server/braille_server/daemon.py
    - PROTOCOL.md
history:
    - at: 2026-06-10T03:47:58.407101672-03:00
      commit: 7edc14b
      change:
        - created
      editor: ff38ed9a-a22a-401d-88da-2e44ca7caa56
    - at: 2026-06-10T04:52:32.582155062-03:00
      commit: 474e37a
      change:
        - claimed
      editor: 01289b19-9fb0-4a26-9720-7977cdad76c0
    - at: 2026-06-10T04:59:00.672004664-03:00
      commit: 4fc58ae
      change:
        - state:done
      editor: 01289b19-9fb0-4a26-9720-7977cdad76c0
completion-summary: |-
    Ported the host-only operator diagnostics to internal/server/status.go: a per-port <cache>/braille-server-<port>.status JSON mirror ({servername, cwd, registered_at}) written atomically (temp+rename) via State.onChange, plus a --status subcommand (printStatus) that reads the file, probes the recorded socket, and prints servername/cwd/registered/idle/reachability. Wired in Main: --status short-circuits before any lock/bind/log side effects; the daemon now constructs State with WithOnChange(writeStatusFile); a clean shutdown clears the file so --status stays honest.

    Divergences from the task body (code is the source of truth):
    - Used unexported names matching the package convention (statusPath/writeStatusFile/printStatus) instead of the sketch's exported WriteStatusFile/StatusPath/PrintStatus. statusPath(port) takes only the port and uses cacheDir() internally, mirroring the existing pidfilePath(port) — not the sketch's StatusPath(cacheDir, port). printStatus(port, io.Writer) keeps the writer seam for tests; Main passes os.Stdout.
    - socketReachable already existed in daemon.go (added in S3) and is shared with the idle-watch probe, so I reused it rather than re-defining it in status.go; its test (TestSocketReachableTrueForLiveSocketFalseOtherwise) already exists in daemon_test.go, so I did not duplicate it.
    - Removed the now-obsolete S3 placeholder TestMainStatusIsReservedNoop from daemon_test.go (superseded by the real status tests).
    - registered_at is stored as whole unix seconds (ActiveInstance.RegisteredAt.Unix()) rather than Python's sub-second float — enough for the idle/registered display.
    - gofmt-normalized a pre-existing whitespace misalignment in daemon.go's run().

    Tests (status_test.go): per-port path; write roundtrip+clear (atomic); State.onChange mirror on register/switch/no-op-deregister/real-deregister/clear; --status no-instance/live-reachable/dead-unreachable via Main+captured stdout; --status short-circuits before bind; and the invariant check that GET /status is 404 (no VM-facing surface). All server tests pass; go build/vet/gofmt clean; manual --status smoke test prints the no-instance line, exit 0.
---
Port the host-only operator diagnostics from `server/braille_server/daemon.py` (the
status-file mirror + `--status` reader + socket-reachable probe). PROTOCOL.md §8 "Operator
diagnostics". Read the source + `task-manager/tasks/00021/00030/go-migration-findings.md`.
Builds on S3 (daemon) and S1 (State.onChange).

## SECURITY INVARIANT (do not break — invariant #3)
The active instance's `servername` (socket path) and `cwd` are HOST-ONLY. They must NEVER be
served over the VM-facing HTTP API. There is deliberately NO `/status` HTTP endpoint (the daemon
binds the host gateway IP, so an endpoint would be VM-reachable). The mechanism is a host-only
FILE side channel, exactly as in Python.

## What to build (`internal/server/status.go`)
1. **Status file mirror.** Per-port `<cache>/braille-server-<port>.status`, JSON
   `{servername, cwd, registered_at}`. Bound as `State.onChange` (wired in S3's `main`): on
   register write atomically (temp file + rename), on clear/deregister remove. Best-effort —
   failure must never disturb request handling (log at debug, swallow OSError-equivalents).
   `registered_at` is the wall-clock unix time from `ActiveInstance.RegisteredAt`.
2. **socket-reachable probe.** `func socketReachable(servername string, timeout time.Duration)
   bool` — raw `net.DialTimeout("unix", servername, timeout)`; true iff it connects. Distinguishes
   a live instance from one that exited without deregistering (stale socket file ->
   ECONNREFUSED). Non-unix host -> false.
3. **`--status` subcommand.** A short-lived invocation (handled in `main` BEFORE any
   lock/bind/logging side effects): read the per-port status file, probe the recorded socket,
   print `servername`, `cwd`, `registered` time, `idle` seconds since register, and
   `socket: reachable|unreachable (instance gone?)`. With no file / no instance, print
   "braille-server: no active instance is registered." Always exit 0.

## API sketch
```go
func WriteStatusFile(path string, inst *ActiveInstance) // nil -> remove; atomic write otherwise
func StatusPath(cacheDir string, port int) string
func PrintStatus(port int, w io.Writer) int             // reads file + probes socket; returns 0
func socketReachable(servername string, timeout time.Duration) bool
```
Wire in S3's `main`: construct `State` with `WithOnChange(func(i){ WriteStatusFile(statusPath, i) })`,
and short-circuit on `--status` before the lock/bind. On clean daemon shutdown, clear the file so
`--status` stays honest.

## Acceptance criteria (mirror server/tests/test_daemon.py)
- [ ] status path is per-port; write/roundtrip/clear works (atomic temp+rename; reader never
      sees a half-written file).
- [ ] `State.onChange` mirrors the status file (register writes it, clear removes it).
- [ ] socket-reachable true for a live temp unix socket, false otherwise.
- [ ] `--status`: no-instance message; reports a live instance (socket reachable); reports a dead
      socket as unreachable; exit 0 in all cases.
- [ ] No VM-facing surface added: assert the router (S2) still exposes only the 5 endpoints — a
      `GET /status` returns 404.

## Tests (`internal/server/status_test.go`)
`t.TempDir()` cache dir, live/dead temp unix sockets, capture stdout via an `io.Writer`. Direct
ports of `test_status_*`, `test_write_status_file_*`, `test_state_on_change_mirrors_status_file`,
`test_socket_reachable_*`, `test_print_status_*`, `test_main_status_*`.
