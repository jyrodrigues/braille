package nvimrpc

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/vmihailenco/msgpack/v5"
)

// fakeNvim is a minimal msgpack-RPC server bound to a temp unix socket. It reads
// `[0, msgid, method, params]` requests and replies with `[1, msgid, error,
// result]` from a per-request handler, capturing every request so tests can
// assert the exact framing the connector emits. No real NeoVim is involved.
type fakeNvim struct {
	t       *testing.T
	ln      net.Listener
	path    string
	handler func(method string, params []any) (result any, rpcErr any)

	mu       sync.Mutex
	requests []capturedReq
	conns    []net.Conn
}

type capturedReq struct {
	method string
	params []any
}

// startFakeNvim binds a unix socket under a short temp dir (kept well under the
// ~108-byte sun_path limit) and serves requests until closed.
func startFakeNvim(t *testing.T, handler func(method string, params []any) (any, any)) *fakeNvim {
	t.Helper()
	dir, err := os.MkdirTemp("", "nvrpc")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	path := filepath.Join(dir, "nvim.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	f := &fakeNvim{t: t, ln: ln, path: path, handler: handler}
	go f.serve()
	t.Cleanup(f.close)
	return f
}

func (f *fakeNvim) serve() {
	for {
		nc, err := f.ln.Accept()
		if err != nil {
			return // listener closed
		}
		f.mu.Lock()
		f.conns = append(f.conns, nc)
		f.mu.Unlock()
		go f.handleConn(nc)
	}
}

func (f *fakeNvim) handleConn(nc net.Conn) {
	defer nc.Close()
	dec := msgpack.NewDecoder(nc)
	dec.UseLooseInterfaceDecoding(true)
	enc := msgpack.NewEncoder(nc)

	for {
		v, err := dec.DecodeInterfaceLoose()
		if err != nil {
			return // EOF / closed
		}
		msg, ok := v.([]any)
		if !ok || len(msg) != 4 {
			return
		}
		msgid := msg[1]
		methodName, _ := msg[2].(string)
		params, _ := msg[3].([]any)

		f.mu.Lock()
		f.requests = append(f.requests, capturedReq{method: methodName, params: params})
		f.mu.Unlock()

		var result, rpcErr any
		if f.handler != nil {
			result, rpcErr = f.handler(methodName, params)
		}
		if err := enc.Encode([]any{typeResponse, msgid, rpcErr, result}); err != nil {
			return
		}
	}
}

func (f *fakeNvim) lastRequest() (capturedReq, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		return capturedReq{}, false
	}
	return f.requests[len(f.requests)-1], true
}

// close stops the listener AND drops every accepted connection, so a client's
// cached conn goes dead (not merely un-redialable) — this is what makes the
// dead-mid-session retry path observable.
func (f *fakeNvim) close() {
	_ = f.ln.Close()
	f.mu.Lock()
	conns := f.conns
	f.conns = nil
	f.mu.Unlock()
	for _, nc := range conns {
		_ = nc.Close()
	}
}

// clientForFake returns a Client whose dialer targets the fake server and counts
// dials, so tests can assert the evict-and-retry-once behavior.
func clientForFake(path string, dials *int) *Client {
	c := New()
	c.dial = func(servername string) (net.Conn, error) {
		if dials != nil {
			*dials++
		}
		return net.Dial("unix", servername)
	}
	return c
}

// --- Acceptance criterion: round-trip with exact framing -------------------

func TestExecLua_RoundTripAndFraming(t *testing.T) {
	const wantCode = "return require('braille.rpc').dispatch(...)"
	wantResult := map[string]any{
		"ok":       true,
		"result":   map[string]any{"file": "src/main.py"},
		"warnings": []any{"selection_exceeds_window"},
		"error":    nil,
	}
	fake := startFakeNvim(t, func(method string, params []any) (any, any) {
		return wantResult, nil
	})

	var dials int
	c := clientForFake(fake.path, &dials)
	defer c.CloseAll()

	args := map[string]any{"path": "src/main.py", "line_start": int64(42)}
	got, err := c.ExecLua(fake.path, wantCode, "goto", args)
	if err != nil {
		t.Fatalf("ExecLua: %v", err)
	}
	if !reflect.DeepEqual(got, wantResult) {
		t.Fatalf("result mismatch:\n got %#v\nwant %#v", got, wantResult)
	}

	// The fake must have seen method nvim_exec_lua with params [code, [args...]].
	req, ok := fake.lastRequest()
	if !ok {
		t.Fatal("fake captured no request")
	}
	if req.method != nvimExecLua {
		t.Fatalf("method = %q, want %q", req.method, nvimExecLua)
	}
	wantParams := []any{wantCode, []any{"goto", args}}
	if !reflect.DeepEqual(req.params, wantParams) {
		t.Fatalf("params mismatch:\n got %#v\nwant %#v", req.params, wantParams)
	}
	if dials != 1 {
		t.Fatalf("dials = %d, want 1", dials)
	}
}

// --- Acceptance criterion: heterogeneous result shapes ---------------------

func TestExecLua_DecodesDescriptorArrayAndEnvelopeMap(t *testing.T) {
	// A manifest() result: an array of descriptor maps -> []any of map[string]any.
	manifest := []any{
		map[string]any{
			"name":         "get_state",
			"description":  "Return what the user currently sees.",
			"input_schema": map[string]any{"type": "object"},
			"enabled":      true,
		},
		map[string]any{
			"name":    "open",
			"enabled": false,
		},
	}
	// A dispatch() result: the envelope map.
	envelope := map[string]any{
		"ok":       false,
		"result":   nil,
		"warnings": []any{},
		"error":    "path_escape",
	}

	fake := startFakeNvim(t, func(method string, params []any) (any, any) {
		code, _ := params[0].(string)
		if code == "manifest" {
			return manifest, nil
		}
		return envelope, nil
	})
	c := clientForFake(fake.path, nil)
	defer c.CloseAll()

	gotManifest, err := c.ExecLua(fake.path, "manifest")
	if err != nil {
		t.Fatalf("manifest ExecLua: %v", err)
	}
	arr, ok := gotManifest.([]any)
	if !ok {
		t.Fatalf("manifest result is %T, want []any", gotManifest)
	}
	if len(arr) != 2 {
		t.Fatalf("manifest has %d descriptors, want 2", len(arr))
	}
	if _, ok := arr[0].(map[string]any); !ok {
		t.Fatalf("descriptor[0] is %T, want map[string]any", arr[0])
	}
	if !reflect.DeepEqual(gotManifest, manifest) {
		t.Fatalf("manifest mismatch:\n got %#v\nwant %#v", gotManifest, manifest)
	}

	gotEnvelope, err := c.ExecLua(fake.path, "dispatch")
	if err != nil {
		t.Fatalf("dispatch ExecLua: %v", err)
	}
	m, ok := gotEnvelope.(map[string]any)
	if !ok {
		t.Fatalf("envelope is %T, want map[string]any", gotEnvelope)
	}
	for _, key := range []string{"ok", "result", "warnings", "error"} {
		if _, present := m[key]; !present {
			t.Fatalf("envelope missing key %q: %#v", key, m)
		}
	}
	if !reflect.DeepEqual(gotEnvelope, envelope) {
		t.Fatalf("envelope mismatch:\n got %#v\nwant %#v", gotEnvelope, envelope)
	}
}

// --- Acceptance criterion: missing socket -> ErrUnreachable, no panic ------

func TestExecLua_MissingSocketIsUnreachable(t *testing.T) {
	dir, err := os.MkdirTemp("", "nvrpc")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	missing := filepath.Join(dir, "does-not-exist.sock")

	var dials int
	c := clientForFake(missing, &dials)
	defer c.CloseAll()

	_, err = c.ExecLua(missing, "manifest")
	if !errors.Is(err, ErrUnreachable) {
		t.Fatalf("err = %v, want ErrUnreachable", err)
	}
	// A bare attach failure must not trigger the mid-call retry: exactly one dial.
	if dials != 1 {
		t.Fatalf("dials = %d, want 1 (no retry on attach failure)", dials)
	}
}

// --- Acceptance criterion: dead mid-session -> one re-dial then unreachable -

func TestExecLua_DeadConnectionRetriesOnceThenUnreachable(t *testing.T) {
	fake := startFakeNvim(t, func(method string, params []any) (any, any) {
		return map[string]any{"ok": true}, nil
	})

	var dials int
	c := clientForFake(fake.path, &dials)
	defer c.CloseAll()

	// First call establishes and caches a live connection (dial #1).
	if _, err := c.ExecLua(fake.path, "manifest"); err != nil {
		t.Fatalf("first ExecLua: %v", err)
	}
	if dials != 1 {
		t.Fatalf("after first call dials = %d, want 1", dials)
	}

	// The instance vanishes: stop the listener and the socket file goes away.
	fake.close()

	// Second call: cached conn is dead -> evict -> exactly one re-dial, which
	// now fails -> ErrUnreachable. Total dials must be 2 (one initial, one retry).
	_, err := c.ExecLua(fake.path, "manifest")
	if !errors.Is(err, ErrUnreachable) {
		t.Fatalf("err = %v, want ErrUnreachable", err)
	}
	if dials != 2 {
		t.Fatalf("dials = %d, want 2 (exactly one re-dial)", dials)
	}
}

// A connection that dies mid-session but whose re-dial SUCCEEDS recovers on the
// single retry (the common stale-socket case the Python bridge rides over).
func TestExecLua_StaleConnectionRecoversOnRedial(t *testing.T) {
	// Each accepted connection serves exactly one request, then closes — so the
	// SECOND ExecLua finds its cached conn dead, re-dials, and succeeds.
	hits := 0
	var hitsMu sync.Mutex
	handler := func(method string, params []any) (any, any) {
		hitsMu.Lock()
		hits++
		n := hits
		hitsMu.Unlock()
		return map[string]any{"call": int64(n)}, nil
	}
	dir, err := os.MkdirTemp("", "nvrpc")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "nvim.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go func(nc net.Conn) {
				defer nc.Close()
				dec := msgpack.NewDecoder(nc)
				dec.UseLooseInterfaceDecoding(true)
				enc := msgpack.NewEncoder(nc)
				v, err := dec.DecodeInterfaceLoose()
				if err != nil {
					return
				}
				msg, _ := v.([]any)
				if len(msg) != 4 {
					return
				}
				result, rpcErr := handler("", nil)
				_ = enc.Encode([]any{typeResponse, msg[1], rpcErr, result})
				// Returning here closes the conn after one reply, so the client's
				// cached connection goes stale before the second ExecLua.
			}(nc)
		}
	}()

	var dials int
	c := clientForFake(path, &dials)
	defer c.CloseAll()

	if _, err := c.ExecLua(path, "manifest"); err != nil {
		t.Fatalf("first ExecLua: %v", err)
	}
	got, err := c.ExecLua(path, "manifest")
	if err != nil {
		t.Fatalf("second ExecLua (after stale conn): %v", err)
	}
	if !reflect.DeepEqual(got, map[string]any{"call": int64(2)}) {
		t.Fatalf("second result = %#v, want call=2", got)
	}
	if dials != 2 {
		t.Fatalf("dials = %d, want 2 (one initial, one recovery re-dial)", dials)
	}
}

// --- Acceptance criterion: nested-map args encode correctly ----------------

func TestExecLua_NestedMapArgsEncodeCorrectly(t *testing.T) {
	fake := startFakeNvim(t, func(method string, params []any) (any, any) {
		return map[string]any{"ok": true}, nil
	})
	c := clientForFake(fake.path, nil)
	defer c.CloseAll()

	const code = "return require('braille.rpc').dispatch(...)"
	args := map[string]any{
		"path": "src/main.py",
		"range": map[string]any{
			"start": int64(1),
			"end":   int64(10),
		},
		"blocks": []any{
			map[string]any{"start": int64(3), "end": int64(7)},
		},
	}
	if _, err := c.ExecLua(fake.path, code, "highlight", args); err != nil {
		t.Fatalf("ExecLua: %v", err)
	}

	req, ok := fake.lastRequest()
	if !ok {
		t.Fatal("fake captured no request")
	}
	wantParams := []any{code, []any{"highlight", args}}
	if !reflect.DeepEqual(req.params, wantParams) {
		t.Fatalf("nested-map params mismatch:\n got %#v\nwant %#v", req.params, wantParams)
	}
}

// --- ExecLua with no args sends an empty params array (not nil) -------------

func TestExecLua_NoArgsSendsEmptyArray(t *testing.T) {
	fake := startFakeNvim(t, func(method string, params []any) (any, any) {
		return []any{}, nil
	})
	c := clientForFake(fake.path, nil)
	defer c.CloseAll()

	const code = "return require('braille.rpc').manifest()"
	if _, err := c.ExecLua(fake.path, code); err != nil {
		t.Fatalf("ExecLua: %v", err)
	}
	req, _ := fake.lastRequest()
	wantParams := []any{code, []any{}}
	if !reflect.DeepEqual(req.params, wantParams) {
		t.Fatalf("no-arg params mismatch:\n got %#v\nwant %#v", req.params, wantParams)
	}
}

// --- An RPC-level error frame surfaces as ErrUnreachable -------------------

func TestExecLua_RPCErrorIsUnreachable(t *testing.T) {
	// Reply with a non-nil error slot on every request (e.g. the Lua threw).
	fake := startFakeNvim(t, func(method string, params []any) (any, any) {
		return nil, []any{int64(0), "Vim:E5108: bad lua"}
	})
	var dials int
	c := clientForFake(fake.path, &dials)
	defer c.CloseAll()

	_, err := c.ExecLua(fake.path, "boom")
	if !errors.Is(err, ErrUnreachable) {
		t.Fatalf("err = %v, want ErrUnreachable", err)
	}
}

// --- Close / CloseAll evict cached connections -----------------------------

func TestCloseEvictsConnection(t *testing.T) {
	fake := startFakeNvim(t, func(method string, params []any) (any, any) {
		return map[string]any{"ok": true}, nil
	})
	var dials int
	c := clientForFake(fake.path, &dials)
	defer c.CloseAll()

	if _, err := c.ExecLua(fake.path, "manifest"); err != nil {
		t.Fatalf("first ExecLua: %v", err)
	}
	c.Close(fake.path) // drop the cache; next call must dial afresh
	if _, err := c.ExecLua(fake.path, "manifest"); err != nil {
		t.Fatalf("second ExecLua: %v", err)
	}
	if dials != 2 {
		t.Fatalf("dials = %d, want 2 (Close forced a re-dial)", dials)
	}
}
