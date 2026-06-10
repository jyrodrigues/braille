---
id: "00040"
title: 'braille-server: active-instance state slot + idle clock (internal/server/state.go)'
state: in-progress
priority: 1
parent: "00035"
blocked-by:
    - "00038"
domains:
    - braille-architecture
files:
    - internal/server/state.go
    - internal/server/state_test.go
    - server/braille_server/state.py
    - PROTOCOL.md
history:
    - at: 2026-06-10T03:46:38.568430748-03:00
      commit: dda9fcf
      change:
        - created
      editor: ff38ed9a-a22a-401d-88da-2e44ca7caa56
    - at: 2026-06-10T04:25:26.772425718-03:00
      commit: 5d32567
      change:
        - claimed
      editor: e929e272-071d-4634-9304-f8e61bb15f6c
---
Port `server/braille_server/state.py` to Go. This is the single active-instance slot + idle
clock (PROTOCOL.md invariant #2, §8). Pure, no HTTP, no nvim. Read the source file and
`task-manager/tasks/00021/00030/go-migration-findings.md`.

## What to build (`internal/server/state.go`)
```go
package server

import "time"

// ActiveInstance is the one controlled NeoVim instance (PROTOCOL.md §4.2).
type ActiveInstance struct {
    Servername   string
    Cwd          string
    RegisteredAt time.Time // wall-clock, diagnostics/--status only
}

// State is the thread-safe single-slot holder + idle clock.
// clock is an injectable monotonic source for deterministic tests (mirrors Python's `clock`).
// onChange fires when the slot CHANGES (register, or a deregister/clear that emptied it),
// passing *ActiveInstance or nil; invoked outside the lock; must not panic.
type State struct{ /* mutex, active *ActiveInstance, lastActivity, clock func() time.Duration, onChange func(*ActiveInstance) */ }

func NewState(opts ...StateOption) *State          // WithClock(...), WithOnChange(...)

func (s *State) Active() *ActiveInstance
func (s *State) Register(servername, cwd string) (previousCwd *string) // returns prev cwd or nil; resets idle clock
func (s *State) Deregister(servername string)      // clears iff servername matches active (idempotent)
func (s *State) Clear()                             // unconditional (dead socket)
func (s *State) Touch()                             // reset idle clock on successful reach
func (s *State) IdleSeconds() float64
```

## Behavioral parity with state.py (assert each)
- `Register` returns the PREVIOUS instance's cwd (or nil) and replaces the slot (single-active);
  resets the idle clock; sets `RegisteredAt = wall clock now`.
- `Deregister(servername)` only clears when it matches the active servername; otherwise no-op
  and NO onChange (PROTOCOL.md §4.3 idempotent).
- `Clear` drops unconditionally, fires onChange(nil) only if something changed.
- `Touch` resets the idle clock; `IdleSeconds` = monotonic now - lastActivity.
- onChange fires on register and on real clear/deregister, never on a no-op deregister.
- Concurrency: all field access mutex-guarded (the HTTP goroutine and the idle-watch goroutine
  both touch this — same reason as Python's RLock). onChange called OUTSIDE the lock.

## Acceptance criteria
- [ ] `go test ./internal/server/...` passes for state.
- [ ] Mirrors these Python tests (`server/tests/test_app.py`,
      `server/tests/test_daemon.py`): register-returns-previous-and-replaces;
      register-resets-idle-clock (injected clock); deregister-only-clears-matching;
      on_change-mirrors (callback fires with instance / nil at the right times);
      idle_seconds uses the injected monotonic clock.

## Tests (`internal/server/state_test.go`)
Use an injectable clock returning scripted `time.Duration` values for deterministic idle tests
(replicating Python's `iter([...])` clock). Capture onChange calls into a slice and assert.
