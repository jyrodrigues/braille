---
id: "00011"
title: 'Plugin handlers: reload with never-clobber conflict + force'
state: in-progress
priority: 1
parent: "00003"
blocked-by:
    - "00008"
domains:
    - braille-architecture
files:
    - plugin/lua/braille/tools.lua
    - plugin/lua/braille/buffers.lua
history:
    - at: 2026-06-07T21:38:51.797289923-03:00
      commit: e1df1ee
      change:
        - created
      editor: 74391f6c-6f06-47dd-a682-65c318b8aea2
    - at: 2026-06-07T21:48:23.452556141-03:00
      commit: a71d256
      change:
        - domains
      editor: 74391f6c-6f06-47dd-a682-65c318b8aea2
    - at: 2026-06-07T22:44:41.989916042-03:00
      commit: 6b5b5ac
      change:
        - claimed
      editor: 8d7a3abb-c8c9-455e-b86f-cd3187115dbd
---
Implement the `reload` tool per PROTOCOL.md. Reuse buffers.lua (unsaved_diff, is_modified).

## reload(args={path?, force=false})
- Resolve `path` (or use current buffer). path_escape on bad path.
- If the target buffer is dirty (modified) and NOT force: refuse. Return `{error='edit_conflict', result={unsaved_diff=buffers.unsaved_diff(bufnr), file=<root-relative>}}` so Claude can show the user exactly what would be lost and ask before forcing.
- If clean, or force=true: reload from disk (`:edit!` / set buffer lines from disk / `checktime`), discarding edits only when force.
- Return current_state on success.

This is the 'be clever, don't clobber' rule: ordinary display tools (open/goto) never destroy unsaved edits; only an explicit `reload force=true` (issued after the user agrees) does.

## Acceptance
Extend `plugin/test/run.sh`: open a fixture, modify the buffer in-memory (`nvim_buf_set_lines` without writing), dispatch('reload',{}) -> assert error=='edit_conflict' and result.unsaved_diff is non-empty; dispatch('reload',{force=true}) -> assert ok and buffer matches disk again; reload on a clean buffer -> ok with no error.
