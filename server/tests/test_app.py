"""Tests for the braille-server core: endpoint handlers, the live HTTP wire, and a
real-nvim manifest/dispatch round-trip.

Three layers:

1. **Handler unit tests** drive `handle_*` directly with a `FakeNvim` (a stand-in for
   `NvimClient` whose `exec_lua` is scripted) and a real `ServerState`. They cover every
   documented envelope of PROTOCOL.md §4–§5 without a socket.
2. **HTTP round-trip** starts the real `HTTPServer` on an ephemeral port and hits it with
   `urllib`, asserting status codes, JSON shapes, 404s, and the bad-JSON 400.
3. **Live nvim** (skipped until the plugin's `rpc.lua` exists) starts a headless nvim with
   the plugin on `runtimepath`, registers it, and asserts `/tools` returns the real
   manifest and `/call get_state` returns `ok:true`. One case drives a REAL pynvim attach
   *through* the running server's `serve_forever` thread, so a regression back to a
   `ThreadingHTTPServer` (attach on a worker thread → `set_wakeup_fd` failure) is caught.

Run: `uv run pytest` from `server/`.
"""

from __future__ import annotations

import json
import logging
import socket
import threading
import urllib.error
import urllib.request
from pathlib import Path
from urllib.parse import urlparse

import pytest

from braille_server.app import (
    create_server,
    handle_call,
    handle_deregister,
    handle_health,
    handle_register,
    handle_tools,
)
from braille_server.nvim_client import NvimUnreachable
from braille_server.state import ServerState

REPO_ROOT = Path(__file__).resolve().parents[2]
PLUGIN_DIR = REPO_ROOT / "plugin"
PLUGIN_READY = (PLUGIN_DIR / "lua" / "braille" / "rpc.lua").exists()

STATE_OBJ = {
    "root": "/home/me/projects/braille",
    "file": "src/main.py",
    "absolute_file": "/home/me/projects/braille/src/main.py",
    "cursor": {"line": 42, "col": 0},
    "visible_range": [33, 80],
    "line_count": 412,
    "modified": False,
    "unsaved_diff": None,
    "buffers": [{"file": "src/main.py", "modified": False}],
}

MANIFEST = [
    {
        "name": "get_state",
        "description": "Return what the user currently sees in NeoVim.",
        "input_schema": {"type": "object", "properties": {}, "additionalProperties": False},
        "enabled": True,
    },
    {
        "name": "reload",
        "description": "Re-read a buffer from disk.",
        "input_schema": {"type": "object"},
        "enabled": False,
    },
]


class FakeNvim:
    """A stand-in for `NvimClient`. `exec_lua` is driven by a per-Lua-code script.

    `script` maps a Lua snippet to either a return value or an exception instance/class to
    raise. Records calls so tests can assert the servername and args that were relayed.
    """

    def __init__(self, script):
        self._script = script
        self.calls = []

    def exec_lua(self, servername, code, *args):
        self.calls.append((servername, code, args))
        outcome = self._script[code]
        if isinstance(outcome, BaseException) or (
            isinstance(outcome, type) and issubclass(outcome, BaseException)
        ):
            raise outcome
        return outcome


# ── handle_health ────────────────────────────────────────────────────────────────


def test_health_inactive_then_active():
    state = ServerState()
    assert handle_health(state) == (200, {"ok": True, "active": False})
    state.register("/run/nvim.1.0", "/proj")
    assert handle_health(state) == (200, {"ok": True, "active": True})


# ── handle_register / deregister ──────────────────────────────────────────────────


def test_register_returns_previous_and_replaces():
    state = ServerState()
    status, payload = handle_register(state, {"servername": "/run/a", "cwd": "/proj/a"})
    assert status == 200
    assert payload == {"ok": True, "previous": None}

    status, payload = handle_register(state, {"servername": "/run/b", "cwd": "/proj/b"})
    assert payload == {"ok": True, "previous": "/proj/a"}  # revoked the first
    assert state.active.servername == "/run/b"  # single-active: only the latest


def test_register_missing_fields_is_bad_request():
    state = ServerState()
    assert handle_register(state, {"servername": "/run/a"})[0] == 400
    assert handle_register(state, {"cwd": "/proj"})[0] == 400
    assert handle_register(state, {"servername": "", "cwd": "/proj"})[0] == 400
    assert state.active is None


def test_register_resets_idle_clock():
    ticks = iter([100.0, 100.0, 250.0])  # init, register, idle_seconds read
    state = ServerState(clock=lambda: next(ticks))
    handle_register(state, {"servername": "/run/a", "cwd": "/proj"})
    assert state.idle_seconds() == pytest.approx(150.0)


def test_deregister_only_clears_matching_servername():
    state = ServerState()
    state.register("/run/a", "/proj/a")
    assert handle_deregister(state, {"servername": "/run/other"}) == (200, {"ok": True})
    assert state.active is not None  # untouched — not the active one
    assert handle_deregister(state, {"servername": "/run/a"}) == (200, {"ok": True})
    assert state.active is None


def test_deregister_missing_servername_is_bad_request():
    state = ServerState()
    assert handle_deregister(state, {})[0] == 400


# ── Host-operator INFO logging (task 00024) ───────────────────────────────────────


class _CapturingHandler(logging.Handler):
    """Collects messages straight off the `braille_server` logger.

    Attached to the logger directly (not via `caplog`) so capture is independent of the
    logger's `propagate` flag — `daemon.setup_logging()`, run by other tests in the
    session, sets `propagate = False`, which would otherwise hide these records from the
    root-level capture handler.
    """

    def __init__(self):
        super().__init__(level=logging.INFO)
        self.messages: list[str] = []

    def emit(self, record):
        self.messages.append(record.getMessage())


def _capture():
    handler = _CapturingHandler()
    logger = logging.getLogger("braille_server")
    logger.addHandler(handler)
    prev_level = logger.level
    if logger.level == logging.NOTSET or logger.level > logging.INFO:
        logger.setLevel(logging.INFO)
    return handler, logger, prev_level


def test_register_logs_identity_at_info():
    """A register emits an INFO line carrying servername + cwd (operator visibility)."""
    handler, logger, prev = _capture()
    try:
        handle_register(ServerState(), {"servername": "/run/a", "cwd": "/proj/a"})
    finally:
        logger.removeHandler(handler)
        logger.setLevel(prev)
    line = next(m for m in handler.messages if "registered instance" in m)
    assert "/run/a" in line and "/proj/a" in line


def test_deregister_logs_only_on_actual_clear():
    state = ServerState()
    state.register("/run/a", "/proj/a")
    handler, logger, prev = _capture()
    try:
        handle_deregister(state, {"servername": "/run/other"})  # no-op, no log
        assert not any("deregistered instance" in m for m in handler.messages)
        handle_deregister(state, {"servername": "/run/a"})  # real clear → logs
    finally:
        logger.removeHandler(handler)
        logger.setLevel(prev)
    assert any("deregistered instance" in m for m in handler.messages)


def test_dead_socket_clear_logs_at_info():
    state = ServerState()
    state.register("/run/a", "/proj")
    nvim = FakeNvim({"return require('braille.rpc').manifest()": NvimUnreachable("gone")})
    handler, logger, prev = _capture()
    try:
        handle_tools(state, nvim)
    finally:
        logger.removeHandler(handler)
        logger.setLevel(prev)
    assert any("unreachable" in m for m in handler.messages)


# ── handle_tools ──────────────────────────────────────────────────────────────────


def test_tools_no_active_instance():
    state = ServerState()
    nvim = FakeNvim({})
    assert handle_tools(state, nvim) == (200, {"connected": False, "tools": []})
    assert nvim.calls == []  # never touches nvim when nothing is registered


def test_tools_returns_live_manifest():
    state = ServerState()
    state.register("/run/a", "/proj")
    nvim = FakeNvim({"return require('braille.rpc').manifest()": MANIFEST})
    status, payload = handle_tools(state, nvim)
    assert status == 200
    assert payload["connected"] is True
    assert [t["name"] for t in payload["tools"]] == ["get_state", "reload"]
    # disabled tools are still in the manifest (the MCP decides what to surface)
    assert payload["tools"][1]["enabled"] is False
    assert nvim.calls[0][0] == "/run/a"  # relayed to the active socket


def test_tools_dead_socket_clears_slot_and_disconnects():
    state = ServerState()
    state.register("/run/a", "/proj")
    nvim = FakeNvim({"return require('braille.rpc').manifest()": NvimUnreachable("gone")})
    assert handle_tools(state, nvim) == (200, {"connected": False, "tools": []})
    assert state.active is None  # PROTOCOL.md §8 dead-socket handling


# ── handle_call ───────────────────────────────────────────────────────────────────


def test_call_no_active_instance_synthesizes_envelope():
    state = ServerState()
    nvim = FakeNvim({})
    status, payload = handle_call(state, nvim, {"tool": "get_state", "args": {}})
    assert status == 200
    assert payload == {"ok": False, "result": None, "warnings": [], "error": "no_active_instance"}
    assert nvim.calls == []


def test_call_passes_envelope_through_verbatim():
    state = ServerState()
    state.register("/run/a", "/proj")
    envelope = {"ok": True, "result": STATE_OBJ, "warnings": ["selection_exceeds_window"], "error": None}
    nvim = FakeNvim({"return require('braille.rpc').dispatch(...)": envelope})
    status, payload = handle_call(
        state, nvim, {"tool": "goto", "args": {"line_start": 42, "line_end": 200}}
    )
    assert status == 200
    assert payload is envelope  # straight through, no reshaping
    # relayed (tool, args) to dispatch on the active socket
    sname, code, args = nvim.calls[0]
    assert sname == "/run/a"
    assert code == "return require('braille.rpc').dispatch(...)"
    assert args == ("goto", {"line_start": 42, "line_end": 200})


def test_call_plugin_errors_pass_through():
    state = ServerState()
    state.register("/run/a", "/proj")
    for code in ("tool_unknown", "tool_disabled", "path_escape", "edit_conflict"):
        envelope = {"ok": False, "result": None, "warnings": [], "error": code}
        nvim = FakeNvim({"return require('braille.rpc').dispatch(...)": envelope})
        status, payload = handle_call(state, nvim, {"tool": "x", "args": {}})
        assert payload["error"] == code  # plugin codes verbatim, never reinvented


def test_call_missing_args_defaults_to_empty_dict():
    state = ServerState()
    state.register("/run/a", "/proj")
    envelope = {"ok": True, "result": STATE_OBJ, "warnings": [], "error": None}
    nvim = FakeNvim({"return require('braille.rpc').dispatch(...)": envelope})
    handle_call(state, nvim, {"tool": "get_state"})  # no "args" key
    assert nvim.calls[0][2] == ("get_state", {})


def test_call_bad_body_is_bad_request():
    state = ServerState()
    state.register("/run/a", "/proj")
    nvim = FakeNvim({})
    assert handle_call(state, nvim, {})[1]["error"] == "bad_request"  # no tool
    assert handle_call(state, nvim, {"tool": ""})[1]["error"] == "bad_request"
    assert handle_call(state, nvim, {"tool": "x", "args": [1, 2]})[1]["error"] == "bad_request"
    assert nvim.calls == []


def test_call_dead_socket_clears_slot_and_reports_no_active_instance():
    state = ServerState()
    state.register("/run/a", "/proj")
    nvim = FakeNvim({"return require('braille.rpc').dispatch(...)": NvimUnreachable("gone")})
    status, payload = handle_call(state, nvim, {"tool": "get_state", "args": {}})
    assert payload["error"] == "no_active_instance"
    assert state.active is None


def test_call_non_dict_plugin_result_becomes_internal_error():
    state = ServerState()
    state.register("/run/a", "/proj")
    nvim = FakeNvim({"return require('braille.rpc').dispatch(...)": "not an envelope"})
    status, payload = handle_call(state, nvim, {"tool": "get_state", "args": {}})
    assert payload["error"] == "internal_error"  # guarded, never a 500


# ── HTTP round-trip over the real HTTPServer ──────────────────────────────────────


@pytest.fixture
def http_server():
    """Start the real server on an ephemeral port with a registered fake instance."""
    state = ServerState()
    state.register("/run/a", "/proj")
    nvim = FakeNvim(
        {
            "return require('braille.rpc').manifest()": MANIFEST,
            "return require('braille.rpc').dispatch(...)": {
                "ok": True,
                "result": STATE_OBJ,
                "warnings": [],
                "error": None,
            },
        }
    )
    srv = create_server(state, nvim, host="127.0.0.1", port=0)
    thread = threading.Thread(target=srv.serve_forever, daemon=True)
    thread.start()
    host, port = srv.server_address
    base = f"http://{host}:{port}"
    try:
        yield base, state
    finally:
        srv.shutdown()
        srv.server_close()
        thread.join(timeout=5)


def _get(base, path):
    try:
        with urllib.request.urlopen(base + path, timeout=5) as resp:
            return resp.status, json.loads(resp.read())
    except urllib.error.HTTPError as exc:
        return exc.code, json.loads(exc.read())


def _post(base, path, payload):
    data = json.dumps(payload).encode("utf-8")
    req = urllib.request.Request(
        base + path, data=data, headers={"Content-Type": "application/json"}, method="POST"
    )
    try:
        with urllib.request.urlopen(req, timeout=5) as resp:
            return resp.status, json.loads(resp.read())
    except urllib.error.HTTPError as exc:
        return exc.code, json.loads(exc.read())


def test_http_health(http_server):
    base, _ = http_server
    status, body = _get(base, "/health")
    assert status == 200
    assert body == {"ok": True, "active": True}


def test_http_tools(http_server):
    base, _ = http_server
    status, body = _get(base, "/tools")
    assert status == 200
    assert body["connected"] is True
    assert [t["name"] for t in body["tools"]] == ["get_state", "reload"]


def test_http_call(http_server):
    base, _ = http_server
    status, body = _post(base, "/call", {"tool": "get_state", "args": {}})
    assert status == 200
    assert body["ok"] is True
    assert body["result"]["file"] == "src/main.py"


def test_http_register_deregister_cycle(http_server):
    base, state = http_server
    status, body = _post(base, "/register", {"servername": "/run/b", "cwd": "/proj/b"})
    assert status == 200
    assert body == {"ok": True, "previous": "/proj"}  # revoked the fixture's instance
    status, body = _post(base, "/deregister", {"servername": "/run/b"})
    assert body == {"ok": True}
    assert state.active is None


def test_http_unknown_path_404(http_server):
    base, _ = http_server
    status, body = _get(base, "/nope")
    assert status == 404
    assert body["ok"] is False


def test_http_malformed_json_400(http_server):
    base, _ = http_server
    req = urllib.request.Request(
        base + "/call",
        data=b"{not json",
        headers={"Content-Type": "application/json"},
        method="POST",
    )
    try:
        with urllib.request.urlopen(req, timeout=5) as resp:
            status, body = resp.status, json.loads(resp.read())
    except urllib.error.HTTPError as exc:
        status, body = exc.code, json.loads(exc.read())
    assert status == 400
    assert body == {"ok": False, "error": "bad_request"}


# ── Keep-alive / single-thread starvation (task 00023) ────────────────────────────


def test_http_response_forces_connection_close(http_server):
    """Every response must carry `Connection: close` and the server must drop the socket.

    With HTTP/1.1 keep-alive the single serving thread would loop in `handle()` reading the
    next request off this same socket; forcing close makes each request a short-lived
    connection so the thread returns to accept the next client. We verify the header is sent
    and that `recv` then returns EOF promptly (the server closed) rather than blocking.
    """
    base, _ = http_server
    parsed = urlparse(base)
    with socket.create_connection((parsed.hostname, parsed.port), timeout=5) as sock:
        sock.sendall(b"GET /health HTTP/1.1\r\nHost: braille\r\n\r\n")
        sock.settimeout(5)
        data = b""
        while True:
            chunk = sock.recv(4096)  # EOF here proves the server closed (no keep-alive park)
            if not chunk:
                break
            data += chunk
    text = data.decode("latin-1")
    assert "Connection: close" in text
    assert '"ok": true' in text  # the body was actually delivered


def test_idle_keepalive_connection_does_not_starve_new_client(http_server):
    """A held-open client connection must not block a concurrent client on the one thread.

    This is the task-00023 starvation repro: client A connects, gets one response, and keeps
    its socket open. On the buggy keep-alive path the single thread parks in `handle()` on
    A's socket, so client B's request is accepted at the TCP layer but never served and times
    out. With `Connection: close` the thread frees up after A's response, so B succeeds
    promptly. (B's `urlopen` timeout turns a regression into a failure, not a hang.)
    """
    base, _ = http_server
    parsed = urlparse(base)
    a = socket.create_connection((parsed.hostname, parsed.port), timeout=5)
    try:
        a.sendall(b"GET /health HTTP/1.1\r\nHost: braille\r\n\r\n")
        a.settimeout(5)
        assert a.recv(4096), "client A never got its response"  # A has been served
        # B must be serviced even though A's socket is still open on the client side.
        status, body = _get(base, "/health")
        assert status == 200
        assert body == {"ok": True, "active": True}
    finally:
        a.close()


# ── Live nvim integration (skipped until the plugin's rpc.lua exists) ─────────────


@pytest.mark.skipif(
    not PLUGIN_READY,
    reason="plugin/lua/braille/rpc.lua not present yet — run once the plugin is built",
)
def test_live_nvim_manifest_and_get_state(tmp_path):
    """Start a headless nvim with the plugin loaded, register it, exercise /tools + /call.

    Uses the real `NvimClient` (real pynvim). Asserts the live manifest contains
    `get_state` and that `/call get_state` returns `ok:true` with a state object whose
    `root` matches the instance cwd.
    """
    import subprocess
    import time

    import pynvim

    from braille_server.nvim_client import NvimClient

    socket = str(tmp_path / "nvim.sock")
    cwd = str(tmp_path)
    proc = subprocess.Popen(
        [
            "nvim",
            "--headless",
            "--listen",
            socket,
            "--cmd",
            f"set rtp+={PLUGIN_DIR}",
            "-c",
            "lua require('braille').setup({})",
        ],
        cwd=cwd,
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
    )
    try:
        # Wait for the socket to come up.
        deadline = time.time() + 10
        nv = None
        while time.time() < deadline:
            try:
                nv = pynvim.attach("socket", path=socket)
                break
            except Exception:
                time.sleep(0.1)
        assert nv is not None, "headless nvim never came up"
        nv.close()

        state = ServerState()
        state.register(socket, cwd)
        client = NvimClient()
        try:
            status, tools = handle_tools(state, client)
            assert status == 200
            assert tools["connected"] is True
            assert any(t["name"] == "get_state" for t in tools["tools"])

            status, env = handle_call(state, client, {"tool": "get_state", "args": {}})
            assert status == 200
            assert env["ok"] is True
            assert env["result"]["root"] == cwd
        finally:
            client.close_all()
    finally:
        proc.terminate()
        proc.wait(timeout=5)


# The regression test below runs a real server in a *fresh subprocess* and POSTs to it
# from a side thread while `serve_forever()` owns the subprocess's main thread. This is the
# only faithful in-repo reproduction of the ThreadingHTTPServer bug, because of how pynvim
# decides whether to install signal handlers:
#
#   * pynvim binds `main_thread = threading.current_thread()` at *import time* (module
#     level in pynvim/msgpack_rpc/event_loop/base.py) and, on every blocking request, runs
#     `_setup_signals()` (→ asyncio `add_signal_handler` → `set_wakeup_fd`) iff the current
#     thread *is* that bound `main_thread`. `set_wakeup_fd` only works on the real main
#     thread of the interpreter.
#   * With the single-threaded `HTTPServer`, `serve_forever()` is on the main thread, so the
#     first `/call` imports+attaches pynvim there: `main_thread` is the real main thread,
#     the signal setup runs there, and it succeeds.
#   * With a `ThreadingHTTPServer`, the first `/call` runs on a worker thread, so pynvim is
#     first imported (and `main_thread` bound) on that worker; the guard then passes on it,
#     `set_wakeup_fd` runs off the real main thread, and it raises → `NvimUnreachable` →
#     the slot is cleared and every call reports `no_active_instance` / `connected:false`.
#
# Crucially this only reproduces when pynvim is *first* imported on a non-main thread, so
# the helper must NOT import pynvim on its main thread — it waits for nvim with a raw
# AF_UNIX connect. (An in-process test can't work: pytest has already imported pynvim on
# its main thread via the live test above, which permanently masks the bug.)
_SERVE_HELPER = '''
import sys, os, json, time, threading, socket as sk
import urllib.request

sock, cwd = sys.argv[1], sys.argv[2]

# Wait for nvim WITHOUT importing pynvim on this (main) thread — see the test's comment.
deadline = time.time() + 10
while time.time() < deadline:
    if os.path.exists(sock):
        try:
            c = sk.socket(sk.AF_UNIX); c.settimeout(0.5); c.connect(sock); c.close()
            break
        except OSError:
            pass
    time.sleep(0.1)
time.sleep(0.3)

from braille_server.state import ServerState
from braille_server.nvim_client import NvimClient
from braille_server.app import create_server

state = ServerState(); state.register(sock, cwd)
nvim = NvimClient()
server = create_server(state, nvim, host="127.0.0.1", port=0)
host, port = server.server_address
base = "http://%s:%d" % (host, port)
out = {}

def client():
    try:
        req = urllib.request.Request(
            base + "/call",
            data=json.dumps({"tool": "get_state", "args": {}}).encode(),
            headers={"Content-Type": "application/json"}, method="POST")
        with urllib.request.urlopen(req, timeout=8) as r:
            out["call"] = json.loads(r.read())
        with urllib.request.urlopen(base + "/tools", timeout=8) as r:
            out["tools"] = json.loads(r.read())
    except Exception as exc:  # noqa: BLE001
        out["error"] = repr(exc)
    finally:
        server.shutdown()  # ends serve_forever() on the main thread below

threading.Thread(target=client, daemon=True).start()
server.serve_forever()  # main thread → first pynvim import+attach happens here
nvim.close_all(); server.server_close()
print(json.dumps(out))
'''


@pytest.mark.skipif(
    not PLUGIN_READY,
    reason="plugin/lua/braille/rpc.lua not present yet — run once the plugin is built",
)
def test_real_attach_through_serve_forever_thread(tmp_path):
    """Regression guard for the ThreadingHTTPServer bug, exercised over the real wire.

    Runs the server in a subprocess and POSTs `/call` + `/tools` to it from a side thread
    while `serve_forever()` holds the subprocess main thread (see `_SERVE_HELPER` and the
    long comment above for why a subprocess + raw-socket wait are required). With the
    single-threaded `HTTPServer` both come back connected/ok; revert `create_server` to a
    `ThreadingHTTPServer` and the worker-thread attach raises `set_wakeup_fd`, flipping
    these to `no_active_instance` / `connected:false` — which fails this test.
    """
    pytest.importorskip("pynvim")
    import subprocess
    import sys

    socket = str(tmp_path / "nvim.sock")
    cwd = str(tmp_path)
    helper = tmp_path / "serve_helper.py"
    helper.write_text(_SERVE_HELPER)

    proc = subprocess.Popen(
        [
            "nvim",
            "--headless",
            "--listen",
            socket,
            "--cmd",
            f"set rtp+={PLUGIN_DIR}",
            "-c",
            "lua require('braille').setup({})",
        ],
        cwd=cwd,
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
    )
    try:
        result = subprocess.run(
            [sys.executable, str(helper), socket, cwd],
            capture_output=True,
            text=True,
            timeout=60,
        )
        assert result.returncode == 0, f"serve helper crashed:\n{result.stderr}"
        out = json.loads(result.stdout.strip().splitlines()[-1])
        assert "error" not in out, out.get("error")
        # Both would be no_active_instance / connected:false under a ThreadingHTTPServer.
        assert out["call"]["ok"] is True, out["call"]
        assert out["call"]["result"]["root"] == cwd
        assert out["tools"]["connected"] is True
        assert any(t["name"] == "get_state" for t in out["tools"]["tools"])
    finally:
        proc.terminate()
        proc.wait(timeout=5)
