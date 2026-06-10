---
id: "00030"
title: 'Research: rewrite Python components in a typed language (Go-first, branching)'
state: in-progress
priority: 0
parent: "00021"
domains:
    - research
    - braille-architecture
    - task-creation
files:
    - server/braille_server/app.py
    - server/braille_server/daemon.py
    - server/braille_server/nvim_client.py
    - server/braille_server/state.py
    - mcp/braille_mcp/server.py
    - mcp/braille_mcp/client.py
    - PROTOCOL.md
history:
    - at: 2026-06-10T01:17:25.357620108-03:00
      commit: 4a303eb
      change:
        - created
      editor: 1c87fb18-8f4f-4cc9-b226-95168bac86e5
    - at: 2026-06-10T03:38:55.790270761-03:00
      commit: be88281
      change:
        - claimed
      editor: ff38ed9a-a22a-401d-88da-2e44ca7caa56
---
# Research: rewrite the Python components in a typed language (Go-first, branching)

## Motivation
The two Python components — `braille-server` (host daemon) and `braille-mcp` (VM shim) —
are both thin and simple. The owner wants to move off Python (preference, and for a typed
language). This is a RESEARCH SPIKE that ends EITHER in a concrete migration plan OR in a
language comparison, depending on what it finds. Priority: low (no rush).

This task is a branching investigation. Follow the branches in order and record findings
(use this task's folder for artifacts per the `research` domain conventions).

## Step 1 — Does a standard/official MCP SDK for Go exist?
Research whether there is a STANDARD MCP server SDK for Go (ideally official /
well-maintained, capable of stdio MCP servers with dynamic `list_tools` + `call_tool`,
matching what `mcp/braille_mcp/server.py` does today with the Python `mcp` low-level
`Server`). Capture: name(s), maintainer, maturity/stability, stdio transport support,
whether dynamic (runtime-built) tool lists are supported.

## Step 2 — If a Go MCP SDK exists: feasibility of our OWN NeoVim connector
The owner's strong preference: because this layer is core and touches the user's most
intimate files, we likely want to WRITE OUR OWN NeoVim connector rather than depend on a
third-party package. The connection is not magic — it's just speaking msgpack-rpc over the
unix socket NeoVim exposes at `v:servername` (today done by pynvim in
`server/braille_server/nvim_client.py`, which only needs `exec_lua`).
Research and assess:
- What `nvim_client.py` actually requires: attach to a unix socket by path, call
  `exec_lua(code, *args)`, get a decoded result, handle disconnect. That's the whole
  surface — see `server/braille_server/nvim_client.py` and PROTOCOL.md §2/§5.2.
- Feasibility of implementing that in Go directly: a msgpack codec + the NeoVim RPC
  request for `nvim_exec_lua` over a unix socket. Estimate effort/risk.
- ALSO survey existing Go NeoVim-RPC packages (e.g. `neovim/go-client`) for reference /
  fallback, and judge whether a stable, reliable one exists — but default to "write our
  own thin connector" unless that proves clearly worse.

## Step 3 — Branch on the results
- **If (Go MCP SDK exists) AND (our-own Go NeoVim connector is feasible):**
  Use the task-manager PLAN skill (the same `/tm-plan` workflow being used to create this
  task) to produce an EXTREMELY DETAILED, carefully planned task DAG to migrate the
  codebase from Python → Go, created in **ready** state. The plan should cover, at minimum:
  port `braille-server` (app/router, daemon lifecycle, pidfile lock, idle-watch, state),
  the NeoVim connector, the MCP shim (`list_tools`/`call_tool`/envelope translation),
  config/env parity (`BRAILLE_HOST`/`BRAILLE_PORT`, flags), single-binary distribution to
  replace the `pyproject`/`uv` setup, test parity, and a cutover/back-compat step. Preserve
  ALL invariants and the PROTOCOL.md contract exactly. Keep `plugin/` (Lua) unchanged.
- **If NO standard MCP SDK for Go exists** (the ONLY thing that disqualifies Go):
  Do NOT plan a Go migration. Instead, RESEARCH ONLY: compare other TYPED languages that
  have a usable MCP SDK + a path to a NeoVim msgpack-rpc connector. Order of preference:
  try **Rust** or **Zig** first, then other strongly-typed languages; **TypeScript is the
  last-resort option** (acceptable only if nothing better exists — the owner dislikes its
  type system). For each candidate capture: MCP SDK availability/maturity, nvim-rpc story
  (package or DIY effort), distribution story, and an overall recommendation. Output a
  short comparison/recommendation artifact. Do NOT create migration tasks in this branch —
  stop at the recommendation for the owner to decide.

## Deliverables
- A findings artifact in this task's folder: the Go MCP SDK verdict, the own-connector
  feasibility assessment, and EITHER a created Go-migration task DAG (link the parent task
  ID) OR the typed-language comparison + recommendation.
- The completion summary must state which branch was taken and why.

## Notes / files to read for scoping
Read (do not modify in this task): `server/braille_server/app.py`, `daemon.py`,
`nvim_client.py`, `state.py`; `mcp/braille_mcp/server.py`, `client.py`; `PROTOCOL.md`;
the `pyproject.toml` + `uv.lock` in `server/` and `mcp/`. This task itself writes no
production code — it researches and (in the Go branch) creates further tasks.
