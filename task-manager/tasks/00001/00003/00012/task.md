---
id: "00012"
title: :Braille command — register active instance + auto-start daemon
state: in-progress
priority: 2
parent: "00003"
blocked-by:
    - "00008"
domains:
    - braille-architecture
files:
    - plugin/lua/braille/register.lua
    - plugin/lua/braille/init.lua
    - plugin/plugin/braille.lua
history:
    - at: 2026-06-07T21:39:07.052501161-03:00
      commit: 139da69
      change:
        - created
      editor: 74391f6c-6f06-47dd-a682-65c318b8aea2
    - at: 2026-06-07T21:48:23.529387778-03:00
      commit: be74933
      change:
        - domains
      editor: 74391f6c-6f06-47dd-a682-65c318b8aea2
    - at: 2026-06-07T22:19:00.42142271-03:00
      commit: a8caef5
      change:
        - claimed
      editor: 6c897d59-3e3c-4995-afcc-111c52a83ce4
---
Implement the user-facing handoff. Read PROTOCOL.md (HTTP API /health /register /deregister, daemon lifecycle, config).

## :Braille command (define in plugin/plugin/braille.lua -> calls register.enter())
register.enter():
1. Determine this instance: `vim.v.servername` (the nvim socket — always present, no --listen needed) and `vim.fn.getcwd()` (the root). Store root in init state for paths.lua.
2. Health-check the daemon: HTTP GET http://{host}:{port}/health. Use a real HTTP call from Lua — prefer shelling `curl` via `vim.system`/`vim.fn.system` (simple, present on host) or a tiny luv/tcp client; document the choice. Timeout ~300ms.
3. If unreachable: spawn the daemon DETACHED via `config.server_cmd` (e.g. `uv run --project <server> braille-server --host {host} --port {port}`), using `vim.fn.jobstart(..., {detach=true})`. Then poll /health up to ~2s.
4. If still unreachable: `vim.notify` an error ('braille server failed to start') and abort.
5. POST /register `{servername, cwd}`. On success, read `previous`:
   - if previous == null: notify 'This NeoVim instance can now be controlled by Claude (braille).'
   - else: notify 'Braille control switched to this instance (revoked: <previous>).'
6. Set up `VimLeave`/`VimLeavePre` autocmd to POST /deregister `{servername}` on exit (best-effort).

## Error transparency
Every failure path notifies the user clearly in nvim (server couldn't start, register failed). The single-active semantics live server-side (register drops the previous); the plugin just reports what `previous` came back as.

## Acceptance
- Manual/headless: with a stub HTTP server responding to /health and /register, `:Braille` (or `require('braille.register').enter()`) POSTs the correct servername+cwd and prints the right message for previous=null vs previous=<path>.
- With no server and a fake server_cmd that starts the stub, assert auto-start path reaches a healthy /health then registers.
- Note: full integration against the real daemon is covered in the integration task; here a stub HTTP endpoint is sufficient.
