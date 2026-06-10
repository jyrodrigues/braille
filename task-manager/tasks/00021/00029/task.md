---
id: "00029"
title: Improve the architecture diagram (PROTOCOL.md §1 + :Braille handoff)
state: done
priority: 1
parent: "00021"
domains:
    - braille-architecture
    - domain-knowledge
files:
    - PROTOCOL.md
    - README.md
    - task-manager/domain-knowledge/braille-architecture.md
history:
    - at: 2026-06-10T01:16:38.162621712-03:00
      commit: 9be9ab8
      change:
        - created
      editor: 1c87fb18-8f4f-4cc9-b226-95168bac86e5
    - at: 2026-06-10T03:30:02.649059637-03:00
      commit: 7129d66
      change:
        - claimed
      editor: be61d2fd-01ec-429b-8ae0-89ab5a5eea00
    - at: 2026-06-10T03:38:27.144985901-03:00
      commit: c87de68
      change:
        - state:done
      editor: be61d2fd-01ec-429b-8ae0-89ab5a5eea00
completion-summary: 'Replaced the 2-line ASCII topology diagram in PROTOCOL.md §1, README.md, and braille-architecture.md with a richer set: (1) a call-path sequence diagram showing request DOWN ({tool,args}) and envelope UP ({ok,result,warnings,error}) passed verbatim through server+shim and translated to prose only at the shim, with per-hop transports (stdio/MCP, HTTP/JSON, msgpack-RPC), the BRAILLE_HOST:BRAILLE_PORT and v:servername anchors, and an explicit VM<->host boundary at the HTTP hop; (2) a manifest-reflection diagram (list_tools -> GET /tools -> Lua manifest() reflected UP, never stored below the plugin); (3) a :Braille handoff diagram in §9 (health-check/spawn -> register -> ... -> VimLeavePre deregister). Renamed §1''s ''## 9. End-to-end example'' to ''## 9. The :Braille handoff & end-to-end example'' and cross-linked it from §1; added an invariant-ownership note (#1/#3/#4 in plugin, #2 in server). Diagrams were generated with a Python column-layout helper to guarantee box-drawing alignment. README mirrors the primary call-path diagram and links to PROTOCOL §1/§9. Pure docs change, no code touched. DIVERGENCE: spotted that README''s tool-table ''highlight'' row is stale (says ''temporary flash, auto-clears ~1.5s'' but highlight is now persistent per PROTOCOL §6.4 / task 00026) — out of scope for the diagram, so filed low-prio task 00032 instead of fixing it here.'
---
# Improve the architecture diagram (PROTOCOL.md §1)

## Problem
The current ASCII diagram in PROTOCOL.md §1 (around lines 17-20) shows only the REQUEST
direction across the three hops:

```
[VM]   Claude ──stdio──▶ braille-mcp ──HTTP(BRAILLE_HOST:BRAILLE_PORT)──▶
[HOST] braille-server ──msgpack-rpc(v:servername socket)──▶ nvim + braille.nvim
```

It omits: the response/envelope flowing back, the manifest being reflected UP from the
plugin, a clear VM↔host boundary, and the `:Braille` registration/handoff flow.

## Goal
Make the diagram(s) communicate the full picture at a glance, while staying ASCII (renders
in plain Markdown/terminals).

## What to add/clarify
1. **Bidirectional data flow** for the call path: request down (tool + args), envelope back
   up ({ok, result, warnings, error}). Show that the envelope passes through server and
   shim largely unchanged, with the shim translating it to prose for Claude.
2. **Per-hop transport + encoding labels:** stdio (MCP) / HTTP+JSON / msgpack-rpc, and the
   `BRAILLE_HOST:BRAILLE_PORT` and `v:servername` anchors.
3. **VM ↔ host boundary** drawn explicitly (which processes live where).
4. **Manifest reflection:** show `list_tools` → `GET /tools` → Lua `manifest()` returning
   UP, i.e. the plugin is the source of truth and the list is reflected, not stored, in the
   server/shim.
5. **Second small diagram for the `:Braille` handoff** (PROTOCOL.md §9): `:Braille` →
   `GET /health` (spawn daemon detached if down) → `POST /register {servername, cwd}` →
   active-instance slot set; and the `VimLeavePre` → `POST /deregister` on exit.

Keep the existing invariants list (§1) intact; only improve the diagram(s) and surrounding
captions. Optionally annotate which hop enforces which invariant (e.g. path confinement &
never-clobber live in the plugin).

## Changes
- `PROTOCOL.md` §1: replace/augment the diagram per above; add the handoff diagram (here or
  near §9, cross-linked).
- `README.md`: mirror the improved primary diagram (README links to PROTOCOL.md; keep them
  consistent).
- `task-manager/domain-knowledge/braille-architecture.md`: if it contains an architecture
  diagram, update it to match so the domain knowledge injected into future tasks stays
  accurate.

## Acceptance criteria
- §1 diagram shows both directions, transports/encodings, the VM↔host split, and manifest
  reflection.
- A `:Braille` handoff diagram exists (register + deregister).
- README and the architecture domain doc match PROTOCOL.md (no drift).
- Pure docs change; no code touched.

## Notes
Docs-only and low-risk, but coordinate ordering: if other tasks change behavior that the
diagram depicts (e.g. the stable-tool-list or persistent-highlight tasks), prefer doing
this after them, or note any forward-looking wording.
