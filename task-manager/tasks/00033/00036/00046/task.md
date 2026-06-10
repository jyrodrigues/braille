---
id: "00046"
title: 'braille-mcp: MCP server wiring with Go SDK — dynamic tools, stdio, main (internal/shim/mcp.go + cmd/braille-mcp)'
state: done
priority: 1
parent: "00036"
blocked-by:
    - "00044"
    - "00045"
domains:
    - braille-architecture
files:
    - internal/shim/mcp.go
    - internal/shim/mcp_test.go
    - cmd/braille-mcp/main.go
    - mcp/braille_mcp/server.py
    - PROTOCOL.md
history:
    - at: 2026-06-10T03:49:05.015421573-03:00
      commit: 3c3dd1c
      change:
        - created
      editor: ff38ed9a-a22a-401d-88da-2e44ca7caa56
    - at: 2026-06-10T04:16:44.088265959-03:00
      commit: 869c7d6
      change:
        - claimed
      editor: c024bb66-792a-4650-8f34-f5cbde41ed01
    - at: 2026-06-10T04:24:54.273522985-03:00
      commit: 26a56a0
      change:
        - state:done
      editor: c024bb66-792a-4650-8f34-f5cbde41ed01
completion-summary: |-
    Wired internal/shim onto the official Go MCP SDK (github.com/modelcontextprotocol/go-sdk v1.6.1) using approach A (receiving middleware), per the findings doc's recommendation. BuildServer registers one AddReceivingMiddleware that intercepts tools/list (returns the live catalog via fetchTools) and tools/call (forwards any name via dispatch), passing initialize/ping/etc through to the SDK defaults. Serve runs it over &mcp.StdioTransport{}. Ported server.py's fetch_tools/diagnose/dispatch/build_server/main into internal/shim/mcp.go; cmd/braille-mcp/main.go reads config.FromEnv, builds the client, pins log output to stderr (stdout is the transport), and serves.

    Key implementation notes / divergences from the body:
    - Capability advertisement: since we register NO static tools (catalog is computed live in middleware), the server wouldn't infer the 'tools' capability — set ServerOptions{HasTools:true} so initialize advertises it. This is the one non-obvious bit the body didn't mention.
    - Middleware fully synthesizes both responses and never calls next for tools/list|tools/call, so the SDK's built-in unknown-tool check never fires (we forward arbitrary names, invariant #1). No AddTool/RemoveTools, so no list_changed notifications and the visible name set stays stable across toggles (the key regression).
    - Version: added an exported package var shim.Version (default 'dev'); main propagates its -X main.version into it so the MCP Implementation advertises a real version.
    - go.mod: pulling the SDK auto-bumped the go directive 1.23 -> 1.25.0 (the SDK requires go>=1.25); builds/tests fine on the installed toolchain. New direct dep + 7 indirect, go.sum updated, go mod tidy clean.

    Tests (internal/shim/mcp_test.go, 17 cases, all green): full-catalog-incl-disabled, disabled-keeps-name-gains-marker, NAME-SET-STABLE-ACROSS-TOGGLE, disconnected/unreachable/empty -> sole braille_status diagnostic, dispatch forwards+renders, args-forwarded-untouched, server-unreachable-no-crash, braille_status reports state (connected lists only enabled tools; unreachable reports reason), and TWO end-to-end tests that connect a real MCP client to BuildServer over mcp.NewInMemoryTransports() and exercise ListTools + CallTool (proves capability advertisement + middleware interception, not just helpers in isolation). Render-copy assertions stay in translate_test.go (M2). stdout-only-protocol is structurally guaranteed (only writes are log->stderr and the transport) rather than asserted. Full-stdio handshake test left to Phase 4/T1 as the body allows.
---
Wire the VM-side stdio MCP shim onto the official Go MCP SDK
(`github.com/modelcontextprotocol/go-sdk/mcp`, v1.6.x), using the M1 HTTP client and M2
translation. Port the non-pure parts of `mcp/braille_mcp/server.py` (`fetch_tools`, `diagnose`,
`dispatch`, `build_server`, `main`). Read the source + `task-manager/tasks/00021/00030/
go-migration-findings.md` (esp. Step 1 — the SDK's dynamic-tools mechanisms). Owns NO tool logic
(invariant #1).

## Dynamic tool list — RECOMMENDED approach (A): receiving middleware
The shim must, on EVERY `tools/list`, re-fetch the live manifest (so `:BrailleTools` toggles
show immediately) and expose a STABLE full catalog; and on `tools/call`, forward ANY tool name.
Use `Server.AddReceivingMiddleware` to intercept `"tools/list"` (return the computed list) and
`"tools/call"` (forward). Alternative: a reconcile loop with `AddTool`/`RemoveTools` — but that
CHANGES the visible name set on toggle, which our policy forbids; prefer middleware. If middleware
cannot cleanly synthesize the `tools/list` response in the installed SDK version, fall back to a
single catch-all raw `ToolHandler` (`*CallToolParamsRaw`, `json.RawMessage` args) plus a
reconcile that preserves names; document whichever path you took in the summary.

## fetch_tools policy (PROTOCOL.md §4.4 — port EXACTLY)
- Connected: expose the FULL catalog — every tool, enabled or not. A disabled tool stays in the
  list with its NAME UNCHANGED; only append `DisabledMarker` (from M2) to its description.
  Keeping the name set constant across toggles avoids busting the LLM prompt cache.
- Unreachable -> a single diagnostic tool `braille_status` whose description states the problem.
- Connected but empty manifest -> also the diagnostic tool (unexpected; get_state is unlockable).
- No active instance (`connected:false`) -> the diagnostic tool.

## call_tool dispatch (port `dispatch` + `diagnose`)
- Name `braille_status` -> `diagnose`: re-probe; report unreachable / no-instance / "connected,
  available tools: ..." Always isError=false.
- Otherwise -> `client.Call(tool, args)`; on `ErrServerUnreachable` synthesize the
  `server_unreachable` envelope; then `RenderEnvelope` (M2) -> `CallToolResult{ Content:
  [TextContent{text}], IsError: isError }`. Forward args untouched (validate_input=false — the
  plugin is the schema authority).

## Server + main
```go
func BuildServer(client *Client) *mcp.Server   // wires list_tools + call_tool handlers/middleware
func Serve(ctx context.Context, client *Client) error // stdio transport until disconnect
```
- `cmd/braille-mcp/main.go`: read `config.FromEnv()`, build the client, log to STDERR ONLY
  (stdout is the MCP stdio transport — critical), `Serve`.
- Server name `"braille"`, version from a package var.

## Acceptance criteria (mirror mcp/tests/test_shim.py list/dispatch paths)
- [ ] list_tools exposes the full catalog INCLUDING disabled tools; a disabled tool is present
      with the marker appended (not dropped).
- [ ] the tool NAME SET is stable across an enabled->disabled toggle (the key regression).
- [ ] disconnected / unreachable -> a single `braille_status` diagnostic tool.
- [ ] call to `braille_status` reports state when connected; a normal call forwards + renders;
      server-unreachable does not crash the loop.
- [ ] stdout carries only MCP protocol bytes; all logs go to stderr.

## Tests (`internal/shim/mcp_test.go`)
Drive `fetch_tools`/`dispatch` with a fake `Client` (inject canned manifests/envelopes — reuse
M1's fake transport). Assert the tool-name-stability and disabled-marker behavior directly. A
full end-to-end stdio handshake test is optional here (covered in Phase 4 / T1).
