---
id: "00028"
title: Fully type the Lua plugin with LuaLS annotations (no any)
state: done
priority: 1
parent: "00021"
domains:
    - braille-architecture
files:
    - plugin/lua/braille/init.lua
    - plugin/lua/braille/config.lua
    - plugin/lua/braille/tools.lua
    - plugin/lua/braille/tools_nav.lua
    - plugin/lua/braille/tools_reload.lua
    - plugin/lua/braille/highlight.lua
    - plugin/lua/braille/buffers.lua
    - plugin/lua/braille/paths.lua
    - plugin/lua/braille/register.lua
    - plugin/lua/braille/ui.lua
    - plugin/lua/braille/rpc.lua
    - plugin/plugin/braille.lua
history:
    - at: 2026-06-10T01:16:09.264965105-03:00
      commit: "4209091"
      change:
        - created
      editor: 1c87fb18-8f4f-4cc9-b226-95168bac86e5
    - at: 2026-06-10T03:09:05.226201212-03:00
      commit: "0300391"
      change:
        - claimed
      editor: f344ab94-2ac5-41a3-a7e8-e5c3c83bd422
    - at: 2026-06-10T03:29:26.69795732-03:00
      commit: 66f1ed2
      change:
        - state:done
      editor: f344ab94-2ac5-41a3-a7e8-e5c3c83bd422
completion-summary: |-
    Annotated all plugin Lua with LuaLS/EmmyLua types: ---@param/---@return on every
    function in plugin/lua/braille/{init,config,tools,tools_nav,tools_reload,highlight,
    buffers,paths,register,rpc,ui}.lua, ---@type on weak-inference module state
    (active_root, registry, options, namespaces, _line_tool), and the shared domain
    shapes as ---@class/---@alias in a new annotations-only lua/braille/types.lua (---@meta):
    BrailleHandlerResult, BrailleHandler, BrailleToolDef/BrailleToolSpec, BrailleToolManifestEntry,
    BrailleEnvelope, BrailleCursor/BrailleBufferInfo/BrailleState, BrailleConfig, BrailleBlock
    (plus BrailleToolRow owned by ui.lua). Added plugin/.luarc.json and documented the
    `lua-language-server --check` workflow in plugin/README.md.

    Verified: `lua-language-server 3.18.2 --check plugin/ --checklevel=Hint` (strictest level)
    reports "no problems found" (empty diagnostics); the earlier return-type-mismatch it caught
    confirms the annotations are validated, not ignored. plugin/test/run.sh: all 7 specs PASS,
    so no behavior change.

    Divergences from the task body:
    - LuaLS ships NO bundled NeoVim `vim` addon, so rather than the task's "configure the addon",
      I set diagnostics.globals=["vim"] (vim.* treated as an external global -> clean check, no
      API redeclaration) and documented that an editor addon (neodev/lazydev) provides full
      in-editor vim typing. Matches the task's "configure it rather than redeclaring the API".
    - Split the task's single "Tool descriptor" shape into BrailleToolDef (register input,
      enabled/lockable optional) + BrailleToolSpec (stored, defaults resolved) so manifest/dispatch
      read concrete booleans without missing-field noise.
    - Added workspace.ignoreDir=["test"]: a spec uses `seen.goto` (valid LuaJIT contextual keyword
      but rejected by LuaLS's parser); test specs are out of the typing scope.
    - One inline `--[[@as string]]` cast in init.get_root (pure annotation, the only code touch):
      canonical()'s nil/empty passthrough makes its return string?, but getcwd() is never empty.
    - Handler args typed `table` (matching the BrailleHandler `fun(args: table)` alias) rather than
      per-tool arg classes, per the task's stated handler signature.
    - diagnostics.unusedLocalExclude=["_*"] so intentionally-ignored handler params (_args) pass.
---
# Fully type the Lua plugin with LuaLS annotations (no `any`)

## Goal
Adopt lua-language-server (LuaLS, https://github.com/LuaLS/lua-language-server) as the
reference type checker and annotate ALL plugin Lua code with proper LuaLS/EmmyLua type
annotations. Nothing should be left as `any` — if a type is unclear, work it out rather
than defaulting to `any`.

Lua has no inline type syntax, so types live in annotation COMMENTS placed just above each
declaration. Use:
- `---@param name type` and `---@return type` on every function.
- `---@type type` on module-level variables/locals where inference is weak.
- `---@class Name` + `---@field name type` for table/struct shapes.
- `---@alias Name ...` for shared/union shapes.
- `---@meta` / library defs only if needed for `vim.*` (LuaLS ships a NeoVim/`vim` addon;
  configure it rather than redeclaring the API — see `.luarc.json` below).

## Scope (all files under `plugin/lua/braille/`)
`init.lua`, `config.lua`, `tools.lua`, `tools_nav.lua`, `tools_reload.lua`, `highlight.lua`,
`buffers.lua`, `paths.lua`, `register.lua`, `ui.lua`, `rpc.lua`, and `plugin/plugin/braille.lua`.

## Define the core shared shapes as `---@class`/`---@alias`
Capture the recurring domain types once and reuse them (these come straight from PROTOCOL.md
and the code):
- **Tool descriptor** (`tools.lua` registry entries):
  `{ description: string, input_schema: table, handler: fun(args: table): BrailleHandlerResult, enabled: boolean, lockable: boolean }`.
- **Handler result** (`BrailleHandlerResult`): `{ result?: table, warnings?: string[], error?: string }`
  (what handlers return before `rpc.dispatch` wraps it).
- **Envelope** (`rpc.lua`): `{ ok: boolean, result: table|nil, warnings: string[], error: string|nil }`.
- **State object** (`buffers.current_state`, PROTOCOL.md §6.0): `root`, `file`,
  `absolute_file`, `cursor {line,col}`, `visible_range [integer,integer]`, `line_count`,
  `modified`, `unsaved_diff`, `buffers: {file, modified}[]`.
- **Manifest descriptor** (`tools.manifest` items): `{ name, description, input_schema, enabled }`.
- **Resolved config** (`config.lua`): `{ host: string, port: integer, server_cmd: string|string[], tools: table<string, boolean> }`.

Put shared classes/aliases somewhere sensible (e.g. a `types.lua` with only `---@meta`-style
annotations, or at the top of the module that owns each shape) and reference them across
modules.

## Tooling
- Add a `.luarc.json` at the plugin root (or repo root scoped to `plugin/`) configuring:
  LuaLS runtime = LuaJIT (NeoVim), the NeoVim `vim` library/addon so `vim.*` is typed,
  diagnostics for undefined/`any`-ish constructs, and workspace library paths. Aim for a
  strict-but-practical setting where missing/`any` types are flagged.
- Document how to run the check (CLI `lua-language-server --check`, or via the editor) in
  `plugin/README.md` or `TESTING.md`.

## Acceptance criteria
- Every function in the listed files has `---@param`/`---@return` (where it takes args /
  returns). Module-level state has `---@type` where inference is weak.
- The shared shapes above exist as `---@class`/`---@alias` and are referenced (not
  re-described ad hoc).
- Running LuaLS `--check` over `plugin/` reports no `any`-typed public signatures and no new
  diagnostics introduced by under-typing (some `vim.*` edge cases may remain — document any
  that are unavoidable).
- `.luarc.json` committed; the run instructions documented.
- No behavior change — this is annotations + config only. Plugin tests still pass
  (`plugin/test/run.sh`).

## Notes
- This is large but mechanical; consider doing it module-by-module. It does not block other
  tasks, but coordinate if another in-flight task is rewriting a module (e.g. the highlight
  or register tasks) to avoid churn — annotate after, or re-apply annotations to the new
  code.
