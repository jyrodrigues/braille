---
id: "00038"
title: 'Go foundation: module, layout, shared internal/protocol + internal/config'
state: done
priority: 1
parent: "00034"
domains:
    - braille-architecture
files:
    - go.mod
    - internal/protocol/envelope.go
    - internal/protocol/codes.go
    - internal/protocol/state.go
    - internal/config/config.go
    - cmd/braille-server/main.go
    - cmd/braille-mcp/main.go
    - Makefile
    - PROTOCOL.md
history:
    - at: 2026-06-10T03:45:48.163615456-03:00
      commit: d6776f0
      change:
        - created
      editor: ff38ed9a-a22a-401d-88da-2e44ca7caa56
    - at: 2026-06-10T03:51:36.950365946-03:00
      commit: 4ed8dad
      change:
        - claimed
      editor: bbd985bd-2fdd-4a08-8eee-60e1f5af504c
    - at: 2026-06-10T03:56:47.841840188-03:00
      commit: 389b54a
      change:
        - state:done
      editor: bbd985bd-2fdd-4a08-8eee-60e1f5af504c
completion-summary: |-
    Go foundation stood up. MODULE PATH: 'braille' (local module) — there is no git remote configured, so per the task's decision point the local module path was chosen (not github.com/<owner>/braille). go.mod pins go 1.23 (>=1.22; toolchain present is 1.26.4). No external deps — entire foundation is stdlib.

    Layout: cmd/braille-server, cmd/braille-mcp (version-printing placeholders, vet-clean, exit 0), internal/protocol, internal/config. Did NOT create internal/nvimrpc/server/shim placeholders (task said not required).

    internal/protocol mirrors PROTOCOL.md §5–§6:
    - envelope.go: Envelope{ok,result,warnings,error}. DIVERGENCE from the task's literal struct (which used error,omitempty): Error is *string and a custom MarshalJSON guarantees 'error' renders as JSON null when empty (matching Python's {"error": null}) and 'warnings' always renders as [] (never null) even for zero-value/decode-passthrough envelopes — not only via the OK()/Err() constructors. Verified Python emits keys in {ok,result,warnings,error} order (app.py) so struct order matches the golden bytes.
    - codes.go: all §5.3 error codes (Code* consts) + §5.4 warning (Warn*). Used Code*/Warn* prefixes rather than Err* to avoid implying Go error values.
    - state.go: State/Cursor/BufferEntry with exact §6.0 tags; nullable file/absolute_file/unsaved_diff are *string; visible_range is [2]int; buffer-entry file kept as string (task listed only the 3 top-level nullables).

    internal/config: FromEnv ports client.py::Config.from_env + daemon.py::_env (BRAILLE_HOST/PORT, empty-string==unset, bad port->8801). Added BaseURL(). DIVERGENCE: introduced an unexported fromEnv(getenv func(string)string) seam (mirrors Python's env-injection) so tests are hermetic without mutating os.Environ; FromEnv() is the os.Getenv wrapper.

    Build tooling: Makefile build/test/vet/fmt; bin/ added to .gitignore.

    Verified: 'go build ./...', 'go vet ./...', 'gofmt -l .' clean, 'go test ./...' pass (protocol golden+round-trip+state-lossless, config defaults/overrides/empty-unset/bad-port/BaseURL); 'make build' produces both binaries which print '<name> dev' and exit 0. Did not touch Python, plugin/, or PROTOCOL.md.
---
Foundation for the whole Go migration (parent tree 00033). Read the research artifact first:
`task-manager/tasks/00021/00030/go-migration-findings.md`. Touch **no** Python and **no**
`plugin/` code.

## Goal
Stand up a single Go module with the target layout and the two SHARED packages every later
task depends on: `internal/protocol` (envelope + codes + state structs) and `internal/config`
(env/flag config). Add build tooling. Provide compiling, empty-ish `cmd/` entry points so
`go build ./...` succeeds from day one.

## 1. Module + layout
- `go mod init <module path>` at repo root. **Decision point:** module path — default to
  `github.com/<owner>/braille` (confirm the repo remote; if none, `braille` local module is
  acceptable). Record the chosen path in the task summary.
- Go version: pin a current stable toolchain (>=1.22) in `go.mod`.
- Create the directory skeleton from the parent task's layout (`cmd/braille-server`,
  `cmd/braille-mcp`, `internal/protocol`, `internal/config`, plus empty `internal/nvimrpc`,
  `internal/server`, `internal/shim` placeholders are NOT required — later tasks create them).
- `cmd/braille-server/main.go` and `cmd/braille-mcp/main.go`: minimal `package main` with a
  `func main()` that prints a version line and exits 0 (real wiring lands in S3/M3). They must
  compile and `go vet ./...` clean.

## 2. internal/protocol (shapes/codes ONLY — never tool logic; invariant #1)
Mirror PROTOCOL.md §5.1, §5.3, §5.4, §6.0.

`envelope.go`:
```go
package protocol

// Envelope is the single response shape (PROTOCOL.md §5.1). ok == (error == "").
type Envelope struct {
    OK       bool        `json:"ok"`
    Result   any         `json:"result"`            // tool-specific or nil on error
    Warnings []string    `json:"warnings"`          // never null on the wire — emit []
    Error    string      `json:"error,omitempty"`   // "" means no error (JSON null/omitted)
}
```
Provide constructors that guarantee `Warnings` serializes as `[]` not `null`, e.g.
`func OK(result any, warnings ...string) Envelope` and `func Err(code string) Envelope`.
**Wire check:** `error` must serialize as JSON `null` when empty to match the Python server
(`{"error": null}`). `omitempty` drops the key entirely — decide and TEST the exact shape
against PROTOCOL.md §4.5/§5.1 (the Python server emits the key with value `null`). Prefer
`*string` or a custom marshaller so the key is present as `null`.

`codes.go`: string constants for every error code (§5.3) and warning code (§5.4):
`no_active_instance, server_unreachable, tool_disabled, tool_unknown, path_escape,
edit_conflict, bad_request, internal_error`; warning `selection_exceeds_window`.

`state.go`: structs for the §6.0 state object (`State`, `Cursor`, `BufferEntry`) with exact
JSON tags (`root, file, absolute_file, cursor{line,col}, visible_range, line_count, modified,
unsaved_diff, buffers[]{file,modified}`). These are decode targets for the manifest/dispatch
results; nullable fields (`file`, `absolute_file`, `unsaved_diff`) use pointers.

## 3. internal/config
Port `mcp/braille_mcp/client.py::Config.from_env` and `server/braille_server/daemon.py::_env`.
```go
package config

const (
    DefaultHost = "127.0.0.1"
    DefaultPort = 8801
)
// FromEnv reads BRAILLE_HOST / BRAILLE_PORT; empty string == unset (matches the plugin).
// Bad port falls back to DefaultPort.
func FromEnv() Config
// BaseURL() string -> "http://host:port"
```
The server's flag>env>default precedence lives in S3 (daemon); this package provides the env
layer + defaults both binaries share.

## 4. Build tooling
- `Makefile` (or `justfile`) with `build` (`go build -o bin/ ./cmd/...`), `test`
  (`go test ./...`), `vet`, `fmt`. Add `bin/` to `.gitignore`.

## Acceptance criteria
- [ ] `go build ./...` and `go vet ./...` succeed; `go test ./...` runs (may be near-empty).
- [ ] `internal/protocol` encodes an Envelope to the EXACT wire JSON the Python server emits
      (`error` present as `null` when no error; `warnings` always an array). A round-trip test
      asserts this against a hand-written golden JSON.
- [ ] All §5.3/§5.4 codes exist as constants; the §6.0 state struct decodes a sample state JSON
      from PROTOCOL.md §6.0 without loss.
- [ ] `config.FromEnv` matches Python: empty env == unset; bad `BRAILLE_PORT` -> 8801.
- [ ] Module path recorded in the completion summary.

## Tests
`internal/protocol/envelope_test.go` (golden wire shape, both ok and error envelopes),
`internal/protocol/state_test.go` (decode §6.0 sample), `internal/config/config_test.go`
(defaults, overrides, empty-unset, bad-port).
