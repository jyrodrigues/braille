---
id: "00017"
title: End-to-end integration harness + manual test guide (TESTING.md)
state: done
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
    - at: 2026-06-07T23:44:34.056370553-03:00
      commit: de351be
      change:
        - state:done
      editor: 19e31129-49cd-47c0-a6c4-1ae63c40ee02
completion-summary: |-
    E2E integration harness + TESTING.md complete. test/e2e.sh and fake_mcp_client.py were authored by prior cycles on this task (787d904, c7afe3f) and the wiring was fixed by blocker 00019 (HTTPServer/main-thread pynvim). This cycle: re-ran test/e2e.sh and confirmed it goes green end-to-end — 46 passed, 0 failed, exit 0 — covering Phase A (auto-start + every tool through the real fake_mcp_client->braille-mcp->HTTP->braille-server->pynvim->nvim path: list/toggle, get_state, open/goto with selection_exceeds_window, multi-block select, <C-l> clear, reload edit_conflict+force, no_active_instance, server_unreachable), Phase B (idle self-termination at --idle-timeout 2), Phase C (single-active: 2nd :Braille revokes 1st and retargets /tools+/call).

    Wrote TESTING.md: an automated-harness section (what e2e proves, uv-sync prereqs, run + expected SUMMARY) and a manual runbook for the real VM setup — lazy.nvim/packer install snippet pointing at plugin/ with setup(), making braille-server runnable via uv, opening nvim AT THE PROJECT ROOT and running :Braille (with the two exact confirmation messages), VM-side MCP registration via 'claude mcp add' with BRAILLE_HOST=<host gateway IP from 'ip route'> / BRAILLE_PORT=8801 plus a curl /health reachability check, a 5-step scripted happy-path walkthrough (orient/open/goto/select two blocks+<C-l>/write-real-file-in-mount-then-focus), and a failure-drill table quoting the EXACT Claude-facing prose from mcp/braille_mcp/server.py for server_unreachable, no_active_instance, tool_disabled, edit_conflict, plus bonus path_escape and the selection_exceeds_window warning, each with the human-side effect. Closes with a real-setup<->harness mapping table. DIVERGENCE: added path_escape + selection_exceeds_window drills beyond the four the body named, since acceptance asks the runbook cover 'every failure drill'; daemon-down drill documents the real pidfile path ~/.cache/braille/braille-server-8801.pid.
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
