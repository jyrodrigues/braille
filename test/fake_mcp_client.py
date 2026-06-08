#!/usr/bin/env python3
"""fake_mcp_client.py — a tiny MCP stdio client that drives braille-mcp end-to-end.

This stands in for Claude. It launches `braille-mcp` as a subprocess (exactly as the VM
would), performs the *real* MCP handshake over stdio, runs one operation, prints the
result as a single JSON line to stdout, and exits. That proves the whole wire — fake
client → braille-mcp (stdio/MCP) → HTTP → braille-server → pynvim → nvim + braille.nvim —
not just the HTTP hop.

It owns no Braille logic; it is pure MCP plumbing plus a convenience: on a successful
`call` it extracts the ```json state block braille-mcp embeds (PROTOCOL.md §6.0) and
returns it parsed as `state`, so shell callers can assert on `root`/`file`/`cursor`
without re-parsing prose.

Usage
-----
    fake_mcp_client.py list-tools
        → {"tools": [{"name": ..., "description": ...}, ...], "count": N}

    fake_mcp_client.py call <tool> [<json-args>]
        → {"text": "<Claude-facing prose>", "isError": <bool>, "state": <obj|null>}

Config
------
`BRAILLE_HOST` / `BRAILLE_PORT` are read from the environment by braille-mcp (PROTOCOL.md
§3); set them in the caller's env. The braille-mcp command defaults to
`<this-python> -m braille_mcp.server` so the client and shim share an interpreter/venv;
override with `BRAILLE_MCP_CMD` (a shell-split command line) to point at the installed
`braille-mcp` console script instead.
"""

from __future__ import annotations

import json
import os
import re
import shlex
import sys
from typing import List, Optional

import anyio
from mcp import ClientSession, StdioServerParameters
from mcp.client.stdio import stdio_client

# Matches the ```json … ``` fence braille-mcp wraps the state object in on success.
_JSON_BLOCK = re.compile(r"```json\s*\n(.*?)\n```", re.DOTALL)


def _mcp_params() -> StdioServerParameters:
    """How to spawn braille-mcp. Defaults to `-m braille_mcp.server` on this interpreter."""
    override = os.environ.get("BRAILLE_MCP_CMD")
    if override:
        parts = shlex.split(override)
        command, args = parts[0], parts[1:]
    else:
        command, args = sys.executable, ["-m", "braille_mcp.server"]
    # Forward the whole env so BRAILLE_HOST/BRAILLE_PORT reach the shim.
    return StdioServerParameters(command=command, args=args, env=dict(os.environ))


def _extract_state(text: str) -> Optional[dict]:
    """Pull the embedded ```json state block out of a success message, or None."""
    match = _JSON_BLOCK.search(text)
    if not match:
        return None
    try:
        return json.loads(match.group(1))
    except ValueError:
        return None


async def _run(op: str, rest: List[str]) -> int:
    params = _mcp_params()
    async with stdio_client(params) as (read, write):
        async with ClientSession(read, write) as session:
            await session.initialize()

            if op == "list-tools":
                result = await session.list_tools()
                tools = [
                    {"name": t.name, "description": t.description} for t in result.tools
                ]
                print(json.dumps({"tools": tools, "count": len(tools)}))
                return 0

            if op == "call":
                if not rest:
                    print(json.dumps({"error": "call requires a tool name"}))
                    return 2
                tool = rest[0]
                raw_args = rest[1] if len(rest) > 1 and rest[1] else "{}"
                try:
                    arguments = json.loads(raw_args)
                except ValueError as exc:
                    print(json.dumps({"error": f"bad json args: {exc}"}))
                    return 2
                result = await session.call_tool(tool, arguments)
                text = "\n".join(
                    c.text for c in result.content if getattr(c, "type", None) == "text"
                )
                print(
                    json.dumps(
                        {
                            "text": text,
                            "isError": bool(result.isError),
                            "state": _extract_state(text),
                        }
                    )
                )
                return 0

            print(json.dumps({"error": f"unknown op {op!r}"}))
            return 2


def main() -> int:
    if len(sys.argv) < 2:
        print(
            json.dumps(
                {"error": "usage: fake_mcp_client.py list-tools | call <tool> [json-args]"}
            )
        )
        return 2
    return anyio.run(_run, sys.argv[1], sys.argv[2:])


if __name__ == "__main__":
    sys.exit(main())
