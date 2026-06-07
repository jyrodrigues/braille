"""Tmux command helpers."""

import asyncio
from typing import Optional


async def tmux_command(*args: str) -> tuple[str, bool]:
    """Execute tmux command and return (output, success)."""
    proc = await asyncio.create_subprocess_exec(
        "tmux",
        *args,
        stdout=asyncio.subprocess.PIPE,
        stderr=asyncio.subprocess.PIPE,
    )
    stdout, _ = await proc.communicate()
    return stdout.decode().strip(), proc.returncode == 0


async def navigate(
    session: str, window: Optional[str] = None, pane: Optional[str] = None
) -> bool:
    """
    Navigate to a tmux session/window/pane.

    Args:
        session: Session name (required)
        window: Window index or name (optional)
        pane: Pane index (optional)

    Returns:
        True if navigation succeeded
    """
    window = window or ""
    pane = pane or ""

    target = f"{session}:{window}.{pane}"

    # Switch to session
    _, success = await tmux_command("switch-client", "-t", target)

    return success
