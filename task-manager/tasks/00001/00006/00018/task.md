---
id: "00018"
title: 'Install & usage docs (README): architecture, install, security model, tool reference'
state: in-progress
priority: 0
parent: "00006"
blocked-by:
    - "00017"
domains:
    - braille-architecture
files:
    - README.md
    - plugin/README.md
history:
    - at: 2026-06-07T21:40:44.908268341-03:00
      commit: cb18b95
      change:
        - created
      editor: 74391f6c-6f06-47dd-a682-65c318b8aea2
    - at: 2026-06-07T21:48:24.081090714-03:00
      commit: 3f3e5fb
      change:
        - domains
      editor: 74391f6c-6f06-47dd-a682-65c318b8aea2
    - at: 2026-06-07T23:45:06.790125698-03:00
      commit: "5017574"
      change:
        - claimed
      editor: 9346fe48-7abe-457f-878f-3d61432f83ca
---
Finalize user-facing docs once the system is proven (depends on the integration task). Read PROTOCOL.md and TESTING.md.

## README.md (root)
- Architecture diagram (the VM->mcp->HTTP->server->rpc->nvim chain) and the design goals: no tmux, no socket discovery, single active instance, plugin is the source of truth, curated root-scoped display tools only.
- Quickstart: install plugin, `:Braille`, register MCP in the VM.
- Config reference: BRAILLE_HOST/BRAILLE_PORT (default 8801), --idle-timeout, server auto-start behavior, gateway-IP note for the VM.
- Security model: the network port is the trust boundary; the ONLY capabilities exposed are curated display tools scoped to the nvim root (root-relative paths, `..`/absolute rejected); no arbitrary nvim/exec; unsaved edits never clobbered without explicit force. Explain why this is safer than the old raw-passthrough/tmux model.
- Tool catalog reference: every tool, args, behavior, and the warnings/errors it can return (get_state, open, goto, highlight, select, clear, reload).

## plugin/README.md
- Plugin install (lazy/packer), `setup()` options (host/port/server_cmd/initial tool enable states), `:Braille` and `:BrailleTools` usage, the passive <C-l> clear behavior.

## Acceptance
A new user can go from zero to a working Claude-controlled nvim using only README.md + TESTING.md.
