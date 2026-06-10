---
id: "00039"
title: Own thin NeoVim msgpack-RPC connector (internal/nvimrpc)
state: done
priority: 1
parent: "00034"
blocked-by:
    - "00038"
domains:
    - braille-architecture
files:
    - internal/nvimrpc/client.go
    - internal/nvimrpc/rpc.go
    - internal/nvimrpc/client_test.go
    - server/braille_server/nvim_client.py
    - PROTOCOL.md
history:
    - at: 2026-06-10T03:46:19.040758762-03:00
      commit: 9d61019
      change:
        - created
      editor: ff38ed9a-a22a-401d-88da-2e44ca7caa56
    - at: 2026-06-10T03:57:28.008186732-03:00
      commit: e4a7d54
      change:
        - claimed
      editor: 4a22b2d8-f831-471a-afe7-0d3b2b51bd8f
    - at: 2026-06-10T04:06:48.888235303-03:00
      commit: 7fcc1f1
      change:
        - state:done
      editor: 4a22b2d8-f831-471a-afe7-0d3b2b51bd8f
completion-summary: |-
    Built internal/nvimrpc: own thin NeoVim msgpack-RPC connector (client.go + rpc.go + client_test.go), porting nvim_client.py's behavioral contract to Go. ExecLua attaches to a v:servername unix socket, calls nvim_exec_lua with params [code, [args...]], decodes results into map[string]any/[]any/scalars via vmihailenco/msgpack v5. Owns only RPC framing (4-array request/response, msgid validated) + lifecycle (one cached conn per servername, all calls serialized behind ONE client mutex per the spec, evict-and-re-attach-once, every transport/codec/RPC error -> ErrUnreachable via %w). Injectable dialer; fake msgpack-RPC server over temp unix socket covers all 5 acceptance criteria. No dep on neovim/go-client; plugin/ untouched.

    Divergences/decisions: (1) Used UseLooseInterfaceDecoding(true) + top-level DecodeInterfaceLoose() so integers decode uniformly as int64 and ALL nested maps are map[string]any (matches the task's decode requirement; the task suggested SetMapDecoder/DecodeUntypedMap as alternatives -- loose decoding is cleaner and library-default-compatible). (2) Faithfully mirrored Python's exact retry semantics: a bare dial/attach failure propagates immediately as ErrUnreachable with NO retry (Python's 'except NvimUnreachable: raise'), while a mid-call failure on an ESTABLISHED conn evicts and re-attaches exactly once -- verified by dial-counting in tests. (3) Single client-level mutex serializes all calls (faithful to spec's 'one mutex') and guards the conns map. (4) Added 4 tests beyond the 5 criteria: stale-conn recovery on re-dial, no-arg empty-array params, RPC-error-frame -> ErrUnreachable, Close eviction. go build/vet/test -race all clean; gofmt clean. PROTOCOL.md not modified (contract frozen; §2 doc wording is a later cutover concern).
---
Build our OWN thin NeoVim connector in Go — the host↔nvim hop (PROTOCOL.md §2/§5.2). This is
the only novel piece of the migration. Read first:
`task-manager/tasks/00021/00030/go-migration-findings.md` and the file being ported,
`server/braille_server/nvim_client.py`. Do NOT depend on `neovim/go-client` (owner preference;
it is the documented fallback only). Do NOT touch `plugin/`.

## Surface to replicate (the WHOLE thing — nothing more)
From `nvim_client.py`: attach to a `v:servername` unix socket by path; run `exec_lua(code,
*args)` returning a DECODED result; one connection cached per servername; on RPC failure evict
and re-attach exactly once, else surface unreachable. We make exactly two calls (PROTOCOL.md §5.2):
- `manifest()`  -> `nvim_exec_lua("return require('braille.rpc').manifest()", {})`
- `dispatch()`  -> `nvim_exec_lua("return require('braille.rpc').dispatch(...)", {tool, args})`

## Design
- Use a vetted msgpack **codec** (recommend `github.com/vmihailenco/msgpack/v5`). DO NOT
  hand-roll msgpack byte encoding. Own only the RPC framing + lifecycle.
- msgpack-RPC framing (we only originate requests and read responses):
  - request  = 4-array `[0, msgid, method, params]`
  - response = 4-array `[1, msgid, error, result]` (error is nil on success)
  - notifications (type 2) are not sent and may be ignored if received.
- Calls are serialized (one mutex) — concurrent `exec_lua` on a single nvim socket is unsafe.
  Because we serialize, msgid correlation is trivial (one in-flight call), but still validate
  the response msgid matches.

```go
package nvimrpc

import "errors"

// ErrUnreachable mirrors Python's NvimUnreachable: attach failed or an RPC errored mid-flight.
var ErrUnreachable = errors.New("nvim unreachable")

type Client struct{ /* mutex, map[servername]*conn, dialer for tests */ }

func New() *Client

// ExecLua runs Lua on `servername` and decodes the result into `any`
// (map[string]any / []any / scalars). Mirrors NvimClient.exec_lua: try cached conn,
// on failure evict + one fresh dial, second failure -> ErrUnreachable.
func (c *Client) ExecLua(servername, code string, args ...any) (any, error)

func (c *Client) Close(servername string)
func (c *Client) CloseAll()
```
- Dial via `net.Dial("unix", servername)`. Make the dialer injectable (a `func(string)
  (net.Conn, error)` field) so tests use an in-memory/temp-socket fake without a real nvim.
- Map every transport/codec/RPC error to `ErrUnreachable` (wrap with `%w` so callers can
  `errors.Is`). Attach-refused, EOF mid-call, msgpack decode failure all -> ErrUnreachable.
- Decode results into `any`: msgpack maps -> `map[string]any` with string keys (the manifest is
  an array of descriptor maps; dispatch is the envelope map). Confirm the codec decodes map keys
  as strings (vmihailenco: set `msgpack.NewDecoder(...).SetMapDecoder` or use
  `DecodeUntypedMap`/`UseLooseInterfaceDecoding(true)` so nested maps are `map[string]any`).

## Acceptance criteria
- [ ] `ExecLua` round-trips against a FAKE msgpack-RPC server bound to a temp unix socket: send
      `nvim_exec_lua` with `(code, args)`, fake replies with a result, decoded value matches.
- [ ] A descriptor-array result and an envelope-map result both decode to the expected Go shapes
      (`[]any` of `map[string]any`; `map[string]any` with `ok/result/warnings/error`).
- [ ] Attach to a missing socket -> `errors.Is(err, ErrUnreachable)` (no panic).
- [ ] A connection that dies mid-session triggers exactly one re-dial, then `ErrUnreachable`
      (mirror `NvimClient.exec_lua`'s evict-and-retry-once).
- [ ] `args` containing a nested map (the `dispatch` `args` object) encodes correctly and the
      fake server sees the expected `[code, [args...]]` params.

## Tests (`internal/nvimrpc/client_test.go`)
Fake msgpack-RPC server over a `net.Listener` on a temp unix socket (`t.TempDir()`); cover the
five criteria above. No real NeoVim required (a live integration test lives in Phase 4 / T1).

## Notes
The Python single-thread / main-thread / `set_wakeup_fd` constraints DO NOT apply here (no
asyncio). We keep only the *behavioral* contract: serialized RPC + dead-socket -> unreachable.
