// Package server is braille-server: the host-side thin router that owns the one
// active NeoVim instance and relays the manifest/dispatch contract to it
// (PROTOCOL.md §2, §4). This file is the foundational piece — the single
// active-instance slot plus the idle clock (PROTOCOL.md invariant #2, §8),
// ported from server/braille_server/state.py with the SAME observable behavior
// and nothing more (no HTTP, no nvim).
package server

import (
	"sync"
	"time"
)

// ActiveInstance is the one controlled NeoVim instance (PROTOCOL.md §4.2).
//
// Servername is its v:servername socket path (what the connector attaches to);
// Cwd is its root (getcwd()), used both for `previous` reporting and as the
// path-confinement root. RegisteredAt is a wall-clock timestamp for
// logging/diagnostics and --status only — never for idle math.
//
// It is treated as immutable: State only ever replaces the whole pointer, never
// mutates fields in place, so handing the pointer out from Active() is safe
// (mirrors Python's frozen dataclass).
type ActiveInstance struct {
	Servername   string
	Cwd          string
	RegisteredAt time.Time
}

// State is the thread-safe holder of the one active-instance slot plus an idle
// clock. Two goroutines touch it concurrently — the HTTP handlers
// (register/call/…) and daemon.go's background idle-watch, which reads
// Active()/IdleSeconds() to decide when to self-terminate — so every field
// access is mutex-guarded. A plain sync.Mutex suffices (not Python's RLock):
// onChange is the only callback and it fires OUTSIDE the lock, so no method ever
// re-enters while holding it.
//
// The idle clock uses an injectable monotonic clock (defaulting to a
// process-monotonic source) so the lifecycle's idle-timeout and its tests are
// deterministic. Every successful registration or reach of the instance Touch()es
// it, resetting the idle countdown (PROTOCOL.md §8).
//
// onChange, if set, fires whenever the slot *changes* — a register, or a
// deregister/clear that actually emptied it — passing the new *ActiveInstance or
// nil. daemon.go uses it to mirror the identity to a host-only status file for
// `braille-server --status`. It is invoked outside the lock and must not panic.
type State struct {
	mu           sync.Mutex
	active       *ActiveInstance
	lastActivity time.Duration
	clock        func() time.Duration
	onChange     func(*ActiveInstance)
}

// StateOption customizes a State at construction (mirrors Python's keyword args
// clock= / on_change=).
type StateOption func(*State)

// WithClock injects a monotonic clock — tests pass a scripted source returning
// fixed time.Duration values for deterministic idle math (replicating Python's
// iter([...]) clock).
func WithClock(clock func() time.Duration) StateOption {
	return func(s *State) { s.clock = clock }
}

// WithOnChange registers the slot-change callback. It fires on register and on a
// real clear/deregister (never on a no-op), outside the lock, and must not panic.
func WithOnChange(onChange func(*ActiveInstance)) StateOption {
	return func(s *State) { s.onChange = onChange }
}

// NewState builds the active-instance holder. By default the idle clock is a
// process-monotonic source; pass WithClock to override it. The clock is read once
// here to seed lastActivity, exactly as Python's __init__ does — so options are
// applied before that read and an injected clock's first tick seeds the slot.
func NewState(opts ...StateOption) *State {
	s := &State{}
	for _, opt := range opts {
		opt(s)
	}
	if s.clock == nil {
		s.clock = monotonicClock()
	}
	s.lastActivity = s.clock()
	return s
}

// Active returns the currently controlled instance, or nil if none.
func (s *State) Active() *ActiveInstance {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active
}

// Register makes servername the sole active instance, revoking any previous, and
// resets the idle clock. It returns the *previous* instance's cwd (or nil if there
// was none) so the plugin can print "now controlling" vs. "switched (revoked: …)".
// RegisteredAt is stamped with the wall clock, independent of the injected idle
// clock. onChange fires with the new instance, outside the lock.
func (s *State) Register(servername, cwd string) (previousCwd *string) {
	s.mu.Lock()
	if s.active != nil {
		prev := s.active.Cwd
		previousCwd = &prev
	}
	s.active = &ActiveInstance{
		Servername:   servername,
		Cwd:          cwd,
		RegisteredAt: time.Now(),
	}
	s.lastActivity = s.clock()
	newActive := s.active
	s.mu.Unlock()

	s.notify(newActive)
	return previousCwd
}

// Deregister clears the slot iff servername is the active one; deregistering a
// non-active or unknown servername is a no-op with NO onChange (PROTOCOL.md §4.3,
// idempotent).
func (s *State) Deregister(servername string) {
	s.mu.Lock()
	changed := s.active != nil && s.active.Servername == servername
	if changed {
		s.active = nil
	}
	s.mu.Unlock()

	if changed {
		s.notify(nil)
	}
}

// Clear drops the active instance unconditionally (used when its socket is found
// dead). onChange(nil) fires only if something was actually cleared.
func (s *State) Clear() {
	s.mu.Lock()
	changed := s.active != nil
	s.active = nil
	s.mu.Unlock()

	if changed {
		s.notify(nil)
	}
}

// Touch resets the idle clock — called on every successful reach of the instance.
func (s *State) Touch() {
	s.mu.Lock()
	s.lastActivity = s.clock()
	s.mu.Unlock()
}

// IdleSeconds reports seconds since the last registration or successful reach of
// the instance, measured on the injected monotonic clock.
func (s *State) IdleSeconds() float64 {
	s.mu.Lock()
	d := s.clock() - s.lastActivity
	s.mu.Unlock()
	return d.Seconds()
}

// notify invokes onChange outside the lock. It is the only callback path, which is
// why a plain Mutex (not an RLock) is safe.
func (s *State) notify(active *ActiveInstance) {
	if s.onChange != nil {
		s.onChange(active)
	}
}

// monotonicClock returns a process-monotonic source mirroring Python's
// time.monotonic: it reports elapsed time since a fixed base, so only differences
// (which is all IdleSeconds ever computes) are meaningful. time.Since reads the
// monotonic clock embedded in base, so it is immune to wall-clock jumps.
func monotonicClock() func() time.Duration {
	base := time.Now()
	return func() time.Duration { return time.Since(base) }
}
