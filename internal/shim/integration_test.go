package shim

// integration_test.go proves the FULL VM<->host chain end to end, with NO Python in
// the loop and no MockTransport: the VM-side shim talks real HTTP to a real Go
// braille-server, which talks real msgpack-RPC to a fake NeoVim:
//
//	shim.Client / fetchTools / dispatch
//	      │  HTTP (the VM<->host boundary)
//	      ▼
//	server.Router  ──►  nvimrpc.Client  ──►  fake nvim (msgpack-RPC over a unix socket)
//
// The unit suites stub one hop each (client_test.go fakes the transport; the server's
// router_test.go fakes the connector); this test wires the genuine articles together so
// the manifest and the response envelopes are proven to cross the HTTP hop and the
// msgpack-RPC hop intact. The only stand-in is the leaf NeoVim, replaced by a minimal
// msgpack-RPC server that answers the two Lua entry points (manifest / dispatch) — the
// same seam the server's real connector attaches to.

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vmihailenco/msgpack/v5"

	"braille/internal/config"
	"braille/internal/nvimrpc"
	"braille/internal/server"
)

// The two Lua entry points the server relays to (PROTOCOL.md §5.2). The server package
// keeps these unexported, so the fake nvim spells them out to branch on the relayed code.
const (
	manifestLua = "return require('braille.rpc').manifest()"
	dispatchLua = "return require('braille.rpc').dispatch(...)"
)

// liveManifest is the §4.4 manifest the fake nvim advertises: get_state + goto enabled,
// reload disabled-but-present (so the full-catalog / disabled-marker contract is exercised
// across the real HTTP hop, not just a MockTransport).
var liveManifest = []any{
	map[string]any{
		"name":         "get_state",
		"description":  "Return what the user currently sees in NeoVim.",
		"input_schema": map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
		"enabled":      true,
	},
	map[string]any{
		"name":         "goto",
		"description":  "Open + position the viewport at a line.",
		"input_schema": map[string]any{"type": "object", "properties": map[string]any{"line_start": map[string]any{"type": "integer"}}},
		"enabled":      true,
	},
	map[string]any{
		"name":         "reload",
		"description":  "Re-read a buffer from disk.",
		"input_schema": map[string]any{"type": "object"},
		"enabled":      false,
	},
}

// liveState is a representative §6.0 state object the fake nvim returns from get_state.
var liveState = map[string]any{
	"root":          "/home/me/projects/braille",
	"file":          "src/main.py",
	"absolute_file": "/home/me/projects/braille/src/main.py",
	"cursor":        map[string]any{"line": int64(42), "col": int64(0)},
	"visible_range": []any{int64(33), int64(80)},
	"line_count":    int64(412),
	"modified":      false,
	"unsaved_diff":  nil,
	"buffers":       []any{map[string]any{"file": "src/main.py", "modified": false}},
}

// dispatchEnvelope returns the envelope the fake nvim's dispatch() yields for a tool —
// covering ok, warning-rides-along, edit_conflict (success-shaped with a diff), and the
// fatal tool_disabled / tool_unknown codes, mirroring the taxonomy the shim must render.
func dispatchEnvelope(tool string) map[string]any {
	switch tool {
	case "get_state":
		return map[string]any{"ok": true, "result": liveState, "warnings": []any{}, "error": nil}
	case "goto":
		return map[string]any{"ok": true, "result": liveState, "warnings": []any{"selection_exceeds_window"}, "error": nil}
	case "reload":
		return map[string]any{
			"ok":       false,
			"result":   map[string]any{"unsaved_diff": "--- a/src/main.py\n+++ b/src/main.py\n-old\n+new\n"},
			"warnings": []any{},
			"error":    "edit_conflict",
		}
	case "disabled_tool":
		return map[string]any{"ok": false, "result": nil, "warnings": []any{}, "error": "tool_disabled"}
	default:
		return map[string]any{"ok": false, "result": nil, "warnings": []any{}, "error": "tool_unknown"}
	}
}

// fakeNvimServer is a minimal msgpack-RPC server bound to a unix socket — the leaf the
// real nvimrpc.Client attaches to. It answers nvim_exec_lua for the two relayed Lua
// snippets: manifestLua -> the manifest array; dispatchLua -> the per-tool envelope.
type fakeNvimServer struct {
	t    *testing.T
	ln   net.Listener
	path string

	mu    sync.Mutex
	conns []net.Conn
}

func startFakeNvimServer(t *testing.T) *fakeNvimServer {
	t.Helper()
	// Short temp dir: the socket path must stay under the ~108-byte sun_path limit.
	dir, err := os.MkdirTemp("", "brl-shim")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "nvim.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	f := &fakeNvimServer{t: t, ln: ln, path: path}
	t.Cleanup(f.close)
	go f.serve()
	return f
}

func (f *fakeNvimServer) serve() {
	for {
		nc, err := f.ln.Accept()
		if err != nil {
			return
		}
		f.mu.Lock()
		f.conns = append(f.conns, nc)
		f.mu.Unlock()
		go f.handleConn(nc)
	}
}

func (f *fakeNvimServer) handleConn(nc net.Conn) {
	defer nc.Close()
	dec := msgpack.NewDecoder(nc)
	dec.UseLooseInterfaceDecoding(true)
	enc := msgpack.NewEncoder(nc)
	for {
		v, err := dec.DecodeInterfaceLoose()
		if err != nil {
			return
		}
		msg, ok := v.([]any)
		if !ok || len(msg) != 4 { // [type, msgid, method, params]
			return
		}
		msgid := msg[1]
		params, _ := msg[3].([]any)
		result := f.handle(params)
		// [typeResponse(1), msgid, error(nil), result]
		if err := enc.Encode([]any{int64(1), msgid, nil, result}); err != nil {
			return
		}
	}
}

// handle maps the relayed exec_lua params [code, [tool, args]] to the result the plugin
// would produce: the manifest for manifestLua, the per-tool envelope for dispatchLua.
func (f *fakeNvimServer) handle(params []any) any {
	if len(params) == 0 {
		return nil
	}
	code, _ := params[0].(string)
	switch code {
	case manifestLua:
		return liveManifest
	case dispatchLua:
		inner, _ := params[1].([]any)
		tool := ""
		if len(inner) > 0 {
			tool, _ = inner[0].(string)
		}
		return dispatchEnvelope(tool)
	default:
		return nil
	}
}

func (f *fakeNvimServer) close() {
	_ = f.ln.Close()
	f.mu.Lock()
	conns := f.conns
	f.conns = nil
	f.mu.Unlock()
	for _, nc := range conns {
		_ = nc.Close()
	}
}

// newFullChain stands up the real braille-server (real connector) over a real
// httptest HTTP server, registered against the fake nvim, and returns a shim Client
// pointed at it via real config — the genuine VM<->host wiring end to end.
func newFullChain(t *testing.T) *Client {
	t.Helper()
	fake := startFakeNvimServer(t)

	state := server.NewState()
	state.Register(fake.path, "/proj")
	nvim := nvimrpc.New()
	t.Cleanup(nvim.CloseAll)

	httpSrv := httptest.NewServer(server.NewRouter(state, nvim, discardSlog()))
	t.Cleanup(httpSrv.Close)

	host, port := splitHostPort(t, httpSrv.URL)
	return NewClient(config.Config{Host: host, Port: port})
}

// splitHostPort parses an httptest base URL ("http://127.0.0.1:PORT") into the host and
// integer port the shim's Config needs.
func splitHostPort(t *testing.T, rawURL string) (host string, port int) {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("parse %q: %v", rawURL, err)
	}
	port, err = strconv.Atoi(u.Port())
	if err != nil {
		t.Fatalf("parse port from %q: %v", rawURL, err)
	}
	return u.Hostname(), port
}

// discardSlog is a no-op logger for the embedded braille-server, keeping the test output
// clean (the server logs register/unreachable lines at INFO).
func discardSlog() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// ── tests ────────────────────────────────────────────────────────────────────────

// TestFullChainListToolsCarriesManifest proves the live manifest survives the whole
// chain: the shim's fetchTools, talking real HTTP to the real server which relays real
// msgpack-RPC to the fake nvim, returns the STABLE full catalog (disabled reload kept and
// marked) — the §4.4 contract honored across both boundaries, no Python.
func TestFullChainListToolsCarriesManifest(t *testing.T) {
	client := newFullChain(t)
	tools := fetchTools(context.Background(), client)

	if got := strings.Join(toolNames(tools), ","); got != "get_state,goto,reload" {
		t.Fatalf("full-chain catalog = %q, want get_state,goto,reload (disabled kept)", got)
	}
	reload := findTool(tools, "reload")
	if reload == nil || !strings.Contains(reload.Description, "tool_disabled") {
		t.Fatalf("disabled reload should ride through marked, got %+v", reload)
	}
	if state := findTool(tools, "get_state"); state == nil ||
		state.Description != "Return what the user currently sees in NeoVim." {
		t.Fatalf("get_state description mutated across the chain: %+v", state)
	}
}

// TestFullChainGetStateRendersThroughEntireStack proves a successful envelope crosses
// the HTTP + msgpack-RPC hops intact and is translated to Claude-facing prose: the §6.0
// state object the fake nvim emits comes back rendered as success with its JSON payload.
func TestFullChainGetStateRendersThroughEntireStack(t *testing.T) {
	client := newFullChain(t)
	text, isError := callDispatch(t, client, "get_state", nil)
	if isError {
		t.Fatalf("get_state should not be an error across the chain: %q", text)
	}
	if !strings.Contains(text, "Braille `get_state` succeeded") {
		t.Fatalf("rendered text should report success, got %q", text)
	}
	if !strings.Contains(text, `"file": "src/main.py"`) {
		t.Fatalf("state payload should ride back through the whole chain, got %q", text)
	}
}

// TestFullChainEnvelopeTaxonomyCrossesTheWire walks the envelope taxonomy end to end:
// a warning rides along with success, edit_conflict is success-shaped with its diff, and
// the fatal tool_disabled / tool_unknown codes survive both hops and render as errors.
func TestFullChainEnvelopeTaxonomyCrossesTheWire(t *testing.T) {
	client := newFullChain(t)

	// warning rides along
	text, isError := callDispatch(t, client, "goto", []byte(`{"line_start":42}`))
	if isError || !strings.Contains(text, "taller than the NeoVim window") || !strings.Contains(text, `"root"`) {
		t.Fatalf("goto warning+result did not survive the chain: isError=%v %q", isError, text)
	}

	// edit_conflict — success-shaped, carries the diff
	text, isError = callDispatch(t, client, "reload", nil)
	if isError || !strings.Contains(text, "force=true") || !strings.Contains(text, "+new") {
		t.Fatalf("edit_conflict did not survive success-shaped with diff: isError=%v %q", isError, text)
	}

	// fatal codes render as errors with the exact prose
	text, isError = callDispatch(t, client, "disabled_tool", nil)
	if !isError || text != `The user has disabled the "disabled_tool" tool in NeoVim.` {
		t.Fatalf("tool_disabled prose wrong across the chain: isError=%v %q", isError, text)
	}
	text, isError = callDispatch(t, client, "nope", nil)
	if !isError || text != `Unknown tool "nope".` {
		t.Fatalf("tool_unknown prose wrong across the chain: isError=%v %q", isError, text)
	}
}

// TestFullChainServesConcurrentClients is the end-to-end non-starvation guarantee (the
// router-level guard is the server package's TestConcurrentCallDoesNotStarveOtherClient):
// many shim clients dispatching get_state at once are all serviced correctly through the
// concurrent net/http server and the connector's serialized single nvim socket — proving
// the dropped Python single-thread/Connection:close contortions stay dropped.
func TestFullChainServesConcurrentClients(t *testing.T) {
	client := newFullChain(t)

	const n = 12
	var wg sync.WaitGroup
	errs := make(chan string, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// dispatch (not the t.Fatalf-using callDispatch helper) is goroutine-safe;
			// failures are funneled to the channel and asserted on the test goroutine.
			res := dispatch(context.Background(), client, &mcp.CallToolParamsRaw{Name: "get_state"})
			if res.IsError {
				errs <- "dispatch reported isError"
				return
			}
			if len(res.Content) == 0 {
				errs <- "dispatch returned no content"
				return
			}
			tc, ok := res.Content[0].(*mcp.TextContent)
			if !ok || !strings.Contains(tc.Text, "succeeded") {
				errs <- "dispatch did not render success"
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatalf("a concurrent full-chain get_state failed: %s", e)
	}
}
