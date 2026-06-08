---
id: "00014"
title: 'Server core: HTTP endpoints + pynvim dispatch + active-instance tracking'
state: done
priority: 2
parent: "00004"
blocked-by:
    - "00007"
domains:
    - braille-architecture
files:
    - server/braille_server/__init__.py
    - server/braille_server/app.py
    - server/braille_server/nvim_client.py
    - server/braille_server/state.py
    - server/pyproject.toml
history:
    - at: 2026-06-07T21:39:35.834085527-03:00
      commit: d613bad
      change:
        - created
      editor: 74391f6c-6f06-47dd-a682-65c318b8aea2
    - at: 2026-06-07T21:48:23.703351367-03:00
      commit: "5243876"
      change:
        - domains
      editor: 74391f6c-6f06-47dd-a682-65c318b8aea2
    - at: 2026-06-07T22:02:31.827304509-03:00
      commit: 19bbba3
      change:
        - claimed
      editor: 5911f22b-d025-4c13-aae1-33ce29ab5fe2
    - at: 2026-06-07T22:08:17.789772106-03:00
      commit: 18d16f6
      change:
        - state:done
      editor: 5911f22b-d025-4c13-aae1-33ce29ab5fe2
completion-summary: 'Implemented the thin HTTP router per PROTOCOL.md §4. Split the work to respect sibling 00015 (lifecycle): state.py = the single active-instance slot (ActiveInstance + ServerState, thread-safe, with an injectable monotonic idle clock + touch/idle_seconds hooks for 00015''s self-kill loop); nvim_client.py = cached pynvim exec_lua keyed by servername with one reconnect-on-failure and NvimUnreachable; app.py = the five endpoints as pure handle_* fns (testable with a fake nvim, no socket) plus a ThreadingHTTPServer factory create_server() that 00015''s daemon.py will serve. Dead sockets clear the slot and surface no_active_instance; plugin envelopes pass through verbatim (non-dict guarded to internal_error); bad JSON/body -> 400 bad_request; unexpected crashes -> 500; expected conditions never 500. DIVERGENCES: (1) did NOT create daemon.py or touch the entry point logic — that''s 00015; the braille-server console script (daemon:main) was already in pyproject and left as-is. (2) Added server/.gitignore + pytest dev-dep + committed uv.lock to mirror mcp/ so ''uv run pytest'' works. (3) The live headless-nvim test is written but skipif-skipped until plugin/lua/braille/rpc.lua exists (only .gitkeep today). 22 unit/HTTP tests pass, 1 skipped.'
---
Implement the thin HTTP router daemon per PROTOCOL.md (HTTP API + error taxonomy). It owns NO tool logic — it relays to the active nvim's Lua dispatch/manifest via pynvim. Python 3.12, pynvim 0.5.0 (installed).

## Endpoints (match PROTOCOL.md exactly)
- `GET /health` -> `{ok:true, active:<bool>}`.
- `POST /register {servername, cwd}` -> set active instance = {servername, cwd, registered_at}; remember+return `previous` cwd (or null); reset idle timer. Replace any prior active (single-active).
- `POST /deregister {servername}` -> if it matches active, clear it.
- `GET /tools` -> if no active: `{connected:false, tools:[]}`. Else connect to the active socket and call Lua `require('braille.rpc').manifest()`; return `{connected:true, tools:[...]}`.
- `POST /call {tool, args}` -> if no active: `{ok:false, error:'no_active_instance'}`. Else exec_lua `return require('braille.rpc').dispatch(...)` with (tool, args); pass the Lua result straight through as `{ok, result, warnings, error}`.

## nvim_client.py
- Connect to a registered nvim via pynvim `attach('socket', path=servername)`. Cache the connection keyed by servername; reconnect on failure. If the socket is dead (instance gone) -> surface `no_active_instance` and clear active state.
- Helper `exec_lua(code, *args)` wrapping pynvim, JSON-friendly.

## Error mapping
- Active set but socket unreachable -> treat as `no_active_instance` (clear it) so the MCP/Claude get a clean 'no instance connected' message.
- Lua-returned errors (tool_unknown, tool_disabled, path_escape, edit_conflict) pass through verbatim.
- Never 500 on expected conditions; always return the JSON envelope.

## Framework
Use stdlib `http.server` (ThreadingHTTPServer) OR aiohttp — pick one and note it in pyproject. Keep deps minimal. Provide a `braille-server` console entry point in pyproject (`[project.scripts]`).

## Acceptance
- Unit: with a fake nvim_client (monkeypatched exec_lua), GET /tools and POST /call return the documented envelopes; no-active-instance paths return the right errors.
- Live: start a headless nvim with the braille plugin loaded, POST /register its servername+cwd, then GET /tools returns the real manifest and POST /call get_state returns ok=true. (This live check may be deferred to the integration task if the plugin isn't ready, but write the test so it runs once it is.)
