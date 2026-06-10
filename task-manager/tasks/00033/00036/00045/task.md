---
id: "00045"
title: 'braille-mcp: envelope→prose translation (internal/shim/translate.go)'
state: in-progress
priority: 1
parent: "00036"
blocked-by:
    - "00038"
domains:
    - braille-architecture
files:
    - internal/shim/translate.go
    - internal/shim/translate_test.go
    - mcp/braille_mcp/server.py
    - PROTOCOL.md
history:
    - at: 2026-06-10T03:48:39.02089161-03:00
      commit: b9616f8
      change:
        - created
      editor: ff38ed9a-a22a-401d-88da-2e44ca7caa56
    - at: 2026-06-10T04:12:55.027720756-03:00
      commit: 85ae03c
      change:
        - claimed
      editor: 28611a87-3088-4489-9b6b-418eb9f0a3cd
---
Port the PURE translation logic from `mcp/braille_mcp/server.py` (`render_envelope`,
`ERROR_TEXT`, `WARNING_TEXT`, the disabled marker, the diagnostic-tool reason strings) to Go as
side-effect-free functions. PROTOCOL.md §5.3/§5.4 taxonomy. Read the source +
`task-manager/tasks/00021/00030/go-migration-findings.md`. No network, no MCP loop — this is the
unit-testable core (M3 wires it onto the Go SDK).

## What to build (`internal/shim/translate.go`)
```go
package shim

// RenderEnvelope translates a /call envelope (PROTOCOL.md §5.1) into Claude-facing prose.
// Returns (text, isError) — isError marks the MCP CallToolResult as an error.
func RenderEnvelope(env protocol.Envelope, tool, host string, port int) (text string, isError bool)
```
Replicate EXACTLY the Python behavior in `render_envelope`:
- **Success (error == "")**: optional warnings note first (`_render_warnings`), then
  ``Braille `<tool>` succeeded. Current NeoVim state:`` + a fenced ```json block of `result`.
- **`edit_conflict`** is success-shaped: show the `result.unsaved_diff` in a ```diff block with
  the "unsaved user edits ... ask before retrying with force=true" copy; `isError=false`.
- **Other fatal codes**: look up `ERROR_TEXT[code]` and `.format(tool, host, port)`; unknown
  code -> `Braille returned an unexpected error code "<code>".`, `isError=true`.
- **Warnings**: `_render_warnings` maps known codes (`selection_exceeds_window`) to prose and
  passes UNKNOWN codes through as `"<code> (non-fatal)"` (never swallow). Prefix `Note: `,
  join with `; `, trailing `.`.

Port the maps verbatim (same wording — Claude-facing copy is part of the contract surface):
- `ERROR_TEXT`: `server_unreachable, no_active_instance, tool_disabled, tool_unknown,
  path_escape, bad_request, internal_error` (use the exact strings from server.py; placeholders
  `{host}`,`{port}`,`{tool}` -> Go formatting, tolerate unused placeholders).
- `WARNING_TEXT`: `selection_exceeds_window` (exact string).
- `DisabledMarker` constant (the "(Currently DISABLED by the user in NeoVim ...)" suffix) and
  the diagnostic-reason helpers (`unreachableReason(cfg)`, `noInstanceReason()`) for M3.

## Acceptance criteria (mirror mcp/tests/test_shim.py render paths)
- [ ] plain-ok returns state JSON, isError=false; warning rides along with success;
      edit_conflict is success-shaped with the diff block.
- [ ] tool_disabled / tool_unknown / path_escape / no_active_instance / server_unreachable
      messages match the Python strings (formatted with tool/host/port where used), isError=true.
- [ ] unknown error code -> generic message, isError=true (no panic).
- [ ] unknown WARNING code passes through as "<code> (non-fatal)" (no panic).

## Tests (`internal/shim/translate_test.go`)
Table-driven over every code; assert exact prose + isError. Pure, no I/O. Port
`test_plain_ok_*`, `test_warning_rides_along`, `test_edit_conflict_*`, the per-code message
tests, `test_unknown_error_code_*`, `test_unknown_warning_passes_through`.
