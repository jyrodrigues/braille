package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"braille/internal/nvimrpc"
)

// fakeNvim is a scripted stand-in for *nvimrpc.Client (the luaExecutor): exec_lua is
// driven per Lua snippet, mirroring the Python FakeNvim. It records every relayed
// call so tests can assert the servername/args, and an optional gate lets a call
// park mid-flight (the concurrency test). No real NeoVim or socket is involved.
type fakeNvim struct {
	results map[string]any   // lua code -> decoded result
	errs    map[string]error // lua code -> error returned instead

	mu    sync.Mutex
	calls []recordedCall
	gate  func(code string) // invoked inside ExecLua, OUTSIDE the lock
}

type recordedCall struct {
	servername string
	code       string
	args       []any
}

func (f *fakeNvim) ExecLua(servername, code string, args ...any) (any, error) {
	f.mu.Lock()
	f.calls = append(f.calls, recordedCall{servername: servername, code: code, args: args})
	f.mu.Unlock()
	if f.gate != nil {
		f.gate(code)
	}
	if err, ok := f.errs[code]; ok {
		return nil, err
	}
	return f.results[code], nil
}

func (f *fakeNvim) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// ── Fixtures (mirror server/tests/test_app.py MANIFEST / STATE_OBJ) ───────────────

func manifestFixture() []any {
	return []any{
		map[string]any{
			"name":         "get_state",
			"description":  "Return what the user currently sees in NeoVim.",
			"input_schema": map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
			"enabled":      true,
		},
		map[string]any{
			"name":         "reload",
			"description":  "Re-read a buffer from disk.",
			"input_schema": map[string]any{"type": "object"},
			"enabled":      false,
		},
	}
}

func stateObjFixture() map[string]any {
	return map[string]any{
		"root":          "/home/me/projects/braille",
		"file":          "src/main.py",
		"absolute_file": "/home/me/projects/braille/src/main.py",
		"cursor":        map[string]any{"line": 42, "col": 0},
		"visible_range": []any{33, 80},
		"line_count":    412,
		"modified":      false,
		"unsaved_diff":  nil,
		"buffers":       []any{map[string]any{"file": "src/main.py", "modified": false}},
	}
}

func okEnvelope() map[string]any {
	return map[string]any{"ok": true, "result": stateObjFixture(), "warnings": []any{}, "error": nil}
}

// ── Test helpers ──────────────────────────────────────────────────────────────────

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func captureLogger() (*slog.Logger, *bytes.Buffer) {
	buf := &bytes.Buffer{}
	return slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelInfo})), buf
}

func newReq(method, path, body string) *http.Request {
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	return httptest.NewRequest(method, path, r)
}

// do drives one handler directly and returns the status and decoded JSON object.
func do(h http.HandlerFunc, req *http.Request) (int, map[string]any) {
	rec := httptest.NewRecorder()
	h(rec, req)
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return rec.Code, body
}

func registeredState(servername, cwd string) *State {
	s := NewState()
	s.Register(servername, cwd)
	return s
}

// ── handleHealth ───────────────────────────────────────────────────────────────────

func TestHealthInactiveThenActive(t *testing.T) {
	state := NewState()
	r := newRouter(state, &fakeNvim{}, discardLogger())

	status, body := do(r.handleHealth, newReq("GET", "/health", ""))
	if status != 200 || body["ok"] != true || body["active"] != false {
		t.Fatalf("inactive health: got status=%d body=%v", status, body)
	}
	// W10 supervision IDENTITY block: One Assistant's umbrella runs talk-to-me's
	// supervise.VerifyIdentity, which reads the "service" field off /health to
	// ADOPT a user-run braille-server instead of fail-loud'ing on it as a port
	// conflict (the D16/D18 "adopt user-run backends" posture). Assert it directly
	// so the cross-repo adopt claim stays reproducible from a clean checkout; role
	// is cosmetic (the conflict message) but pinned alongside it.
	if body["service"] != "braille" || body["role"] != "editor-driver" {
		t.Fatalf("health identity block: got service=%v role=%v, want braille/editor-driver", body["service"], body["role"])
	}
	state.Register("/run/nvim.1.0", "/proj")
	status, body = do(r.handleHealth, newReq("GET", "/health", ""))
	if status != 200 || body["ok"] != true || body["active"] != true {
		t.Fatalf("active health: got status=%d body=%v", status, body)
	}
}

// ── handleRegister / handleDeregister ──────────────────────────────────────────────

func TestRegisterHandlerReturnsPreviousAndReplaces(t *testing.T) {
	state := NewState()
	r := newRouter(state, &fakeNvim{}, discardLogger())

	status, body := do(r.handleRegister, newReq("POST", "/register", `{"servername":"/run/a","cwd":"/proj/a"}`))
	if status != 200 || body["ok"] != true || body["previous"] != nil {
		t.Fatalf("first register: got status=%d body=%v", status, body)
	}
	_, body = do(r.handleRegister, newReq("POST", "/register", `{"servername":"/run/b","cwd":"/proj/b"}`))
	if body["previous"] != "/proj/a" { // revoked the first
		t.Fatalf("second register previous: got %v", body["previous"])
	}
	if a := state.Active(); a == nil || a.Servername != "/run/b" { // single-active: only the latest
		t.Fatalf("active after replace: got %v", a)
	}
}

func TestRegisterMissingFieldsIsBadRequest(t *testing.T) {
	state := NewState()
	r := newRouter(state, &fakeNvim{}, discardLogger())
	for _, body := range []string{
		`{"servername":"/run/a"}`,
		`{"cwd":"/proj"}`,
		`{"servername":"","cwd":"/proj"}`,
	} {
		status, payload := do(r.handleRegister, newReq("POST", "/register", body))
		if status != 400 || payload["error"] != "bad_request" {
			t.Fatalf("register %s: got status=%d body=%v", body, status, payload)
		}
	}
	if state.Active() != nil {
		t.Fatalf("active should remain nil after bad registers")
	}
}

func TestRegisterHandlerResetsIdleClock(t *testing.T) {
	// ticks: init, register, idle_seconds read — mirrors the Python iter([100,100,250]).
	state := NewState(WithClock(scriptedClock(100*time.Second, 100*time.Second, 250*time.Second)))
	r := newRouter(state, &fakeNvim{}, discardLogger())
	do(r.handleRegister, newReq("POST", "/register", `{"servername":"/run/a","cwd":"/proj"}`))
	if got := state.IdleSeconds(); got != 150 {
		t.Fatalf("idle after register: want 150, got %v", got)
	}
}

func TestDeregisterOnlyClearsMatchingServername(t *testing.T) {
	state := registeredState("/run/a", "/proj/a")
	r := newRouter(state, &fakeNvim{}, discardLogger())

	status, body := do(r.handleDeregister, newReq("POST", "/deregister", `{"servername":"/run/other"}`))
	if status != 200 || body["ok"] != true {
		t.Fatalf("deregister non-active: got status=%d body=%v", status, body)
	}
	if state.Active() == nil {
		t.Fatalf("non-matching deregister must not clear the slot")
	}
	do(r.handleDeregister, newReq("POST", "/deregister", `{"servername":"/run/a"}`))
	if state.Active() != nil {
		t.Fatalf("matching deregister must clear the slot")
	}
}

func TestDeregisterMissingServernameIsBadRequest(t *testing.T) {
	r := newRouter(NewState(), &fakeNvim{}, discardLogger())
	status, body := do(r.handleDeregister, newReq("POST", "/deregister", `{}`))
	if status != 400 || body["error"] != "bad_request" {
		t.Fatalf("missing servername: got status=%d body=%v", status, body)
	}
}

// ── Host-operator INFO logging ─────────────────────────────────────────────────────

func TestRegisterLogsIdentityAtInfo(t *testing.T) {
	logger, buf := captureLogger()
	r := newRouter(NewState(), &fakeNvim{}, logger)
	do(r.handleRegister, newReq("POST", "/register", `{"servername":"/run/a","cwd":"/proj/a"}`))
	out := buf.String()
	if !strings.Contains(out, "registered instance") || !strings.Contains(out, "/run/a") || !strings.Contains(out, "/proj/a") {
		t.Fatalf("register INFO line missing identity: %q", out)
	}
}

func TestDeregisterLogsOnlyOnActualClear(t *testing.T) {
	state := registeredState("/run/a", "/proj/a")
	logger, buf := captureLogger()
	r := newRouter(state, &fakeNvim{}, logger)

	do(r.handleDeregister, newReq("POST", "/deregister", `{"servername":"/run/other"}`)) // no-op
	if strings.Contains(buf.String(), "deregistered instance") {
		t.Fatalf("no-op deregister must not log: %q", buf.String())
	}
	do(r.handleDeregister, newReq("POST", "/deregister", `{"servername":"/run/a"}`)) // real clear
	if !strings.Contains(buf.String(), "deregistered instance") {
		t.Fatalf("real clear must log: %q", buf.String())
	}
}

func TestDeadSocketClearLogsAtInfo(t *testing.T) {
	state := registeredState("/run/a", "/proj")
	fake := &fakeNvim{errs: map[string]error{manifestLua: nvimrpc.ErrUnreachable}}
	logger, buf := captureLogger()
	r := newRouter(state, fake, logger)
	do(r.handleTools, newReq("GET", "/tools", ""))
	if !strings.Contains(buf.String(), "unreachable") {
		t.Fatalf("dead-socket clear must log unreachable: %q", buf.String())
	}
}

// ── handleTools ─────────────────────────────────────────────────────────────────────

func TestToolsNoActiveInstance(t *testing.T) {
	fake := &fakeNvim{}
	r := newRouter(NewState(), fake, discardLogger())
	status, body := do(r.handleTools, newReq("GET", "/tools", ""))
	if status != 200 || body["connected"] != false {
		t.Fatalf("no-instance tools: got status=%d body=%v", status, body)
	}
	if tools, _ := body["tools"].([]any); len(tools) != 0 {
		t.Fatalf("tools should be empty: %v", body["tools"])
	}
	if fake.callCount() != 0 { // never touches nvim when nothing is registered
		t.Fatalf("nvim must not be called with no active instance")
	}
}

func TestToolsReturnsLiveManifest(t *testing.T) {
	state := registeredState("/run/a", "/proj")
	fake := &fakeNvim{results: map[string]any{manifestLua: manifestFixture()}}
	r := newRouter(state, fake, discardLogger())

	status, body := do(r.handleTools, newReq("GET", "/tools", ""))
	if status != 200 || body["connected"] != true {
		t.Fatalf("live manifest: got status=%d body=%v", status, body)
	}
	tools := body["tools"].([]any)
	if names := toolNames(tools); !reflect.DeepEqual(names, []string{"get_state", "reload"}) {
		t.Fatalf("tool names: got %v", names)
	}
	// disabled tools are still in the manifest (the MCP decides what to surface)
	if tools[1].(map[string]any)["enabled"] != false {
		t.Fatalf("disabled tool must pass through: %v", tools[1])
	}
	if fake.calls[0].servername != "/run/a" { // relayed to the active socket
		t.Fatalf("relayed servername: got %q", fake.calls[0].servername)
	}
}

func TestToolsDeadSocketClearsSlotAndDisconnects(t *testing.T) {
	state := registeredState("/run/a", "/proj")
	fake := &fakeNvim{errs: map[string]error{manifestLua: nvimrpc.ErrUnreachable}}
	r := newRouter(state, fake, discardLogger())

	status, body := do(r.handleTools, newReq("GET", "/tools", ""))
	if status != 200 || body["connected"] != false {
		t.Fatalf("dead-socket tools: got status=%d body=%v", status, body)
	}
	if state.Active() != nil { // PROTOCOL.md §8 dead-socket handling
		t.Fatalf("dead socket must clear the active slot")
	}
}

// ── handleCall ──────────────────────────────────────────────────────────────────────

func TestCallNoActiveInstanceSynthesizesEnvelope(t *testing.T) {
	fake := &fakeNvim{}
	r := newRouter(NewState(), fake, discardLogger())
	status, body := do(r.handleCall, newReq("POST", "/call", `{"tool":"get_state","args":{}}`))
	if status != 200 {
		t.Fatalf("status: got %d", status)
	}
	assertEnvelope(t, body, false, nil, "no_active_instance")
	if fake.callCount() != 0 {
		t.Fatalf("nvim must not be called with no active instance")
	}
}

func TestCallPassesEnvelopeThroughVerbatim(t *testing.T) {
	state := registeredState("/run/a", "/proj")
	envelope := map[string]any{"ok": true, "result": stateObjFixture(), "warnings": []any{"selection_exceeds_window"}, "error": nil}
	fake := &fakeNvim{results: map[string]any{dispatchLua: envelope}}
	r := newRouter(state, fake, discardLogger())

	status, body := do(r.handleCall, newReq("POST", "/call", `{"tool":"goto","args":{"line_start":42,"line_end":200}}`))
	if status != 200 || body["ok"] != true || body["error"] != nil {
		t.Fatalf("verbatim envelope: got status=%d body=%v", status, body)
	}
	if warns, _ := body["warnings"].([]any); len(warns) != 1 || warns[0] != "selection_exceeds_window" {
		t.Fatalf("warnings did not ride along verbatim: %v", body["warnings"])
	}
	if result, _ := body["result"].(map[string]any); result["file"] != "src/main.py" {
		t.Fatalf("result reshaped: %v", body["result"])
	}
	// relayed (tool, args) to dispatch on the active socket
	call := fake.calls[0]
	if call.servername != "/run/a" || call.code != dispatchLua {
		t.Fatalf("relay target: got servername=%q code=%q", call.servername, call.code)
	}
	wantArgs := []any{"goto", map[string]any{"line_start": float64(42), "line_end": float64(200)}}
	if !reflect.DeepEqual(call.args, wantArgs) {
		t.Fatalf("relayed args: got %#v", call.args)
	}
}

func TestCallPluginErrorsPassThrough(t *testing.T) {
	state := registeredState("/run/a", "/proj")
	for _, code := range []string{"tool_unknown", "tool_disabled", "path_escape", "edit_conflict"} {
		envelope := map[string]any{"ok": false, "result": nil, "warnings": []any{}, "error": code}
		fake := &fakeNvim{results: map[string]any{dispatchLua: envelope}}
		r := newRouter(state, fake, discardLogger())
		_, body := do(r.handleCall, newReq("POST", "/call", `{"tool":"x","args":{}}`))
		if body["error"] != code { // plugin codes verbatim, never reinvented
			t.Fatalf("plugin error %s not passed through: %v", code, body["error"])
		}
	}
}

func TestCallMissingArgsDefaultsToEmptyDict(t *testing.T) {
	state := registeredState("/run/a", "/proj")
	fake := &fakeNvim{results: map[string]any{dispatchLua: okEnvelope()}}
	r := newRouter(state, fake, discardLogger())
	do(r.handleCall, newReq("POST", "/call", `{"tool":"get_state"}`)) // no "args" key
	wantArgs := []any{"get_state", map[string]any{}}
	if !reflect.DeepEqual(fake.calls[0].args, wantArgs) {
		t.Fatalf("missing args must default to {}: got %#v", fake.calls[0].args)
	}
}

func TestCallBadBodyIsBadRequest(t *testing.T) {
	state := registeredState("/run/a", "/proj")
	fake := &fakeNvim{}
	r := newRouter(state, fake, discardLogger())
	for _, body := range []string{
		`{}`,                        // no tool
		`{"tool":""}`,               // empty tool
		`{"tool":"x","args":[1,2]}`, // args not an object
	} {
		status, payload := do(r.handleCall, newReq("POST", "/call", body))
		if status != 400 || payload["error"] != "bad_request" {
			t.Fatalf("bad body %s: got status=%d body=%v", body, status, payload)
		}
	}
	if fake.callCount() != 0 {
		t.Fatalf("nvim must not be called for a bad body")
	}
}

func TestCallDeadSocketClearsSlotAndReportsNoActiveInstance(t *testing.T) {
	state := registeredState("/run/a", "/proj")
	fake := &fakeNvim{errs: map[string]error{dispatchLua: nvimrpc.ErrUnreachable}}
	r := newRouter(state, fake, discardLogger())

	_, body := do(r.handleCall, newReq("POST", "/call", `{"tool":"get_state","args":{}}`))
	if body["error"] != "no_active_instance" {
		t.Fatalf("dead socket: got error=%v", body["error"])
	}
	if state.Active() != nil {
		t.Fatalf("dead socket must clear the active slot")
	}
}

func TestCallNonObjectResultBecomesInternalError(t *testing.T) {
	state := registeredState("/run/a", "/proj")
	fake := &fakeNvim{results: map[string]any{dispatchLua: "not an envelope"}}
	r := newRouter(state, fake, discardLogger())
	_, body := do(r.handleCall, newReq("POST", "/call", `{"tool":"get_state","args":{}}`))
	if body["error"] != "internal_error" { // guarded, never a 500
		t.Fatalf("non-object result: got error=%v", body["error"])
	}
}

// ── HTTP round-trip over the real net/http server ──────────────────────────────────

// newHTTPFixture starts the real router (via NewRouter's internal constructor with a
// fake nvim) on an httptest.Server with a registered instance.
func newHTTPFixture(t *testing.T) (string, *State, *fakeNvim) {
	t.Helper()
	state := registeredState("/run/a", "/proj")
	fake := &fakeNvim{results: map[string]any{
		manifestLua: manifestFixture(),
		dispatchLua: okEnvelope(),
	}}
	srv := httptest.NewServer(newRouter(state, fake, discardLogger()).handler())
	t.Cleanup(srv.Close)
	return srv.URL, state, fake
}

func TestHTTPHealth(t *testing.T) {
	base, _, _ := newHTTPFixture(t)
	status, body, ct := getJSON(t, base+"/health")
	if status != 200 || body["ok"] != true || body["active"] != true {
		t.Fatalf("http health: status=%d body=%v", status, body)
	}
	if ct != "application/json" {
		t.Fatalf("content-type: got %q", ct)
	}
}

func TestHTTPTools(t *testing.T) {
	base, _, _ := newHTTPFixture(t)
	status, body, _ := getJSON(t, base+"/tools")
	if status != 200 || body["connected"] != true {
		t.Fatalf("http tools: status=%d body=%v", status, body)
	}
	if names := toolNames(body["tools"].([]any)); !reflect.DeepEqual(names, []string{"get_state", "reload"}) {
		t.Fatalf("http tools names: %v", names)
	}
}

func TestHTTPCall(t *testing.T) {
	base, _, _ := newHTTPFixture(t)
	status, body, _ := postJSON(t, base+"/call", `{"tool":"get_state","args":{}}`)
	if status != 200 || body["ok"] != true {
		t.Fatalf("http call: status=%d body=%v", status, body)
	}
	if result, _ := body["result"].(map[string]any); result["file"] != "src/main.py" {
		t.Fatalf("http call result: %v", body["result"])
	}
}

func TestHTTPRegisterDeregisterCycle(t *testing.T) {
	base, state, _ := newHTTPFixture(t)
	status, body, _ := postJSON(t, base+"/register", `{"servername":"/run/b","cwd":"/proj/b"}`)
	if status != 200 || body["ok"] != true || body["previous"] != "/proj" { // revoked the fixture's instance
		t.Fatalf("http register: status=%d body=%v", status, body)
	}
	_, body, _ = postJSON(t, base+"/deregister", `{"servername":"/run/b"}`)
	if body["ok"] != true {
		t.Fatalf("http deregister: body=%v", body)
	}
	if state.Active() != nil {
		t.Fatalf("active should be cleared after the cycle")
	}
}

func TestHTTPUnknownPath404(t *testing.T) {
	base, _, _ := newHTTPFixture(t)
	status, body, _ := getJSON(t, base+"/nope")
	if status != 404 || body["ok"] != false {
		t.Fatalf("unknown path: status=%d body=%v", status, body)
	}
}

func TestHTTPMalformedJSON400(t *testing.T) {
	base, _, _ := newHTTPFixture(t)
	status, body, _ := postJSON(t, base+"/call", `{not json`)
	if status != 400 {
		t.Fatalf("malformed json: status=%d", status)
	}
	if body["ok"] != false || body["error"] != "bad_request" {
		t.Fatalf("malformed json body: %v", body)
	}
}

func TestHTTPInternalPanicBecomes500(t *testing.T) {
	// A non-ErrUnreachable failure is unexpected; the recoverer must turn it into a
	// clean 500 internal_error JSON rather than a dropped connection.
	state := registeredState("/run/a", "/proj")
	fake := &fakeNvim{errs: map[string]error{dispatchLua: errors.New("boom")}}
	srv := httptest.NewServer(newRouter(state, fake, discardLogger()).handler())
	t.Cleanup(srv.Close)

	status, body, _ := postJSON(t, srv.URL+"/call", `{"tool":"get_state","args":{}}`)
	if status != 500 || body["ok"] != false || body["error"] != "internal_error" {
		t.Fatalf("internal panic: status=%d body=%v", status, body)
	}
}

// TestNewRouterServesHealthWithRealClient exercises the public NewRouter wiring with
// a real *nvimrpc.Client. /health never touches nvim, so no socket is needed.
func TestNewRouterServesHealthWithRealClient(t *testing.T) {
	srv := httptest.NewServer(NewRouter(NewState(), nvimrpc.New(), discardLogger()))
	t.Cleanup(srv.Close)
	status, body, _ := getJSON(t, srv.URL+"/health")
	if status != 200 || body["ok"] != true || body["active"] != false {
		t.Fatalf("NewRouter health: status=%d body=%v", status, body)
	}
}

// TestConcurrentCallDoesNotStarveOtherClient is the Go analogue of the Python
// keep-alive starvation regression: with app.py's single serving thread a parked
// request starved all others; with net/http a /call parked inside exec_lua must NOT
// block a concurrent /health (which never touches nvim).
func TestConcurrentCallDoesNotStarveOtherClient(t *testing.T) {
	state := registeredState("/run/a", "/proj")
	entered := make(chan struct{})
	release := make(chan struct{})
	fake := &fakeNvim{
		results: map[string]any{dispatchLua: okEnvelope()},
		gate: func(code string) {
			if code == dispatchLua {
				close(entered)
				<-release // park inside ExecLua until released
			}
		},
	}
	srv := httptest.NewServer(newRouter(state, fake, discardLogger()).handler())
	t.Cleanup(srv.Close)

	callDone := make(chan struct{})
	go func() {
		resp, err := http.Post(srv.URL+"/call", "application/json", strings.NewReader(`{"tool":"get_state","args":{}}`))
		if err == nil {
			resp.Body.Close()
		}
		close(callDone)
	}()
	<-entered // the /call is now parked inside ExecLua

	type result struct {
		status int
		err    error
	}
	done := make(chan result, 1)
	go func() {
		resp, err := http.Get(srv.URL + "/health")
		if err != nil {
			done <- result{0, err}
			return
		}
		resp.Body.Close()
		done <- result{resp.StatusCode, nil}
	}()

	select {
	case r := <-done:
		if r.err != nil || r.status != 200 {
			t.Fatalf("/health while a /call is parked: status=%d err=%v", r.status, r.err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("/health was starved by an in-flight /call")
	}

	close(release) // let the parked /call finish
	<-callDone
}

// ── small assertion/util helpers ──────────────────────────────────────────────────
// (scriptedClock lives in state_test.go and is shared across the package's tests.)

func toolNames(tools []any) []string {
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		names = append(names, tool.(map[string]any)["name"].(string))
	}
	return names
}

// assertEnvelope checks the synthesized envelope shape {ok, result, warnings:[], error}.
func assertEnvelope(t *testing.T, body map[string]any, ok bool, result any, errCode string) {
	t.Helper()
	if body["ok"] != ok {
		t.Fatalf("envelope ok: want %v, got %v", ok, body["ok"])
	}
	if body["result"] != result {
		t.Fatalf("envelope result: want %v, got %v", result, body["result"])
	}
	if warns, isArr := body["warnings"].([]any); !isArr || len(warns) != 0 {
		t.Fatalf("envelope warnings: want [], got %v", body["warnings"])
	}
	if body["error"] != errCode {
		t.Fatalf("envelope error: want %q, got %v", errCode, body["error"])
	}
}

func getJSON(t *testing.T, url string) (int, map[string]any, string) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	return readJSONResp(t, resp)
}

func postJSON(t *testing.T, url, body string) (int, map[string]any, string) {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	return readJSONResp(t, resp)
}

func readJSONResp(t *testing.T, resp *http.Response) (int, map[string]any, string) {
	t.Helper()
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	return resp.StatusCode, body, resp.Header.Get("Content-Type")
}
