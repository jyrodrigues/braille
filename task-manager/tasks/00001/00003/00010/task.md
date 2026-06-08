---
id: "00010"
title: 'Plugin handlers: highlight (flash), select (extmark), clear, passive C-l clear'
state: done
priority: 1
parent: "00003"
blocked-by:
    - "00008"
domains:
    - braille-architecture
files:
    - plugin/lua/braille/highlight.lua
    - plugin/lua/braille/tools.lua
    - plugin/lua/braille/init.lua
history:
    - at: 2026-06-07T21:38:40.73625934-03:00
      commit: a5ce68e
      change:
        - created
      editor: 74391f6c-6f06-47dd-a682-65c318b8aea2
    - at: 2026-06-07T21:48:23.380385912-03:00
      commit: 0bdba40
      change:
        - domains
      editor: 74391f6c-6f06-47dd-a682-65c318b8aea2
    - at: 2026-06-07T22:37:37.002195053-03:00
      commit: 3b53b59
      change:
        - claimed
      editor: b60c3510-339e-49b2-8208-567fa1916a67
    - at: 2026-06-07T22:44:12.186795671-03:00
      commit: a99d264
      change:
        - state:done
      editor: b60c3510-339e-49b2-8208-567fa1916a67
completion-summary: 'Implemented highlight/select/clear handlers in new plugin/lua/braille/highlight.lua (registered into tools.lua''s registry) and wired highlight.setup() into braille.setup() in init.lua. All highlighting uses extmarks (never real visual mode). Two namespaces: ''braille'' for persistent select (BrailleSelect) and ''braille_flash'' for temporary flash (BrailleFlash) — this separation (per the task body''s ''SEPARATE flash namespace'', a refinement over PROTOCOL §6.4''s loose wording) is what lets clear/<C-l> remove only persistent highlights while leaving an in-flight flash alone. highlight auto-clears after 1500ms via a generation-guarded vim.defer_fn timer so a stale timer never wipes a newer flash. select sorts blocks by start (min start = top-most), moves the cursor there, and warns selection_exceeds_window when (max end - min start + 1) > nvim_win_get_height(0); span uses min-start/max-end to generalize the formula to overlapping blocks. clear sweeps the select namespace across all loaded buffers (a prior select may live in another file). Passive <C-l> via vim.on_key (non-consuming observer registered once, never a mapping) schedules clear_persistent via vim.schedule+pcall so buffer mutation is always allowed; confirmed it does NOT interfere with normal handling (verified in the spec: a user matchadd search highlight survives <C-l> while braille highlights vanish). Highlight groups link to Search/Visual with default=true (user-overridable) and re-link on ColorScheme so they survive :colorscheme clears. Added plugin/test/highlight_spec.lua (auto-discovered by run.sh''s *_spec.lua glob, so run.sh needed no edit) covering: select cursor+extmarks at both ranges, clear removal, passive <C-l> clear with surviving user highlight, selection_exceeds_window, and flash-namespace isolation. Full suite (4 specs) green on NeoVim 0.9.5.'
---
Implement the highlighting/selection handlers per PROTOCOL.md. All multi-range; both single and multi block use EXTMARKS (never real visual mode). Register into the tools registry.

## Highlight groups & namespace
- Create a dedicated extmark namespace `vim.api.nvim_create_namespace('braille')`.
- Define two highlight groups linked to sensible defaults (overridable by user): `BrailleFlash` (temporary) and `BrailleSelect` (persistent). Link e.g. to `Search`/`Visual` if not user-defined.

## highlight(args={blocks:[{start,end}], path?})  -- TEMPORARY flash
- Optional `path` -> open first (reuse buffers.find_or_open). Resolve via paths; path_escape on failure.
- Add line-range extmarks with `BrailleFlash` for each block, on a SEPARATE flash namespace.
- Auto-clear after a timeout (e.g. 1500ms) via `vim.defer_fn`/timer that deletes the flash extmarks.
- Return current_state.

## select(args={blocks:[{start,end}], path?})  -- PERSISTENT
- Optional path -> open first.
- Clear any previous persistent braille highlights, then add `BrailleSelect` extmarks for every block.
- Cursor moves to the TOP (start) of the FIRST (top-most) block. Sort blocks by start to determine top-most.
- Window-fit warning: span = bottom-of-last-block - top-of-first-block + 1; if > `nvim_win_get_height(0)` add warning `selection_exceeds_window` (LLM must know the user can't see the whole intended selection).
- Return current_state (+ warnings).

## clear(args={})
- Delete all persistent braille extmarks. Return current_state.

## Passive <C-l> clear (NO mapping)
- Use `vim.on_key(cb, ns)` to OBSERVE keystrokes without remapping. When the observed key equals `<C-l>` (byte 0x0c / term code), clear persistent braille highlights. This is passive: it does not consume the key, so the user's normal `<C-l>` (redraw/:nohl) still works. Register this in init/setup once. Confirm in the task that vim.on_key does not interfere with normal handling.

## Acceptance
Extend `plugin/test/run.sh`: dispatch('select',{blocks={{start=10,end=12},{start=40,end=42}}}) -> assert cursor line == 10 and extmarks exist at both ranges; dispatch('clear') removes them; feed a `<C-l>` via `nvim_feedkeys` and assert persistent highlights cleared while a search highlight / redraw still functions; a select spanning more than the window height yields `selection_exceeds_window`.
