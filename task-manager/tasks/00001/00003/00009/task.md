---
id: "00009"
title: 'Plugin handlers: open + goto (navigation/viewport)'
state: in-progress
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
