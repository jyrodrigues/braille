"""braille-mcp: the VM-side stdio MCP shim.

This is the thin end of the wire contract (PROTOCOL.md). It owns **no** tool logic:

- `list_tools` re-fetches the live manifest from braille-server on *every* call (so a
  `:BrailleTools` toggle on the host takes effect immediately) and exposes the enabled
  tools to Claude. When the host is unreachable or no NeoVim instance is connected, it
  exposes a single diagnostic tool (`braille_status`) instead, so the failure is visible
  the moment Claude tries to act.
- `call_tool` forwards `{tool, args}` to the server and translates the response envelope
  — especially every error/warning code in §5 — into clear Claude-facing prose.

The translation (`render_envelope`) is a pure function so it can be unit-tested without a
running MCP loop or a network.
"""

from __future__ import annotations

import logging
import sys
from typing import Tuple

import anyio
import mcp.server.stdio as stdio_transport
import mcp.types as types
from mcp.server.lowlevel import Server

from .client import BrailleClient, Config, ServerUnreachable

logger = logging.getLogger("braille_mcp")

# Name of the synthetic diagnostic tool surfaced when Braille is unavailable. It is the
# one tool the shim "owns": it carries no display capability, only connection state.
DIAGNOSTIC_TOOL = "braille_status"
_EMPTY_SCHEMA = {"type": "object", "properties": {}, "additionalProperties": False}

# Fatal error codes (PROTOCOL.md §5.3) → Claude-facing prose. `.format` is fed host/port/
# tool, and ignores placeholders a given message doesn't use.
ERROR_TEXT = {
    "server_unreachable": (
        "The braille server is not reachable at {host}:{port}. "
        "Is the daemon running and the port open from the VM?"
    ),
    "no_active_instance": (
        "No NeoVim instance is currently connected. Ask the user to run :Braille in "
        "the instance they want you to control."
    ),
    "tool_disabled": 'The user has disabled the "{tool}" tool in NeoVim.',
    "tool_unknown": 'Unknown tool "{tool}".',
    "path_escape": (
        "Path is outside the NeoVim project root; only root-relative paths are allowed."
    ),
    "bad_request": (
        'The braille server rejected the "{tool}" request as malformed (bad_request).'
    ),
    "internal_error": "The braille server hit an internal error.",
}

# Warning codes (PROTOCOL.md §5.4) → prose. Unknown codes are passed through verbatim so
# new warnings degrade to a generic note rather than being swallowed.
WARNING_TEXT = {
    "selection_exceeds_window": (
        "the intended span is taller than the NeoVim window, so the user cannot see all "
        "of it at once"
    ),
}


def _json_block(value) -> str:
    import json

    return "```json\n" + json.dumps(value, indent=2, ensure_ascii=False) + "\n```"


def _render_warnings(warnings) -> str:
    notes = [WARNING_TEXT.get(code, f"{code} (non-fatal)") for code in warnings]
    return "Note: " + "; ".join(notes) + "."


def render_envelope(envelope: dict, *, tool: str, host: str, port: int) -> Tuple[str, bool]:
    """Translate a `/call` envelope into `(text, is_error)` for Claude.

    `envelope` is the standard `{ok, result, warnings, error}` (PROTOCOL.md §5.1), or the
    shim-synthesized `server_unreachable` envelope. Returns the prose Claude sees and
    whether to mark the MCP result as an error.
    """
    error = envelope.get("error")
    warnings = envelope.get("warnings") or []
    result = envelope.get("result")

    # Success — possibly carrying non-fatal warnings.
    if error is None:
        parts = []
        if warnings:
            parts.append(_render_warnings(warnings))
        parts.append(f"Braille `{tool}` succeeded. Current NeoVim state:")
        parts.append(_json_block(result))
        return "\n\n".join(parts), False

    # edit_conflict is "success-shaped": the buffer has unsaved edits and Braille
    # deliberately refused to clobber them. Show the diff and tell Claude to ask first.
    if error == "edit_conflict":
        diff = None
        if isinstance(result, dict):
            diff = result.get("unsaved_diff")
        text = (
            "The buffer has unsaved user edits, so Braille did not reload it (it never "
            "silently discards in-progress work). Show the user this diff and ask before "
            "retrying with force=true, which discards their unsaved edits:\n\n"
            "```diff\n" + (diff or "(no diff available)") + "\n```"
        )
        return text, False

    # Other fatal codes.
    template = ERROR_TEXT.get(error)
    if template is None:
        return f'Braille returned an unexpected error code "{error}".', True
    return template.format(tool=tool, host=host, port=port), True


async def fetch_tools(client: BrailleClient) -> list:
    """Build the MCP tool list from the live manifest.

    Connected → the enabled tools the plugin advertises. Unreachable or no active
    instance → a single diagnostic tool whose description already states the problem, so
    Claude can call it to re-check after the user fixes things.
    """
    cfg = client.config
    try:
        manifest = await client.fetch_manifest()
    except ServerUnreachable:
        return [_diagnostic_tool(_unreachable_reason(cfg))]

    if not manifest.get("connected"):
        return [_diagnostic_tool(_no_instance_reason())]

    tools = []
    for desc in manifest.get("tools", []):
        if not desc.get("enabled", True):
            continue  # disabled tools are hidden; a stale call still yields tool_disabled
        name = desc.get("name")
        if not name:
            continue
        tools.append(
            types.Tool(
                name=name,
                description=desc.get("description") or "",
                inputSchema=desc.get("input_schema") or {"type": "object"},
            )
        )
    if not tools:
        # Connected but nothing enabled (get_state is meant to be unlockable, so this is
        # unexpected) — still give Claude the diagnostic so the state is explainable.
        return [_diagnostic_tool(_no_instance_reason())]
    return tools


def _unreachable_reason(cfg: Config) -> str:
    return ERROR_TEXT["server_unreachable"].format(host=cfg.host, port=cfg.port)


def _no_instance_reason() -> str:
    return ERROR_TEXT["no_active_instance"]


def _diagnostic_tool(reason: str) -> types.Tool:
    return types.Tool(
        name=DIAGNOSTIC_TOOL,
        description=(
            "Braille is currently unavailable: " + reason + " Call this tool to re-check "
            "the connection after the daemon is started or :Braille is run."
        ),
        inputSchema=_EMPTY_SCHEMA,
    )


async def diagnose(client: BrailleClient) -> Tuple[str, bool]:
    """Re-probe the host and report connection state (the `braille_status` handler)."""
    cfg = client.config
    try:
        manifest = await client.fetch_manifest()
    except ServerUnreachable:
        return _unreachable_reason(cfg), False
    if not manifest.get("connected"):
        return _no_instance_reason(), False
    names = [
        t.get("name")
        for t in manifest.get("tools", [])
        if t.get("enabled", True) and t.get("name")
    ]
    listed = ", ".join(names) if names else "(none enabled)"
    return (
        "Braille is connected. Available tools: " + listed + ". They appear in your tool "
        "list on the next refresh.",
        False,
    )


async def dispatch(client: BrailleClient, name: str, arguments: dict) -> Tuple[str, bool]:
    """Forward one tool call and translate the result."""
    if name == DIAGNOSTIC_TOOL:
        return await diagnose(client)
    cfg = client.config
    try:
        envelope = await client.call(name, arguments)
    except ServerUnreachable:
        envelope = {"ok": False, "result": None, "warnings": [], "error": "server_unreachable"}
    return render_envelope(envelope, tool=name, host=cfg.host, port=cfg.port)


def build_server(client: BrailleClient) -> Server:
    """Wire the MCP handlers onto a low-level Server.

    `validate_input=False`: the plugin is the single source of truth for schemas, so the
    shim forwards arguments untouched rather than duplicating validation.
    """
    from . import __version__

    server: Server = Server("braille", version=__version__)

    @server.list_tools()
    async def _list_tools():
        return await fetch_tools(client)

    @server.call_tool(validate_input=False)
    async def _call_tool(name: str, arguments: dict):
        text, is_error = await dispatch(client, name, arguments or {})
        return types.CallToolResult(
            content=[types.TextContent(type="text", text=text)], isError=is_error
        )

    return server


async def _serve(client: BrailleClient) -> None:
    server = build_server(client)
    try:
        async with stdio_transport.stdio_server() as (read_stream, write_stream):
            await server.run(read_stream, write_stream, server.create_initialization_options())
    finally:
        await client.aclose()


def main() -> None:
    """Console entry point (`braille-mcp`)."""
    # Logs MUST go to stderr: stdout is the MCP stdio transport.
    logging.basicConfig(
        level=logging.INFO,
        stream=sys.stderr,
        format="%(asctime)s %(levelname)s %(name)s: %(message)s",
    )
    cfg = Config.from_env()
    logger.info("braille-mcp starting; forwarding to %s", cfg.base_url)
    client = BrailleClient(cfg)
    anyio.run(_serve, client)


if __name__ == "__main__":
    main()
