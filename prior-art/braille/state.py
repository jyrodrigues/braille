"""State discovery via nvim-ls and tmux-ls CLI tools."""

import asyncio
import json
import os
from typing import Optional

from .types import (
    CorrelatedNvimInstance,
    EnvironmentState,
    NvimInstance,
    ProjectState,
    TmuxPane,
    TmuxState,
)

NVIM_LS_PATH = os.path.expanduser("~/code/mine/tinytools/nvim-ls")
TMUX_LS_PATH = os.path.expanduser("~/code/mine/tinytools/tmux-ls")


async def run_command(cmd: list[str]) -> tuple[str, str, int]:
    """Run a command asynchronously and return (stdout, stderr, returncode)."""
    proc = await asyncio.create_subprocess_exec(
        *cmd, stdout=asyncio.subprocess.PIPE, stderr=asyncio.subprocess.PIPE
    )
    stdout, stderr = await proc.communicate()
    return stdout.decode(), stderr.decode(), proc.returncode or 0


async def get_tmux_state() -> Optional[TmuxState]:
    """Get tmux state from tmux-ls."""
    if not os.path.exists(TMUX_LS_PATH):
        return None
    stdout, stderr, code = await run_command([TMUX_LS_PATH, "--json"])
    if code != 0:
        return None
    try:
        return json.loads(stdout)
    except json.JSONDecodeError:
        return None


async def get_nvim_instances() -> list[NvimInstance]:
    """Get nvim instances from nvim-ls."""
    if not os.path.exists(NVIM_LS_PATH):
        return []
    stdout, stderr, code = await run_command([NVIM_LS_PATH, "--json"])
    if code != 0:
        return []
    try:
        return json.loads(stdout)
    except json.JSONDecodeError:
        return []


def correlate_nvim_to_pane(
    nvim: NvimInstance, panes: list[TmuxPane]
) -> Optional[TmuxPane]:
    """Find the tmux pane running a given nvim instance by PID matching."""
    nvim_pid = nvim["info"]["pid"]
    for pane in panes:
        if pane.get("child_pid") == nvim_pid:
            return pane
    return None


def get_parent_pids(pid: int) -> list[int]:
    """Walk up the process tree and return list of parent PIDs."""
    pids = []
    current = pid
    try:
        import psutil

        while current and current != 1:
            pids.append(current)
            try:
                proc = psutil.Process(current)
                current = proc.ppid()
            except (psutil.NoSuchProcess, psutil.AccessDenied):
                break
    except ImportError:
        pass
    return pids


async def get_environment_state(caller_pid: int) -> EnvironmentState:
    """Get full environment state with correlations and current session for caller."""
    tmux_state, nvim_instances = await asyncio.gather(
        get_tmux_state(), get_nvim_instances()
    )

    panes = tmux_state["panes"] if tmux_state else []

    # Correlate nvim instances to panes
    correlated: list[CorrelatedNvimInstance] = []
    for nvim in nvim_instances:
        pane = correlate_nvim_to_pane(nvim, panes)
        correlated.append(
            {"socket": nvim["socket"], "info": nvim["info"], "pane": pane}
        )

    # Build project states
    projects: list[ProjectState] = []
    if tmux_state:
        for session in tmux_state["sessions"]:
            session_panes = [p for p in panes if p["session"] == session["name"]]
            session_windows = [
                w for w in tmux_state["windows"] if w["session"] == session["name"]
            ]
            session_nvim = [
                n
                for n in correlated
                if n["pane"] and n["pane"]["session"] == session["name"]
            ]
            projects.append(
                {
                    "session": session,
                    "windows": session_windows,
                    "panes": session_panes,
                    "nvim_instances": session_nvim,
                }
            )

    # Determine current session from caller PID
    current_session: Optional[str] = None
    if tmux_state:
        parent_pids = get_parent_pids(caller_pid)
        for pane in panes:
            if pane["pid"] in parent_pids or pane.get("child_pid") in parent_pids:
                current_session = pane["session"]
                break

    return {
        "tmux": tmux_state,
        "nvim_instances": correlated,
        "projects": projects,
        "current_session": current_session,
    }


