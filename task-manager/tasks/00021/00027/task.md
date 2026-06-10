---
id: "00027"
title: Let an instance deregister without quitting NeoVim (:BrailleStop)
state: in-progress
priority: 1
parent: "00021"
domains:
    - braille-architecture
files:
    - plugin/lua/braille/register.lua
    - plugin/plugin/braille.lua
    - plugin/test/register_spec.lua
history:
    - at: 2026-06-10T01:15:35.371367398-03:00
      commit: 2133b59
      change:
        - created
      editor: 1c87fb18-8f4f-4cc9-b226-95168bac86e5
    - at: 2026-06-10T03:03:26.78567333-03:00
      commit: b91442d
      change:
        - claimed
      editor: 6cca9c4c-fb4a-4f91-8af9-36f2ff781034
---
# Let an instance deregister without quitting NeoVim

## Problem
Today the only way to release Braille control is to quit NeoVim:
- `:Braille` (`plugin/lua/braille/register.lua`, `M.enter`) registers this instance;
  calling it again just re-registers (near no-op since it's already active).
- The only deregister path is the `VimLeavePre` autocmd armed by `arm_deregister`, which
  fires on quit.

There is no way to hand control back / disconnect while keeping NeoVim open.

## Goal
Provide an explicit deregister-without-quitting path. The server already supports it:
`POST /deregister {servername}` is idempotent (`server/braille_server/app.py`
`handle_deregister`; PROTOCOL.md §4.3).

## Approach (implement this default; no user interview needed)
Implement BOTH, since they compose cleanly:
1. **New command `:BrailleStop`** (a.k.a. deactivate/deregister) — POSTs
   `/deregister {servername}` for this instance and clears the local root
   (`require('braille').clear_root()`), then notifies the user
   ("Braille: this instance is no longer controlled."). Also clear the `BrailleRegister`
   augroup so the now-redundant `VimLeavePre` deregister doesn't linger (re-armed on next
   `:Braille`).
2. **Make `:Braille` idempotent-aware**: if this instance `is_active()` already, print a
   short notice that it's already the controlled instance (and hint `:BrailleStop` to
   release). Do NOT turn `:Braille` itself into a silent toggle — an explicit stop command
   is clearer and avoids accidental disconnects.

(If you instead think a single toggling `:Braille` is strictly better, that's a UX decision
the user marked low-stakes — go with the explicit `:BrailleStop` + notice default above
unless you find a strong reason; note any deviation in the summary.)

## Changes
- `plugin/lua/braille/register.lua`: add `M.leave()` (or `M.stop()`) that does the
  deregister POST + `clear_root()` + clears the `BrailleRegister` augroup + notifies. Reuse
  the existing `post()` helper and `config.get()` for host/port. Guard for the
  no-servername / not-active cases.
- `plugin/plugin/braille.lua`: register the `:BrailleStop` user command
  (`require('braille.register').leave()`), with a `desc`. Add the "already active" notice
  branch for `:Braille` if implemented in the command (or in `enter`).
- Expose `M.leave`/`M._leave` for headless tests (mirror how `_health_ok`/`_post` are
  exposed).

## Acceptance criteria
- Run `:Braille` (registers), then `:BrailleStop`: the server's `/health` reports
  `active:false`, `get_state`/tools report no active instance, and NeoVim stays open.
- Running `:Braille` again after `:BrailleStop` re-registers cleanly and re-arms the
  `VimLeavePre` deregister (no duplicate autocmds — `arm_deregister` already clears+recreates
  the augroup; verify `:BrailleStop` leaves it in a clean state).
- Running `:Braille` while already active prints the "already controlled" notice.
- `plugin/test/register_spec.lua` extended to cover `leave()` (deregister POST issued,
  root cleared).

## Test
`plugin/test/run.sh`.
