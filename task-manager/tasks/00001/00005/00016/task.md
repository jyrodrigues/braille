---
id: "00016"
title: 'MCP shim: stdio server reflecting live manifest, forwarding calls'
state: in-progress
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
