---
id: "00049"
title: 'Cutover: remove Python server/ + mcp/, update PROTOCOL.md §2/§10 + READMEs, verify e2e'
state: in-progress
priority: 1
parent: "00037"
blocked-by:
    - "00047"
    - "00048"
domains:
    - braille-architecture
files:
    - PROTOCOL.md
    - README.md
    - server/README.md
    - mcp/README.md
    - task-manager/domain-knowledge/braille-architecture.md
history:
    - at: 2026-06-10T03:50:09.537000652-03:00
      commit: 34cc435
      change:
        - created
      editor: ff38ed9a-a22a-401d-88da-2e44ca7caa56
    - at: 2026-06-10T05:19:00.767382161-03:00
      commit: 3a04d3a
      change:
        - claimed
      editor: f754b059-e3a9-4c88-8df2-f89946234f36
---
Final cutover from Python to Go. Depends on the integration sweep (T1/00047) being green and
distribution (DIST/00048) being ready. This is the ONLY task that deletes the Python and edits
the contract doc — do it atomically. `plugin/` (Lua) is NOT touched. Read
`task-manager/tasks/00021/00030/go-migration-findings.md` (Architecture notes §3) first.

## 1. Verify before removing (back-compat gate)
- Run the full Go suite (`go test ./...`) green, including the live-nvim integration test when
  nvim is present.
- Manually (or via T1's harness) confirm the real round-trip: `:Braille` in a NeoVim ->
  plugin spawns the Go `braille-server` detached -> register -> Claude's `braille-mcp` lists
  tools and drives `get_state`/`goto` -> envelopes return. The plugin must behave IDENTICALLY
  (it is unchanged). If anything diverges, STOP and file a blocker task rather than deleting
  Python.

## 2. Remove the Python components
- Delete `server/braille_server/`, `server/tests/`, `server/pyproject.toml`, `server/uv.lock`,
  `server/README.md` (or replace server/ + mcp/ READMEs with a one-line pointer to the Go
  binaries) and the equivalent `mcp/` Python files. Keep whatever the Go build expects; remove
  `uv.lock`/`pyproject.toml`/`__pycache__`.
- Ensure `.gitignore` no longer needs Python entries that are now irrelevant (leave Go `bin/`).

## 3. Update the contract + docs (ATOMIC with the removal)
- **PROTOCOL.md §2**: change the host↔nvim line from "msgpack-RPC over the NeoVim socket at
  `v:servername`, via pynvim `exec_lua`" to "... via our own msgpack-RPC connector
  (`internal/nvimrpc`)". This is the ONLY wire-contract wording change; the VM-facing contract
  (§4/§5/§6/§7) stays byte-for-byte identical.
- **PROTOCOL.md §10** repo layout: replace the `server/` (Python) and `mcp/` (Python) entries
  with the Go module layout (`go.mod`, `cmd/braille-server`, `cmd/braille-mcp`, `internal/...`).
- **README.md** (root): remove any remaining Python references; point at the Go build.
- **task-manager/domain-knowledge/braille-architecture.md**: update the component descriptions
  that say "Python HTTP daemon"/"Python stdio MCP server"/"pynvim"/"Python via uv, console entry
  points" to describe the Go binaries + own connector. Keep all four invariants and the
  rationale intact — only the implementation-language facts change. (This keeps `tm claim`
  domain injection accurate for future tasks.)

## Acceptance criteria
- [ ] No Python source remains for the two components; `grep -ri pynvim .` and `grep -ri 'uv.lock' .`
      return nothing outside history.
- [ ] `go build ./...` and `go test ./...` pass from a clean checkout.
- [ ] PROTOCOL.md §2 host↔nvim wording updated; §10 layout reflects the Go module; the VM-facing
      contract (§4/§5/§6/§7) is unchanged (diff shows ONLY the two intended edits there).
- [ ] braille-architecture.md component descriptions match the Go reality; invariants unchanged.
- [ ] A real `:Braille` -> list_tools -> get_state round-trip works against the Go binaries with
      the unchanged plugin.

## Notes
If the live round-trip cannot be exercised in this environment (no host NeoVim), document that
clearly in the summary and rely on the Go integration tests + a careful manual review of the
spawn command, rather than deleting Python on an unverified path — escalate via a blocker if the
verification is impossible.
