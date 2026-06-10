# Research: rewrite the Python components in a typed language (Go-first, branching)

**Task:** 00030 · **Parent:** 00021 · **Date:** 2026-06-10
**Branch taken:** ✅ **GO MIGRATION** — a standard Go MCP SDK exists *and* an own thin
NeoVim connector is feasible. A detailed Python→Go migration task DAG was created in
`ready` state (see "Deliverable" at the bottom).

---

## Step 1 — Does a standard/official MCP SDK for Go exist? → YES

**`github.com/modelcontextprotocol/go-sdk`** (package `.../mcp`).

| Attribute | Finding |
|-----------|---------|
| Maintainer | **Official** MCP SDK, "maintained in collaboration with Google" (the Go team). |
| Maturity | **v1.6.1** (May 2026) — well past 1.0, stable, semver. Actively developed. |
| stdio transport | **Yes** — `&mcp.StdioTransport{}`; `server.Run(ctx, transport)` until the client disconnects. This is exactly braille-mcp's transport (`mcp.server.stdio` today). |
| Dynamic (runtime-built) tool lists | **Yes** — three mechanisms, all matching the Python low-level `Server`: |

Dynamic-tools support (the load-bearing question, since our shim re-fetches the manifest on
every `list_tools` and forwards arbitrary tool names — it owns *no* static catalog):

1. **Runtime add/remove on a live server**
   - `func (s *Server) AddTool(t *Tool, h ToolHandler)`
   - `func (s *Server) RemoveTools(names ...string)`
   - Adding/removing while peers are connected auto-emits `notifications/tools/list_changed`.
2. **Receiving middleware** — `func (s *Server) AddReceivingMiddleware(middleware ...Middleware)`
   can intercept incoming method calls including `"tools/list"` and `"tools/call"` before they
   reach handlers. This lets us compute the tool list on the fly per request, exactly like
   `@server.list_tools()` does in Python.
3. **Raw tool handlers** — `ToolHandler` over `*ServerRequest[*CallToolParamsRaw]` exposes
   arguments as `json.RawMessage`, so we can forward arbitrary `{tool, args}` upstream without
   pre-declaring a schema (mirrors `@server.call_tool(validate_input=False)` — the plugin is the
   sole schema authority, invariant #1).

**Two viable shim implementations in Go (both preserve the contract):**
- **(A) Receiving middleware** intercepts `tools/list` → return the live manifest verbatim, and
  `tools/call` → forward. Closest 1:1 to the Python `list_tools`/`call_tool` handlers.
- **(B) Reconcile** the registered tool set against the live manifest on each `list_tools`
  (AddTool new / RemoveTools gone / replace changed). More idiomatic but more moving parts and
  it would *change* the visible name set on toggle — which our policy explicitly forbids (we keep
  names stable and only annotate disabled tools). **Approach (A) is recommended** because it
  preserves the "stable full catalog, disabled-annotated, never flapping" policy
  (`fetch_tools`, PROTOCOL.md §4.4) with the least friction.

**Verdict:** Go is **not** disqualified — the only thing that would force the non-Go branch was
the absence of a standard MCP SDK, and a stable official one exists.

> Note on a sibling community SDK: `mark3labs/mcp-go` also exists and is popular, but the
> official Google-maintained SDK is the right default for a core, long-lived component.

---

## Step 2 — Feasibility of our OWN NeoVim connector in Go → FEASIBLE, LOW–MEDIUM RISK

### What `nvim_client.py` actually requires (the whole surface)
Reading `server/braille_server/nvim_client.py` + PROTOCOL.md §2/§5.2, the connector needs only:

1. **Attach to a unix socket by path** (`v:servername`).
2. **`exec_lua(code, *args)`** — run Lua, get a *decoded* result. We make exactly two calls:
   - `manifest()`: `nvim_exec_lua("return require('braille.rpc').manifest()", {})`
   - `dispatch()`: `nvim_exec_lua("return require('braille.rpc').dispatch(...)", {tool, args})`
3. **Decode** an arbitrary return value (manifest = array of descriptors; dispatch = the
   `{ok,result,warnings,error}` envelope) into Go `any` / `map[string]any` / `[]any`.
4. **Disconnect handling** — on attach failure or mid-call RPC error, raise the equivalent of
   `NvimUnreachable`; cache one connection per servername and retry once on a stale connection
   (the `_get` → evict → re-attach dance in `NvimClient.exec_lua`).

That is the *entire* contract. No buffer APIs, no event loop, no notifications consumed.

### DIY effort/risk
msgpack-RPC is a small, well-specified protocol. A request is a 4-element array
`[0, msgid, method, params]`; a response is `[1, msgid, error, result]` (notifications, type 2,
we neither send nor need to handle beyond ignoring). We call exactly one method,
`nvim_exec_lua`, with `params = [code, args]`.

- **Recommended:** use a vetted msgpack **codec** library (e.g. `github.com/vmihailenco/msgpack/v5`
  or `github.com/tinylib/msgp`) — *do not hand-roll msgpack itself*; the byte-level format has
  real edge cases (ext types, bin vs str, int width). Own only the **RPC framing** (msgid
  correlation, the 4-element envelope), the **single `nvim_exec_lua` call**, and the
  **connection lifecycle** (dial `net.Dial("unix", path)`, mutex-serialize calls on the one
  socket, evict+reconnect-once, map errors to `ErrNvimUnreachable`).
- **Size:** a few hundred lines incl. tests. **Risk: LOW–MEDIUM.** Risk areas: correct msgpack
  encoding of the nested `args` map, decoding heterogeneous return values into Go, msgid
  correlation if calls ever overlap (we serialize, so they don't), and clean EOF/`ECONNREFUSED`
  → unreachable mapping. All tractable and unit-testable against a fake msgpack-RPC server bound
  to a temp unix socket.

### Fallback / reference: `github.com/neovim/go-client/nvim`
Official Neovim Go client. Has exactly what we'd need:
- `func Dial(address string, options ...DialOption) (*Nvim, error)` — connects over a unix socket.
- `func (v *Nvim) ExecLua(code string, result interface{}, args ...interface{}) error`
- `func (v *Nvim) Close() error`
- Apache-2.0, stable (v1.x). **But** last release was **Jan 2022 (v1.2.1)** — passively
  maintained, and it pulls in the full generated NeoVim API surface for a one-method need.

**Recommendation:** **write our own thin connector** (owner's stated preference, and it's a
small, intimate, core layer touching the user's editor socket), using a vetted msgpack codec for
the wire format. Keep `neovim/go-client` documented as a drop-in fallback if the DIY connector
ever proves flaky.

---

## Step 3 — Branch decision

- (Go MCP SDK exists) = **TRUE**
- (own Go NeoVim connector feasible) = **TRUE**

→ **Go branch.** A detailed migration DAG was authored (below). The non-Go typed-language
comparison (Rust/Zig/… → TS last resort) was **not** produced, because its only trigger — "no
standard MCP SDK for Go" — did not fire.

---

## Architecture notes that shaped the plan (carry into implementation)

These are the non-obvious findings from reading the Python source; the migration tasks encode
them so a context-free agent preserves the contract.

1. **Several Python workarounds are Python-only and should NOT be ported literally — only their
   *observable behavior* must survive.** In particular (`server/braille_server/app.py` +
   `daemon.py` docstrings):
   - The **single-threaded `HTTPServer` on the main thread** and the forced **`Connection:
     close`** exist *solely* because pynvim installs asyncio signal handlers (`set_wakeup_fd`)
     that only work on the interpreter's main thread, and because a keep-alive park would starve
     the one serving thread. With our **own** connector (no asyncio) + Go's `net/http`, this
     constraint **disappears**: use a normal concurrent `net/http` server. **BUT** still
     **serialize access to the single nvim socket** behind a mutex — concurrent `exec_lua` on one
     socket is genuinely unsafe. Net effect: keep the *contract* (serialized RPC, dead-socket →
     `no_active_instance`, never a 500 for expected conditions), drop the contortions.
   - The **idle-watch liveness probe uses a raw `AF_UNIX connect()`** instead of pynvim
     specifically to avoid the off-main-thread asyncio problem. In Go a raw `net.Dial("unix",…)`
     probe is still the right call (cheap, thread-safe, authoritative vs a stale socket file) —
     port the *behavior*, and it stays clean.
2. **Envelope + codes are shared by server and shim** → put them in one `internal/protocol`
   package (envelope struct, error/warning code constants, the §6.0 state-object structs). This
   is a small, justified DRY improvement over Python's duplicated string literals; it keeps the
   two binaries in lockstep with PROTOCOL.md §5. Tool *logic* still lives only in the plugin
   (invariant #1) — the shared package holds *shapes/codes*, not tool definitions.
3. **Contract is frozen.** PROTOCOL.md is the source of truth for shapes. The migration changes
   **only one** documented sentence: §2's "via pynvim `exec_lua`" host↔nvim note becomes "via our
   msgpack-RPC connector." That hop is host-internal; the VM-facing wire contract (§4, §5, §6,
   §7) is byte-for-byte unchanged. `plugin/` (Lua) is **not touched**.
4. **Config/env parity:** `BRAILLE_HOST`/`BRAILLE_PORT` (default `127.0.0.1`/`8801`), server
   flags `--host`/`--port`/`--idle-timeout`/`--log-level`/`--status`, precedence
   **flag > env > default**, empty-string env treated as unset (matches the plugin). Cache dir
   `$XDG_CACHE_HOME/braille` (else `~/.cache/braille`); per-port pidfile + status file.
5. **Distribution:** replace the two `pyproject.toml` + `uv.lock` packages with a single Go
   module producing two static binaries `braille-server` and `braille-mcp` (`go build ./...`).
   The binary *names* are unchanged, so the plugin's `setup({server_cmd=...})` default keeps
   working; only the build/install story changes (no `uv`, just a built binary on `PATH`).

## Test-parity inventory (what the Go suites must cover)

Mirror the existing Python tests (behavioral parity, not line-by-line):

- **`server/tests/test_app.py`** (≈30 cases): health active/inactive; register returns
  `previous` + single-active replace; register/deregister bad-request + idle-clock reset;
  deregister only-on-match + INFO logging; tools no-instance / live-manifest (incl. disabled
  kept) / dead-socket clears slot; call no-instance synth / verbatim passthrough / plugin-codes
  verbatim / missing-args→`{}` / bad-body→`bad_request` / non-dict-result→`internal_error`;
  real HTTP round-trip for all endpoints, 404, malformed-JSON 400; **keep-alive starvation
  regression** (Go equivalent: prove a concurrent client isn't starved — trivially true with
  `net/http`, but assert it); a **live-nvim integration** test (skipped until a real nvim+plugin
  is available).
- **`server/tests/test_daemon.py`** (≈25 cases): arg defaults / env-overrides / flag-beats-env /
  empty-env-unset / `--status` parse; pidfile exclusive + per-port; `health_ok` live/down;
  `should_self_terminate`; liveness probe clears-dead / keeps-live / noop-no-instance /
  doesn't-reset-idle-for-live; status path per-port; status file roundtrip+clear; `on_change`
  mirrors status file; socket-reachable true/false; `--status` no-instance / live / dead;
  `main` self-terminates when idle / after registered instance dies / exits-0 when port served.
- **`mcp/tests/test_shim.py`** (≈22 cases): list_tools exposes full catalog incl. disabled;
  disabled-marker present; **name set stable across toggle**; disconnected/unreachable →
  diagnostic tool; render of plain-ok / warning-rides-along / edit_conflict-with-diff /
  tool_disabled / tool_unknown / path_escape / no_active_instance / server_unreachable-no-crash /
  unknown-error-generic / diagnostic-tool-call-when-connected / unknown-warning-passthrough;
  config from-env defaults / overrides / bad-port.

---

## Deliverable

A Python→Go migration task DAG was created in **ready** state under a new top-level parent.
The parent task ID and the full tree are recorded in this task's completion summary. The DAG
covers: foundation (Go module + shared `internal/protocol`/`config`), the own msgpack-RPC nvim
connector, braille-server (state → router → daemon lifecycle → host-only diagnostics),
braille-mcp (HTTP client → envelope translation → Go-SDK MCP wiring), and a final phase of
integration/parity tests, single-binary distribution, and cutover/back-compat — preserving every
invariant and the PROTOCOL.md contract, leaving `plugin/` untouched.
