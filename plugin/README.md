# braille.nvim

The Lua plugin and **single source of truth for the Braille tool catalog**. Runs inside
NeoVim on the host. Owns the tool registry, every handler's behavior, path confinement,
the `:Braille` handoff + daemon auto-start, the `:BrailleTools` toggle UI, and the passive
`<C-l>` highlight clear. The wire contract is [`../PROTOCOL.md`](../PROTOCOL.md); the
project overview (architecture, security model, full tool table) is
[`../README.md`](../README.md).

## Install

Point your plugin manager at this `plugin/` subdirectory (**not** the repo root) and call
`require('braille').setup{}`. The `:Braille` / `:BrailleTools` commands are defined by
`plugin/braille.lua` as soon as the dir is on the runtimepath, but `setup{}` must run to
register the tool handlers, define the highlight groups, and install the `<C-l>` observer.

**lazy.nvim** (local checkout):

```lua
{
  dir = "/path/to/braille/plugin",
  config = function()
    require("braille").setup({
      -- all options are optional; see below
    })
  end,
}
```

**packer.nvim**:

```lua
use({
  "/path/to/braille/plugin",
  config = function() require("braille").setup({}) end,
})
```

The plugin auto-starts `braille-server`, so that console script must be on the `PATH`
NeoVim sees — or point `server_cmd` at the venv binary. See
[`../TESTING.md` §2](../TESTING.md#2-host--make-braille-server-runnable) for `uv` setup.

## `setup()` options

```lua
require("braille").setup({
  host       = "127.0.0.1",       -- daemon host. Default: $BRAILLE_HOST or 127.0.0.1.
  port       = 8801,              -- daemon port. Default: $BRAILLE_PORT or 8801.
  server_cmd = "braille-server",  -- command used to spawn the daemon detached. A string
                                  --   (split on whitespace) or an argv list. `--host`/
                                  --   `--port` are appended automatically. Point this at
                                  --   the venv binary if it isn't on PATH, e.g.
                                  --   "/path/to/braille/server/.venv/bin/braille-server".
  tools = {                       -- initial per-tool enabled state, keyed by tool name.
    reload = false,               --   Disable a tool at startup with `<name> = false`.
  },                              --   Unknown names are ignored; get_state can't be disabled.
})
```

Every key is optional; defaults are shown. `host`/`port` default to `BRAILLE_HOST`/
`BRAILLE_PORT` (then `127.0.0.1:8801`); on the host the defaults are correct (only the
VM-side MCP overrides `BRAILLE_HOST`). Precedence and the full config table are in
[`../PROTOCOL.md` §3](../PROTOCOL.md#3-configuration--environment).

> The `tools` map takes **booleans** keyed by tool name (`tools = { reload = false }`), not
> nested tables. These are the *initial* states applied at startup; live toggles in
> `:BrailleTools` are in-memory and reset to these on the next NeoVim restart.

## Commands

- **`:Braille`** — make this instance the sole active one. Health-checks the daemon, spawns
  it detached if down (polling `/health` ~2s), then `POST /register {servername, cwd}`, and
  arms a best-effort `/deregister` on `VimLeavePre`. Prints one of:
  - *“This NeoVim instance can now be controlled by Claude (braille).”* — first registration.
  - *“Braille control switched to this instance (revoked: <previous cwd>).”* — control moved
    here from another instance, which was revoked.

  Open NeoVim at the **project root** before running it — tool paths are root-relative.

- **`:BrailleTools`** — a centered floating panel listing every tool with its `[x]`/`[ ]`
  enabled mark and a one-line description, plus a status banner (active? configured
  host:port). `<CR>`/`<Space>` toggles the tool under the cursor, driving the live manifest
  so the server/MCP see it on the next `list_tools` — no redeploy. `q`/`<Esc>` closes.
  `get_state` shows as `(always on)` and cannot be toggled off (`lockable=false`). Toggles
  are in-memory for the session; on restart, initial states come from `setup({ tools })`.

## Passive `<C-l>` clear

Persistent braille highlights (from both `highlight` and `select`) clear when the user
presses `<C-l>`. This is observed via `vim.on_key` (a non-consuming observer registered once
in `setup()`), **never** a mapping — so your normal `<C-l>` redraw / `:nohlsearch` behavior is
completely untouched; Braille just piggybacks on it to drop its `BrailleSelect` extmarks.
They also clear on `clear` and on the next `highlight`/`select` (replace-on-call) — there is
no auto-clear timer, so marks stay put until something replaces or clears them.

The highlight group `BrailleSelect` (links to `Visual`) is defined with `default = true`, so
your own `:highlight BrailleSelect …` wins; it's re-applied on `ColorScheme`.

## Layout

```
plugin/
├── README.md              ← this file
├── .luarc.json            ← lua-language-server config (LuaJIT, vim global, strict-ish)
├── plugin/braille.lua     ← auto-loaded entry; defines :Braille, :BrailleTools
└── lua/braille/
    ├── init.lua           ← setup({host, port, server_cmd, tools}); the active root
    ├── types.lua          ← shared LuaLS ---@class/---@alias (annotations only; `---@meta`)
    ├── config.lua         ← config + defaults (BRAILLE_HOST/PORT)
    ├── register.lua       ← :Braille: health-check, detached auto-start, register/deregister
    ├── ui.lua             ← :BrailleTools floating panel + live toggles
    ├── rpc.lua            ← manifest() + dispatch(tool, args)  [PROTOCOL §5.2]
    ├── tools.lua          ← the tool registry (source of truth) + get_state
    ├── tools_nav.lua      ← open, goto handlers
    ├── tools_reload.lua   ← reload handler (the only edit_conflict source)
    ├── paths.lua          ← root-relative path resolution + path_escape  [PROTOCOL §7]
    ├── buffers.lua        ← is_modified, disk/buffer lines, unsaved_diff, current_state
    └── highlight.lua      ← persistent extmark highlight/select + <C-l> passive clear
```

## Dispatch contract

The server attaches to this instance's socket via pynvim and calls:

```lua
require('braille.rpc').manifest()            -- → tool descriptor list
require('braille.rpc').dispatch(tool, args)  -- → {ok, result, warnings, error} envelope
```

See [`../PROTOCOL.md` §5.2](../PROTOCOL.md#52-lua-dispatch-contract-plugin-implements-server-calls)
and §6 for the tool catalog.

## Requirements

- NeoVim **0.9.5** (uses 0.9.x-available APIs only: `vim.diff`, `vim.on_key`,
  `nvim_buf_set_extmark`, `nvim_win_get_height`; spawn/HTTP via `vim.fn.jobstart` /
  `vim.fn.system` + `curl`). `vim.v.servername` is always present — no `--listen` flag
  needed.
- `curl` on `PATH` (used by `:Braille` for the health/register HTTP calls).

## Tests

Headless plugin specs live in `plugin/test/` and run via `plugin/test/run.sh` (they drive a
stub server for the register/dispatch paths). The whole system's end-to-end harness is
[`../test/e2e.sh`](../TESTING.md#automated-end-to-end-teste2esh).

## Type checking (lua-language-server)

The plugin Lua is fully annotated with [LuaLS](https://github.com/LuaLS/lua-language-server)
(EmmyLua) type comments — `---@param`/`---@return` on every function, `---@type` where
inference is weak, and the shared domain shapes as `---@class`/`---@alias` in
[`lua/braille/types.lua`](lua/braille/types.lua) (`---@meta`, annotations only — never
`require`d at runtime). The config lives in [`.luarc.json`](.luarc.json):

- `runtime.version = "LuaJIT"` (NeoVim's Lua), with `runtime.path` so cross-module
  `require('braille.*')` resolves.
- `diagnostics.globals = ["vim"]` — the editor's NeoVim runtime / a type addon
  (e.g. [`neodev.nvim`](https://github.com/folke/neodev.nvim) /
  [`lazydev.nvim`](https://github.com/folke/lazydev.nvim)) types `vim.*` in-editor; the
  CLI check treats `vim` as an external global so it focuses on the plugin's *own* types
  rather than redeclaring the NeoVim API.
- `diagnostics.unusedLocalExclude = ["_*"]` so intentionally-ignored handler params
  (`_args`) are not flagged.
- `workspace.ignoreDir = ["test"]` — the specs are excluded from the type check (one uses
  `seen.goto`, a field name LuaLS's parser rejects as a keyword though LuaJIT accepts it).

**In the editor:** open the `plugin/` directory with the lua-language-server LSP installed
(it picks up `.luarc.json` automatically) and diagnostics appear inline.

**On the CLI:**

```bash
# install once (see github.com/LuaLS/lua-language-server/releases for your platform)
lua-language-server --check plugin/ --checklevel=Hint
# → "Diagnosis completed, no problems found"
```

`--checklevel=Hint` is the strictest level (reports every severity). A clean run prints no
problems and writes an empty diagnostics file; any finding is written as JSON to a
`--check_out_path` you can pass explicitly.
