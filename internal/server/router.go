// The HTTP router — the five endpoints of PROTOCOL.md §4. This is the whole "thin
// router": it tracks the one active instance (State, state.go) and on /tools and
// /call relays to the active NeoVim's Lua manifest()/dispatch() through the
// connector (internal/nvimrpc), passing the result straight through. It owns NO
// tool logic — the plugin's Lua side does (architecture invariant #1).
//
// Ported from server/braille_server/app.py with the SAME observable behavior, but
// WITHOUT the Python contortions: app.py forces a single-threaded HTTPServer on the
// main thread and `Connection: close` ONLY because pynvim installs asyncio signal
// handlers (set_wakeup_fd) bound to the main thread and a keep-alive park would
// starve the one serving thread (see go-migration-findings.md §"Architecture
// notes"). Our connector has no asyncio, so this uses a NORMAL concurrent net/http
// server — keep-alive is fine. The single-nvim-socket serialization the contract
// still needs is provided by nvimrpc.Client's own mutex, so concurrent /calls are
// safe and simply queue on the socket. We keep the contract (serialized RPC,
// dead-socket -> no_active_instance, expected conditions never 500) and drop the
// contortions.
//
// Error discipline (PROTOCOL.md §4, §5.3): expected conditions never 500. No active
// instance -> no_active_instance envelope; a dead socket -> clear the slot and
// report the same; malformed JSON / bad body -> 400 bad_request; only an unexpected
// panic -> 500 internal_error (the recoverer). Every response is application/json.
package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"braille/internal/nvimrpc"
	"braille/internal/protocol"
)

// Lua entry points the server relays to (PROTOCOL.md §5.2). The plugin owns their
// bodies; the server stores no tool logic of its own (invariant #1).
const (
	manifestLua = "return require('braille.rpc').manifest()"
	dispatchLua = "return require('braille.rpc').dispatch(...)"
)

// luaExecutor is the sliver of *nvimrpc.Client the router depends on: a single,
// serialized exec_lua over the active instance's socket. Narrowing to this
// interface keeps every handler unit-testable with a scripted fake nvim (mirroring
// the Python FakeNvim); *nvimrpc.Client satisfies it in production.
type luaExecutor interface {
	ExecLua(servername, code string, args ...any) (any, error)
}

// Router is the braille-server HTTP surface: the five endpoints of PROTOCOL.md §4
// over the one active-instance State and the nvim connector. Handlers mirror
// app.py's pure handle_* functions — they relay to the plugin and pass the
// envelope/manifest through verbatim, inventing no codes of their own.
type Router struct {
	state  *State
	nvim   luaExecutor
	logger *slog.Logger
}

// NewRouter builds the serving http.Handler: a ServeMux over the five endpoints,
// wrapped in a panic-recovering middleware so an unexpected crash becomes a clean
// 500 JSON rather than a dropped connection. `nvim` is the live connector; pass a
// nil logger to fall back to slog.Default(). The handler is safe for net/http's
// concurrent serving — nvim access is serialized inside the connector.
func NewRouter(state *State, nvim *nvimrpc.Client, logger *slog.Logger) http.Handler {
	return newRouter(state, nvim, logger).handler()
}

// newRouter is the internal constructor taking the luaExecutor interface, so tests
// inject a fake nvim without a real socket. NewRouter is the public entry point.
func newRouter(state *State, nvim luaExecutor, logger *slog.Logger) *Router {
	if logger == nil {
		logger = slog.Default()
	}
	return &Router{state: state, nvim: nvim, logger: logger}
}

// handler wires the endpoints onto a ServeMux (method-qualified so a wrong method
// or unknown path falls through to the JSON 404) and wraps it in the recoverer.
func (r *Router) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", r.handleHealth)
	mux.HandleFunc("GET /tools", r.handleTools)
	mux.HandleFunc("POST /register", r.handleRegister)
	mux.HandleFunc("POST /deregister", r.handleDeregister)
	mux.HandleFunc("POST /call", r.handleCall)
	mux.HandleFunc("/", r.handleNotFound)
	return r.recoverer(mux)
}

// ── Endpoint handlers (each individually testable with a fake nvim) ───────────────

// handleHealth answers GET /health: liveness. `active` reflects only the slot and
// never touches nvim (PROTOCOL.md §4.1).
//
// service+role are the supervision IDENTITY block (W10): talk-to-me's
// supervise.VerifyIdentity reads the "service" field to ADOPT a process already
// serving this port instead of fail-loud'ing on an unrecognized server. Without
// it the One Assistant umbrella classified a healthy, user-run braille-server as
// a port CONFLICT (the opposite of the D16/D18 "adopt user-run backends"
// posture). Advertising {"service":"braille"} makes the umbrella adopt the real
// daemon end-to-end. role is cosmetic (the conflict message), not matched on.
func (r *Router) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"active":  r.state.Active() != nil,
		"service": "braille",
		"role":    "editor-driver",
	})
}

// handleRegister answers POST /register {servername, cwd}: become the sole active
// instance, returning the previous instance's cwd (or null). Logs the new identity
// at INFO — the logfile lives on the host and never reaches the VM, so this does
// not breach invariant #3 (PROTOCOL.md §4.2).
func (r *Router) handleRegister(w http.ResponseWriter, req *http.Request) {
	body, ok := r.decodeBody(w, req)
	if !ok {
		return
	}
	servername, _ := body["servername"].(string)
	cwd, _ := body["cwd"].(string)
	if servername == "" || cwd == "" {
		r.badRequestSimple(w)
		return
	}
	previous := r.state.Register(servername, cwd)
	resp := map[string]any{"ok": true, "previous": nil}
	prevForLog := "none"
	if previous != nil {
		resp["previous"] = *previous
		prevForLog = *previous
	}
	r.logger.Info("registered instance", "servername", servername, "cwd", cwd, "previous", prevForLog)
	writeJSON(w, http.StatusOK, resp)
}

// handleDeregister answers POST /deregister {servername}: clear the slot iff it
// matches. Idempotent; logs only on a real clear (PROTOCOL.md §4.3).
func (r *Router) handleDeregister(w http.ResponseWriter, req *http.Request) {
	body, ok := r.decodeBody(w, req)
	if !ok {
		return
	}
	servername, _ := body["servername"].(string)
	if servername == "" {
		r.badRequestSimple(w)
		return
	}
	active := r.state.Active()
	r.state.Deregister(servername)
	if active != nil && active.Servername == servername {
		r.logger.Info("deregistered instance", "servername", servername, "cwd", active.Cwd)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleTools answers GET /tools: the live manifest, or {connected:false, tools:[]}.
// No active instance, or a registered socket that's gone, both report disconnected;
// the dead-socket case also clears the slot (PROTOCOL.md §4.4, §8). It never touches
// nvim when nothing is registered.
func (r *Router) handleTools(w http.ResponseWriter, _ *http.Request) {
	active := r.state.Active()
	if active == nil {
		writeJSON(w, http.StatusOK, map[string]any{"connected": false, "tools": []any{}})
		return
	}
	result, err := r.nvim.ExecLua(active.Servername, manifestLua)
	if err != nil {
		if errors.Is(err, nvimrpc.ErrUnreachable) {
			r.state.Clear()
			r.logger.Info("active instance unreachable — cleared", "servername", active.Servername)
			writeJSON(w, http.StatusOK, map[string]any{"connected": false, "tools": []any{}})
			return
		}
		panic(err) // unexpected: bubble to the recoverer -> 500 (mirrors app.py)
	}
	r.state.Touch()
	tools, _ := result.([]any)
	if tools == nil {
		tools = []any{} // a non-array manifest renders as [] but still connected:true
	}
	writeJSON(w, http.StatusOK, map[string]any{"connected": true, "tools": tools})
}

// handleCall answers POST /call {tool, args}: dispatch to the plugin and pass the
// envelope through verbatim (PROTOCOL.md §4.5, §5.1). No active instance (or a dead
// socket, which also clears the slot) synthesizes the no_active_instance envelope;
// a bad body -> a bad_request envelope; a non-object dispatch result -> an
// internal_error envelope (guarded, never a 500). HTTP 200 even for tool errors.
func (r *Router) handleCall(w http.ResponseWriter, req *http.Request) {
	body, ok := r.decodeBody(w, req)
	if !ok {
		return
	}
	tool, _ := body["tool"].(string)
	args, argsOK := callArgs(body)
	if tool == "" || !argsOK {
		writeJSON(w, http.StatusBadRequest, protocol.Err(protocol.CodeBadRequest))
		return
	}
	active := r.state.Active()
	if active == nil {
		writeJSON(w, http.StatusOK, protocol.Err(protocol.CodeNoActiveInstance))
		return
	}
	envelope, err := r.nvim.ExecLua(active.Servername, dispatchLua, tool, args)
	if err != nil {
		if errors.Is(err, nvimrpc.ErrUnreachable) {
			r.state.Clear()
			r.logger.Info("active instance unreachable — cleared", "servername", active.Servername)
			writeJSON(w, http.StatusOK, protocol.Err(protocol.CodeNoActiveInstance))
			return
		}
		panic(err) // unexpected: bubble to the recoverer -> 500 (mirrors app.py)
	}
	r.state.Touch()
	writeJSON(w, http.StatusOK, coerceEnvelope(envelope))
}

// handleNotFound answers any unmatched path/method with a JSON 404.
func (r *Router) handleNotFound(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "not_found"})
}

// ── Helpers ──────────────────────────────────────────────────────────────────────

// decodeBody reads and JSON-decodes a POST body into an object. A malformed body or
// a non-object JSON value is answered with the simple HTTP-layer bad_request (the
// {"ok":false,"error":"bad_request"} shape, distinct from /call's envelope-shaped
// one) and returns ok=false so the caller stops. Mirrors app.py's do_POST
// pre-routing check.
func (r *Router) decodeBody(w http.ResponseWriter, req *http.Request) (map[string]any, bool) {
	body, ok := readBody(req)
	if !ok {
		r.badRequestSimple(w)
		return nil, false
	}
	return body, true
}

// badRequestSimple writes the HTTP-layer {"ok":false,"error":"bad_request"} (400).
func (r *Router) badRequestSimple(w http.ResponseWriter) {
	writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": protocol.CodeBadRequest})
}

// recoverer turns a handler panic into a clean 500 internal_error JSON instead of a
// dropped connection (PROTOCOL.md §4). Handlers build their full payload before the
// single write, so a panic in the logic happens before any header is sent.
func (r *Router) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				r.logger.Error("internal error handling request",
					"method", req.Method, "path", req.URL.Path, "panic", rec)
				writeJSON(w, http.StatusInternalServerError,
					map[string]any{"ok": false, "error": protocol.CodeInternalError})
			}
		}()
		next.ServeHTTP(w, req)
	})
}

// readBody reads the whole request body and decodes it as a JSON object. An empty
// body is treated as {} (mirrors app.py's _read_json). Malformed JSON or a valid
// non-object (array/string/number/null) returns ok=false.
func readBody(req *http.Request) (map[string]any, bool) {
	data, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, false
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return map[string]any{}, true
	}
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, false
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, false
	}
	return m, true
}

// callArgs extracts /call's args object: a missing or null `args` defaults to {},
// and a present-but-non-object `args` is rejected (ok=false). Mirrors handle_call's
// `args = body.get("args", {}); if None -> {}; must be a dict`.
func callArgs(body map[string]any) (map[string]any, bool) {
	raw, present := body["args"]
	if !present || raw == nil {
		return map[string]any{}, true
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return nil, false
	}
	return m, true
}

// coerceEnvelope passes the plugin's dispatch envelope straight through, guarding
// against a non-object result: dispatch() is contracted to return the
// {ok,result,warnings,error} object (§5.1, decoded as map[string]any), so anything
// else means the plugin misbehaved — surface a clean internal_error envelope rather
// than letting it become a 500. Mirrors app.py's _coerce_envelope.
func coerceEnvelope(value any) any {
	if _, ok := value.(map[string]any); ok {
		return value
	}
	return protocol.Err(protocol.CodeInternalError)
}

// writeJSON renders payload as JSON with Content-Type: application/json. The header
// is set before WriteHeader; a marshal failure (unreachable for our payloads) falls
// back to a minimal 500.
func writeJSON(w http.ResponseWriter, status int, payload any) {
	body, err := json.Marshal(payload)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"ok":false,"error":"internal_error"}`)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
