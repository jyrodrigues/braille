"""Tests for the braille-mcp shim against a stub braille-server.

The stub is an `httpx.MockTransport` handler emulating `/tools` and `/call` — no real
socket, no daemon. It lets us drive every branch of the envelope taxonomy (PROTOCOL.md
§5) and assert the exact Claude-facing prose, plus the unreachable case (the handler
raises `httpx.ConnectError`).

Run: `uv run pytest` from `mcp/`.
"""

from __future__ import annotations

import json

import anyio
import httpx
import pytest

from braille_mcp.client import BrailleClient, Config, ServerUnreachable
from braille_mcp.server import (
    DIAGNOSTIC_TOOL,
    dispatch,
    fetch_tools,
    render_envelope,
)

CFG = Config(host="10.0.2.2", port=8801)

# A representative manifest: get_state always-on, goto enabled, reload disabled.
MANIFEST = {
    "connected": True,
    "tools": [
        {
            "name": "get_state",
            "description": "Return what the user currently sees in NeoVim.",
            "input_schema": {"type": "object", "properties": {}, "additionalProperties": False},
            "enabled": True,
        },
        {
            "name": "goto",
            "description": "Open + position the viewport at a line.",
            "input_schema": {"type": "object", "properties": {"line_start": {"type": "integer"}}},
            "enabled": True,
        },
        {
            "name": "reload",
            "description": "Re-read a buffer from disk.",
            "input_schema": {"type": "object"},
            "enabled": False,
        },
    ],
}

STATE = {
    "root": "/home/me/projects/braille",
    "file": "src/main.py",
    "cursor": {"line": 42, "col": 0},
    "visible_range": [33, 80],
    "modified": False,
}


def make_client(handler, config=CFG) -> BrailleClient:
    transport = httpx.MockTransport(handler)
    http = httpx.AsyncClient(base_url=config.base_url, transport=transport)
    return BrailleClient(config, client=http)


def server_handler(request: httpx.Request) -> httpx.Response:
    """Emulate braille-server: branch on path, and on tool name for /call."""
    if request.url.path == "/tools":
        return httpx.Response(200, json=MANIFEST)
    if request.url.path == "/call":
        body = json.loads(request.content)
        tool = body["tool"]
        envelopes = {
            "get_state": {"ok": True, "result": STATE, "warnings": [], "error": None},
            "goto": {
                "ok": True,
                "result": STATE,
                "warnings": ["selection_exceeds_window"],
                "error": None,
            },
            "reload": {
                "ok": False,
                "result": {"unsaved_diff": "--- a/src/main.py\n+++ b/src/main.py\n-old\n+new\n"},
                "warnings": [],
                "error": "edit_conflict",
            },
            "disabled_tool": {"ok": False, "result": None, "warnings": [], "error": "tool_disabled"},
            "nope": {"ok": False, "result": None, "warnings": [], "error": "tool_unknown"},
            "escape": {"ok": False, "result": None, "warnings": [], "error": "path_escape"},
            "no_inst": {"ok": False, "result": None, "warnings": [], "error": "no_active_instance"},
        }
        env = envelopes.get(tool, {"ok": False, "result": None, "warnings": [], "error": "internal_error"})
        return httpx.Response(200, json=env)
    return httpx.Response(404, json={"ok": False, "error": "not_found"})


def unreachable_handler(request: httpx.Request) -> httpx.Response:
    raise httpx.ConnectError("Connection refused", request=request)


# ── list_tools ────────────────────────────────────────────────────────────────


def test_list_tools_exposes_full_catalog_including_disabled():
    """Stable list: disabled tools are NOT dropped, so the name set never flaps."""

    async def run():
        client = make_client(server_handler)
        try:
            return await fetch_tools(client)
        finally:
            await client.aclose()

    tools = anyio.run(run)
    names = [t.name for t in tools]
    assert names == ["get_state", "goto", "reload"]  # reload disabled but still present
    state = next(t for t in tools if t.name == "get_state")
    assert state.description == "Return what the user currently sees in NeoVim."  # unchanged
    assert state.inputSchema["additionalProperties"] is False


def test_disabled_tool_is_present_with_marker():
    """The disabled tool keeps its name/schema; only its description gains the marker."""

    async def run():
        client = make_client(server_handler)
        try:
            return await fetch_tools(client)
        finally:
            await client.aclose()

    tools = anyio.run(run)
    reload = next(t for t in tools if t.name == "reload")
    assert reload.description.startswith("Re-read a buffer from disk.")  # original kept
    assert "DISABLED by the user in NeoVim" in reload.description
    assert "tool_disabled" in reload.description


def test_tool_name_set_is_stable_across_toggle():
    """Toggling a tool off changes only its description, never the set of names."""

    def all_enabled(request):
        manifest = json.loads(json.dumps(MANIFEST))  # deep copy
        for t in manifest["tools"]:
            t["enabled"] = True
        return httpx.Response(200, json=manifest)

    async def names_for(handler):
        client = make_client(handler)
        try:
            tools = await fetch_tools(client)
            return [t.name for t in tools]
        finally:
            await client.aclose()

    enabled_names = anyio.run(lambda: names_for(all_enabled))
    toggled_names = anyio.run(lambda: names_for(server_handler))  # reload disabled
    assert enabled_names == toggled_names


def test_list_tools_disconnected_yields_diagnostic():
    def disconnected(request):
        return httpx.Response(200, json={"connected": False, "tools": []})

    async def run():
        client = make_client(disconnected)
        try:
            return await fetch_tools(client)
        finally:
            await client.aclose()

    tools = anyio.run(run)
    assert len(tools) == 1
    assert tools[0].name == DIAGNOSTIC_TOOL
    assert "No NeoVim instance is currently connected" in tools[0].description


def test_list_tools_unreachable_yields_diagnostic():
    async def run():
        client = make_client(unreachable_handler)
        try:
            return await fetch_tools(client)
        finally:
            await client.aclose()

    tools = anyio.run(run)
    assert len(tools) == 1
    assert tools[0].name == DIAGNOSTIC_TOOL
    assert "10.0.2.2:8801" in tools[0].description


# ── call_tool translation (each taxonomy branch) ──────────────────────────────


def _dispatch(handler, tool, args=None):
    async def run():
        client = make_client(handler)
        try:
            return await dispatch(client, tool, args or {})
        finally:
            await client.aclose()

    return anyio.run(run)


def test_plain_ok_returns_state():
    text, is_error = _dispatch(server_handler, "get_state")
    assert is_error is False
    assert "succeeded" in text
    assert '"file": "src/main.py"' in text  # state payload rendered as JSON


def test_warning_rides_along_with_success():
    text, is_error = _dispatch(server_handler, "goto", {"line_start": 42})
    assert is_error is False
    assert "taller than the NeoVim window" in text
    assert '"root"' in text  # the result is still present alongside the warning


def test_edit_conflict_is_success_shaped_with_diff():
    text, is_error = _dispatch(server_handler, "reload")
    assert is_error is False  # success-shaped, not an error
    assert "unsaved" in text.lower()
    assert "force=true" in text
    assert "+new" in text  # the diff rides along


def test_tool_disabled_message():
    text, is_error = _dispatch(server_handler, "disabled_tool")
    assert is_error is True
    assert text == 'The user has disabled the "disabled_tool" tool in NeoVim.'


def test_tool_unknown_message():
    text, is_error = _dispatch(server_handler, "nope")
    assert is_error is True
    assert text == 'Unknown tool "nope".'


def test_path_escape_message():
    text, is_error = _dispatch(server_handler, "escape")
    assert is_error is True
    assert text == "Path is outside the NeoVim project root; only root-relative paths are allowed."


def test_no_active_instance_message():
    text, is_error = _dispatch(server_handler, "no_inst")
    assert is_error is True
    assert text == (
        "No NeoVim instance is currently connected. Ask the user to run :Braille in "
        "the instance they want you to control."
    )


def test_server_unreachable_does_not_crash():
    text, is_error = _dispatch(unreachable_handler, "get_state")
    assert is_error is True
    assert text == (
        "The braille server is not reachable at 10.0.2.2:8801. "
        "Is the daemon running and the port open from the VM?"
    )


def test_unknown_error_code_is_generic_not_crash():
    text, is_error = _dispatch(server_handler, "something_weird")  # → internal_error stub
    assert is_error is True
    assert "internal error" in text.lower()


def test_diagnostic_tool_call_reports_state_when_connected():
    text, is_error = _dispatch(server_handler, DIAGNOSTIC_TOOL)
    assert is_error is False
    assert "connected" in text.lower()
    assert "get_state" in text and "goto" in text


# ── render_envelope unit (unknown warning passthrough) ────────────────────────


def test_unknown_warning_passes_through():
    env = {"ok": True, "result": STATE, "warnings": ["brand_new_warning"], "error": None}
    text, is_error = render_envelope(env, tool="goto", host="h", port=1)
    assert is_error is False
    assert "brand_new_warning" in text


# ── config ────────────────────────────────────────────────────────────────────


def test_config_from_env_defaults():
    cfg = Config.from_env({})
    assert cfg.host == "127.0.0.1"
    assert cfg.port == 8801
    assert cfg.base_url == "http://127.0.0.1:8801"


def test_config_from_env_overrides_and_bad_port():
    cfg = Config.from_env({"BRAILLE_HOST": "10.0.2.2", "BRAILLE_PORT": "9000"})
    assert cfg.base_url == "http://10.0.2.2:9000"
    bad = Config.from_env({"BRAILLE_PORT": "not-a-number"})
    assert bad.port == 8801  # falls back, never crashes


if __name__ == "__main__":
    raise SystemExit(pytest.main([__file__, "-v"]))
