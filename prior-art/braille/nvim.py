"""Neovim remote command helpers."""

import asyncio
import json
from typing import Optional

from .types import NvimView

# Single source of truth for nvim command
NVIM_BINARY = "nvim11.5"


async def nvim_remote_expr(socket: str, expr: str) -> tuple[str, bool]:
    """Execute a remote-expr and return (result, success)."""
    proc = await asyncio.create_subprocess_exec(
        NVIM_BINARY,
        "--clean",
        "--headless",
        "--server",
        socket,
        "--remote-expr",
        expr,
        stdout=asyncio.subprocess.PIPE,
        stderr=asyncio.subprocess.PIPE,
    )
    stdout, stderr = await proc.communicate()
    return stdout.decode().strip(), proc.returncode == 0


async def nvim_remote_send(socket: str, keys: str) -> bool:
    """Send keys to nvim instance. Returns success."""
    proc = await asyncio.create_subprocess_exec(
        NVIM_BINARY,
        "--clean",
        "--headless",
        "--server",
        socket,
        "--remote-send",
        keys,
        stdout=asyncio.subprocess.PIPE,
        stderr=asyncio.subprocess.PIPE,
    )
    await proc.wait()
    return proc.returncode == 0


async def get_nvim_view(socket: str) -> NvimView | dict:
    """Get detailed view of nvim instance."""
    expr = """json_encode({
        "tabs": tabpagenr("$"),
        "current_tab": tabpagenr(),
        "cursor": getcurpos(),
        "line_count": line("$"),
        "current_file": expand("%:p"),
        "visible_range": [line("w0"), line("w$")],
        "buffers": map(getbufinfo({"buflisted": 1}), {_, b -> {"bufnr": b.bufnr, "name": b.name, "changed": b.changed}})
    })"""
    result, success = await nvim_remote_expr(socket, expr)
    if success:
        try:
            return json.loads(result)
        except json.JSONDecodeError:
            return {"error": f"Failed to parse nvim response: {result}"}
    return {"error": "Failed to query nvim"}


async def navigate(
    socket: str,
    file: Optional[str] = None,
    line_start: Optional[int] = None,
    line_end: Optional[int] = None,
) -> bool:
    """
    Navigate nvim to file/lines with visual feedback.

    Behavior:
    1. If file provided: open file in current tab
    2. If line_start provided:
       - Go to line_start
       - Position it 10 lines from top
       - Flash the range (line_start to line_end) for visual highlight
       - Put cursor at line_start in visual line mode (only line_start selected)

    Args:
        socket: Nvim socket path
        file: Absolute file path to open (optional)
        line_start: Line to navigate to (optional)
        line_end: End of line range for flashing (optional, defaults to line_start)

    Returns:
        True if navigation succeeded
    """
    # Open file if provided
    if file:
        escaped_path = file.replace(" ", r"\ ")
        success = await nvim_remote_send(socket, f"<C-\\><C-n>:edit {escaped_path}<CR>")
        if not success:
            return False

    if line_start is None:
        return True

    # Go to line, position 10 lines from top (zt then 10<C-y>)
    success = await nvim_remote_send(
        socket, f"<C-\\><C-n>:{line_start}<CR>zt10<C-y>"
    )

    if not success:
        return False

    if line_end is None or line_start == line_end:
        return True

    match_type = "Search"

    # Flash the range using matchaddpos and timer
    # Use nvim_remote_send instead of nvim_remote_expr for reliability
    # Using double-quotes here because we wrap it in single quotes on `nvim_remote_send(... :execute ' {...} ')`
    # ` | ` allows joining commands inline
    flash = f"""let g:braille_flash = matchaddpos("{match_type}", range({line_start}, {line_end}))"""
    flash_stop = f"""call timer_start(5000, {{timer -> matchdelete(g:braille_flash)}})"""
    success = await nvim_remote_send(socket, f"<C-\\><C-n>:execute ' {flash} | {flash_stop} '<CR>")

    if not success:
        return False

    success = await nvim_remote_send(
        socket, f"<C-\\><C-n>:{line_start}<CR>"
    )

    return success
