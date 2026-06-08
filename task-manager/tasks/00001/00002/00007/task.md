---
id: "00007"
title: Write PROTOCOL.md + repo skeleton (the contract)
state: done
priority: 1
parent: "00002"
domains:
    - braille-architecture
files:
    - PROTOCOL.md
    - README.md
    - plugin/README.md
    - server/pyproject.toml
    - mcp/pyproject.toml
history:
    - at: 2026-06-07T21:37:45.40012384-03:00
      commit: 58ef8d8
      change:
        - created
      editor: 74391f6c-6f06-47dd-a682-65c318b8aea2
    - at: 2026-06-07T21:48:23.167719793-03:00
      commit: 1fcfeef
      change:
        - domains
      editor: 74391f6c-6f06-47dd-a682-65c318b8aea2
    - at: 2026-06-07T21:50:09.725799266-03:00
      commit: e4c6a7d
      change:
        - claimed
      editor: 45d2df22-208d-4c30-8516-a250c0af044c
    - at: 2026-06-07T21:54:47.379053938-03:00
      commit: 6f16ccb
      change:
        - state:done
      editor: 45d2df22-208d-4c30-8516-a250c0af044c
completion-summary: 'Delivered the keystone contract. PROTOCOL.md (repo root) specifies: architecture+invariants, transport/encoding (1-based lines, inclusive ranges), config/env table (BRAILLE_HOST/PORT 8801, --idle-timeout/--host/--port/--log-level with flag>env>default precedence), all 5 HTTP endpoints (/health /register /deregister /tools /call) with concrete request+response JSON, the {ok,result,warnings,error} envelope, the Lua dispatch contract (manifest()/dispatch() via exec_lua), full error taxonomy (no_active_instance, server_unreachable, tool_disabled, tool_unknown, path_escape, edit_conflict, bad_request, internal_error) + warnings (selection_exceeds_window), the 7-tool catalog (get_state[lockable=false], open, goto, highlight, select, clear, reload) each with input_schema + semantics + the shared state object result, the path-confinement resolution/rejection rule, daemon lifecycle, and an end-to-end example. Skeleton: root README.md (links to PROTOCOL.md), plugin/ (README + lua/braille/ via .gitkeep), server/ and mcp/ as uv-compatible pyprojects (braille_server/braille_mcp packages, hatchling, console entry points; server dep pynvim>=0.5.0 + stdlib http.server, mcp deps mcp+httpx) plus per-package READMEs. Both Python skeletons verified buildable with ''uv build''. Divergences from task body: (1) added bad_request/internal_error to the taxonomy as HTTP-layer codes for completeness; (2) chose stdlib http.server over aiohttp so server/ has no third-party HTTP dep (matches domain-knowledge); (3) added server/ and mcp/ READMEs because their pyproject ''readme'' field needs them to build; (4) added a buffer ''col'' (0-based) clarification and made every non-state tool return the state object as result, per domain knowledge.'
---
Keystone task. Produce the contract that the plugin (B), server (C), and MCP (D) all implement against. No runtime code beyond skeleton/pyproject. Deliver `PROTOCOL.md` at repo root, plus the directory skeleton `plugin/`, `server/`, `mcp/`.

## Architecture (document this in PROTOCOL.md)
```
[VM]  Claude --stdio--> braille-mcp --HTTP(BRAILLE_HOST:BRAILLE_PORT)--> [HOST] braille-server --msgpack-rpc(socket)--> nvim + braille.nvim
```
- ONE active nvim instance at a time. `:Braille` in any instance makes THAT instance the sole active one, revoking the previous.
- Plugin (Lua) is the single source of truth for the tool catalog + each tool's enabled flag. Server and MCP are thin relays that reflect whatever the plugin advertises.
- Claude only ever sees curated display tools; never arbitrary nvim commands, never socket/instance IDs, never tmux.
- Default config: BRAILLE_HOST default 127.0.0.1, BRAILLE_PORT default 8801. VM reaches host via a configurable gateway IP (BRAILLE_HOST in the VM points at the host). Both env-overridable.

## HTTP API (server, document exact JSON shapes)
- `GET /health` -> 200 `{\"ok\":true,\"active\":<bool>}`. Used by the plugin to decide whether to spawn the daemon.
- `POST /register` body `{\"servername\":\"<nvim socket>\",\"cwd\":\"<abs root>\"}` -> `{\"ok\":true,\"previous\":<cwd-or-null>}`. Sets this instance active, drops previous. `previous` lets the new plugin print a 'switched from X' message.
- `POST /deregister` body `{\"servername\":...}` -> `{\"ok\":true}` (on nvim exit).
- `GET /tools` -> the live manifest: `{\"connected\":<bool>,\"tools\":[{\"name\",\"description\",\"input_schema\":<JSONSchema>,\"enabled\":<bool>}]}`. Server obtains this by calling the active instance's Lua `manifest()`. If no active instance: `{\"connected\":false,\"tools\":[]}`.
- `POST /call` body `{\"tool\":\"<name>\",\"args\":{...}}` -> `{\"ok\":<bool>,\"result\":<any>,\"warnings\":[<str>],\"error\":<str-or-null>}`.

## Error/warning taxonomy (shared vocabulary — every layer maps to these)
- `no_active_instance` — nothing registered / instance gone. MCP tells Claude: 'No NeoVim instance is currently connected. Ask the user to run :Braille in the instance they want controlled.'
- `server_unreachable` — MCP cannot reach host:port. Tell Claude the braille server isn't running / port not reachable.
- `tool_disabled` — tool exists but is toggled off in nvim. Tell Claude this tool was disabled by the user.
- `tool_unknown` — no such tool.
- `path_escape` — requested path resolves outside the nvim root. Reject.
- `edit_conflict` — buffer has unsaved user edits; operation refused unless `force:true`. Result carries the unsaved diff so Claude can ask the user.
- Warnings are non-fatal and ride alongside a successful result, e.g. `selection_exceeds_window` (the requested span is taller than the current window, so the user can't see all of it).

## Lua dispatch contract (document; B implements)
- `require('braille.rpc').manifest()` -> Lua table -> JSON: list of `{name, description, input_schema, enabled}`.
- `require('braille.rpc').dispatch(tool, args)` -> `{ok, result, warnings, error}`. The server calls these via pynvim `exec_lua`.

## Tool catalog (define name + schema + exact semantics for each; B implements, D surfaces)
1. `get_state` (always enabled, cannot be disabled) — returns what the USER currently sees: `{root, file (root-relative), absolute_file, cursor:{line,col}, visible_range:[top,bottom], line_count, modified:<bool>, unsaved_diff:<unified diff buffer-vs-disk or null>, buffers:[{file(root-relative),modified}]}`.
2. `open` — args `{path (root-relative), reload?:bool=true}`. Open file in the CURRENT window (reuse existing buffer if loaded, else :edit), bring to front. If `reload` and buffer clean, re-read disk; if dirty, do NOT clobber -> warnings include nothing but result notes modified (no edit_conflict here since we're only displaying). Returns new state.
3. `goto` — args `{path?:root-relative, line_start:int, line_end?:int, reload?:bool=true}`. Open file if path given, reload-if-clean, position viewport so line_start sits ~10 lines from top, move cursor to line_start. If span (line_start..line_end) taller than window -> warning `selection_exceeds_window`. Returns state.
4. `highlight` — args `{blocks:[{start:int,end:int}], path?}`. TEMPORARY flash of one or more ranges (auto-clears after a timeout). Returns state.
5. `select` — args `{blocks:[{start:int,end:int}], path?}`. PERSISTENT highlight of one or more blocks via extmarks (a dedicated highlight group); single OR multi block both use extmarks (NOT real visual mode). Cursor moves to the TOP of the first (top-most) block. If the full span top-of-first..bottom-of-last is taller than the window -> warning `selection_exceeds_window`. Persistent highlights clear when the user presses <C-l> (observed passively via vim.on_key, NOT a mapping) or via `clear`.
6. `clear` — args `{}`. Clear all persistent braille highlights.
7. `reload` — args `{path?:root-relative, force?:bool=false}`. Re-read buffer from disk. If buffer dirty and not force -> `edit_conflict` error with `unsaved_diff` in result; if force, discard edits and reload. Returns state.

## Path confinement
Every path arg is root-relative and resolved against the active instance's nvim cwd (the root). Reject absolute paths and any `..` escape with `path_escape`. Document the exact resolution + rejection rule so B and reviewers agree.

## Daemon lifecycle (document; C implements)
- Auto-started by the plugin (detached) if `/health` fails. Single instance via pidfile/lockfile.
- Self-terminates after a configurable idle timeout (default 5 min, flag `--idle-timeout`) during which no instance is registered/reachable.

## Config / env (document)
`BRAILLE_HOST`, `BRAILLE_PORT` (default 8801), `--idle-timeout`. Plugin holds the command used to spawn the daemon.

## Deliverables / acceptance
- `PROTOCOL.md` covering everything above with concrete JSON examples for each endpoint and each tool's args+result.
- Repo skeleton: `plugin/` (with `lua/braille/` dirs and a stub `plugin/README.md`), `server/pyproject.toml` (deps: pynvim, an HTTP framework — stdlib http.server or aiohttp), `mcp/pyproject.toml` (deps: mcp, httpx). Use `uv`-compatible pyproject. No implementation logic required, just buildable skeletons.
- Root `README.md` stub linking to PROTOCOL.md.
