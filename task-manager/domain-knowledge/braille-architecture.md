---
name: braille-architecture
description: The three-component Braille system (NeoVim Lua plugin, host HTTP daemon, in-VM MCP), their contracts, data flow, security model, and invariants
---

# Braille Architecture

## Scope

Braille lets a **VM-sandboxed Claude** drive a **single host NeoVim instance** through a curated, read-mostly set of *display* tools — open/focus a file, jump to lines, highlight, select, reload — so the human watching that NeoVim sees what Claude is pointing at.

This domain covers the whole system and the contracts between its parts:

- `plugin/` — `braille.nvim`, a Lua plugin running inside NeoVim on the **host**.
- `cmd/braille-server` — `braille-server`, a Go HTTP daemon on the **host**.
- `cmd/braille-mcp` — `braille-mcp`, a Go stdio MCP server running **inside the VM** next to Claude.
- `PROTOCOL.md` (repo root) — the authoritative wire contract: exact JSON shapes for every HTTP endpoint, the Lua dispatch contract, the tool catalog schemas, and the error/warning taxonomy. Treat `PROTOCOL.md` as the single source of truth for *shapes*; this file is the source of truth for *architecture, rationale, and invariants*.

**Explicitly out of scope** (and deliberately removed from the old `prior-art/braille` design):
- Controlling tmux, or any tmux awareness at all.
- Discovering or enumerating NeoVim instances/sockets and exposing them to Claude.
- Arbitrary `nvim --remote-expr`/`--remote-send` or raw-command passthrough to Claude.
- Controlling more than one NeoVim instance at a time.
- A "draft" scratch-file tool — dropped; Claude writes real files (visible to the host NeoVim via the shared mount) and focuses them instead.

## Foundational Decisions

These four decisions shape the *entire* system; nearly every convention below follows from one of them.

1. **The Lua plugin is the single source of truth for tools.** The tool catalog — each tool's name, description, JSON schema, behavior, and `enabled` flag — lives only in `plugin/lua/braille/tools.lua`. The server and MCP own **no** tool definitions; they relay whatever the plugin advertises via `manifest()`. This is why `:BrailleTools` toggling a tool in NeoVim instantly changes what Claude sees, with no redeploy.

2. **Single active instance, ever.** At most one NeoVim instance is "controlled" at any moment. Running `:Braille` in an instance makes *that* instance the sole active one and revokes the previous. There is no instance addressing in any tool — Claude never names, sees, or chooses an instance.

3. **Curated tools scoped to the NeoVim root are the security boundary.** The host↔VM network port is an open trust boundary, so safety comes from *capability restriction*, not network restriction: the only things Claude can do are the curated display tools, and every file path is resolved relative to the active instance's root with `..`/absolute escapes rejected. There is no code execution, no shell, no arbitrary buffer mutation.

4. **Display tools never destroy unsaved user edits.** Reading-for-display always wins over clobbering. A buffer with unsaved changes is never silently overwritten; conflicts are reported back up to Claude (with a diff) so it can ask the human, and only an explicit `reload force=true` discards edits.

## Topology & Data Flow

A tool call travels **down** the four-process chain across the VM↔host boundary; the
response envelope `{ok, result, warnings, error}` travels **back up** it, passed through
verbatim and translated to Claude-facing prose only at the top (the shim):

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

The **VM↔host boundary is the HTTP hop** (the `┊` line); the msgpack-RPC hop is
host-internal. The tool catalog flows the *other* way — `list_tools` → `GET /tools` → Lua
`manifest()` reflects the descriptors **up** the chain on every call, so the server and shim
store no tool definitions of their own (decision #1). `PROTOCOL.md` §1 carries the same
diagram plus the manifest-reflection and `:Braille`-handoff diagrams.

Each hop has one job:

- **`braille-mcp` (VM, thin):** exposes MCP tools to Claude. `list_tools` re-fetches the live manifest over HTTP every call (so NeoVim-side toggles reflect immediately). `call_tool` forwards `{tool, args}` and translates the response envelope into clear Claude-facing prose, especially for every error/warning code. Owns no tool logic. Config: `BRAILLE_HOST` (the host gateway IP as seen from inside the VM), `BRAILLE_PORT` (default 8801).

- **`braille-server` (host, thin router):** tracks the one active instance `{servername, cwd}`. On `/tools` and `/call` it connects to the active NeoVim socket via its **own msgpack-RPC connector** (`internal/nvimrpc`) and calls the plugin's Lua `manifest()` / `dispatch(tool, args)` via `exec_lua`, passing the result straight through. Owns no tool logic. It is also the lifecycle owner (auto-started, single-instance, idle self-terminating).

- **`braille.nvim` (host, all the brains):** owns the tool registry, every handler's clever behavior, path confinement, the `:Braille` handoff + daemon auto-start, the `:BrailleTools` toggle UI, and the passive `<C-l>` highlight clear.

**Request lifecycle:** `:Braille` → plugin health-checks the daemon, spawns it detached if down, then `POST /register {servername=v:servername, cwd=getcwd()}`. The server marks this active and returns the `previous` cwd (or null) so the plugin prints "now controlled" vs "switched (revoked: …)". Thereafter Claude → MCP → server → `exec_lua dispatch` → handler → envelope back up the chain.

## Conventions

- **Thin relays, fat plugin.** Any new capability is a new entry in `tools.lua` with a Lua handler; the server and MCP require **no** change to gain it (they discover it through the manifest). *Why: keeps the catalog in one place and makes `:BrailleTools` authoritative.* Evidence: `plugin/lua/braille/tools.lua`, `plugin/lua/braille/rpc.lua`.

- **One response envelope everywhere.** Every `/call` and every `dispatch` returns `{ok, result, warnings, error}`. `warnings` is a list of non-fatal codes that ride alongside a successful result; `error` is a single fatal code or null. The MCP maps codes → human text; the server never invents codes. Evidence: `PROTOCOL.md` taxonomy, `internal/shim/translate.go`.

- **Root-relative paths only.** Tool path args are always relative to the active instance's `cwd`. `plugin/lua/braille/paths.lua` resolves them and rejects absolute paths and `..` escapes with `path_escape`. *Why: this is decision #3, and it also makes host paths and VM paths line up across the shared project mount.* Evidence: `plugin/lua/braille/paths.lua`.

- **`get_state` is always on and unlockable.** It is the orientation tool (open file, cursor, visible range, root-relative path, `modified` flag, buffer-vs-disk `unsaved_diff`, buffer list). It has `lockable=false` so `:BrailleTools` cannot disable it. Evidence: `plugin/lua/braille/tools.lua`, `plugin/lua/braille/buffers.lua`.

- **Buffer/disk reasoning is centralized.** `is_modified`, `disk_lines`, `buffer_lines`, `unsaved_diff` (via `vim.diff()`), `find_or_open`, and `current_state` live in `plugin/lua/braille/buffers.lua` and are reused by `get_state`, `open`, `goto`, and `reload`. *Why: the never-clobber rule (decision #4) must be enforced identically across all of them.*

- **Highlights use a `braille` extmark namespace, not `matchadd`.** Both `select` and `highlight` are persistent and **replace-on-call**: each call first clears the previous braille marks, then draws its own extmarks under the shared `braille` namespace with the `BrailleSelect` highlight group, so only the latest call is visible. There is no auto-clear timer — marks clear on `clear`, on the next `highlight`/`select`, or on `<C-l>`. The only difference between the two tools is cursor movement: `select` moves the cursor to the top of the top-most block (and warns `selection_exceeds_window`); `highlight` leaves the cursor untouched. Evidence: `plugin/lua/braille/highlight.lua`.

- **`<C-l>` clears persistent highlights passively.** Detected via `vim.on_key` (a non-consuming observer registered once in setup), **never** a mapping — the user's normal redraw/`:nohl` behavior is untouched. Evidence: `plugin/lua/braille/highlight.lua`, `plugin/lua/braille/init.lua`.

- **Selection ergonomics are fixed by contract.** On `select`, the cursor moves to the top of the top-most block (blocks sorted by start). If the span from the top of the first block to the bottom of the last exceeds the window height, the handler adds a `selection_exceeds_window` warning so Claude knows the human cannot see the whole intended span. The same window-fit check applies to `goto`.

- **Config & defaults.** `BRAILLE_HOST`/`BRAILLE_PORT` (default 8801) are read by both Go binaries; flags beat env on the server (`--host`, `--port`, `--idle-timeout`, `--log-level`). The plugin's `setup({host, port, server_cmd, tools={...}})` holds the command used to spawn the daemon and any initial tool-enable overrides. Evidence: `internal/config/config.go`, `internal/server/daemon.go`, `plugin/lua/braille/config.lua`.

- **Daemon is auto-managed, never hand-run.** The plugin starts it detached when `/health` fails; it is single-instance (pidfile/port check, so two `:Braille` calls never spawn two servers) and self-terminates after `--idle-timeout` (default 300s) with no registered/reachable instance. Re-registration resets the clock. Evidence: `internal/server/daemon.go`.

- **One Go module, two static binaries.** A single `go.mod` (module `braille`) builds `braille-server` (`cmd/braille-server`) and `braille-mcp` (`cmd/braille-mcp`) via `go build ./cmd/...` (or `just install`); the binary *names* match the plugin's `server_cmd` default, so nothing on the Lua side changed. Load-bearing deps: the official Go MCP SDK (`github.com/modelcontextprotocol/go-sdk`) for the shim and a msgpack codec (`github.com/vmihailenco/msgpack/v5`) for the own NeoVim connector; the host↔nvim wire format is hand-framed msgpack-RPC, not a third-party nvim client.

## Competing Patterns

- **Tool logic in Lua vs. in the Go server.** Chosen: **Lua** (decision #1). Putting it in the server would have forced a separate server-side config surface for enable/disable and split the catalog from the NeoVim UI. The cost of the Lua choice is that the server must `exec_lua` for every call; accepted.

- **HTTP/JSON vs. WebSocket for host↔VM.** Chosen: **HTTP/JSON**. Simpler to auto-start, health-check, and debug over the single open port. The tradeoff — no server→MCP push for live tool-list changes — is mitigated by the MCP re-fetching the manifest on every `list_tools`.

- **Server→nvim via our own connector vs. an outbound connection from the plugin.** Chosen: **our own msgpack-RPC connector (`internal/nvimrpc`) attaching to `v:servername`** on localhost. Both processes are on the host, so the server reaching the socket is trivial and lets the plugin stay a passive RPC target. An outbound plugin connection would only matter if the server couldn't reach the socket, which never happens host-local. (Library choice for the host↔nvim hop: a hand-framed msgpack-RPC connector over a vetted msgpack codec, rather than the passively-maintained `neovim/go-client`, since only `nvim_exec_lua` is ever called.)

- **Extmark highlights vs. real Vim visual mode for `select`.** Chosen: **extmarks for both single and multi-block.** Vim supports only one true visual selection, so multi-block requires extmarks anyway; using them uniformly keeps single- and multi-block behavior identical and clearable on `<C-l>`. The cost: there is no genuine cursor visual selection.

## Known Pitfalls

- **Relative-path alignment requires NeoVim opened at the project root.** Host paths match VM paths only because both are rooted at the same project. If the human opens NeoVim in a *subdirectory*, Claude's project-relative paths won't resolve. `get_state` returns `root`, so Claude can orient — but the runbook must tell users to open NeoVim at the project root.

- **Empty `tasks/` directory is dropped by git.** `task-manager/tasks/` is empty-tracked; a fresh checkout may lack it, making `tm create` fail with "cannot read tasks directory". Re-create the dir — this is *not* a reason to re-`tm init`.

- **NeoVim here is 0.9.5.** Use APIs available in 0.9.x (`vim.diff`, `vim.on_key`, `nvim_buf_set_extmark`, `nvim_win_get_height`, `vim.system` exists in 0.10 — on 0.9.5 prefer `vim.fn.jobstart`/`vim.fn.system` for spawning/HTTP via `curl`). `vim.v.servername` is always present, so no `--listen` flag is needed.

- **A dead active socket must read as `no_active_instance`.** If the registered NeoVim exits without deregistering, the server's connector dial/RPC fails; map that to `no_active_instance` and clear the active slot, so Claude gets a clean "no instance connected" message instead of a 500.

- **`tool_disabled` vs `tool_unknown` are different.** A tool toggled off in `:BrailleTools` still appears unknown to a stale MCP tool list; `dispatch` must return `tool_disabled` (not `tool_unknown`) when the tool exists but `enabled=false`, and the MCP must phrase it as a user choice.

- **Never let display tools clobber edits.** `open`/`goto` reload from disk only when the buffer is clean; when dirty they display without overwriting. Only `reload` reports `edit_conflict` (with `unsaved_diff`) and only `reload force=true` discards. Getting this wrong silently destroys the human's in-progress work.

- **Idle timeout can surprise an integration test.** With `--idle-timeout` short and no registered instance, the daemon exits on its own; tests that pause between register and call may see the server vanish. Keep a registration alive or set a generous timeout in tests.

- **`tm` mutations are never parallel.** Every `tm create/update` auto-commits; concurrent calls collide on git's index lock. Run them one at a time.
