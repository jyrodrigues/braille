"""Tests for the daemon lifecycle: config precedence, the single-instance guard, the
idle self-kill predicate, and two end-to-end `main()` behaviours.

Layers:

1. **Config** — `parse_args` precedence (flag > env > default), via monkeypatched env.
2. **Single instance** — `PidFileLock` is exclusive; `_health_ok` against a real server.
3. **Idle predicate** — `_should_self_terminate` with an injected clock (no wall time).
4. **End-to-end `main()`** — (a) self-terminates when idle within the timeout; (b) exits
   `0` *without binding* when the port is already served (and leaves that server running).

Run: `uv run pytest` from `server/`.
"""

from __future__ import annotations

import socket
import threading

import pytest

from braille_server.app import create_server
from braille_server.daemon import (
    PidFileLock,
    _health_ok,
    _pidfile_path,
    _should_self_terminate,
    main,
    parse_args,
)
from braille_server.state import ServerState


@pytest.fixture
def cache_home(tmp_path, monkeypatch):
    """Point the cache dir (pidfile + logfile) at a throwaway tmp dir."""
    monkeypatch.setenv("XDG_CACHE_HOME", str(tmp_path))
    return tmp_path


def _free_port() -> int:
    """Grab an unused localhost port, then release it (small TOCTOU race, fine for tests)."""
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


# ── Config precedence (PROTOCOL.md §3) ────────────────────────────────────────────


def test_args_defaults(monkeypatch):
    monkeypatch.delenv("BRAILLE_HOST", raising=False)
    monkeypatch.delenv("BRAILLE_PORT", raising=False)
    args = parse_args([])
    assert args.host == "127.0.0.1"
    assert args.port == 8801
    assert args.idle_timeout == 300.0
    assert args.log_level == "info"


def test_args_env_overrides_default(monkeypatch):
    monkeypatch.setenv("BRAILLE_HOST", "10.1.2.3")
    monkeypatch.setenv("BRAILLE_PORT", "9001")
    args = parse_args([])
    assert args.host == "10.1.2.3"
    assert args.port == 9001


def test_args_flag_beats_env(monkeypatch):
    monkeypatch.setenv("BRAILLE_HOST", "10.1.2.3")
    monkeypatch.setenv("BRAILLE_PORT", "9001")
    args = parse_args(["--host", "127.0.0.1", "--port", "8801", "--idle-timeout", "2"])
    assert args.host == "127.0.0.1"
    assert args.port == 8801
    assert args.idle_timeout == 2.0


def test_args_empty_env_treated_as_unset(monkeypatch):
    monkeypatch.setenv("BRAILLE_HOST", "")
    monkeypatch.setenv("BRAILLE_PORT", "")
    args = parse_args([])
    assert args.host == "127.0.0.1"
    assert args.port == 8801


# ── Single-instance guard ─────────────────────────────────────────────────────────


def test_pidfile_lock_is_exclusive(tmp_path):
    path = tmp_path / "braille-server-8801.pid"
    first = PidFileLock(path)
    assert first.acquire() is True
    first.write_pid()
    assert path.read_text().strip().isdigit()  # pid recorded

    second = PidFileLock(path)
    assert second.acquire() is False  # held by `first`

    first.release()
    third = PidFileLock(path)  # released → re-acquirable
    assert third.acquire() is True
    third.release()


def test_pidfile_path_is_per_port(cache_home):
    assert _pidfile_path(8801) != _pidfile_path(9001)
    assert _pidfile_path(8801).name == "braille-server-8801.pid"


def test_health_ok_true_against_live_server_false_when_down(cache_home):
    state = ServerState()
    server = create_server(state, object(), host="127.0.0.1", port=0)  # /health ignores nvim
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    _, port = server.server_address
    try:
        assert _health_ok("127.0.0.1", port) is True
        assert _health_ok("127.0.0.1", _free_port()) is False  # nothing listening
    finally:
        server.shutdown()
        server.server_close()
        thread.join(timeout=5)


# ── Idle self-termination predicate ───────────────────────────────────────────────


def test_should_self_terminate_only_when_no_active_and_expired():
    now = {"t": 0.0}
    state = ServerState(clock=lambda: now["t"])  # construction reads clock at t=0

    now["t"] = 1.0
    assert _should_self_terminate(state, 2.0) is False  # idle 1s < 2s
    now["t"] = 2.0
    assert _should_self_terminate(state, 2.0) is True  # idle 2s >= 2s, no instance

    state.register("/run/a", "/proj")  # touches at t=2.0
    now["t"] = 100.0
    assert _should_self_terminate(state, 2.0) is False  # registered → stays alive

    state.deregister("/run/a")
    assert _should_self_terminate(state, 2.0) is True  # gone again → idle expired


# ── End-to-end main() ─────────────────────────────────────────────────────────────


def test_main_self_terminates_when_idle(cache_home):
    """With a short idle-timeout and no registration, the daemon exits on its own."""
    port = _free_port()
    rc: list[int] = []
    runner = threading.Thread(
        target=lambda: rc.append(
            main(["--host", "127.0.0.1", "--port", str(port), "--idle-timeout", "1"])
        ),
        daemon=True,
    )
    runner.start()
    runner.join(timeout=15)
    assert not runner.is_alive(), "daemon did not self-terminate within 15s"
    assert rc == [0]


def test_main_exits_zero_when_port_already_served(cache_home):
    """A second launch on a port that already answers /health exits 0 without binding,
    leaving the original server untouched."""
    state = ServerState()
    server = create_server(state, object(), host="127.0.0.1", port=0)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    _, port = server.server_address
    try:
        rc = main(["--host", "127.0.0.1", "--port", str(port), "--idle-timeout", "60"])
        assert rc == 0
        assert _health_ok("127.0.0.1", port) is True  # original still up
    finally:
        server.shutdown()
        server.server_close()
        thread.join(timeout=5)
