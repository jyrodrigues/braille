"""TypedDict definitions for braille MCP data structures."""

from typing import Optional, TypedDict


class NvimVisible(TypedDict):
    """A visible window in nvim showing a file at a specific line."""

    file: str
    line: int


class NvimInfo(TypedDict):
    """Information about a nvim instance."""

    pid: int
    cwd: str
    pwd: str
    argv: list[str]
    visible: list[NvimVisible]


class NvimInstance(TypedDict):
    """A nvim instance with its socket path and info."""

    socket: str
    info: NvimInfo


class TmuxClient(TypedDict):
    """A tmux client connection."""

    tty: str
    pid: int
    session: str


class TmuxSession(TypedDict):
    """A tmux session."""

    name: str
    id: str
    windows: int
    created_at: int
    attached: bool
    attached_to: Optional[str]
    last_attached: int
    last_activity: int
    path: str
    group: Optional[str]
    alerts: str


class TmuxWindow(TypedDict):
    """A tmux window."""

    session: str
    index: int
    name: str
    panes: int
    active: bool
    zoomed: bool
    last_activity: int


class TmuxPane(TypedDict):
    """A tmux pane."""

    session: str
    window_index: int
    window_name: str
    index: int
    id: str
    target: str
    active: bool
    zoomed: bool
    window_zoomed: bool
    pid: int
    child_pid: Optional[int]
    child_cmd: str
    current_command: str
    last_activity: int


class TmuxState(TypedDict):
    """Full tmux state from tmux-ls."""

    clients: list[TmuxClient]
    sessions: list[TmuxSession]
    windows: list[TmuxWindow]
    panes: list[TmuxPane]


class CorrelatedNvimInstance(TypedDict):
    """Nvim instance with tmux pane correlation."""

    socket: str
    info: NvimInfo
    pane: Optional[TmuxPane]


class ProjectState(TypedDict):
    """State for a single project/session."""

    session: TmuxSession
    windows: list[TmuxWindow]
    panes: list[TmuxPane]
    nvim_instances: list[CorrelatedNvimInstance]


class EnvironmentState(TypedDict):
    """Full environment panorama."""

    tmux: Optional[TmuxState]
    nvim_instances: list[CorrelatedNvimInstance]
    projects: list[ProjectState]
    current_session: Optional[str]  # Session name for caller's PPID


class NvimView(TypedDict):
    """Detailed view of a nvim instance."""

    tabs: int
    current_tab: int
    cursor: list[int]  # [bufnum, lnum, col, off, curswant]
    line_count: int
    current_file: str
    visible_range: list[int]  # [start_line, end_line]
    buffers: list[dict]


