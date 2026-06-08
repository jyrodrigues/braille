---
id: "00016"
title: 'MCP shim: stdio server reflecting live manifest, forwarding calls'
state: done
priority: 2
parent: "00005"
blocked-by:
    - "00007"
domains:
    - braille-architecture
files:
    - mcp/braille_mcp/__init__.py
    - mcp/braille_mcp/server.py
    - mcp/braille_mcp/client.py
    - mcp/pyproject.toml
history:
    - at: 2026-06-07T21:40:07.263002581-03:00
      commit: e4f637f
      change:
        - created
      editor: 74391f6c-6f06-47dd-a682-65c318b8aea2
    - at: 2026-06-07T21:48:23.893038486-03:00
      commit: fcde939
      change:
        - domains
      editor: 74391f6c-6f06-47dd-a682-65c318b8aea2
    - at: 2026-06-07T21:55:11.735791007-03:00
      commit: 3ecf2e1
      change:
        - claimed
      editor: 83890cf1-b982-4ec0-830b-06bfb6f331a2
    - at: 2026-06-07T22:02:01.186707433-03:00
      commit: 506cc14
      change:
        - state:done
      editor: 83890cf1-b982-4ec0-830b-06bfb6f331a2
completion-summary: 'Implemented the thin VM-side MCP shim. client.py: httpx wrapper over GET /tools and POST /call with Config.from_env (BRAILLE_HOST/PORT, default 127.0.0.1:8801) and a ServerUnreachable exception for transport faults. server.py: low-level mcp.Server over stdio — list_tools re-fetches the live manifest every call and exposes only ENABLED tools (validate_input=False so the plugin stays the single schema authority); call_tool forwards and render_envelope() translates every §5 code into Claude-facing prose (server_unreachable/no_active_instance/tool_disabled/tool_unknown/path_escape, edit_conflict rendered success-shaped with the unsaved_diff + force=true guidance, warnings ride along with successes, unknown warning/error codes degrade gracefully). 16 pytest tests pass against an httpx.MockTransport stub; a full stdio E2E (mcp ClientSession ↔ real stub HTTP server) confirms the protocol wiring. README documents the Claude Code registration snippet (CLI + .mcp.json, command=braille-mcp). DIVERGENCES: (1) chose the ''single informational tool'' option over an empty list when disconnected — a synthetic braille_status tool whose description states the problem and whose call re-probes, so the failure is visible ''when Claude tries to act'' per the task. (2) Disabled tools are hidden from list_tools (per PROTOCOL §4.4 ''MCP decides''); the tool_disabled message still covers the stale/race call path. (3) Added bad_request/internal_error prose from PROTOCOL §5.3 beyond the codes the task listed. (4) Committed uv.lock pinning the verified mcp==1.27.2/httpx==0.28.1 + added a dev dep group and mcp/.gitignore.'
---
Implement the in-VM MCP server per PROTOCOL.md. It is a THIN shim: it owns no tool definitions — it reflects whatever the host plugin advertises and forwards calls over HTTP. Python, `mcp` SDK (stdio transport), `httpx` for HTTP. Provide a `braille-mcp` console entry point.

## Config
- `BRAILLE_HOST` (the host's gateway IP as seen from inside the VM), `BRAILLE_PORT` (default 8801). Base URL `http://{host}:{port}`.

## list_tools
- GET /tools from the server. Map each advertised tool `{name, description, input_schema}` to an MCP `Tool`. If `connected:false` or the request fails, return an empty tool list (or a single informational tool) — and ensure the failure is visible to Claude when it tries to act (see below). Re-fetch on every list_tools so nvim-side toggles reflect live.

## call_tool
- POST /call `{tool, args}`. Translate the envelope into Claude-facing text:
  - transport failure / connection refused -> 'The braille server is not reachable at {host}:{port}. Is the daemon running and the port open from the VM?' (`server_unreachable`).
  - `no_active_instance` -> 'No NeoVim instance is currently connected. Ask the user to run :Braille in the instance they want you to control.'
  - `tool_disabled` -> 'The user has disabled the "{tool}" tool in NeoVim.'
  - `tool_unknown` -> 'Unknown tool "{tool}".'
  - `path_escape` -> 'Path is outside the NeoVim project root; only root-relative paths are allowed.'
  - `edit_conflict` -> success-shaped but explain: the buffer has unsaved user edits; include the unsaved_diff and tell Claude to ask the user before using reload force=true.
  - ok with `warnings` (e.g. selection_exceeds_window) -> include the warning text alongside the result so Claude knows the user can't see the whole intended span.
  - plain ok -> return the result (e.g. the state payload) as readable text/JSON.

## Acceptance
- Against a stub HTTP server emulating /tools and /call: list_tools returns the advertised tools; each error envelope produces the correct Claude-facing message; a disabled tool is reported clearly; warnings ride along with successful results.
- Misconfigured host/port yields the `server_unreachable` message, not a crash.
- Document the Claude Code MCP registration snippet (command = `braille-mcp`, env BRAILLE_HOST/BRAILLE_PORT) — used by the integration/docs task.
