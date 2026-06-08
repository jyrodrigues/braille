"""braille-mcp: stdio MCP shim (VM-side) for Braille.

Implements the VM side of the wire contract in ../PROTOCOL.md. Re-fetches the live
manifest over HTTP on every list_tools, forwards call_tool to braille-server, and
translates the response envelope (esp. the error/warning taxonomy) into Claude-facing
prose. Owns no tool logic. This is a skeleton; the implementation lands in `server.py`.
"""

__version__ = "0.1.0"
