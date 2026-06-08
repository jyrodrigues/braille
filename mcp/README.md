# braille-mcp

VM-side stdio MCP shim for Braille. Exposes curated MCP tools to Claude, re-fetches the
live manifest over HTTP on every `list_tools`, forwards `call_tool` to `braille-server`,
and translates the response envelope (especially the error/warning taxonomy) into clear
Claude-facing prose. Owns no tool logic.

Implements the VM side of the wire contract in [`../PROTOCOL.md`](../PROTOCOL.md).
Configured by `BRAILLE_HOST` (host gateway IP from inside the VM) and `BRAILLE_PORT`
(default `8801`) — see [§3](../PROTOCOL.md#3-configuration--environment).

Skeleton only at this stage; implementation lands in `braille_mcp/server.py`.

```sh
BRAILLE_HOST=10.0.2.2 BRAILLE_PORT=8801 uv run braille-mcp
```
