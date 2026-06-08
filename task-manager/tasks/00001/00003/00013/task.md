---
id: "00013"
title: :BrailleTools UI — view & toggle which tools Claude can use
state: done
priority: 1
parent: "00003"
blocked-by:
    - "00008"
domains:
    - braille-architecture
files:
    - plugin/lua/braille/ui.lua
    - plugin/plugin/braille.lua
history:
    - at: 2026-06-07T21:39:17.810406551-03:00
      commit: 6efa8ed
      change:
        - created
      editor: 74391f6c-6f06-47dd-a682-65c318b8aea2
    - at: 2026-06-07T21:48:23.615115439-03:00
      commit: 5b4766c
      change:
        - domains
      editor: 74391f6c-6f06-47dd-a682-65c318b8aea2
    - at: 2026-06-07T22:48:13.558540743-03:00
      commit: 0be0963
      change:
        - claimed
      editor: bf5f0e8c-bfe6-4e6a-9dcd-20fc8cbb8ef0
    - at: 2026-06-07T22:53:04.64938619-03:00
      commit: 97ec310
      change:
        - state:done
      editor: bf5f0e8c-bfe6-4e6a-9dcd-20fc8cbb8ef0
completion-summary: |-
    Implemented the :BrailleTools control panel in a new plugin/lua/braille/ui.lua and wired the :BrailleTools command in plugin/plugin/braille.lua. The panel is a centered, bordered floating scratch window showing a status banner ('Active instance: yes/no, server host:port'), one row per registered tool ([x]/[ ] mark + padded name + ellipsized one-line description), and a key hint. Buffer-local keymaps: <CR>/<Space> toggle the tool under the cursor via tools.set_enabled() (re-rendering in place and driving the live manifest), q/<Esc> close. get_state (lockable=false) renders as always-on and reports not_lockable on a toggle attempt (surfaced via vim.notify) rather than silently. Toggles are in-memory only; documented in the module + README that they last until restart and defaults come from setup({tools={...}}).

    Divergences/additions beyond the literal body: (1) added an is_active() accessor to init.lua so the status line can distinguish a registered instance from the cwd fallback in get_root(); (2) ui.open() calls a small ensure_tools_loaded() that pcall-requires tools_nav/tools_reload/highlight so the panel always lists the full catalog even if opened before setup() (otherwise only get_state would show); (3) also bound <Esc> alongside q to close. The optional setup({tools={reload=false}}) config already worked via apply_config from task 00008 — verified, not re-implemented. Added plugin/test/ui_spec.lua (passes, full suite green) covering: all tools listed with correct marks, toggling reload off -> manifest enabled=false + dispatch('reload') -> tool_disabled, get_state never disablable, and the setup override.
---
Implement the in-nvim control panel so the user can SEE every tool Claude could use and enable/disable each. The enabled flags drive `tools.manifest()` from B1, which the server/MCP reflect live — so toggling here instantly changes what Claude sees.

## :BrailleTools command
- Open a small scratch buffer/floating window listing every tool from the registry: name, [x]/[ ] enabled state, and one-line description. `get_state` (lockable=false) shown but not toggleable.
- Keymaps local to that buffer: `<CR>` or `<Space>` toggles the tool under cursor via `tools.set_enabled(name, not enabled)`; `q` closes. Re-render after toggle.
- Optionally a status line at top: 'Active instance: <yes/no>, server <host:port>'.
- Persistence is in-memory for the session (no file). Document that toggles last until nvim restarts; defaults come from setup().

## Optional setup config
Allow `setup({ tools = { reload = false } })` to set initial enabled states (disable specific tools by default).

## Acceptance
- `:BrailleTools` opens the panel listing all registered tools with correct enabled marks.
- Toggling `reload` off then calling `require('braille.rpc').manifest()` shows reload with enabled=false (and `dispatch('reload',...)` returns `tool_disabled`).
- `get_state` cannot be toggled off.
