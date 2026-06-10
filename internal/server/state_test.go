package server

import (
	"sync"
	"testing"
	"time"
)

// scriptedClock mirrors Python's iter([...]) clock: it hands back the supplied
// durations in order, one per call. Running past the end panics, surfacing a
// mis-budgeted test rather than silently reusing a tick.
func scriptedClock(ticks ...time.Duration) func() time.Duration {
	i := 0
	return func() time.Duration {
		d := ticks[i]
		i++
		return d
	}
}

// TestRegisterReturnsPreviousAndReplaces mirrors
// test_register_returns_previous_and_replaces: the first register has no previous
// and the second returns the first's cwd while replacing the slot (single-active).
func TestRegisterReturnsPreviousAndReplaces(t *testing.T) {
	s := NewState()

	if prev := s.Register("/run/a", "/proj/a"); prev != nil {
		t.Fatalf("first register: want nil previous, got %q", *prev)
	}
	if a := s.Active(); a == nil || a.Servername != "/run/a" || a.Cwd != "/proj/a" {
		t.Fatalf("active after first register = %+v", a)
	}

	prev := s.Register("/run/b", "/proj/b")
	if prev == nil || *prev != "/proj/a" {
		t.Fatalf("second register: want previous cwd /proj/a, got %v", prev)
	}
	if a := s.Active(); a == nil || a.Servername != "/run/b" || a.Cwd != "/proj/b" {
		t.Fatalf("active after replace = %+v (should be single-active /run/b)", a)
	}
}

// TestRegisterStampsWallClock proves RegisteredAt comes from the wall clock, not
// the injected idle clock: even with a scripted idle clock, RegisteredAt lands
// between the call's before/after wall-clock bracket.
func TestRegisterStampsWallClock(t *testing.T) {
	s := NewState(WithClock(scriptedClock(0, 0))) // init + register idle-clock reads

	before := time.Now()
	s.Register("/run/a", "/proj")
	after := time.Now()

	got := s.Active().RegisteredAt
	if got.Before(before) || got.After(after) {
		t.Fatalf("RegisteredAt %v outside wall-clock bracket [%v, %v] — should be wall clock", got, before, after)
	}
}

// TestRegisterResetsIdleClock mirrors test_register_resets_idle_clock: with the
// scripted clock [100, 100, 250] (init, register, idle read) the idle seconds are
// measured from the register, giving 150.
func TestRegisterResetsIdleClock(t *testing.T) {
	s := NewState(WithClock(scriptedClock(100*time.Second, 100*time.Second, 250*time.Second)))

	s.Register("/run/a", "/proj")

	if got := s.IdleSeconds(); got != 150.0 {
		t.Fatalf("IdleSeconds = %v, want 150 (250 - register-reset 100)", got)
	}
}

// TestTouchResetsIdleClock checks Touch re-seeds lastActivity on the injected
// clock and IdleSeconds measures from it. Ticks: init=10, read=30 (→20),
// touch=100, read=130 (→30).
func TestTouchResetsIdleClock(t *testing.T) {
	s := NewState(WithClock(scriptedClock(10*time.Second, 30*time.Second, 100*time.Second, 130*time.Second)))

	if got := s.IdleSeconds(); got != 20.0 {
		t.Fatalf("IdleSeconds before touch = %v, want 20 (30 - init 10)", got)
	}
	s.Touch()
	if got := s.IdleSeconds(); got != 30.0 {
		t.Fatalf("IdleSeconds after touch = %v, want 30 (130 - touch 100)", got)
	}
}

// TestDeregisterOnlyClearsMatching mirrors
// test_deregister_only_clears_matching_servername: a non-matching deregister is a
// no-op; a matching one clears; and it is idempotent thereafter.
func TestDeregisterOnlyClearsMatching(t *testing.T) {
	s := NewState()
	s.Register("/run/a", "/proj/a")

	s.Deregister("/run/other")
	if s.Active() == nil {
		t.Fatal("non-matching deregister cleared the slot")
	}

	s.Deregister("/run/a")
	if s.Active() != nil {
		t.Fatal("matching deregister did not clear the slot")
	}

	// Idempotent: deregistering the now-empty slot must not panic or revive it.
	s.Deregister("/run/a")
	if s.Active() != nil {
		t.Fatal("deregister on empty slot produced a non-nil active")
	}
}

// TestOnChangeMirrors mirrors the on_change parity expectation: the callback fires
// with the new instance on register, with nil on a real clear/deregister, and
// NEVER on a no-op deregister or a clear of an already-empty slot.
func TestOnChangeMirrors(t *testing.T) {
	var calls []*ActiveInstance
	s := NewState(WithOnChange(func(a *ActiveInstance) { calls = append(calls, a) }))

	s.Register("/run/a", "/proj/a") // fire: instance a
	s.Deregister("/run/other")      // no-op: no fire
	s.Register("/run/b", "/proj/b") // fire: instance b (revokes a)
	s.Deregister("/run/b")          // fire: nil (real clear)
	s.Deregister("/run/b")          // no-op: already empty
	s.Clear()                       // no-op: already empty
	s.Register("/run/c", "/proj/c") // fire: instance c
	s.Clear()                       // fire: nil (real clear)

	if len(calls) != 5 {
		t.Fatalf("onChange fired %d times, want 5; calls=%v", len(calls), calls)
	}
	wantServer := func(i int, name string) {
		t.Helper()
		if calls[i] == nil || calls[i].Servername != name {
			t.Fatalf("call %d = %v, want instance %q", i, calls[i], name)
		}
	}
	wantNil := func(i int) {
		t.Helper()
		if calls[i] != nil {
			t.Fatalf("call %d = %v, want nil", i, calls[i])
		}
	}
	wantServer(0, "/run/a")
	wantServer(1, "/run/b")
	wantNil(2)
	wantServer(3, "/run/c")
	wantNil(4)
}

// TestClearUnconditional checks Clear empties any registered instance and fires
// onChange(nil) only when something actually changed.
func TestClearUnconditional(t *testing.T) {
	var calls []*ActiveInstance
	s := NewState(WithOnChange(func(a *ActiveInstance) { calls = append(calls, a) }))

	s.Clear() // empty → no change
	if len(calls) != 0 {
		t.Fatalf("Clear on empty slot fired onChange %d times, want 0", len(calls))
	}

	s.Register("/run/a", "/proj") // call 0: instance
	s.Clear()                     // call 1: nil
	if s.Active() != nil {
		t.Fatal("Clear left a non-nil active")
	}
	if len(calls) != 2 || calls[1] != nil {
		t.Fatalf("after register+clear, calls=%v, want [instance, nil]", calls)
	}
}

// TestActiveInitiallyNil checks a fresh State has no controlled instance.
func TestActiveInitiallyNil(t *testing.T) {
	if a := NewState().Active(); a != nil {
		t.Fatalf("fresh State.Active() = %+v, want nil", a)
	}
}

// TestOnChangeFiresOutsideLock guards the documented invariant that onChange runs
// outside the mutex. The callback re-enters State (Active/IdleSeconds); if those
// ran under the same held lock with a plain Mutex, this would deadlock and the
// test would hang/panic instead of passing.
func TestOnChangeFiresOutsideLock(t *testing.T) {
	var seen *ActiveInstance
	var s *State
	s = NewState(WithOnChange(func(a *ActiveInstance) {
		_ = s.Active()      // re-entrant read — would deadlock if held under the lock
		_ = s.IdleSeconds() // ditto
		seen = a
	}))

	s.Register("/run/a", "/proj")
	if seen == nil || seen.Servername != "/run/a" {
		t.Fatalf("onChange saw %v, want instance /run/a", seen)
	}
}

// TestConcurrentAccessIsRaceFree exercises the concurrency criterion: the HTTP and
// idle-watch goroutines both touch State, so all field access must be guarded. Run
// with -race to catch an unguarded field.
func TestConcurrentAccessIsRaceFree(t *testing.T) {
	s := NewState()
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.Register("/run/x", "/proj")
			_ = s.Active()
			_ = s.IdleSeconds()
			s.Touch()
			s.Deregister("/run/x")
			s.Clear()
		}()
	}
	wg.Wait()
}
