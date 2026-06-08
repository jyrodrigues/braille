# braille.nvim

The Lua plugin and **single source of truth for the Braille tool catalog**. Runs inside
NeoVim on the host. Owns the tool registry, every handler's behavior, path confinement,
the `:Braille` handoff + daemon auto-start, the `:BrailleTools` toggle UI, and the passive
`<C-l>` highlight clear.

> Implementation is a stub at this stage. This README describes the intended layout so the
> server (`server/`) and MCP (`mcp/`) have a stable target. The wire contract is
> [`../PROTOCOL.md`](../PROTOCOL.md).

## Commands (intended)

- `:Braille` — make this instance the sole active one. Health-checks the daemon, spawns it
  detached if down, then `POST /register {servername, cwd}`. Prints "now controlling" or
  "switched (revoked: …)" based on the `previous` field.
- `:BrailleTools` — floating panel listing every tool with its `[x]`/`[ ]` enabled mark
  and a one-line description. `<CR>`/`<Space>` toggles the tool under the cursor (driving
  the live manifest, so the server/MCP see it immediately); `q`/`<Esc>` closes. `get_state`
  is `lockable=false` and cannot be disabled. Toggles are in-memory for the session — they
  last until NeoVim restarts, after which initial states come from `setup({ tools = {…} })`.

## Layout

```
plugin/
├── README.md              ← this file
├── plugin/braille.lua     ← (intended) auto-loaded entry; defines :Braille, :BrailleTools
└── lua/braille/
    ├── init.lua           ← (intended) setup({host, port, server_cmd, tools={...}})
    ├── config.lua         ← (intended) config + defaults (BRAILLE_HOST/PORT)
    ├── rpc.lua            ← (intended) manifest() + dispatch(tool, args)  [PROTOCOL §5.2]
    ├── tools.lua          ← (intended) the tool catalog: name, description, schema, enabled
    ├── paths.lua          ← (intended) root-relative path resolution + path_escape [PROTOCOL §7]
    ├── buffers.lua        ← (intended) is_modified, disk/buffer lines, unsaved_diff, current_state
    └── highlight.lua      ← (intended) extmark select/flash + <C-l> passive clear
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

- NeoVim **0.9.5** (use 0.9.x-available APIs: `vim.diff`, `vim.on_key`,
  `nvim_buf_set_extmark`, `nvim_win_get_height`; spawn/HTTP via `vim.fn.jobstart` /
  `curl`). `vim.v.servername` is always present — no `--listen` flag needed.
