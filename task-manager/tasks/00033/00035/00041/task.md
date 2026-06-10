---
id: "00041"
title: 'braille-server: HTTP router — 5 endpoints, envelope passthrough (internal/server/router.go)'
state: in-progress
priority: 1
parent: "00035"
blocked-by:
    - "00040"
    - "00039"
domains:
    - braille-architecture
files:
    - internal/server/router.go
    - internal/server/router_test.go
    - server/braille_server/app.py
    - PROTOCOL.md
history:
    - at: 2026-06-10T03:47:06.894988169-03:00
      commit: 4a757e8
      change:
        - created
      editor: ff38ed9a-a22a-401d-88da-2e44ca7caa56
    - at: 2026-06-10T04:29:24.260790765-03:00
      commit: eee5d64
      change:
        - claimed
      editor: 3e3df52c-59b0-4265-9c6e-1ad31f7e4c78
---
Port `server/braille_server/app.py` (the thin HTTP router, PROTOCOL.md §4/§5) to Go on top of
`internal/server/state.go` (S1) and `internal/nvimrpc` (NV). Read both source files and
`task-manager/tasks/00021/00030/go-migration-findings.md`. Owns NO tool logic (invariant #1) —
it relays to the plugin's Lua `manifest()`/`dispatch()` via the connector and passes the
envelope through verbatim.

## Endpoints (PROTOCOL.md §4) — exact shapes
Build pure handler funcs `(state, nvim) -> http.HandlerFunc` or a `Router` struct with methods,
plus a `http.ServeMux` wiring. The Lua entry points relayed (PROTOCOL.md §5.2):
- manifest: `return require('braille.rpc').manifest()`
- dispatch: `return require('braille.rpc').dispatch(...)` with args `(tool, args)`

1. `GET /health` -> `200 {"ok":true,"active":<bool>}` — `active` reflects only the slot; never
   touches nvim.
2. `POST /register {servername,cwd}` -> `200 {"ok":true,"previous":<cwd|null>}`. Missing/empty
   `servername` or `cwd` -> `400 {"ok":false,"error":"bad_request"}`. Log identity at INFO
   (host-only logfile; never reaches the VM).
3. `POST /deregister {servername}` -> `200 {"ok":true}`; idempotent; log only on a real clear.
   Missing servername -> 400 bad_request.
4. `GET /tools` -> live manifest. No active instance -> `200 {"connected":false,"tools":[]}`,
   WITHOUT touching nvim. Active -> `ExecLua(manifest)`; `ErrUnreachable` -> clear slot + log +
   `{"connected":false,"tools":[]}` (dead-socket, §4.4/§8); success -> `{"connected":true,
   "tools":[...]}` and `state.Touch()`.
5. `POST /call {tool,args}` -> envelope (§5.1) verbatim, HTTP 200 even for tool-level errors.
   Bad body (tool not a non-empty string, or args not an object) -> `400 {"ok":false,
   "result":null,"warnings":[],"error":"bad_request"}`. Missing `args` -> `{}`. No active
   instance (or dead socket -> clear slot) -> synthesize `{"ok":false,"result":null,
   "warnings":[],"error":"no_active_instance"}`. A non-object dispatch result ->
   `internal_error` envelope (guard, never a 500). `state.Touch()` on success.
- Unknown path -> 404 JSON. Internal panic/unexpected -> 500 `{"ok":false,"error":
  "internal_error"}` (recover middleware; never leak a stack trace as a dropped connection).
- Every response is `Content-Type: application/json`.

## KEY SIMPLIFICATION vs Python (see findings §"Architecture notes")
Python forces a single-threaded `HTTPServer` on the main thread and `Connection: close` ONLY
because pynvim installs asyncio signal handlers (`set_wakeup_fd`) bound to the main thread and a
keep-alive park would starve the one serving thread. With our own connector (no asyncio) and
Go's `net/http`, use a NORMAL concurrent `http.Server` — keep-alive is fine. BUT still
**serialize all nvim access**: the connector already mutex-serializes `ExecLua`, so concurrent
`/call`s are safe and simply queue on the socket. Preserve the *contract* (serialized RPC,
dead-socket -> no_active_instance, expected conditions never 500), drop the contortions. Do NOT
force `Connection: close`.

## API sketch
```go
func NewRouter(state *State, nvim *nvimrpc.Client, logger *slog.Logger) http.Handler
```
Keep handlers individually testable with a fake nvim (inject an `ExecLua` func or a small
interface) and a `State` — mirror Python's `handle_*(state, nvim, body)` pure functions.

## Acceptance criteria (mirror server/tests/test_app.py)
- [ ] health inactive/active; register returns previous + single-active replace;
      register/deregister bad_request; deregister only-clears-matching + INFO logging on real
      clear only.
- [ ] tools: no-instance (never calls nvim); live-manifest incl. disabled tools passed through;
      dead-socket clears slot + reports connected:false.
- [ ] call: no-instance synthesizes envelope; envelope passthrough VERBATIM (no reshaping);
      plugin error codes verbatim; missing-args -> {}; bad-body -> bad_request;
      non-object result -> internal_error; dead-socket clears slot -> no_active_instance.
- [ ] Real HTTP round-trip via `httptest.Server`: all endpoints, unknown path 404, malformed
      JSON 400. A concurrency test proves a second client is NOT starved while another `/call`
      is in flight (the Go analogue of the keep-alive starvation regression).

## Tests (`internal/server/router_test.go`)
Table-driven handler tests with a fake nvim (returns scripted results / `ErrUnreachable`), plus
`httptest` round-trips. No real NeoVim (live test in T1).
