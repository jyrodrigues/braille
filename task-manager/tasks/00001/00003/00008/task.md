---
id: "00008"
title: 'Plugin core: setup, registry, rpc dispatch, paths, buffer/disk diff'
state: done
priority: 2
parent: "00003"
blocked-by:
    - "00007"
domains:
    - braille-architecture
files:
    - plugin/lua/braille/init.lua
    - plugin/lua/braille/config.lua
    - plugin/lua/braille/rpc.lua
    - plugin/lua/braille/tools.lua
    - plugin/lua/braille/paths.lua
    - plugin/lua/braille/buffers.lua
history:
    - at: 2026-06-07T21:38:08.110246522-03:00
      commit: 30bff4f
      change:
        - created
      editor: 74391f6c-6f06-47dd-a682-65c318b8aea2
    - at: 2026-06-07T21:48:23.246767197-03:00
      commit: a31a858
      change:
        - domains
      editor: 74391f6c-6f06-47dd-a682-65c318b8aea2
    - at: 2026-06-07T22:08:46.783233019-03:00
      commit: 9916a38
      change:
        - claimed
      editor: c7c2adaa-0f61-4e8b-9f18-b51cfcb0a97f
    - at: 2026-06-07T22:18:39.018107172-03:00
      commit: 084335e
      change:
        - state:done
      editor: c7c2adaa-0f61-4e8b-9f18-b51cfcb0a97f
completion-summary: |-
    Implemented braille.nvim plugin core across 6 modules + a headless test harness, all per PROTOCOL.md. config.lua merges defaults (host/port/server_cmd/tools) from env+setup. paths.lua enforces §7 root confinement: rejects absolute/.. /symlink escapes (path_escape), with lexical normalization plus a deepest-existing-ancestor realpath check; self-tests guarded by BRAILLE_TEST. buffers.lua centralizes is_modified/buffer_lines/disk_lines/disk_text/buffer_text/unsaved_diff (via vim.diff)/find_or_open (never-clobber) and current_state() building the §6.0 state object. tools.lua is the registry (register/get/manifest/set_enabled/apply_config) with get_state fully implemented and lockable=false. rpc.lua provides manifest()/dispatch() returning the §5.1 envelope (tool_unknown/tool_disabled/internal_error, pcall-wrapped). init.lua wires modules and owns the active root (set_root/get_root, falls back to cwd before :Braille).

    Key decisions: used vim.empty_dict() for input_schema.properties (forces JSON {} not []) and vim.NIL for null fields (file/absolute_file/unsaved_diff/error) so they serialize as null over both vim.json and the msgpack/pynvim server path. Verified the real wire path end-to-end by attaching pynvim to a live headless nvim and calling manifest()/dispatch().

    Divergences from task body: (1) added plugin/test/min_init.lua + core_spec.lua alongside run.sh (run.sh runs all *_spec.lua so later tasks drop in their own specs); (2) cursor reporting reads {0,0} during headless startup -c (cursor unsettled until the main loop runs) — harmless since the server always calls a live instance (pynvim test showed line=1); core_spec sets the cursor explicitly to keep the assertion deterministic; (3) removed the obsolete plugin/lua/braille/.gitkeep. All acceptance criteria pass.
---
Foundation of the Lua plugin. Read PROTOCOL.md first (Lua dispatch contract, tool catalog, path confinement, error/warning taxonomy). Subsequent plugin tasks (handlers, highlight/select, reload, register, toggle UI) build on this.

## Modules
- `config.lua` — `require('braille').setup(opts)` merges defaults: `{host='127.0.0.1', port=8801, server_cmd=<how to spawn braille-server>}`. Exposes resolved config.
- `tools.lua` — the tool REGISTRY: a table keyed by tool name, each entry `{description, input_schema, handler=function(args)->{result,warnings,error}, enabled=true, lockable=true}`. `get_state` has `lockable=false` (can never be disabled). Provide `tools.manifest()` (list of `{name,description,input_schema,enabled}` honoring enabled flags) and `tools.set_enabled(name, bool)`. Register concrete handlers in later tasks; here, register the table shape + `get_state` stub wiring.
- `rpc.lua` — `manifest()` returns `tools.manifest()`. `dispatch(tool, args)`: look up tool; if unknown -> `{error='tool_unknown'}`; if not enabled -> `{error='tool_disabled'}`; else call handler in pcall, normalize to `{ok,result,warnings,error}`. This is exactly what the server calls via pynvim exec_lua. Return plain Lua tables (JSON-encodable; the server json-encodes).
- `paths.lua` — `resolve(rel)`: resolve a root-relative path against the active root (nvim cwd at register time; store it). Reject absolute paths and any `..` escape -> return nil + 'path_escape'. `to_relative(abs)`: inverse, for state reporting. Include unit-style asserts at bottom guarded by an env/test flag.
- `buffers.lua` — shared helpers reused by get_state/open/goto/reload: `is_modified(bufnr)`, `disk_lines(path)`, `buffer_lines(bufnr)`, `unsaved_diff(bufnr)` using `vim.diff()` of disk vs buffer (returns unified diff string or nil if clean/no-file), `find_or_open(path, {reload})` honoring the never-clobber-if-dirty rule, `current_state()` building the `get_state` payload (root, root-relative file, cursor, visible_range via line('w0')/line('w$'), line_count, modified, unsaved_diff, buffers list).
- `init.lua` — wires modules, exposes `setup`, and stores the active root once registered (set by the register task).

## get_state handler
Implement fully here (it's the always-on orientation tool from PROTOCOL.md): return `buffers.current_state()`.

## Acceptance / test
- Headless test: `nvim --headless -u <minimal init that calls require('braille').setup{}> -c "lua print(vim.json.encode(require('braille.rpc').manifest()))" -c qa` prints a manifest containing `get_state`.
- `nvim --headless ... -c "lua print(vim.json.encode(require('braille.rpc').dispatch('get_state', {})))"` returns ok=true with a populated state for an opened file.
- Path tests: `paths.resolve('../etc/passwd')` and `paths.resolve('/etc/passwd')` both yield path_escape; `paths.resolve('src/a.lua')` resolves under root.
- Provide a `plugin/test/run.sh` that boots headless nvim against a fixture dir and asserts the above (used again by later tasks).
