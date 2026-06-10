---
id: "00025"
title: Idle-watch should actively probe a registered instance's liveness
state: in-progress
priority: 1
parent: "00021"
domains:
    - braille-architecture
files:
    - server/braille_server/daemon.py
    - server/braille_server/nvim_client.py
    - server/braille_server/state.py
    - server/tests/test_daemon.py
history:
    - at: 2026-06-10T01:14:30.742026267-03:00
      commit: 6100a4d
      change:
        - created
      editor: 1c87fb18-8f4f-4cc9-b226-95168bac86e5
    - at: 2026-06-10T02:53:26.602719328-03:00
      commit: 8c795ea
      change:
        - claimed
      editor: b003061b-7425-47a3-ab8f-314a52b14936
---
# Idle-watch should actively probe a registered instance's liveness

## Problem
The daemon self-terminates only when there is NO registered instance:

```python
def _should_self_terminate(state, idle_timeout):
    return state.active is None and state.idle_seconds() >= idle_timeout
```

(`server/braille_server/daemon.py`, `_idle_watch` / `_should_self_terminate`.)

A dead socket (NeoVim quit/crashed without `POST /deregister`) is only detected
**reactively**, on the next `/tools` or `/call` that fails to reach it (then
`state.clear()` runs and the idle clock starts). If Claude never calls again, the slot
stays "active" forever and the daemon never reaps itself — an orphan process lingering
indefinitely, also pinning the port.

## Goal
On each idle-watch tick, if there IS a registered instance, actively verify its socket is
still alive. If it's gone, clear the slot (`state.clear()`). After that, the EXISTING idle
logic takes over: `active is None`, the clock runs out, the daemon self-reaps exactly as it
already does. No new shutdown path needed — just earlier detection.

## Design notes
- The probe must be CHEAP and must not interfere with real request handling. Options:
  - Reuse `NvimClient` to attempt a trivial `exec_lua` (e.g. `return 1`) against
    `state.active.servername`; on `NvimUnreachable`, clear the slot.
  - Or a lighter check: `os.stat` the `servername` socket path (unix socket file exists).
    Note a stale socket file can exist after a crash, so the pynvim attach/exec probe is
    more authoritative — prefer it, fall back to stat only if attach is too heavy.
- Concurrency: the idle-watch runs on a background thread; `NvimClient` is already
  thread-safe (its own lock) and `ServerState` is lock-guarded. BUT remember the
  main-thread `set_wakeup_fd` constraint (see `app.py` docstring): a fresh `pynvim.attach`
  from a worker thread may fail for the wrong reason. Investigate whether reusing the
  EXISTING cached connection (already attached on the main thread) for a probe is safe, vs.
  attaching anew. Document the finding. If attaching from the watch thread is unsafe,
  prefer the socket-path stat probe, or signal the main thread to do the probe.
- Do not probe so often it adds load: tie it to the existing idle-watch interval
  (`_idle_watch` already computes `interval`).

## Changes
- `server/braille_server/daemon.py`: in `_idle_watch` (or a new helper), when
  `state.active is not None`, run the liveness probe; clear the slot on failure. Keep
  `_should_self_terminate` as-is (it already reaps once active is None).
- Possibly `server/braille_server/nvim_client.py`: add a small `is_alive(servername)`
  helper (a guarded trivial exec) if reusing pynvim.
- `server/braille_server/state.py`: no change expected (already has `clear()`).

## Acceptance criteria
- Register an instance, kill its NeoVim WITHOUT deregistering, and make NO further
  `/tools`/`/call`. Within ~one idle interval the slot is cleared, and within the
  idle-timeout the daemon self-terminates. (Today it would live forever.)
- A live, registered-but-idle instance is NOT reaped (probe succeeds → slot kept → clock
  keeps resetting only on real reaches; confirm the probe itself does or does not `touch()`
  — decide and document: a successful liveness probe should NOT reset the user-activity
  idle clock, otherwise an idle-but-alive instance keeps the daemon up forever, which may
  or may not be desired — DECIDE and document).
- `server/tests/test_daemon.py` extended with a fake nvim that goes unreachable, asserting
  the slot clears and shutdown follows.

## Test
`cd server && uv run pytest`.

## Cross-reference
Complements the host-side diagnostic task (00024): both concern instance liveness. The
`--status` "socket reachable?" check there can share the `is_alive` helper added here.
