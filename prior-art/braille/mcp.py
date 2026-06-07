"""MCP server for tmux and neovim control."""

import asyncio
import json

from mcp.server import Server
from mcp.server.stdio import stdio_server
from mcp.types import TextContent, Tool

from . import nvim, state, tmux

app = Server("braille")


@app.list_tools()
async def list_tools() -> list[Tool]:
    """List all available braille tools."""
    return [
        Tool(
            name="get_tmux_state",
            description="Get full tmux/nvim environment state including caller's current session. Returns all tmux sessions, windows, panes, and nvim instances with correlations.",
            inputSchema={
                "type": "object",
                "properties": {
                    "caller_pid": {
                        "type": "integer",
                        "description": "Caller's PPID for session detection (use $PPID from shell)",
                    }
                },
                "required": ["caller_pid"],
            },
        ),
        Tool(
            name="get_nvim_view",
            description="Get detailed view of a specific nvim instance: current file, cursor position, visible line range, tabs, buffers.",
            inputSchema={
                "type": "object",
                "properties": {
                    "socket": {
                        "type": "string",
                        "description": "Nvim socket path (from get_tmux_state)",
                    }
                },
                "required": ["socket"],
            },
        ),
        Tool(
            name="tmux_navigate",
            description="Focus a tmux session/window/pane. Session is required, window and pane are optional.",
            inputSchema={
                "type": "object",
                "properties": {
                    "session": {
                        "type": "string",
                        "description": "Session name (required)",
                    },
                    "window": {
                        "type": "integer",
                        "description": "Window index (optional)",
                    },
                    "pane": {
                        "type": "integer",
                        "description": "Pane index (optional)",
                    },
                },
                "required": ["session"],
            },
        ),
        Tool(
            name="nvim_navigate",
            description="Navigate nvim to file/lines. Opens file in current tab, positions line 10 from top, flashes the range, and enters visual line mode at line_start.",
            inputSchema={
                "type": "object",
                "properties": {
                    "socket": {
                        "type": "string",
                        "description": "Nvim socket path",
                    },
                    "file": {
                        "type": "string",
                        "description": "Absolute file path to open (optional)",
                    },
                    "line_start": {
                        "type": "integer",
                        "description": "Line to navigate to (optional)",
                    },
                    "line_end": {
                        "type": "integer",
                        "description": "End of line range for flashing (optional, defaults to line_start)",
                    },
                },
                "required": ["socket"],
            },
        ),
        # Tool(
        #     name="nvim_remote_expr",
        #     description="Execute a VimScript expression in nvim and return the result. Low-level tool for custom nvim queries.",
        #     inputSchema={
        #         "type": "object",
        #         "properties": {
        #             "socket": {
        #                 "type": "string",
        #                 "description": "Nvim socket path",
        #             },
        #             "expr": {
        #                 "type": "string",
        #                 "description": "VimScript expression to evaluate",
        #             },
        #         },
        #         "required": ["socket", "expr"],
        #     },
        # ),
        # Tool(
        #     name="nvim_remote_send",
        #     description="Send raw key sequences to nvim instance. Low-level tool for custom nvim commands.",
        #     inputSchema={
        #         "type": "object",
        #         "properties": {
        #             "socket": {
        #                 "type": "string",
        #                 "description": "Nvim socket path",
        #             },
        #             "keys": {
        #                 "type": "string",
        #                 "description": "Key sequence to send (e.g., '<C-\\\\><C-n>:q<CR>')",
        #             },
        #         },
        #         "required": ["socket", "keys"],
        #     },
        # ),
    ]


@app.call_tool()
async def call_tool(name: str, arguments: dict) -> list[TextContent]:
    """Handle tool calls."""
    try:
        if name == "get_tmux_state":
            caller_pid = arguments.get("caller_pid")
            if not caller_pid:
                return [TextContent(type="text", text="Error: caller_pid required")]
            result = await state.get_environment_state(caller_pid)
            return [TextContent(type="text", text=json.dumps(result, indent=2))]

        elif name == "get_nvim_view":
            socket = arguments.get("socket")
            if not socket:
                return [TextContent(type="text", text="Error: socket required")]
            result = await nvim.get_nvim_view(socket)
            return [TextContent(type="text", text=json.dumps(result, indent=2))]

        elif name == "tmux_navigate":
            session = arguments.get("session")
            if not session:
                return [TextContent(type="text", text="Error: session required")]
            window = arguments.get("window")
            pane = arguments.get("pane")

            success = await tmux.navigate(session, window, pane)
            if success:
                parts = [f"session '{session}'"]
                if window is not None:
                    parts.append(f"window {window}")
                if pane is not None:
                    parts.append(f"pane {pane}")
                return [
                    TextContent(type="text", text=f"Navigated to {', '.join(parts)}")
                ]
            return [TextContent(type="text", text="Failed to navigate")]

        elif name == "nvim_navigate":
            socket = arguments.get("socket")
            if not socket:
                return [TextContent(type="text", text="Error: socket required")]
            file = arguments.get("file")
            line_start = arguments.get("line_start")
            line_end = arguments.get("line_end")

            success = await nvim.navigate(socket, file, line_start, line_end)
            if success:
                parts = []
                if file:
                    parts.append(f"opened {file}")
                if line_start is not None:
                    if line_end and line_end != line_start:
                        parts.append(f"navigated to lines {line_start}-{line_end}")
                    else:
                        parts.append(f"navigated to line {line_start}")
                return [
                    TextContent(
                        type="text",
                        text=", ".join(parts) if parts else "Navigation complete",
                    )
                ]
            return [TextContent(type="text", text="Failed to navigate in nvim")]

        # elif name == "nvim_remote_expr":
        #     socket = arguments.get("socket")
        #     expr = arguments.get("expr")
        #     if not socket or not expr:
        #         return [
        #             TextContent(type="text", text="Error: socket and expr required")
        #         ]
        #     result, success = await nvim.nvim_remote_expr(socket, expr)
        #     if success:
        #         return [TextContent(type="text", text=result)]
        #     return [TextContent(type="text", text=f"Failed to execute expression")]
        #
        # elif name == "nvim_remote_send":
        #     socket = arguments.get("socket")
        #     keys = arguments.get("keys")
        #     if not socket or not keys:
        #         return [
        #             TextContent(type="text", text="Error: socket and keys required")
        #         ]
        #     success = await nvim.nvim_remote_send(socket, keys)
        #     return [
        #         TextContent(
        #             type="text",
        #             text="Keys sent successfully" if success else "Failed to send keys",
        #         )
        #     ]

        else:
            return [TextContent(type="text", text=f"Unknown tool: {name}")]

    except Exception as e:
        return [TextContent(type="text", text=f"Error: {e}")]


async def _async_main():
    """Run the MCP server."""
    async with stdio_server() as (read_stream, write_stream):
        await app.run(read_stream, write_stream, app.create_initialization_options())


def main():
    """Entry point."""
    asyncio.run(_async_main())


if __name__ == "__main__":
    main()
