---
id: "00047"
title: 'Integration & test-parity sweep: live nvim e2e + audit vs Python suites'
state: in-progress
priority: 1
parent: "00037"
blocked-by:
    - "00043"
    - "00046"
domains:
    - braille-architecture
files:
    - internal/server/integration_test.go
    - internal/shim/integration_test.go
    - server/tests/test_app.py
    - server/tests/test_daemon.py
    - mcp/tests/test_shim.py
    - PROTOCOL.md
history:
    - at: 2026-06-10T03:49:25.772802484-03:00
      commit: e263e58
      change:
        - created
      editor: ff38ed9a-a22a-401d-88da-2e44ca7caa56
    - at: 2026-06-10T04:59:30.935608137-03:00
      commit: 4d9d62f
      change:
        - claimed
      editor: 74492293-dcd5-49e3-9748-ff7fb86aba92
---
Cross-cutting verification that the Go port matches the Python behavior end-to-end. Depends on
the full server (S4/00043) and shim (M3/00046). Read the three Python test files (the parity
inventory is in `task-manager/tasks/00021/00030/go-migration-findings.md` under
"Test-parity inventory") and PROTOCOL.md.

## 1. Parity audit (gap analysis)
Go through each Python test case in `server/tests/test_app.py`, `server/tests/test_daemon.py`,
`mcp/tests/test_shim.py` and confirm a Go test already covers the behavior (most live in
S1–S4 / M1–M3). For any GAP, add the missing Go test in the appropriate package. Produce a
short coverage-map artifact (Python test -> Go test, or "gap filled here") and attach it via
`tm update <id> --artifacts`.

## 2. Live-nvim integration test (the Python `test_live_nvim_*` analogue)
Build-tagged or `t.Skip`-gated (skip unless a real `nvim` binary + the `plugin/` are available,
matching Python's skip): launch a headless `nvim --listen <tmp socket>`, source the `braille`
plugin, register via the Go server, then assert `GET /tools` returns the live manifest and a
`POST /call {tool:"get_state"}` returns a §6.0 state object through the WHOLE Go chain
(router -> nvimrpc -> plugin -> envelope). This is the only test that exercises the real
msgpack-RPC connector against a real NeoVim. `plugin/` is read-only.

## 3. Full-chain shim<->server integration
Stand up the Go braille-server (`httptest` or a real bind on a free port) with a fake nvim, and
drive the Go shim's `Client` + `fetch_tools`/`dispatch` against it — proving the HTTP hop
(VM<->host boundary) carries the manifest and envelopes intact, end to end, with no Python in
the loop.

## 4. Concurrency / non-starvation
Assert the Go `net/http` server services a second client while a `/call` is in flight (the Go
analogue of the Python keep-alive starvation regression — should pass trivially, but assert it
so the simplification is locked in).

## Acceptance criteria
- [ ] `go test ./...` is green (live-nvim test skips cleanly when nvim/plugin absent).
- [ ] Every Python test case maps to a Go test (coverage-map artifact attached); no silent gaps.
- [ ] The live-nvim test, when nvim is present, drives a real `get_state` through the full Go
      chain and validates the §6.0 shape.
- [ ] The shim<->server integration test passes with zero Python processes involved.

## Notes
Do NOT modify production Go code to make tests pass unless you find a real parity bug — if you
find one, fix it and note it in the summary (and, if it is out of this task's scope, file a
follow-up task per the worker rules).
