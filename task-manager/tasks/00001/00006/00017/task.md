---
id: "00017"
title: End-to-end integration harness + manual test guide (TESTING.md)
state: in-progress
priority: 2
parent: "00006"
blocked-by:
    - "00009"
    - "00010"
    - "00011"
    - "00012"
    - "00013"
    - "00015"
    - "00016"
    - "00019"
domains:
    - braille-architecture
files:
    - TESTING.md
    - test/e2e.sh
    - test/fake_mcp_client.py
history:
    - at: 2026-06-07T21:40:33.684831103-03:00
      commit: ba534eb
      change:
        - created
      editor: 74391f6c-6f06-47dd-a682-65c318b8aea2
    - at: 2026-06-07T21:48:23.99446726-03:00
      commit: 5e4c599
      change:
        - domains
      editor: 74391f6c-6f06-47dd-a682-65c318b8aea2
    - at: 2026-06-07T22:53:31.767612298-03:00
      commit: 728b940
      change:
        - claimed
      editor: 64b5d12d-9514-4934-be1b-873d49cb54ad
    - at: 2026-06-07T23:11:13.843855379-03:00
      commit: 787d904
      change:
        - blockers
      editor: 64b5d12d-9514-4934-be1b-873d49cb54ad
    - at: 2026-06-07T23:40:15.98329869-03:00
      commit: c3c1137
      change:
        - claimed
      editor: 19e31129-49cd-47c0-a6c4-1ae63c40ee02
---
Wire all three components together and prove the whole flow on this single host (the VM boundary is stood in with localhost; document how it maps to the real VM). Read PROTOCOL.md and all component tasks.

## Automated e2e (test/e2e.sh)
Drive everything headless on localhost:
1. Launch a headless nvim in a fixture project dir with the braille plugin on the runtimepath; call `require('braille.register').enter()` (or `:Braille`).
2. Assert the daemon auto-started (GET /health ok, active:true) and the instance registered.
3. Exercise the full tool path THROUGH the MCP layer (use a small `fake_mcp_client.py` that speaks MCP stdio to `braille-mcp`, or call braille-mcp's call_tool directly):
   - list_tools reflects the plugin manifest (toggle one tool off via the running nvim's exec_lua, re-list, confirm it disappears, toggle back).
   - get_state returns the fixture's open file/cursor/visible range/root-relative path.
   - open + goto move the viewport (verify via a follow-up get_state).
   - select multiple blocks -> cursor at top of first block; a too-tall select returns `selection_exceeds_window`.
   - feed <C-l> to nvim, confirm persistent highlights clear.
   - modify the buffer in memory, reload -> `edit_conflict` with unsaved_diff; reload force=true -> ok.
4. Error paths: stop the daemon -> a tool call yields `server_unreachable`; with daemon up but no registered instance -> `no_active_instance`.
5. Idle-timeout: with `--idle-timeout 2` and no instance, confirm the daemon exits.
6. Single-active: register a SECOND headless nvim via :Braille; confirm /tools now targets the second and the first is revoked (register returned previous=<first cwd>).

## TESTING.md (manual, step-by-step)
A concise but thorough runbook for the REAL setup:
- Install the plugin (lazy.nvim/packer snippet pointing at plugin/).
- Open nvim in the host copy of the project; run `:Braille`; read the confirmation message.
- On the VM: register the MCP with Claude Code (command `braille-mcp`, env BRAILLE_HOST=<host gateway IP>, BRAILLE_PORT=8801); confirm the port is reachable from the VM.
- A scripted walkthrough: ask Claude to open a file, jump to a function, select two blocks, then create a new file in the VM mount and have Claude focus+reload it on the host nvim.
- Failure drills: stop the daemon / no :Braille run / disabled tool / unsaved-edit conflict — and the exact message the user/Claude should see for each.

## Acceptance
`test/e2e.sh` runs green end-to-end on this machine. TESTING.md is complete enough that a fresh user can reproduce both the happy path and every failure drill.
