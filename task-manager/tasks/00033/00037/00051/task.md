---
id: "00051"
title: 'Review: PROTOCOL.md §1 + §5.2 still say ''pynvim'' after the §2 cutover edit'
description: 'PROTOCOL.md is internally inconsistent re: the host<->nvim hop after 00049'
state: done
priority: 0
parent: "00037"
files:
    - PROTOCOL.md
history:
    - at: 2026-06-10T05:32:40.956774477-03:00
      commit: be95afe
      change:
        - created
      editor: f754b059-e3a9-4c88-8df2-f89946234f36
    - at: 2026-06-10T13:40:14.150189-03:00
      commit: ce4d194
      change:
        - state:ready
      editor: Human
    - at: 2026-06-10T13:41:15.726433321-03:00
      commit: bf22685
      change:
        - claimed
      editor: e71170b4-81ec-4bb2-b7a9-627953e28eee
    - at: 2026-06-10T13:42:48.716065475-03:00
      commit: 45fbc84
      change:
        - state:done
      editor: e71170b4-81ec-4bb2-b7a9-627953e28eee
completion-summary: 'Reconciled the two stale ''pynvim'' mentions PROTOCOL.md still carried after the §2/§10 cutover (00049), per the task''s pre-approved suggested change. §1 (Topology, braille-server bullet): ''via pynvim'' -> ''via its own msgpack-RPC connector (internal/nvimrpc)'', kept ''exec_lua''. §5.2: lead-in ''The server calls these via pynvim exec_lua:'' -> ''...through its own msgpack-RPC connector (internal/nvimrpc), which issues nvim_exec_lua''; relabeled the snippet as illustrative and replaced the fictional pynvim python with the real Go connector call (client.ExecLua(servername, ...)) to match internal/nvimrpc/client.go:65-66. Verified against code: nvimrpc exposes ExecLua and calls method ''nvim_exec_lua'' (rpc.go:22). DIVERGENCE from the task''s two options (drop OR relabel python): chose to relabel AND rewrite the snippet to the accurate Go form rather than keep dead python pseudocode. No wire shapes touched — diff is exactly two hunks; §4/§5.1/§6/§7 and the Lua contract block byte-for-byte unchanged. grep -i pynvim PROTOCOL.md now returns nothing; host<->nvim hop is consistent across §1/§2/§5.2/§10.'
---
Cutover task 00049 was scoped (by its own acceptance criteria) to edit ONLY PROTOCOL.md §2 (host<->nvim wording) and §10 (repo layout), keeping the VM-facing contract §4/§5/§6/§7 byte-for-byte identical. That was followed exactly.

Side effect: two other 'pynvim' mentions remain, so the doc now contradicts the updated §2:
- §1 (Topology, ~line 77): 'braille-server ... connects to the active NeoVim socket via **pynvim** and calls ... via exec_lua'.
- §5.2 (~line 306-311): 'The server calls these via pynvim exec_lua:' followed by a ```python code block calling nvim.exec_lua(...).

§5.2 sits inside §5, which 00049 was explicitly required to leave byte-for-byte, so it was intentionally NOT touched. Reconciling these requires an owner decision on relaxing that freeze.

## Suggested change (once approved)
- §1: 'via pynvim' -> 'via its own msgpack-RPC connector (internal/nvimrpc)'; keep 'exec_lua' (the connector does call nvim_exec_lua).
- §5.2: reword 'The server calls these via pynvim exec_lua:' -> '... via its own msgpack-RPC connector (internal/nvimrpc), which issues nvim_exec_lua:' and either drop the python snippet or relabel it as illustrative pseudocode (the Lua entry points + envelope shapes are the actual contract and must not change).

Goal: PROTOCOL.md describes the host<->nvim hop consistently (own connector, not pynvim) without altering any wire shapes.
