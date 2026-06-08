---
id: "00009"
title: 'Plugin handlers: open + goto (navigation/viewport)'
state: done
priority: 1
parent: "00003"
blocked-by:
    - "00008"
domains:
    - braille-architecture
files:
    - plugin/lua/braille/tools_nav.lua
    - plugin/lua/braille/tools.lua
    - plugin/lua/braille/buffers.lua
history:
    - at: 2026-06-07T21:38:23.205409818-03:00
      commit: 4bf308c
      change:
        - created
      editor: 74391f6c-6f06-47dd-a682-65c318b8aea2
    - at: 2026-06-07T21:48:23.307128674-03:00
      commit: f16f260
      change:
        - domains
      editor: 74391f6c-6f06-47dd-a682-65c318b8aea2
    - at: 2026-06-07T22:33:04.125906536-03:00
      commit: 2119ed3
      change:
        - claimed
      editor: f20a5277-ed6d-471d-99bc-07d4a108ce7f
    - at: 2026-06-07T22:37:14.006857726-03:00
      commit: f5aba89
      change:
        - state:done
      editor: f20a5277-ed6d-471d-99bc-07d4a108ce7f
completion-summary: 'Implemented open + goto handlers in a new plugin/lua/braille/tools_nav.lua, registered into the tools.lua registry from init.setup() (before apply_config so setup({tools=...}) can toggle them). open: paths.resolve(path) -> {error=''path_escape''} on escape; else buffers.find_or_open(reload-if-clean, never-clobber) and return {result=current_state(), warnings={}}. goto: opens path first when given (else reload-if-clean the current buffer in place), then positions via a winrestview helper that sets topline=max(line_start-10,1) with lnum=line_start (the deterministic equivalent of prior art''s zt+scroll, independent of scrolloff); window-fit check adds selection_exceeds_window when (line_end or line_start)-line_start+1 > nvim_win_get_height(0). Reused buffers.lua/paths.lua unchanged. Extended run.sh with a 100-line src/big.lua fixture and added tools_nav_spec.lua: asserts open focuses big.lua (file+line_count), open of ../etc/passwd -> path_escape, goto{line_start=40} yields visible_range top<=40<=bottom with line 40 exactly 10 below top and cursor on 40 and no warnings, and goto{line_start=1,line_end=win_h+5} warns selection_exceeds_window. All three specs (core/register/tools_nav) pass on nvim 0.9.5. Divergences: (1) goto_handler named to avoid the ''goto'' identifier (registry key is the string ''goto''); (2) light defensive guard line_start=max(1, args.line_start or 1) since the schema requires it; (3) used winrestview topline rather than literal zt+Ctrl-Y keystrokes for determinism.'
---
Implement the `open` and `goto` tool handlers per PROTOCOL.md, registered into the `tools.lua` registry from B1. Reuse `buffers.lua` and `paths.lua`.

## open(args={path, reload=true})
- `paths.resolve(path)`; on escape return `{error='path_escape'}`.
- `buffers.find_or_open(path, {reload=reload})`: if a buffer for that file is loaded, switch the current window to it; else `:edit` it in the current window. Bring to front (make it the current window's buffer).
- reload semantics: if `reload` and buffer clean, re-read disk (`:edit`/`checktime`); if dirty, do NOT clobber (leave edits), just display.
- Return `{result=buffers.current_state(), warnings={}}`.

## goto(args={path?, line_start, line_end?, reload=true})
- If `path` given, do the `open` step first.
- Reload-if-clean as above.
- Position: move cursor to `line_start`, then place that line ~10 from the top of the window. Mirror prior art's effect (`zt` then scroll down 10) but implement with nvim API: set cursor, `vim.fn.winrestview`/`normal! zt` then adjust topline so line_start is ~10 below top (clamp at file start).
- Window-fit check: span = (line_end or line_start) - line_start + 1; if span > window height (`vim.api.nvim_win_get_height(0)`), add warning `selection_exceeds_window`.
- Return `{result=buffers.current_state(), warnings=...}`.

## Acceptance
Extend `plugin/test/run.sh`: open a fixture file via dispatch('open',...), assert current_state().file matches; dispatch('goto',{line_start=40}) on a 100-line fixture and assert visible_range top <= 40 <= bottom and that line_start sits roughly 10 from top; goto with a span taller than the headless window returns the `selection_exceeds_window` warning.
