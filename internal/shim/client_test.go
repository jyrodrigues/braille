package shim

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"braille/internal/config"
	"braille/internal/protocol"
)

// testCfg mirrors the Python test_shim.py CFG (Config(host="10.0.2.2", port=8801)),
// so transport faults surface the same host:port M2 renders for Claude.
var testCfg = config.Config{Host: "10.0.2.2", Port: 8801}

// roundTripFunc adapts a function to http.RoundTripper, the Go analog of httpx's
// MockTransport: every request is answered (or failed) by canned logic, no socket.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// newTestClient builds a Client whose transport is the given RoundTripper.
func newTestClient(rt http.RoundTripper) *Client {
	return NewClient(testCfg, WithHTTPClient(&http.Client{Transport: rt}))
}

// jsonResponse builds a canned HTTP response with a JSON (or arbitrary) body.
func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     make(http.Header),
	}
}

// manifestJSON is a representative §4.4 manifest: get_state always-on, goto enabled,
// reload disabled but still present (mirrors test_shim.py MANIFEST).
const manifestJSON = `{
  "connected": true,
  "tools": [
    {"name": "get_state", "description": "Return what the user currently sees in NeoVim.",
     "input_schema": {"type": "object", "properties": {}, "additionalProperties": false}, "enabled": true},
    {"name": "goto", "description": "Open + position the viewport at a line.",
     "input_schema": {"type": "object", "properties": {"line_start": {"type": "integer"}}}, "enabled": true},
    {"name": "reload", "description": "Re-read a buffer from disk.",
     "input_schema": {"type": "object"}, "enabled": false}
  ]
}`

// callEnvelopes maps a tool name to the envelope braille-server would return for it,
// covering each taxonomy branch (mirrors test_shim.py server_handler).
var callEnvelopes = map[string]string{
	"get_state":     `{"ok": true, "result": {"file": "src/main.py"}, "warnings": [], "error": null}`,
	"goto":          `{"ok": true, "result": {"root": "/p"}, "warnings": ["selection_exceeds_window"], "error": null}`,
	"reload":        `{"ok": false, "result": {"unsaved_diff": "--- a\n+++ b\n-old\n+new\n"}, "warnings": [], "error": "edit_conflict"}`,
	"disabled_tool": `{"ok": false, "result": null, "warnings": [], "error": "tool_disabled"}`,
	"nope":          `{"ok": false, "result": null, "warnings": [], "error": "tool_unknown"}`,
	"escape":        `{"ok": false, "result": null, "warnings": [], "error": "path_escape"}`,
	"no_inst":       `{"ok": false, "result": null, "warnings": [], "error": "no_active_instance"}`,
}

// serverHandler emulates braille-server: branch on path, and on tool name for /call.
// Unknown tools yield internal_error; an unknown path yields 404.
func serverHandler(t *testing.T) roundTripFunc {
	t.Helper()
	return func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/tools":
			return jsonResponse(200, manifestJSON), nil
		case "/call":
			raw, _ := io.ReadAll(r.Body)
			var req struct {
				Tool string `json:"tool"`
			}
			if err := json.Unmarshal(raw, &req); err != nil {
				t.Fatalf("call body not JSON: %s", raw)
			}
			env, ok := callEnvelopes[req.Tool]
			if !ok {
				env = `{"ok": false, "result": null, "warnings": [], "error": "internal_error"}`
			}
			return jsonResponse(200, env), nil
		default:
			return jsonResponse(404, `{"ok": false, "error": "not_found"}`), nil
		}
	}
}

// unreachable simulates a transport fault (connection refused), the Go analog of
// httpx.ConnectError. http.Client.Do wraps it in *url.Error, which still unwraps to
// our ErrServerUnreachable via errors.Is.
func unreachable() roundTripFunc {
	return func(r *http.Request) (*http.Response, error) {
		return nil, errors.New("connect: connection refused")
	}
}

// ── construction ──────────────────────────────────────────────────────────────

// TestNewClientDefaultTimeout proves the owned http.Client carries the 10s timeout.
func TestNewClientDefaultTimeout(t *testing.T) {
	c := NewClient(testCfg)
	if c.http.Timeout != 10*time.Second {
		t.Errorf("default timeout = %v, want 10s", c.http.Timeout)
	}
	if c.Config() != testCfg {
		t.Errorf("Config() = %+v, want %+v", c.Config(), testCfg)
	}
}

// ── FetchManifest ─────────────────────────────────────────────────────────────

// TestFetchManifestParses asserts {connected, tools} decodes, the full catalog
// (including the disabled reload) is present, descriptions are untouched, and the
// opaque input_schema rides through as raw JSON. Mirrors the request path too.
func TestFetchManifestParses(t *testing.T) {
	var gotMethod, gotPath string
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		gotMethod, gotPath = r.Method, r.URL.Path
		return jsonResponse(200, manifestJSON), nil
	})
	m, err := newTestClient(rt).FetchManifest(context.Background())
	if err != nil {
		t.Fatalf("FetchManifest: %v", err)
	}
	if gotMethod != http.MethodGet || gotPath != "/tools" {
		t.Errorf("request = %s %s, want GET /tools", gotMethod, gotPath)
	}
	if !m.Connected {
		t.Error("connected should be true")
	}
	names := make([]string, len(m.Tools))
	for i, d := range m.Tools {
		names[i] = d.Name
	}
	if strings.Join(names, ",") != "get_state,goto,reload" {
		t.Errorf("tool names = %v, want get_state,goto,reload (disabled kept)", names)
	}
	if m.Tools[0].Description != "Return what the user currently sees in NeoVim." {
		t.Errorf("description mutated: %q", m.Tools[0].Description)
	}
	if m.Tools[2].Enabled {
		t.Error("reload should be enabled=false")
	}
	// input_schema is forwarded opaquely; it must remain valid JSON.
	if !json.Valid(m.Tools[0].InputSchema) || len(m.Tools[0].InputSchema) == 0 {
		t.Errorf("input_schema should be opaque valid JSON, got %q", m.Tools[0].InputSchema)
	}
}

// TestFetchManifestTransportErrorIsUnreachable: a connect fault surfaces as
// ErrServerUnreachable, not a decoded manifest.
func TestFetchManifestTransportErrorIsUnreachable(t *testing.T) {
	_, err := newTestClient(unreachable()).FetchManifest(context.Background())
	if !errors.Is(err, ErrServerUnreachable) {
		t.Fatalf("err = %v, want ErrServerUnreachable", err)
	}
}

// TestFetchManifestMalformedDegrades: a reachable-but-malformed body decodes to
// {connected:false, tools:[]} with no error (non-JSON, a JSON array, and an empty
// body all degrade the same way).
func TestFetchManifestMalformedDegrades(t *testing.T) {
	for _, body := range []string{"not json at all", "[1,2,3]", "", "null", `"a string"`} {
		body := body
		rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return jsonResponse(200, body), nil
		})
		m, err := newTestClient(rt).FetchManifest(context.Background())
		if err != nil {
			t.Errorf("body %q: unexpected error %v", body, err)
		}
		if m.Connected || len(m.Tools) != 0 {
			t.Errorf("body %q: got %+v, want disconnected/empty", body, m)
		}
	}
}

// ── Call ──────────────────────────────────────────────────────────────────────

// TestCallPostsToolAndArgs asserts the request is POST /call with the exact
// {tool, args} body.
func TestCallPostsToolAndArgs(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody struct {
		Tool string         `json:"tool"`
		Args map[string]any `json:"args"`
	}
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		gotMethod, gotPath = r.Method, r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Fatalf("body not JSON: %s", raw)
		}
		return jsonResponse(200, callEnvelopes["get_state"]), nil
	})
	_, err := newTestClient(rt).Call(context.Background(), "goto", map[string]any{"line_start": float64(42)})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/call" {
		t.Errorf("request = %s %s, want POST /call", gotMethod, gotPath)
	}
	if gotBody.Tool != "goto" {
		t.Errorf("tool = %q, want goto", gotBody.Tool)
	}
	if gotBody.Args["line_start"] != float64(42) {
		t.Errorf("args = %v, want {line_start:42}", gotBody.Args)
	}
}

// TestCallNilArgsSendsEmptyObject: a nil args map is sent as {} (not null), so the
// server always sees an object (PROTOCOL.md §4.5 args is required).
func TestCallNilArgsSendsEmptyObject(t *testing.T) {
	var rawArgs json.RawMessage
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Args json.RawMessage `json:"args"`
		}
		_ = json.Unmarshal(raw, &body)
		rawArgs = body.Args
		return jsonResponse(200, callEnvelopes["get_state"]), nil
	})
	if _, err := newTestClient(rt).Call(context.Background(), "get_state", nil); err != nil {
		t.Fatalf("Call: %v", err)
	}
	if string(rawArgs) != "{}" {
		t.Errorf("args wire shape = %s, want {}", rawArgs)
	}
}

// TestCallReturnsEnvelopeVerbatim: ok / warning-rides-along / edit_conflict are all
// returned as-is for M2 to translate — the client never reshapes them.
func TestCallReturnsEnvelopeVerbatim(t *testing.T) {
	c := newTestClient(serverHandler(t))

	ok, err := c.Call(context.Background(), "get_state", nil)
	if err != nil {
		t.Fatalf("get_state: %v", err)
	}
	if !ok.OK || ok.Error != nil || len(ok.Warnings) != 0 {
		t.Errorf("get_state envelope = %+v, want ok with no warnings/error", ok)
	}

	warn, err := c.Call(context.Background(), "goto", map[string]any{"line_start": float64(42)})
	if err != nil {
		t.Fatalf("goto: %v", err)
	}
	if !warn.OK || warn.Error != nil {
		t.Errorf("goto should be ok-with-warning, got %+v", warn)
	}
	if len(warn.Warnings) != 1 || warn.Warnings[0] != protocol.WarnSelectionExceedsWindow {
		t.Errorf("goto warnings = %v, want [selection_exceeds_window]", warn.Warnings)
	}

	conflict, err := c.Call(context.Background(), "reload", nil)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if conflict.OK || conflict.Error == nil || *conflict.Error != protocol.CodeEditConflict {
		t.Errorf("reload should carry edit_conflict, got %+v", conflict)
	}
	// The diagnostic result (the unsaved diff) must ride along untouched.
	res, _ := conflict.Result.(map[string]any)
	if diff, _ := res["unsaved_diff"].(string); !strings.Contains(diff, "+new") {
		t.Errorf("edit_conflict result should carry the diff, got %v", conflict.Result)
	}
}

// TestCallErrorCodesPassThrough: every fatal code — including HTTP 400/500 bodies —
// comes back as a verbatim envelope, never raised, so M2 owns the translation.
func TestCallErrorCodesPassThrough(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"tool_disabled", 200, callEnvelopes["disabled_tool"], protocol.CodeToolDisabled},
		{"tool_unknown", 200, callEnvelopes["nope"], protocol.CodeToolUnknown},
		{"path_escape", 200, callEnvelopes["escape"], protocol.CodePathEscape},
		{"no_active_instance", 200, callEnvelopes["no_inst"], protocol.CodeNoActiveInstance},
		{"bad_request_400", 400, `{"ok": false, "result": null, "warnings": [], "error": "bad_request"}`, protocol.CodeBadRequest},
		{"internal_500", 500, `{"ok": false, "result": null, "warnings": [], "error": "internal_error"}`, protocol.CodeInternalError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return jsonResponse(tc.status, tc.body), nil
			})
			env, err := newTestClient(rt).Call(context.Background(), "x", nil)
			if err != nil {
				t.Fatalf("Call returned error %v (codes must pass through, not raise)", err)
			}
			if env.OK || env.Error == nil || *env.Error != tc.want {
				t.Errorf("envelope = %+v, want error %q", env, tc.want)
			}
		})
	}
}

// TestCallTransportErrorIsUnreachable: a connect fault surfaces as
// ErrServerUnreachable (not an envelope).
func TestCallTransportErrorIsUnreachable(t *testing.T) {
	_, err := newTestClient(unreachable()).Call(context.Background(), "get_state", nil)
	if !errors.Is(err, ErrServerUnreachable) {
		t.Fatalf("err = %v, want ErrServerUnreachable", err)
	}
}

// TestCallNonJSONBodyIsInternalError: a reachable-but-odd body (non-JSON, a JSON
// array, null, an empty body) degrades to an internal_error envelope, never a crash.
func TestCallNonJSONBodyIsInternalError(t *testing.T) {
	for _, body := range []string{"<html>500</html>", "[1,2,3]", "null", "", `"oops"`} {
		body := body
		rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return jsonResponse(500, body), nil
		})
		env, err := newTestClient(rt).Call(context.Background(), "get_state", nil)
		if err != nil {
			t.Errorf("body %q: unexpected error %v", body, err)
			continue
		}
		if env.OK || env.Error == nil || *env.Error != protocol.CodeInternalError {
			t.Errorf("body %q: envelope = %+v, want internal_error", body, env)
		}
	}
}

// ── config wiring (mirror test_config_from_env_*) ─────────────────────────────

// TestClientTargetsConfiguredHostPort proves env → config.FromEnv → NewClient wires
// the base URL through to the actual request: defaults, overrides, and a bad port
// (which falls back to 8801) all hit the expected host:port.
func TestClientTargetsConfiguredHostPort(t *testing.T) {
	cases := []struct {
		name     string
		host     string
		port     string
		wantHost string
	}{
		{"defaults", "", "", "127.0.0.1:8801"},
		{"overrides", "10.0.2.2", "9000", "10.0.2.2:9000"},
		{"bad_port_falls_back", "10.0.2.2", "not-a-number", "10.0.2.2:8801"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("BRAILLE_HOST", tc.host)
			t.Setenv("BRAILLE_PORT", tc.port)
			cfg := config.FromEnv()

			var gotHost string
			rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
				gotHost = r.URL.Host
				return jsonResponse(200, manifestJSON), nil
			})
			c := NewClient(cfg, WithHTTPClient(&http.Client{Transport: rt}))
			if _, err := c.FetchManifest(context.Background()); err != nil {
				t.Fatalf("FetchManifest: %v", err)
			}
			if gotHost != tc.wantHost {
				t.Errorf("request host = %q, want %q", gotHost, tc.wantHost)
			}
		})
	}
}
