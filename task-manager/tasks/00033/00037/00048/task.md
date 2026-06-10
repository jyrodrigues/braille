---
id: "00048"
title: 'Single-binary distribution: replace pyproject/uv with Go build + install docs'
state: done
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
    - at: 2026-06-10T05:18:25.546525921-03:00
      commit: 093b597
      change:
        - state:done
      editor: 9644558d-9acb-4bba-aa36-6122a6446971
completion-summary: "Single-binary Go distribution in place; plugin/ untouched, PROTOCOL.md untouched (its §2/§10 wording is deferred to CUT as instructed).\n\nMakefile (finalized from F): build/test/vet/fmt already present; added install (builds both binaries into $GOBIN, else $(go env GOPATH)/bin, or PREFIX/bin) and clean. Builds are static (export CGO_ENABLED=0) with -s -w stripping and git-describe version injection via -ldflags -X main.version (only braille-mcp has the var; harmlessly ignored for braille-server). Verified: static ELF (ldd: 'not a dynamic executable'), make install PREFIX=... works.\n\n.goreleaser.yaml: DID the optional cross-platform config (not skipped) — two builds (braille-server, braille-mcp), goos linux+darwin, goarch amd64+arm64, CGO_ENABLED=0, -trimpath, one tar.gz archive per OS/arch carrying both binaries, draft release, snapshot template. NOTE: goreleaser is not installed in this VM, so the file is unvalidated by 'goreleaser check' — written against the v2 schema (version:2, archives.ids, formats:[tar.gz], snapshot.version_template).\n\nDocs: root README, server/README.md, mcp/README.md now reference Go only (no uv/pyproject anywhere — grep-confirmed). Build/install via make build|install or go install ./cmd/... ; host vs VM placement documented (braille-server on host PATH that NeoVim sees; braille-mcp in the VM, registered as the MCP command). MCP registration snippet still points at the braille-mcp binary (verified). \n\nDivergences from the body: (1) also updated README's repo-layout block to add cmd/ + internal/ and mark server//mcp/ Python as 'superseded (removed in cutover)' — a small consistency fix so the Go-build story isn't contradicted by the layout. (2) In server/README I neutralized the host↔nvim transport phrasing to 'over its socket (§5.2)' instead of 'via pynvim', avoiding contract-doc claims that CUT owns. plugin/config.lua read-confirmed: server_cmd default = 'braille-server', so binary-name parity holds and the plugin's default still resolves.\n\nAcceptance: all four criteria verified functionally — make build yields working binaries; --help/--status work; flag>env>default confirmed (BRAILLE_PORT=8899 bound 8899; --port 8898 beat env 8899); go test ./... and go vet ./... pass."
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
