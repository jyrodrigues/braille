package server

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// freePort grabs an unused localhost port and releases it (small TOCTOU race, fine
// for tests) — mirrors test_daemon.py::_free_port.
func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("free port: %v", err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	return port
}

// liveUnixSocket binds+listens an AF_UNIX socket under a SHORT temp dir (the ~108-byte
// sun_path limit rules out t.TempDir's long names) so socketReachable sees a live
// listener. The dir is cleaned up automatically.
func liveUnixSocket(t *testing.T) (path string, ln net.Listener) {
	t.Helper()
	dir, err := os.MkdirTemp("", "brl")
	if err != nil {
		t.Fatalf("tempdir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path = filepath.Join(dir, "n.sock")
	ln, err = net.Listen("unix", path)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	return path, ln
}

// waitHealthy blocks until host:port answers GET /health, or fails the test.
func waitHealthy(t *testing.T, port int) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if healthOK("127.0.0.1", port, healthProbeTimeout) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("daemon did not become healthy on port %d", port)
}

// ── Config precedence (PROTOCOL.md §3) ────────────────────────────────────────────

func TestArgsDefaults(t *testing.T) {
	t.Setenv("BRAILLE_HOST", "")
	t.Setenv("BRAILLE_PORT", "")
	a, err := parseArgs(nil)
	if err != nil {
		t.Fatalf("parseArgs: %v", err)
	}
	if a.host != "127.0.0.1" || a.port != 8801 || a.idleTimeout != 300.0 || a.logLevel != "info" {
		t.Fatalf("defaults = %+v", a)
	}
}

func TestArgsEnvOverridesDefault(t *testing.T) {
	t.Setenv("BRAILLE_HOST", "10.1.2.3")
	t.Setenv("BRAILLE_PORT", "9001")
	a, err := parseArgs(nil)
	if err != nil {
		t.Fatalf("parseArgs: %v", err)
	}
	if a.host != "10.1.2.3" || a.port != 9001 {
		t.Fatalf("env-seeded args = %+v", a)
	}
}

func TestArgsFlagBeatsEnv(t *testing.T) {
	t.Setenv("BRAILLE_HOST", "10.1.2.3")
	t.Setenv("BRAILLE_PORT", "9001")
	a, err := parseArgs([]string{"--host", "127.0.0.1", "--port", "8801", "--idle-timeout", "2"})
	if err != nil {
		t.Fatalf("parseArgs: %v", err)
	}
	if a.host != "127.0.0.1" || a.port != 8801 || a.idleTimeout != 2.0 {
		t.Fatalf("flag-beats-env args = %+v", a)
	}
}

func TestArgsEmptyEnvTreatedAsUnset(t *testing.T) {
	t.Setenv("BRAILLE_HOST", "")
	t.Setenv("BRAILLE_PORT", "")
	a, err := parseArgs(nil)
	if err != nil {
		t.Fatalf("parseArgs: %v", err)
	}
	if a.host != "127.0.0.1" || a.port != 8801 {
		t.Fatalf("empty-env args = %+v (empty should mean unset → defaults)", a)
	}
}

func TestArgsStatusDefaultsOffAndParses(t *testing.T) {
	if a, _ := parseArgs(nil); a.status {
		t.Fatal("--status should default off")
	}
	if a, _ := parseArgs([]string{"--status"}); !a.status {
		t.Fatal("--status should parse to true")
	}
}

// ── Single-instance guard ─────────────────────────────────────────────────────────

func TestPidFileLockIsExclusive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "braille-server-8801.pid")

	first := NewPidFileLock(path)
	if !first.Acquire() {
		t.Fatal("first Acquire should succeed")
	}
	first.WritePid()
	if data, _ := os.ReadFile(path); !isAllDigits(strings.TrimSpace(string(data))) {
		t.Fatalf("pid not recorded: %q", data)
	}

	second := NewPidFileLock(path)
	if second.Acquire() {
		t.Fatal("second Acquire on a held lock should return false")
	}

	first.Release()
	third := NewPidFileLock(path) // released → re-acquirable
	if !third.Acquire() {
		t.Fatal("Acquire after Release should succeed")
	}
	third.Release()
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func TestPidfilePathIsPerPort(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if pidfilePath(8801) == pidfilePath(9001) {
		t.Fatal("pidfile path must differ per port")
	}
	if got := filepath.Base(pidfilePath(8801)); got != "braille-server-8801.pid" {
		t.Fatalf("pidfile name = %q", got)
	}
}

func TestHealthOKTrueAgainstLiveServerFalseWhenDown(t *testing.T) {
	ts := httptest.NewServer(NewRouter(NewState(), nil, discardLogger()))
	defer ts.Close()
	_, portStr, _ := net.SplitHostPort(ts.Listener.Addr().String())
	port, _ := strconv.Atoi(portStr)

	if !healthOK("127.0.0.1", port, healthProbeTimeout) {
		t.Fatal("healthOK should be true against the live server")
	}
	if healthOK("127.0.0.1", freePort(t), healthProbeTimeout) {
		t.Fatal("healthOK should be false when nothing is listening")
	}
}

// ── Idle self-termination predicate ───────────────────────────────────────────────

func TestShouldSelfTerminateOnlyWhenNoActiveAndExpired(t *testing.T) {
	now := time.Duration(0)
	s := NewState(WithClock(func() time.Duration { return now })) // construction reads clock at 0

	now = 1 * time.Second
	if shouldSelfTerminate(s, 2.0) {
		t.Fatal("idle 1s < 2s should not self-terminate")
	}
	now = 2 * time.Second
	if !shouldSelfTerminate(s, 2.0) {
		t.Fatal("idle 2s >= 2s with no instance should self-terminate")
	}

	s.Register("/run/a", "/proj") // touches at t=2
	now = 100 * time.Second
	if shouldSelfTerminate(s, 2.0) {
		t.Fatal("a registered instance keeps the daemon alive")
	}

	s.Deregister("/run/a")
	if !shouldSelfTerminate(s, 2.0) {
		t.Fatal("gone again → idle expired → self-terminate")
	}
}

// ── Idle-watch liveness probe ─────────────────────────────────────────────────────

func TestProbeClearsADeadRegisteredSocket(t *testing.T) {
	s := NewState()
	s.Register("/run/gone.sock", "/proj") // nothing is listening there
	probeLiveness(s, discardLogger())
	if s.Active() != nil {
		t.Fatal("dead socket → slot should be cleared so idle reaping can proceed")
	}
}

func TestProbeKeepsALiveRegisteredSocket(t *testing.T) {
	path, ln := liveUnixSocket(t)
	defer ln.Close()
	s := NewState()
	s.Register(path, "/proj")
	probeLiveness(s, discardLogger())
	if a := s.Active(); a == nil || a.Servername != path {
		t.Fatalf("live socket should stay registered, active = %+v", a)
	}
}

func TestProbeIsANoopWhenNoInstance(t *testing.T) {
	s := NewState()
	probeLiveness(s, discardLogger()) // must not panic
	if s.Active() != nil {
		t.Fatal("no instance → still none after probe")
	}
}

func TestProbeDoesNotResetIdleClockForLiveInstance(t *testing.T) {
	path, ln := liveUnixSocket(t)
	defer ln.Close()
	now := time.Duration(0)
	s := NewState(WithClock(func() time.Duration { return now }))
	s.Register(path, "/proj") // touches at t=0
	now = 5 * time.Second
	probeLiveness(s, discardLogger()) // live → kept, but must NOT reset the clock
	if got := s.IdleSeconds(); got != 5.0 {
		t.Fatalf("idle = %.1fs, want 5.0 (measured from register, not the probe)", got)
	}
}

func TestSocketReachableTrueForLiveSocketFalseOtherwise(t *testing.T) {
	path, ln := liveUnixSocket(t)
	defer ln.Close()
	if !socketReachable(path, socketProbeTimeout) {
		t.Fatal("live socket should be reachable")
	}
	if socketReachable(filepath.Join(filepath.Dir(path), "nope.sock"), socketProbeTimeout) {
		t.Fatal("absent socket should be unreachable")
	}
	if socketReachable("", socketProbeTimeout) {
		t.Fatal("empty servername should be unreachable")
	}
}

// ── End-to-end Main() ─────────────────────────────────────────────────────────────

func TestMainStatusIsReservedNoop(t *testing.T) {
	// --status is parsed and reserved here (S4 implements the diagnostic). It must
	// exit 0 without binding a port or spawning a daemon.
	if rc := Main([]string{"--status", "--port", "8801"}); rc != 0 {
		t.Fatalf("Main --status rc = %d, want 0", rc)
	}
}

func TestMainSelfTerminatesWhenIdle(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	port := freePort(t)
	done := make(chan int, 1)
	go func() {
		done <- Main([]string{"--host", "127.0.0.1", "--port", strconv.Itoa(port), "--idle-timeout", "1"})
	}()
	select {
	case rc := <-done:
		if rc != 0 {
			t.Fatalf("rc = %d, want 0", rc)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("daemon did not self-terminate within 15s")
	}
}

func TestMainSelfTerminatesAfterRegisteredInstanceDies(t *testing.T) {
	// The orphan-reap path: register a (live) instance, then kill its socket with NO
	// further /tools or /call. The idle-watch liveness probe clears the silently-dead
	// slot and the daemon self-terminates within the idle-timeout.
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	path, ln := liveUnixSocket(t)
	port := freePort(t)
	done := make(chan int, 1)
	go func() {
		done <- Main([]string{"--host", "127.0.0.1", "--port", strconv.Itoa(port), "--idle-timeout", "1"})
	}()

	waitHealthy(t, port)

	body := fmt.Sprintf(`{"servername":%q,"cwd":"/proj"}`, path)
	resp, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d/register", port), "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("register status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	ln.Close() // the instance "dies": close its socket, no /deregister

	select {
	case rc := <-done:
		if rc != 0 {
			t.Fatalf("rc = %d, want 0", rc)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("daemon did not self-terminate after the instance died")
	}
}

func TestMainExitsZeroWhenPortAlreadyServed(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	ts := httptest.NewServer(NewRouter(NewState(), nil, discardLogger()))
	defer ts.Close()
	_, portStr, _ := net.SplitHostPort(ts.Listener.Addr().String())
	port, _ := strconv.Atoi(portStr)

	rc := Main([]string{"--host", "127.0.0.1", "--port", strconv.Itoa(port), "--idle-timeout", "60"})
	if rc != 0 {
		t.Fatalf("rc = %d, want 0 (redundant launch exits without binding)", rc)
	}
	if !healthOK("127.0.0.1", port, healthProbeTimeout) {
		t.Fatal("the original server should still be up")
	}
}
