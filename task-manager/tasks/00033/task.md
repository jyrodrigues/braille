---
id: "00033"
title: Migrate Braille Python components (braille-server + braille-mcp) to Go
description: 'Port the two Python components to a single Go module: own thin msgpack-RPC nvim connector + official Go MCP SDK. Preserve PROTOCOL.md contract and all invariants; leave plugin/ (Lua) untouched. Spawned from research spike 00030 (parent 00021).'
state: done
priority: 1
parent: "00000"
history:
    - at: 2026-06-10T03:44:46.804868558-03:00
      commit: 3a6d327
      change:
        - created
      editor: ff38ed9a-a22a-401d-88da-2e44ca7caa56
    - at: 2026-06-10T05:38:09.089291326-03:00
      commit: 9f5b14b
      change:
        - state:backlog
      editor: c7c5f11a-be78-4da6-8d46-a7227ce2acc4
    - at: 2026-06-10T13:40:14.1643-03:00
      commit: ce4d194
      change:
        - state:in-progress
      editor: Human
    - at: 2026-06-10T13:42:48.776532863-03:00
      commit: 45fbc84
      change:
        - state:done
      editor: e71170b4-81ec-4bb2-b7a9-627953e28eee
---
Migrate the two thin Python components to **Go**, keeping `plugin/` (Lua) unchanged and the
PROTOCOL.md wire contract byte-for-byte intact. This parent groups the whole effort; the work
is in the four phase sub-parents and their leaves.

## Why Go (from research spike 00030)
- A **standard, official Go MCP SDK** exists: `github.com/modelcontextprotocol/go-sdk` (v1.6.x,
  Google-maintained, stdio + dynamic tool lists via receiving middleware / raw handlers).
- An **own thin NeoVim msgpack-RPC connector** is feasible (LOW–MEDIUM risk): dial a unix
  socket, call `nvim_exec_lua(code, args)`, decode the result, handle disconnect. Use a vetted
  msgpack codec (e.g. `vmihailenco/msgpack`), own the RPC framing. `neovim/go-client` is a
  documented fallback (official but passively maintained since 2022).
Full findings: `task-manager/tasks/00021/00030/go-migration-findings.md` — READ IT FIRST.

## Frozen contract (do not drift)
- PROTOCOL.md is the source of truth for shapes. The migration changes exactly **one** sentence:
  §2's "via pynvim `exec_lua`" becomes "via our msgpack-RPC connector" (host-internal hop). The
  VM-facing wire (§4/§5/§6/§7) is unchanged.
- All four invariants (§1) hold: (1) plugin is the sole tool source; (2) one active instance;
  (3) curated root-scoped tools are the security boundary; (4) display tools never clobber edits.
- `plugin/` is **not** touched by any task in this tree.

## Target Go layout (single module, two binaries)
```
go.mod                       (module path: confirm with owner; default github.com/<owner>/braille)
cmd/braille-server/main.go   (host daemon entry)
cmd/braille-mcp/main.go      (VM shim entry)
internal/protocol/           (shared: envelope, error/warning codes, §6.0 state structs)
internal/config/             (BRAILLE_HOST/PORT, precedence flag>env>default)
internal/nvimrpc/            (own thin msgpack-RPC connector)
internal/server/             (state, router, daemon lifecycle, status diagnostics)
internal/shim/               (HTTP client, envelope translation, MCP wiring)
```
Python `server/` and `mcp/` coexist until the final cutover task removes them.

## Phases (sub-parents)
1. Foundation & nvim connector.
2. braille-server (host daemon): state → router → daemon lifecycle → host-only diagnostics.
3. braille-mcp (VM shim): HTTP client → envelope translation → Go-SDK MCP wiring.
4. Integration & parity tests, single-binary distribution, cutover/back-compat.
