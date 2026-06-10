---
id: "00026"
title: Make highlight persistent (drop auto-flash); highlight tools replace-on-call
state: done
priority: 1
parent: "00021"
domains:
    - braille-architecture
files:
    - plugin/lua/braille/highlight.lua
    - plugin/test/highlight_spec.lua
    - PROTOCOL.md
history:
    - at: 2026-06-10T01:15:04.182238688-03:00
      commit: f32b87f
      change:
        - created
      editor: 1c87fb18-8f4f-4cc9-b226-95168bac86e5
    - at: 2026-06-10T02:57:51.979334345-03:00
      commit: b992001
      change:
        - claimed
      editor: 916f64b7-607a-40bd-b3d9-ba74e3600434
    - at: 2026-06-10T03:03:06.223514313-03:00
      commit: 399c9c9
      change:
        - state:done
      editor: 916f64b7-607a-40bd-b3d9-ba74e3600434
completion-summary: 'Followed the task''s RECOMMENDATION: kept both highlight and select as two tools, made both persistent + replace-on-call, and removed the flash timer entirely. Refactored the two handlers into a single apply_persistent(args, move_cursor) helper (replace-on-call lives in one place): it calls M.clear_persistent() then sets BrailleSelect extmarks for each block; select passes move_cursor=true (cursor to top of top-most block + selection_exceeds_window warning), highlight passes false (cursor untouched, never warns). Deleted FLASH_TIMEOUT_MS, M._flash_generation, the vim.defer_fn auto-clear block, and the entire ns_flash/braille_flash namespace + BrailleFlash highlight group (ensure_highlight_groups now only links BrailleSelect->Visual). clear and the passive <C-l> observer were already namespace-correct (they clear ns_select, which both tools now use). Updated tool descriptions, PROTOCOL.md 6.4 (now ''persistent highlight (no cursor move)'') and 6.5, and the clear description (''created by highlight or select''). DIVERGENCE FROM LISTED FILES: also updated plugin/README.md (Passive <C-l> section + layout line) and the braille-architecture domain-knowledge doc''s highlights bullet, since both made now-false claims about BrailleFlash/auto-clear-timer and the domain doc is injected into every braille task via tm claim; committed them alongside the change. All 6 plugin specs pass on NeoVim 0.9.5; highlight_spec now asserts highlight creates a persistent mark without moving the cursor and that a second call replaces the previous marks (replace-on-call).'
---
# Make `highlight` persistent (drop the auto-flash); highlight tools replace-on-call

## Background / decision (already agreed with the user)
Today `highlight` (`plugin/lua/braille/highlight.lua`, `highlight_handler`) is a TEMPORARY
flash: it sets `BrailleFlash` extmarks in the `braille_flash` namespace and schedules an
auto-clear after `FLASH_TIMEOUT_MS` (1500ms) via `vim.defer_fn` (+ a `_flash_generation`
guard). `select` (`select_handler`) is the PERSISTENT one (`BrailleSelect` extmarks in the
`braille`/`ns_select` namespace), cleared by `clear`, by the next `select`, or by `<C-l>`.

The user wants highlights to STAY PUT (no timer) so they can scroll/navigate and keep the
marks visible. The removal/replacement should happen INSIDE the plugin tool itself:
every highlight-capable tool call first clears the previous braille highlights, then
applies the new ones (replace-on-call). The standalone `clear` tool stays as the explicit
fallback (e.g. at the end of a session, when no further highlight call will come to
replace the marks). Net effect: `highlight` converges onto `select`'s persistent model.

## Goal
Unify `highlight` and `select` onto persistent, replace-on-call semantics; remove the
timer-based flash entirely.

## Decide & document (small design choice)
With both tools now persistent + replace-on-call, decide whether `highlight` and `select`
should remain TWO tools or collapse to one:
- If kept as two: they can share the same persistent namespace and clear-previous logic;
  the only remaining difference (e.g. cursor movement: `select` moves cursor to the
  top-most block, `highlight` does not) becomes their distinction. Keep that distinction
  and document it.
- If collapsed to one: prefer keeping `select` (cursor-moving) and deprecating `highlight`,
  OR keep `highlight` (non-cursor-moving) — pick based on which is more useful for an LLM
  guiding a human's eye. Update the registry + PROTOCOL.md + the MCP descriptions
  accordingly.
RECOMMENDATION: keep both, make both persistent + replace-on-call, drop the flash timer;
`highlight` = persistent marks WITHOUT moving the cursor, `select` = persistent marks that
also move the cursor to the top block. This is the least surprising for callers.

## Changes (`plugin/lua/braille/highlight.lua`)
- Remove the auto-clear timer path: delete `FLASH_TIMEOUT_MS`, `_flash_generation`, and the
  `vim.defer_fn(...)` block in `highlight_handler`.
- Make `highlight_handler` clear previous persistent braille highlights first (reuse
  `M.clear_persistent()`), then set persistent extmarks (use the persistent namespace
  `ns_select`/`BrailleSelect`, or a single shared persistent namespace if collapsing).
- Consider whether the separate `ns_flash`/`BrailleFlash` namespace and group are still
  needed; remove if nothing uses them after this change (clean up `ensure_highlight_groups`
  too if `BrailleFlash` goes away).
- Keep `clear` (`clear_handler` / `M.clear_persistent`) and the passive `<C-l>` observer
  working — they already clear `ns_select`; make sure they cover whatever namespace the new
  persistent highlights live in.
- `select_handler` largely already does clear-previous-then-set; align both handlers to the
  same helper so the "replace-on-call" rule lives in one place.

## Update the contract & MCP prose
- PROTOCOL.md §6.4 (`highlight`) and §6.5 (`select`): rewrite so `highlight` is persistent
  (no auto-clear), describe replace-on-call, and clarify the cursor-movement distinction.
- `mcp/braille_mcp/server.py`: the tool descriptions come from the plugin manifest, so no
  shim code change is needed, but verify the new descriptions read well to Claude (the
  `highlight` description currently says "auto-clearing after a moment" — that text lives
  in the Lua `tools.register('highlight', {description=...})`; update it).

## Acceptance criteria
- Calling `highlight` leaves marks visible indefinitely (no disappearance after 1.5s);
  scrolling/navigating keeps them.
- A second `highlight` (or `select`) call removes the previous marks before drawing new
  ones — only the latest call's marks are visible.
- `clear` still removes all persistent braille marks; `<C-l>` still passively clears them.
- The flash timer code is gone; no `vim.defer_fn`-based auto-clear remains.
- Plugin specs updated: `plugin/test/highlight_spec.lua` (and any others touching flash)
  reflect persistence + replace-on-call; tests pass.
- PROTOCOL.md §6.4/§6.5 and the Lua tool descriptions updated.

## Test
Run the plugin tests: `plugin/test/run.sh` (see `TESTING.md` / `plugin/README.md`).
