---
id: "00031"
title: 'INTERVIEW: design configurable path access (allow/block lists) + force policy'
state: backlog
priority: 0
parent: "00021"
domains:
    - braille-architecture
    - task-creation
files:
    - plugin/lua/braille/paths.lua
    - plugin/lua/braille/config.lua
    - plugin/lua/braille/ui.lua
    - plugin/lua/braille/buffers.lua
    - plugin/lua/braille/tools_reload.lua
    - PROTOCOL.md
history:
    - at: 2026-06-10T01:17:59.392333746-03:00
      commit: a112c78
      change:
        - created
      editor: 1c87fb18-8f4f-4cc9-b226-95168bac86e5
---
# INTERVIEW + DESIGN: configurable path access (allow/block lists) + force policy

## Type of task
This is an **interview-driven design task**, not a code task. It requires live input from
the project owner. Do NOT implement anything autonomously. When this task is claimed
(expected: the owner runs it interactively via tm-do), conduct an interview to pin the
design, then produce a detailed implementation task DAG via the `/tm-plan` workflow.
Priority is intentionally LOW.

## Background
Today path access is hard-coded to root-only confinement: `paths.resolve`
(`plugin/lua/braille/paths.lua`) rejects absolute paths and any `..`/symlink escape, so
Claude can only see files under the active instance's NeoVim cwd (PROTOCOL.md §7,
invariant #3). The never-clobber rule (`plugin/lua/braille/tools_reload.lua`) lets
`reload force=true` discard unsaved edits once the user agrees.

The owner wants BOTH of these to become user-configurable. Several possible shapes were
captured (in `to-do-enhancements.md`); the right one depends on owner preference.

## Interview — decisions to resolve with the owner (use AskUserQuestion)
1. **Access model.** Which shape (or combination):
   - *Three-tier:* (1) default restriction list explicit in config; (2) an allow-list the
     owner layers on top (e.g. grant a specific folder under $HOME); (3) a block-list to
     exclude specific files/dirs within allowed areas. (Owner flagged per-file block-lists
     as possibly too granular.)
   - *Simpler:* allow all currently-open buffers + everything under NeoVim's cwd; to hide
     something, close/wipe the buffer.
   - *Interactive panel:* a `:BrailleTools`-style view but for files — toggle file/dir
     visibility (dynamic allow/block list).
   - *Buffer-as-config:* an editable scratch buffer, one path per line; a leading `!` means
     exclude, otherwise include; default seeds the cwd.
2. **Default posture.** Confirm root-only stays the SAFE DEFAULT and any loosening is
   explicit/opt-in.
3. **Persistence.** Session-only (like `:BrailleTools` toggles) vs. persisted in
   `setup({...})` / a config file. Where does it live?
4. **Force policy.** Should `reload force=true` discarding unsaved edits be allowed at all
   by default? Make it a toggle? Default to refuse / require explicit opt-in?
5. **Surfacing to Claude.** How does the active policy show up (if at all) in `get_state` /
   tool descriptions, WITHOUT leaking paths the model shouldn't know exist?
6. **Enforcement point.** Confirm enforcement stays in the plugin (`paths.lua`) — the
   security boundary — not in the server/shim.

## After the interview
Use `/tm-plan` (the task-manager plan skill) to create a detailed implementation task DAG
for the chosen design. Likely touch points to scope into sub-tasks:
- `plugin/lua/braille/paths.lua` — extend `resolve` to consult the configured allow/block
  policy (keeping the absolute/`..`/symlink rejections as the floor).
- `plugin/lua/braille/config.lua` — config schema + defaults for the policy.
- `plugin/lua/braille/ui.lua` — the interactive file/policy panel (if chosen).
- `plugin/lua/braille/buffers.lua` — buffer/visibility interplay (if the open-buffers model
  is chosen).
- `plugin/lua/braille/tools_reload.lua` — gate `force` per the policy.
- `PROTOCOL.md` §7 (and §6.7) — update the contract to describe configurable access + force.
Decide ready vs backlog for those sub-tasks WITH the owner at planning time.

## Acceptance criteria
- The access-model, default-posture, persistence, force-policy, surfacing, and
  enforcement-point decisions are recorded (artifact in this task's folder).
- A concrete implementation task DAG exists (via `/tm-plan`) reflecting the agreed design.
- No production code changed by THIS task — it only decides and plans.
