---
id: "00050"
title: Rewrite TESTING.md runbook for the Go build (drop uv/pynvim/test-e2e.sh)
description: TESTING.md is stale after the Python->Go cutover (00049)
state: done
priority: 1
parent: "00037"
files:
    - TESTING.md
history:
    - at: 2026-06-10T05:32:25.788270925-03:00
      commit: c4042eb
      change:
        - created
      editor: f754b059-e3a9-4c88-8df2-f89946234f36
    - at: 2026-06-10T05:34:25.114580467-03:00
      commit: 507186f
      change:
        - claimed
      editor: c7c5f11a-be78-4da6-8d46-a7227ce2acc4
    - at: 2026-06-10T05:38:09.007867404-03:00
      commit: 9f5b14b
      change:
        - state:done
      editor: c7c5f11a-be78-4da6-8d46-a7227ce2acc4
completion-summary: 'Rewrote TESTING.md for the Go build. Automated section: replaced the test/e2e.sh + fake_mcp_client.py harness with ''go test ./...'', documenting the two integration tests (internal/shim/integration_test.go = full VM<->host shim chain with a fake-nvim leaf; internal/server/integration_test.go = live headless-nvim chain via the real msgpack-RPC connector) plus what the daemon/state/router/connector unit suites cover. Manual runbook: build/install now via ''make install'' / ''go install ./cmd/...'' / ''make build'' (no uv/Python); component table says host<->nvim goes through the own msgpack-RPC connector (internal/nvimrpc), not pynvim; braille-mcp built with Go in the VM. Kept all PROTOCOL.md wire-contract references, the §5 anchor, and every failure-drill code/prose intact. Verified: acceptance grep (pynvim|uv sync|uv tool|fake_mcp_client|test/e2e.sh|.venv) returns nothing; make build/make install both produce braille-server+braille-mcp; go test ./... passes with both integration tests running (nvim 0.9.5 on PATH). Divergence from task body: documented the live-nvim test as skip-gated (self-skips with no nvim) and noted the shim test uses a fake-nvim leaf while the server test uses the real plugin — each integration test stubs the opposite leaf, which is the accurate end-to-end story.'
---
The Python->Go cutover (00049) deleted server/ + mcp/ (Python) and the dead Python e2e harness (test/e2e.sh + test/fake_mcp_client.py). TESTING.md still documents the Python world and now references removed paths/tools.

## What is stale in TESTING.md
- Install via 'cd server && uv sync' / 'uv tool install .' and 'cd mcp && uv sync' — no uv/Python anymore.
- The data-flow line and component table say 'pynvim' (host<->nvim is now our own msgpack-RPC connector, internal/nvimrpc).
- The automated harness section points at test/e2e.sh + fake_mcp_client.py — both deleted.
- '$REPO/server/.venv/bin/braille-server' and 'mcp/.venv/bin/python' style paths.

## What to change
- Build/install: 'make install' (or 'go install ./cmd/...') puts braille-server (host) + braille-mcp (VM) on PATH; binary names unchanged so the plugin's server_cmd default still works.
- Automated coverage: 'go test ./...' is the harness now — call out the live-nvim integration test (internal/server/integration_test.go) and the full VM<->host shim test (internal/shim/integration_test.go), both headless on 127.0.0.1.
- Manual VM<->host runbook + failure drills: keep the contract-level behavior (every error/warning code) but describe the Go binaries; host<->nvim is the own connector, not pynvim.
- Keep the wire contract references (PROTOCOL.md) intact; only implementation/runbook facts change.

Acceptance: 'grep -niE "pynvim|uv sync|uv tool|fake_mcp_client|test/e2e\.sh|\.venv" TESTING.md' returns nothing; the documented build + automated-test commands actually work from a clean checkout.
