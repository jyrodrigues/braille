# Braille Protocol

The authoritative wire contract for Braille. This document defines the **shapes**:
every HTTP endpoint, the Lua dispatch contract, the tool catalog schemas, and the
shared error/warning taxonomy. It is the single source of truth that the plugin
(`plugin/`, "B"), the server (`server/`, "C"), and the MCP shim (`mcp/`, "D") all
implement against.

> Architecture rationale, invariants, and the "why" behind these shapes live in
> `task-manager/domain-knowledge/braille-architecture.md`. This file is the source of
> truth for *shapes*; that file is the source of truth for *architecture*.

---

## 1. Architecture

Four processes in a chain, split across the VM↔host boundary. A tool call travels **down**
the chain and the response envelope travels **back up** it:

```
        VM (sandboxed)                ┊                   HOST
                                      ┊
  Claude        braille-mcp           ┊          braille-server            nvim + braille.nvim
 (agent)        (thin shim)           ┊          (thin router)             (all the brains)
    │                 │               ┊             │                       │
    │  call_tool      │  POST /call   ┊             │                       │
    │  {tool,args}    │  {tool,args}  ┊             │  exec_lua dispatch    │
    ├────────────────▶├───────────────╂────────────▶├──────────────────────▶│
    │    stdio        │   HTTP / JSON ┊             │  msgpack-RPC          │ handler runs:
    │    (MCP)        │  BRAILLE_HOST ┊             │  v:servername sock    │ path-confined,
    │                 │  :BRAILLE_PORT┊             │                       │ never clobbers edits
    │                 │               ┊             │                       │
    │  prose          │  envelope     ┊             │  envelope             │
    │◀───────────────◀┤───────────────╂────────────◀┤───────────────────────┤ {ok, result,
    │ (translated)    │  (verbatim)   ┊             │  (verbatim)           │ warnings, error}
    │                 │               ┊             │                       │
```

The request goes down as `{tool, args}`; the response comes back up as the single envelope
`{ok, result, warnings, error}` (§5.1). The server and shim pass that envelope through
**verbatim** — only the shim, at the very top, translates it into Claude-facing prose
(especially the error/warning codes in §5). The **VM↔host boundary is the HTTP hop** (the
`┊` line): everything left of it runs in the VM, everything right of it on the host. The
msgpack-RPC hop is host-internal — Claude and the shim never see it.

The tool **catalog itself flows the other way** — up, not down — and is never stored below
the plugin:

```
  Claude        braille-mcp           ┊          braille-server            nvim + braille.nvim
    │                 │               ┊             │                       │
    │  list_tools     │  GET /tools   ┊             │  exec_lua manifest()  │
    ├────────────────▶├───────────────╂────────────▶├──────────────────────▶│ tools.lua
    │                 │               ┊             │                       │ (source of truth)
    │  tool list      │  {connected,  ┊             │  descriptors          │
    │◀───────────────◀┤────tools}─────╂────────────◀┤───────────────────────┤ reflected UP,
    │ (full + stable) │               ┊             │                       │ never stored below
```

`list_tools` re-fetches the catalog live on every call: the shim asks `GET /tools`, the
server runs Lua `manifest()`, and the descriptors are *reflected up* the chain. The server
and shim hold **no** tool definitions of their own (invariant #1), so a `:BrailleTools`
toggle in NeoVim is visible to Claude on its next `list_tools` with no redeploy.

The `:Braille` registration/deregistration handoff that sets up this chain has its own
diagram in [§9](#9-the-braille-handoff--end-to-end-example).

Each hop has exactly one job:

- **`braille-mcp` (VM, thin):** exposes curated MCP tools to Claude. On every
  `list_tools` it re-fetches the live manifest over HTTP (so NeoVim-side toggles take
  effect immediately). On `call_tool` it forwards `{tool, args}` to the server and
  translates the response envelope into clear Claude-facing prose — especially the
  error/warning codes in §5. Owns **no** tool logic.
- **`braille-server` (host, thin router):** tracks the one active instance
  `{servername, cwd}`. On `/tools` and `/call` it attaches to the active NeoVim socket
  via its own msgpack-RPC connector (`internal/nvimrpc`) and calls the plugin's Lua
  `manifest()` / `dispatch(tool, args)` via `exec_lua`, passing the result straight
  through. Owns **no** tool logic. Also owns the daemon lifecycle (auto-started,
  single-instance, idle self-terminating).
- **`braille.nvim` (host, all the brains):** owns the tool registry, every handler's
  behavior, path confinement, the `:Braille` handoff + daemon auto-start, the
  `:BrailleTools` toggle UI, and the passive `<C-l>` highlight clear.

### Invariants

1. **The Lua plugin is the single source of truth for tools.** Names, descriptions,
   JSON schemas, behavior, and `enabled` flags live only in the plugin. Server and MCP
   reflect whatever the plugin advertises.
2. **Exactly one active NeoVim instance.** `:Braille` in any instance makes *that*
   instance the sole active one and revokes the previous. Claude never names, sees, or
   chooses an instance. There is no instance addressing anywhere in this protocol.
3. **Curated, root-scoped tools are the security boundary.** Claude only ever sees the
   display tools in §6 — never arbitrary nvim commands, never socket/instance IDs, never
   tmux. Every path is resolved relative to the active instance's root (§7).
4. **Display tools never destroy unsaved user edits.** Reading-for-display always wins
   over clobbering; conflicts are reported back (with a diff) and only an explicit
   `reload force=true` discards edits.

Where each invariant is enforced (read against the diagrams above): #1, #3, and #4 live
entirely in **`braille.nvim`** — the rightmost node — since it owns the catalog, the path
confinement, and the never-clobber buffer logic; #2 lives in **`braille-server`**, the one
node that holds the single active-instance slot.

---

## 2. Transport & encoding

- **VM ↔ host:** HTTP/1.1, JSON bodies, `Content-Type: application/json`. All request
  and response bodies are UTF-8 JSON objects.
- **host ↔ nvim:** msgpack-RPC over the NeoVim socket at `v:servername`, via our own
  msgpack-RPC connector (`internal/nvimrpc`). This hop is internal; Claude and the MCP
  never see it.
- All line numbers in this protocol are **1-based**, matching NeoVim. Columns are
  **0-based byte columns** (NeoVim `nvim_win_get_cursor` convention) unless noted.
- All ranges `[start, end]` are **inclusive** of both endpoints.

---

## 3. Configuration & environment

| Name             | Component        | Default     | Meaning                                                        |
|------------------|------------------|-------------|----------------------------------------------------------------|
| `BRAILLE_HOST`   | MCP, server      | `127.0.0.1` | Host address. In the VM, points at the host gateway IP.        |
| `BRAILLE_PORT`   | MCP, server      | `8801`      | Host TCP port the server listens on.                           |
| `--host`         | server flag      | env/default | Bind address (overrides `BRAILLE_HOST`).                       |
| `--port`         | server flag      | env/default | Listen port (overrides `BRAILLE_PORT`).                        |
| `--idle-timeout` | server flag      | `300` (sec) | Self-terminate after this many seconds with no live instance.  |
| `--log-level`    | server flag      | `info`      | Log verbosity.                                                 |
| `--status`       | server flag      | —           | Host-operator diagnostic: print the active instance and exit (§8). |

- **Precedence:** explicit flag > environment variable > default.
- The plugin holds the command used to spawn the daemon (`setup({server_cmd=...})`) and
  any initial tool-enable overrides (`setup({tools={...}})`).
- Inside the VM, `BRAILLE_HOST` must be set to the host gateway IP as seen from the VM
  (e.g. the default-route gateway). On the host the default `127.0.0.1` is correct.

---

## 4. HTTP API (server)

The server exposes exactly five endpoints. Unknown paths return `404`. Malformed JSON
bodies return `400` with `{"ok":false,"error":"bad_request"}`. All endpoints respond
with `Content-Type: application/json`.

### 4.1 `GET /health`

Liveness probe. The plugin calls this to decide whether to spawn the daemon. Always
`200` when the server is up.

**Response**

```json
{ "ok": true, "active": true }
```

- `active` — whether an instance is currently registered (`true`) or not (`false`).
  `/health` never connects to nvim; `active` reflects only the registration slot.

### 4.2 `POST /register`

Marks the calling NeoVim instance as the sole active one, revoking any previous. Called
by the plugin when the user runs `:Braille`.

**Request**

```json
{ "servername": "/run/user/1000/nvim.12345.0", "cwd": "/home/me/projects/braille" }
```

| Field        | Type   | Notes                                                    |
|--------------|--------|----------------------------------------------------------|
| `servername` | string | The instance's `v:servername` socket path. Required.     |
| `cwd`        | string | Absolute path to the instance's root (`getcwd()`). Req.  |

**Response**

```json
{ "ok": true, "previous": "/home/me/projects/other" }
```

- `previous` — the `cwd` of the instance that was active before this call, or `null` if
  none. Lets the new plugin print "now controlled" vs. "switched (revoked: …)".

### 4.3 `POST /deregister`

Clears the active slot if (and only if) the given `servername` is the active one. Called
by the plugin on `VimLeave`.

**Request**

```json
{ "servername": "/run/user/1000/nvim.12345.0" }
```

**Response**

```json
{ "ok": true }
```

- Idempotent. Deregistering a non-active or unknown `servername` still returns
  `{"ok":true}` and leaves any current active slot untouched.

### 4.4 `GET /tools`

Returns the live manifest by calling the active instance's Lua `manifest()` (§5.2). The
MCP calls this on every `list_tools`.

**Response (active instance present)**

```json
{
  "connected": true,
  "tools": [
    {
      "name": "get_state",
      "description": "Return what the user currently sees in NeoVim.",
      "input_schema": { "type": "object", "properties": {}, "additionalProperties": false },
      "enabled": true
    }
  ]
}
```

**Response (no active instance, or active socket is dead)**

```json
{ "connected": false, "tools": [] }
```

- `tools` reflects every tool the plugin advertises, **including disabled ones**
  (`enabled:false`); the manifest is the full truth. The MCP exposes this list to Claude
  **in full and stable**: it surfaces *all* tools (it does not drop disabled ones) and
  marks a disabled tool by appending a note to its `description` rather than removing it.
  Holding the set of tool *names* constant across `:BrailleTools` toggles avoids busting
  the LLM prompt cache and stops tools flapping in/out between turns; a call to a disabled
  tool still returns `tool_disabled` (§5.3), so leaving it visible is graceful.
- If the registered socket is unreachable (instance exited without deregistering), the
  server clears the active slot and returns `{"connected":false,"tools":[]}`.

### 4.5 `POST /call`

Dispatches one tool call to the active instance's Lua `dispatch(tool, args)` (§5.2) and
returns the envelope (§5.1) verbatim.

**Request**

```json
{ "tool": "goto", "args": { "path": "src/main.py", "line_start": 42, "line_end": 58 } }
```

| Field  | Type   | Notes                                          |
|--------|--------|------------------------------------------------|
| `tool` | string | Tool name from the manifest. Required.         |
| `args` | object | Tool arguments per its `input_schema`. Req.    |

**Response** — always the standard envelope (§5.1), HTTP `200` even for tool-level
errors. HTTP non-200 is reserved for transport/HTTP-layer faults (bad JSON → 400,
internal crash → 500).

```json
{
  "ok": true,
  "result": { "...": "tool-specific state object" },
  "warnings": ["selection_exceeds_window"],
  "error": null
}
```

When there is no active instance, the server itself synthesizes the envelope (it cannot
reach the plugin):

```json
{ "ok": false, "result": null, "warnings": [], "error": "no_active_instance" }
```

---

## 5. Response envelope & taxonomy

### 5.1 The envelope

Every `/call` response and every Lua `dispatch()` return value is the same object:

```json
{
  "ok":       true,                 // boolean: did the call succeed?
  "result":   { },                  // any: tool-specific payload, or null on error
  "warnings": ["selection_exceeds_window"],  // array of non-fatal codes (§5.4)
  "error":    null                  // a single fatal code (§5.3) or null
}
```

- `ok === (error === null)` always holds. When `ok:false`, `error` is a non-null code
  and `result` is `null` (except where a code below specifies a diagnostic `result`).
- `warnings` ride alongside a **successful** result; they never imply failure.
- The server passes the plugin's envelope through unchanged. The MCP maps codes → prose.

### 5.2 Lua dispatch contract (plugin implements, server calls)

```lua
require('braille.rpc').manifest()        -- → table → JSON array of tool descriptors:
                                         --   {name, description, input_schema, enabled}
require('braille.rpc').dispatch(tool, args)  -- → envelope table {ok, result, warnings, error}
```

The server calls these through its own msgpack-RPC connector (`internal/nvimrpc`), which
issues `nvim_exec_lua` (illustrative — the Lua entry points and envelope shapes above are
the contract, not this call form):

```go
client.ExecLua(servername, "return require('braille.rpc').manifest()")
client.ExecLua(servername, "return require('braille.rpc').dispatch(...)", tool, args)
```

`manifest()` returns the tool descriptor list (the `tools` array of §4.4). `dispatch()`
resolves the tool, enforces `enabled`, validates/handles args, and returns the envelope.

### 5.3 Error codes (fatal — at most one per envelope)

| Code                  | Raised by   | Meaning & required MCP phrasing to Claude                                                                                                 |
|-----------------------|-------------|-------------------------------------------------------------------------------------------------------------------------------------------|
| `no_active_instance`  | server/plugin | Nothing registered, or the registered instance is gone. → "No NeoVim instance is currently connected. Ask the user to run `:Braille` in the instance they want controlled." |
| `server_unreachable`  | MCP         | The MCP cannot reach `BRAILLE_HOST:BRAILLE_PORT`. → "The braille server isn't running or the port isn't reachable from here."             |
| `tool_disabled`       | plugin      | The tool exists but is toggled **off** in `:BrailleTools`. → "That tool was disabled by the user in NeoVim."                              |
| `tool_unknown`        | plugin      | No tool with that name exists. → "There is no such braille tool."                                                                         |
| `path_escape`         | plugin      | The requested path is absolute or escapes the root via `..` (§7). → "That path is outside the project root and was rejected."             |
| `edit_conflict`       | plugin      | The buffer has unsaved user edits and the operation would clobber them. `result` carries `{unsaved_diff}`. → show the diff, ask the user, offer `force:true`. |
| `bad_request`         | server      | Malformed/invalid request body at the HTTP layer (HTTP 400).                                                                              |
| `internal_error`      | server/plugin | Unexpected failure (HTTP 500). → "The braille server hit an internal error."                                                            |

`edit_conflict` is the only error that carries a non-null `result`:

```json
{
  "ok": false,
  "result": { "unsaved_diff": "--- a/src/main.py\n+++ b/src/main.py\n@@ ... @@\n-old\n+new\n" },
  "warnings": [],
  "error": "edit_conflict"
}
```

### 5.4 Warning codes (non-fatal — zero or more per envelope)

| Code                       | Raised by | Meaning                                                                                       |
|----------------------------|-----------|-----------------------------------------------------------------------------------------------|
| `selection_exceeds_window` | plugin    | The requested span is taller than the current window, so the user cannot see all of it at once. |

Warnings accompany an otherwise successful (`ok:true`) result. New warning codes may be
added; the MCP must pass through unknown warning codes as generic non-fatal notes rather
than failing.

---

## 6. Tool catalog

The plugin is the source of truth; the shapes below are the contract every tool's
`input_schema` and `result` must satisfy. Unless a tool's result is otherwise specified,
**every tool returns the current state object (§6.0) as its `result`** so Claude always
gets fresh orientation after an action.

All `path` arguments are **root-relative** and resolved per §7. The `reload?` flag, where
present, means "if the target buffer is clean, re-read it from disk before displaying; if
dirty, display without clobbering" (never an `edit_conflict` — only `reload` raises that).

### 6.0 The state object

The canonical snapshot of what the user currently sees. Returned by `get_state` and as
the `result` of every other (successful) tool call.

```json
{
  "root": "/home/me/projects/braille",
  "file": "src/main.py",
  "absolute_file": "/home/me/projects/braille/src/main.py",
  "cursor": { "line": 42, "col": 0 },
  "visible_range": [33, 80],
  "line_count": 412,
  "modified": false,
  "unsaved_diff": null,
  "buffers": [
    { "file": "src/main.py", "modified": false },
    { "file": "README.md", "modified": true }
  ]
}
```

| Field           | Type                | Notes                                                                       |
|-----------------|---------------------|-----------------------------------------------------------------------------|
| `root`          | string              | Active instance's absolute cwd. Lets Claude orient relative paths.          |
| `file`          | string \| null      | Current buffer's path, **root-relative**. `null` if unnamed/outside root.   |
| `absolute_file` | string \| null      | Current buffer's absolute path, or `null`.                                  |
| `cursor`        | `{line, col}`       | 1-based line, 0-based byte col.                                             |
| `visible_range` | `[top, bottom]`     | First and last visible buffer lines (`line("w0")`, `line("w$")`), inclusive. |
| `line_count`    | integer             | Total lines in the current buffer.                                          |
| `modified`      | boolean             | Whether the current buffer has unsaved changes.                            |
| `unsaved_diff`  | string \| null      | Unified diff of buffer-vs-disk for the current buffer, or `null` if clean.  |
| `buffers`       | array               | Listed buffers: `{file (root-relative), modified}`.                         |

### 6.1 `get_state` — orientation *(always enabled; `lockable=false`)*

Returns the state object (§6.0). Cannot be disabled in `:BrailleTools`.

- **input_schema:** `{ "type": "object", "properties": {}, "additionalProperties": false }`
- **result:** the state object.

### 6.2 `open` — open/focus a file

Open `path` in the **current** window (reuse the buffer if already loaded, else `:edit`)
and bring it to front.

- **input_schema:**
  ```json
  {
    "type": "object",
    "properties": {
      "path":   { "type": "string", "description": "Root-relative file path." },
      "reload": { "type": "boolean", "default": true,
                  "description": "Re-read from disk if the buffer is clean." }
    },
    "required": ["path"],
    "additionalProperties": false
  }
  ```
- **semantics:** if `reload` and the buffer is clean, re-read disk. If dirty, do **not**
  clobber — display the existing buffer as-is (no `edit_conflict`; `result.modified`
  will be `true`).
- **result:** the new state object.

### 6.3 `goto` — open + position viewport at a line

Open `path` (if given), reload-if-clean, scroll so `line_start` sits ~10 lines from the
top of the window, and move the cursor to `line_start`.

- **input_schema:**
  ```json
  {
    "type": "object",
    "properties": {
      "path":       { "type": "string", "description": "Root-relative file path (optional; current file if omitted)." },
      "line_start": { "type": "integer", "minimum": 1, "description": "Line to bring into view and place the cursor on." },
      "line_end":   { "type": "integer", "minimum": 1, "description": "End of the intended span (optional; defaults to line_start)." },
      "reload":     { "type": "boolean", "default": true }
    },
    "required": ["line_start"],
    "additionalProperties": false
  }
  ```
- **semantics:** cursor lands on `line_start`, positioned ~10 lines from the top. If the
  span `line_start..line_end` is taller than the window → warning
  `selection_exceeds_window`.
- **result:** the state object.

### 6.4 `highlight` — persistent highlight (no cursor move)

Persistently highlight one or more blocks via extmarks (`BrailleSelect` group). The marks
stay put — there is **no** auto-clear timer — so the user can scroll and navigate while
they remain. Unlike `select` (§6.5), `highlight` does **not** move the cursor.

- **input_schema:**
  ```json
  {
    "type": "object",
    "properties": {
      "blocks": {
        "type": "array", "minItems": 1,
        "items": {
          "type": "object",
          "properties": {
            "start": { "type": "integer", "minimum": 1 },
            "end":   { "type": "integer", "minimum": 1 }
          },
          "required": ["start", "end"],
          "additionalProperties": false
        }
      },
      "path": { "type": "string", "description": "Root-relative file path (optional)." }
    },
    "required": ["blocks"],
    "additionalProperties": false
  }
  ```
- **semantics:**
  - Highlights use the `braille` extmark namespace (`BrailleSelect` group), shared with
    `select`. They persist until replaced or cleared — there is no timer.
  - **Replace-on-call:** every `highlight`/`select` first clears the previous persistent
    braille highlights, then draws its own, so only the latest call's marks are visible.
  - Does **not** move the cursor and never warns.
  - Marks clear when the user presses `<C-l>` (observed passively via `vim.on_key`,
    **never** a mapping), on the next `highlight`/`select`, or via `clear` (§6.6).
- **result:** the state object.

### 6.5 `select` — persistent highlight (moves cursor)

Persistently highlight one or more blocks via extmarks (`BrailleSelect` group), **not**
real visual mode. Single and multi-block use extmarks uniformly. Identical to `highlight`
(§6.4) except `select` also moves the cursor.

- **input_schema:** identical to `highlight` (§6.4).
- **semantics:**
  - **Replace-on-call:** first clears the previous persistent braille highlights, then
    draws its own (same shared `braille` namespace as `highlight`). No timer.
  - Blocks are sorted by `start`; the cursor moves to the **top of the top-most block**.
  - If the span from the top of the first block to the bottom of the last exceeds the
    window height → warning `selection_exceeds_window`.
  - Marks clear when the user presses `<C-l>` (observed passively via `vim.on_key`,
    **never** a mapping), on the next `highlight`/`select`, or via `clear` (§6.6).
- **result:** the state object.

### 6.6 `clear` — clear persistent highlights

Clear all persistent braille highlights (the `BrailleSelect` extmarks).

- **input_schema:** `{ "type": "object", "properties": {}, "additionalProperties": false }`
- **result:** the state object.

### 6.7 `reload` — re-read buffer from disk

Re-read a buffer from disk. The **only** tool that raises `edit_conflict`.

- **input_schema:**
  ```json
  {
    "type": "object",
    "properties": {
      "path":  { "type": "string", "description": "Root-relative file path (optional; current file if omitted)." },
      "force": { "type": "boolean", "default": false,
                 "description": "Discard unsaved edits and reload anyway." }
    },
    "additionalProperties": false
  }
  ```
- **semantics:**
  - Buffer clean → re-read, return state.
  - Buffer dirty and `force:false` → `error: "edit_conflict"`, with
    `result.unsaved_diff` set (§5.3). No reload happens.
  - Buffer dirty and `force:true` → discard edits, re-read, return state.
- **result:** the state object on success; the `{unsaved_diff}` diagnostic on conflict.

---

## 7. Path confinement

Every `path` argument is **root-relative** and resolved against the active instance's
NeoVim cwd (the `root`). The resolution and rejection rule, which the plugin enforces and
reviewers verify:

1. The `root` is the active instance's `getcwd()` (the `cwd` from `/register`), with
   symlinks resolved to a canonical absolute path.
2. **Reject** any path that is absolute (starts with `/`, or a drive/UNC prefix) →
   `path_escape`.
3. Join the relative path onto `root`, then canonicalize (resolve `.`, `..`, and
   symlinks).
4. The canonical result **must** be `root` itself or a descendant of `root` (a true path
   prefix at a component boundary). If it is not, **reject** → `path_escape`.

This makes the curated tools the security boundary (invariant #3): Claude cannot read or
focus anything outside the project root, regardless of `..` tricks or symlinks. Because
host and VM are rooted at the same project mount, root-relative paths line up across both
sides.

---

## 8. Daemon lifecycle (server)

- **Auto-start:** the plugin probes `GET /health`. If it fails, the plugin spawns the
  server **detached** using `setup({server_cmd=...})`, then `POST /register`s.
- **Single instance:** the server guards against duplicates via a pidfile/lockfile (and a
  port-in-use check), so two `:Braille` calls never spawn two servers.
- **Idle self-termination:** the server exits on its own after `--idle-timeout` seconds
  (default `300`) during which **no** instance is registered/reachable. Any
  `register` (or successful reach of the active instance) resets the idle clock.
- **Dead-socket handling:** if the registered instance exits without `/deregister`, the
  next `/tools` or `/call` that fails to reach its socket clears the active slot and
  reports `no_active_instance` (never a 500).

### Operator diagnostics (host-only — NOT part of the VM contract)

These let a person on the **host** answer "which NeoVim instance / project is Braille
driving?" without ever exposing instance identity to the VM. The active instance's
`servername` (socket path) and `cwd` are host-only by invariant #3 — they are never served
over the VM-facing `/tools` / `/call`, and there is no `/status` HTTP endpoint.

- **`braille-server --status`:** a short-lived invocation that prints the active instance's
  `servername`, `cwd`, idle seconds (since it registered), and whether its socket is
  currently reachable; with none registered it says so. Exit `0`. It reads a host-only
  **status file**, never the HTTP API — the daemon binds the host gateway IP (so a `/status`
  endpoint would be reachable from the VM), so a file side channel keeps the VM-facing
  surface unchanged.
- **Status file:** `~/.cache/braille/braille-server-<port>.status` (`$XDG_CACHE_HOME` honored),
  a JSON `{servername, cwd, registered_at}` the running daemon writes on register and removes
  on deregister / dead-socket clear / clean shutdown. Per-port, mirroring the pidfile.
- **Log lines:** register, deregister, and dead-socket clear are logged at `INFO` to
  `~/.cache/braille/braille-server.log` with `servername` + `cwd`. The logfile is host-only.

---

## 9. The `:Braille` handoff & end-to-end example

Before any call can flow, an instance must register. `:Braille` health-checks the daemon
(spawning it detached if down), registers this instance as the sole active one, and on exit
`VimLeavePre` deregisters it (§4.2–§4.3, §8):

```
 nvim + braille.nvim (host)                      braille-server (host)
      │                                                 │
      ├──GET /health───────────────────────────────────▶│
      │                                                 │ down? plugin spawns the
      │◀──────────200  /  connection refused────────────┤
      │                                                 │ daemon DETACHED, re-probes
      │                                                 │
      ├──POST /register {servername, cwd}──────────────▶│
      │                                                 │ set active slot
      │◀──────────{ok, previous}────────────────────────┤
      │                                                 │ (revoke previous, if any)
      ⋮    ... Claude now drives THIS instance ...      ⋮
      │                                                 │
  VimLeavePre                                           │
      ├──POST /deregister {servername}─────────────────▶│
      │                                                 │ clear active slot
      │◀──────────{ok}──────────────────────────────────┤
      │                                                 │ (only if it was ours)
```

A full walk-through — user runs `:Braille` in NeoVim at `/home/me/projects/braille`:

1. Plugin: `GET /health` fails → spawns server detached → `GET /health` → `200`.
2. Plugin: `POST /register {servername, cwd}` → `{"ok":true,"previous":null}` → prints
   "Braille: now controlling this instance."

Claude asks the MCP to list tools, then to jump to a range:

3. MCP: `GET /tools` → `{"connected":true,"tools":[…]}` → exposes them to Claude.
4. Claude calls `goto {path:"src/main.py", line_start:42, line_end:120}`.
5. MCP: `POST /call {tool:"goto", args:{…}}`.
6. Server: `exec_lua dispatch("goto", {…})` on the active socket.
7. Plugin: opens `src/main.py`, scrolls so line 42 is ~10 from top, cursor on 42; span
   120−42 exceeds window → adds warning.
8. Envelope returns up the chain:
   ```json
   { "ok": true, "result": { "...state..." }, "warnings": ["selection_exceeds_window"], "error": null }
   ```
9. MCP tells Claude the result, noting the user can't see the whole span at once.

---

## 10. Repository layout

```
braille/
├── PROTOCOL.md            ← this file (the contract)
├── README.md              ← overview, links here
├── go.mod, go.sum         ← single Go module `braille` (two binaries below)
├── Makefile               ← build / install / clean the two binaries
├── plugin/                ← braille.nvim (Lua, host)
│   ├── README.md
│   └── lua/braille/       ← rpc.lua, tools.lua, paths.lua, buffers.lua, highlight.lua, …
├── cmd/                   ← binary entry points (names match the plugin's server_cmd)
│   ├── braille-server/    ← main.go → internal/server (host daemon + HTTP router)
│   └── braille-mcp/       ← main.go → internal/shim (VM stdio MCP shim)
└── internal/              ← shared, non-public Go packages
    ├── protocol/          ← envelope, error/warning codes, §6.0 state object
    ├── config/            ← BRAILLE_HOST / BRAILLE_PORT env (§3)
    ├── nvimrpc/           ← own msgpack-RPC NeoVim connector (host ↔ nvim, §2)
    ├── server/            ← braille-server: state, router, daemon lifecycle, status
    └── shim/              ← braille-mcp: HTTP client, envelope translation, MCP wiring
```
