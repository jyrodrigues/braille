package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// captureStdout redirects os.Stdout for the duration of fn and returns what was
// written. Used by the Main-level --status tests, which print through os.Stdout —
// mirrors pytest's capsys around main().
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = w
	done := make(chan string, 1)
	go func() {
		var buf bytes.Buffer
		_, _ = io.Copy(&buf, r)
		done <- buf.String()
	}()
	fn()
	_ = w.Close()
	os.Stdout = old
	out := <-done
	_ = r.Close()
	return out
}

// ── Status file path & mirror ──────────────────────────────────────────────────────

func TestStatusPathIsPerPort(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if statusPath(8801) == statusPath(9001) {
		t.Fatal("status path must differ per port")
	}
	if got := filepath.Base(statusPath(8801)); got != "braille-server-8801.status" {
		t.Fatalf("status name = %q", got)
	}
}

func TestWriteStatusFileRoundtripAndClear(t *testing.T) {
	path := filepath.Join(t.TempDir(), "braille-server-8801.status")
	inst := &ActiveInstance{Servername: "/run/a.sock", Cwd: "/proj/a", RegisteredAt: time.Unix(1700, 0)}

	writeStatusFile(path, inst)
	var got map[string]any
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read status: %v", err)
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal status: %v", err)
	}
	want := map[string]any{"servername": "/run/a.sock", "cwd": "/proj/a", "registered_at": float64(1700)}
	if got["servername"] != want["servername"] || got["cwd"] != want["cwd"] || got["registered_at"] != want["registered_at"] {
		t.Fatalf("roundtrip = %v, want %v", got, want)
	}

	writeStatusFile(path, nil) // clear
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("clear should remove the file, stat err = %v", err)
	}
	writeStatusFile(path, nil) // idempotent: clearing an absent file is fine
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("re-clear should stay absent, stat err = %v", err)
	}
}

func TestStateOnChangeMirrorsStatusFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "braille-server-8801.status")
	state := NewState(WithOnChange(func(inst *ActiveInstance) { writeStatusFile(path, inst) }))

	state.Register("/run/a.sock", "/proj/a")
	if got := readServername(t, path); got != "/run/a.sock" {
		t.Fatalf("after register servername = %q", got)
	}

	state.Register("/run/b.sock", "/proj/b") // switch → rewrites with the new identity
	if got := readField(t, path, "cwd"); got != "/proj/b" {
		t.Fatalf("after switch cwd = %q", got)
	}

	state.Deregister("/run/other") // no-op: not the active one → file untouched
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("no-op deregister should leave the file, stat err = %v", err)
	}

	state.Deregister("/run/b.sock") // actually clears → file removed
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("real deregister should remove the file, stat err = %v", err)
	}

	state.Register("/run/c.sock", "/proj/c")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("re-register should recreate the file, stat err = %v", err)
	}
	state.Clear() // dead-socket path → file removed
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("clear should remove the file, stat err = %v", err)
	}
}

func readServername(t *testing.T, path string) string {
	t.Helper()
	return readField(t, path, "servername")
}

func readField(t *testing.T, path, field string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read status: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("unmarshal status: %v", err)
	}
	s, _ := m[field].(string)
	return s
}

// ── --status diagnostic ─────────────────────────────────────────────────────────────

func TestPrintStatusNoInstance(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir()) // no status file written yet
	var buf bytes.Buffer
	if rc := printStatus(8801, &buf); rc != 0 {
		t.Fatalf("rc = %d, want 0", rc)
	}
	if !strings.Contains(strings.ToLower(buf.String()), "no active instance") {
		t.Fatalf("output = %q, want a no-active-instance message", buf.String())
	}
}

func TestMainStatusReportsLiveInstance(t *testing.T) {
	// `braille-server --status` prints the active instance with a reachable socket.
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	path, ln := liveUnixSocket(t)
	defer ln.Close()
	writeStatusFile(statusPath(8801), &ActiveInstance{
		Servername: path, Cwd: "/proj/live", RegisteredAt: time.Unix(1, 0),
	})

	var rc int
	out := captureStdout(t, func() { rc = Main([]string{"--status", "--port", "8801"}) })
	if rc != 0 {
		t.Fatalf("rc = %d, want 0", rc)
	}
	if !strings.Contains(out, path) || !strings.Contains(out, "/proj/live") {
		t.Fatalf("output = %q, want servername + cwd", out)
	}
	if !strings.Contains(out, "idle:") {
		t.Fatalf("output = %q, want an idle line", out)
	}
	if !strings.Contains(out, "reachable") || strings.Contains(out, "unreachable") {
		t.Fatalf("output = %q, want reachable (and not unreachable)", out)
	}
}

func TestMainStatusReportsDeadSocket(t *testing.T) {
	// A registered identity whose socket is gone reads as unreachable, still exit 0.
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	writeStatusFile(statusPath(8801), &ActiveInstance{
		Servername: "/run/gone.sock", Cwd: "/proj/x", RegisteredAt: time.Unix(1, 0),
	})

	var rc int
	out := captureStdout(t, func() { rc = Main([]string{"--status", "--port", "8801"}) })
	if rc != 0 {
		t.Fatalf("rc = %d, want 0", rc)
	}
	if !strings.Contains(out, "unreachable") {
		t.Fatalf("output = %q, want unreachable", out)
	}
}

func TestMainStatusShortCircuitsBeforeBind(t *testing.T) {
	// --status must print and exit 0 without ever binding a port (it reads a file only).
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	port := freePort(t)
	var rc int
	_ = captureStdout(t, func() { rc = Main([]string{"--status", "--port", strconv.Itoa(port)}) })
	if rc != 0 {
		t.Fatalf("rc = %d, want 0", rc)
	}
	if healthOK("127.0.0.1", port, healthProbeTimeout) {
		t.Fatal("--status must not bind/serve the port")
	}
}

// ── No VM-facing surface added (architecture invariant #3) ──────────────────────────

func TestRouterExposesNoStatusEndpoint(t *testing.T) {
	// The status mechanism is a host-only file, NOT an HTTP endpoint: the router still
	// exposes only the 5 endpoints, so GET /status is a plain 404.
	ts := httptest.NewServer(NewRouter(NewState(), nil, discardLogger()))
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/status")
	if err != nil {
		t.Fatalf("GET /status: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /status status = %d, want 404 (no VM-facing status endpoint)", resp.StatusCode)
	}
}
