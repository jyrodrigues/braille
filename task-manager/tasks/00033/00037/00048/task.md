---
id: "00048"
title: 'Single-binary distribution: replace pyproject/uv with Go build + install docs'
state: in-progress
priority: 1
parent: "00037"
blocked-by:
    - "00043"
    - "00046"
domains:
    - braille-architecture
files:
    - Makefile
    - .goreleaser.yaml
    - README.md
    - server/README.md
    - mcp/README.md
    - plugin/lua/braille/config.lua
    - PROTOCOL.md
history:
    - at: 2026-06-10T03:49:45.69077299-03:00
      commit: f8f77de
      change:
        - created
      editor: ff38ed9a-a22a-401d-88da-2e44ca7caa56
    - at: 2026-06-10T05:11:57.117433488-03:00
      commit: 2f655c3
      change:
        - claimed
      editor: 9644558d-9acb-4bba-aa36-6122a6446971
---
Replace the two Python packages' `pyproject.toml` + `uv.lock` distribution with a single Go
module producing two static binaries. Depends on the full server (S4/00043) and shim
(M3/00046). Read `task-manager/tasks/00021/00030/go-migration-findings.md` (Deliverable §5).
Does NOT delete the Python yet — that is the cutover task (CUT). Does NOT modify `plugin/`
behavior (you may READ `plugin/lua/braille/config.lua` to confirm the spawn command).

## Build
- `go build ./cmd/...` produces `braille-server` and `braille-mcp`. The binary NAMES are
  unchanged from the Python `[project.scripts]`, so the plugin's `setup({server_cmd=...})`
  default keeps working — only the build/install path changes (no `uv`).
- Finalize the `Makefile` (from F): `build`, `install` (copy to `$GOBIN`/`$(go env GOPATH)/bin`
  or a `PREFIX`), `test`, `vet`, `fmt`, `clean`. Static builds (`CGO_ENABLED=0`).
- Optional but recommended: a `.goreleaser.yaml` for cross-platform release artifacts
  (linux/amd64+arm64, darwin) of both binaries. Mark optional in the summary if skipped.

## Install / runbook docs
- Update `README.md` (root): replace the `uv`/pyproject build+run instructions with the Go build
  (`make build` / `go install ./cmd/...`) and where the binaries must live (server on PATH on the
  HOST; `braille-mcp` on PATH in the VM, registered with Claude as the MCP command). Keep the
  NeoVim-at-project-root runbook note.
- Update `server/README.md` and `mcp/README.md` to describe the Go build (or note they are
  superseded — final removal is in CUT). Keep `BRAILLE_HOST`/`BRAILLE_PORT` and the flag table
  (PROTOCOL.md §3) accurate.
- Verify the MCP registration snippet (the command Claude runs in the VM) points at the
  `braille-mcp` binary.

## Acceptance criteria
- [ ] `make build` yields working `braille-server` and `braille-mcp` binaries; `braille-server
      --help` and `--status` work; `braille-server` honors `--host/--port/--idle-timeout/
      --log-level` and `BRAILLE_HOST/BRAILLE_PORT` (flag>env>default).
- [ ] Root README's build/run/install instructions reference Go only (no `uv`), and the
      host/VM placement of each binary is documented.
- [ ] The plugin's default `server_cmd` still resolves (binary name parity confirmed by reading
      `plugin/lua/braille/config.lua`); `plugin/` is unchanged.
- [ ] `BRAILLE_HOST`/`BRAILLE_PORT` semantics and the §3 flag table remain accurate.

## Notes
PROTOCOL.md §10 repo-layout + §2 host↔nvim wording are updated in CUT (the cutover task), not
here, so the contract doc changes land atomically with the Python removal.
