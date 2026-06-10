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

import json
import socket
import threading
import time
import urllib.request

import pytest

from braille_server.app import create_server
from braille_server.daemon import (
    PidFileLock,
    _health_ok,
    _pidfile_path,
    _print_status,
    _probe_active_liveness,
    _should_self_terminate,
    _socket_reachable,
    _status_path,
    _write_status_file,
    main,
    parse_args,
)
from braille_server.state import ActiveInstance, ServerState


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


def test_args_status_defaults_off_and_parses(monkeypatch):
    monkeypatch.delenv("BRAILLE_PORT", raising=False)
    assert parse_args([]).status is False
    assert parse_args(["--status"]).status is True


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


# ── Idle-watch liveness probe (task 00025) ────────────────────────────────────────


def _live_unix_socket(path: str) -> socket.socket:
    """Bind+listen an AF_UNIX socket at `path`, so `_socket_reachable` sees a live listener."""
    listener = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    listener.bind(path)
    listener.listen(1)
    return listener


def test_probe_clears_a_dead_registered_socket():
    """A registered instance whose socket no longer answers is cleared by the probe."""
    state = ServerState()
    state.register("/run/gone.sock", "/proj")  # nothing is listening there
    assert state.active is not None
    _probe_active_liveness(state)
    assert state.active is None  # dead socket → slot cleared, so idle reaping can proceed


def test_probe_keeps_a_live_registered_socket(tmp_path):
    """A registered instance with a live socket is left registered."""
    sock_path = str(tmp_path / "nvim.sock")
    listener = _live_unix_socket(sock_path)
    try:
        state = ServerState()
        state.register(sock_path, "/proj")
        _probe_active_liveness(state)
        assert state.active is not None  # live → kept
        assert state.active.servername == sock_path
    finally:
        listener.close()


def test_probe_is_a_noop_when_no_instance():
    """No registered instance → the probe does nothing and never raises."""
    state = ServerState()
    _probe_active_liveness(state)  # must not raise
    assert state.active is None


def test_probe_does_not_reset_idle_clock_for_live_instance(tmp_path):
    """A successful liveness probe is NOT user activity: it must not touch the idle clock.

    Otherwise an idle-but-alive instance would keep resetting the clock and, once it finally
    died, the daemon would wait a full extra idle-timeout from the last probe rather than
    from the last real reach.
    """
    sock_path = str(tmp_path / "nvim.sock")
    listener = _live_unix_socket(sock_path)
    try:
        now = {"t": 0.0}
        state = ServerState(clock=lambda: now["t"])
        state.register(sock_path, "/proj")  # touches at t=0
        now["t"] = 5.0
        _probe_active_liveness(state)  # live → kept, but must NOT reset the clock
        assert state.idle_seconds() == 5.0  # measured from the register, not the probe
    finally:
        listener.close()


# ── Host-operator status file & `--status` (task 00024) ───────────────────────────


def test_status_path_is_per_port(cache_home):
    assert _status_path(8801) != _status_path(9001)
    assert _status_path(8801).name == "braille-server-8801.status"


def test_write_status_file_roundtrip_and_clear(tmp_path):
    """Writing an instance persists its identity; writing None removes the file."""
    path = tmp_path / "braille-server-8801.status"
    inst = ActiveInstance(servername="/run/a.sock", cwd="/proj/a", registered_at=1700.0)
    _write_status_file(path, inst)
    assert json.loads(path.read_text()) == {
        "servername": "/run/a.sock",
        "cwd": "/proj/a",
        "registered_at": 1700.0,
    }
    _write_status_file(path, None)  # clear
    assert not path.exists()
    _write_status_file(path, None)  # idempotent: clearing an absent file is fine
    assert not path.exists()


def test_state_on_change_mirrors_status_file(tmp_path):
    """ServerState.on_change drives the status file on register/deregister/clear."""
    path = tmp_path / "braille-server-8801.status"
    state = ServerState(on_change=lambda inst: _write_status_file(path, inst))

    state.register("/run/a.sock", "/proj/a")
    assert json.loads(path.read_text())["servername"] == "/run/a.sock"

    state.register("/run/b.sock", "/proj/b")  # switch → rewrites with the new identity
    assert json.loads(path.read_text())["cwd"] == "/proj/b"

    state.deregister("/run/other")  # no-op: not the active one → file untouched
    assert path.exists()

    state.deregister("/run/b.sock")  # actually clears → file removed
    assert not path.exists()

    state.register("/run/c.sock", "/proj/c")
    assert path.exists()
    state.clear()  # dead-socket path → file removed
    assert not path.exists()


def test_socket_reachable_true_for_live_socket_false_otherwise(tmp_path):
    sock_path = str(tmp_path / "live.sock")
    listener = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    listener.bind(sock_path)
    listener.listen(1)
    try:
        assert _socket_reachable(sock_path) is True
        assert _socket_reachable(str(tmp_path / "nope.sock")) is False
        assert _socket_reachable("") is False
    finally:
        listener.close()


def test_print_status_no_instance(cache_home, capsys):
    rc = _print_status(8801)  # no status file written yet
    assert rc == 0
    out = capsys.readouterr().out
    assert "no active instance" in out.lower()


def test_main_status_reports_live_instance(cache_home, capsys, tmp_path):
    """`braille-server --status` prints the active instance with a reachable socket."""
    sock_path = str(tmp_path / "nvim.sock")
    listener = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    listener.bind(sock_path)
    listener.listen(1)
    try:
        _write_status_file(
            _status_path(8801),
            ActiveInstance(servername=sock_path, cwd="/proj/live", registered_at=1.0),
        )
        rc = main(["--status", "--port", "8801"])
        assert rc == 0
        out = capsys.readouterr().out
        assert sock_path in out
        assert "/proj/live" in out
        assert "idle:" in out
        assert "reachable" in out and "unreachable" not in out
    finally:
        listener.close()


def test_main_status_reports_dead_socket(cache_home, capsys):
    """A registered identity whose socket is gone reads as unreachable, still exit 0."""
    _write_status_file(
        _status_path(8801),
        ActiveInstance(servername="/run/gone.sock", cwd="/proj/x", registered_at=1.0),
    )
    rc = main(["--status", "--port", "8801"])
    assert rc == 0
    assert "unreachable" in capsys.readouterr().out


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


def test_main_self_terminates_after_registered_instance_dies(cache_home, tmp_path):
    """The orphan-reap path (task 00025): register an instance, then kill its socket with
    NO further /tools or /call. The idle-watch liveness probe clears the silently-dead slot
    and the daemon self-terminates within the idle-timeout. (Previously the slot stayed
    'active' forever and the daemon never reaped itself, pinning the port.)"""
    sock_path = str(tmp_path / "nvim.sock")
    listener = _live_unix_socket(sock_path)
    port = _free_port()
    rc: list[int] = []
    runner = threading.Thread(
        target=lambda: rc.append(
            main(["--host", "127.0.0.1", "--port", str(port), "--idle-timeout", "1"])
        ),
        daemon=True,
    )
    runner.start()
    try:
        # Wait for the daemon to bind, then register the (live) instance over HTTP.
        for _ in range(100):
            if _health_ok("127.0.0.1", port):
                break
            time.sleep(0.05)
        assert _health_ok("127.0.0.1", port), "daemon did not start"

        req = urllib.request.Request(
            f"http://127.0.0.1:{port}/register",
            data=json.dumps({"servername": sock_path, "cwd": "/proj"}).encode("utf-8"),
            headers={"Content-Type": "application/json"},
            method="POST",
        )
        with urllib.request.urlopen(req, timeout=2) as resp:  # noqa: S310 (localhost)
            assert resp.status == 200

        # The instance "dies": close its socket. No /deregister, no further reaches.
        listener.close()

        # Within ~one idle interval the probe clears the slot; within the idle-timeout the
        # daemon self-terminates — even though Claude never called again.
        runner.join(timeout=15)
        assert not runner.is_alive(), "daemon did not self-terminate after instance died"
        assert rc == [0]
    finally:
        listener.close()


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
