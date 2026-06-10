"""The HTTP router — the five endpoints of PROTOCOL.md §4.

This is the whole "thin router": it tracks the active instance (`ServerState`), and on
`/tools` and `/call` it relays to the active NeoVim's Lua `manifest()` / `dispatch()`
through pynvim (`NvimClient`). It owns no tool logic — the plugin's Lua side does.

The endpoint logic lives in plain `handle_*` functions that take `(state, nvim, body)`
and return `(status, payload)`, so they're unit-testable with a fake nvim client and no
sockets. `create_server()` wraps them in a single-threaded `HTTPServer` for `daemon.py`
(the lifecycle owner) to serve.

Requests are served on **one** thread on purpose: `daemon.run()` calls `serve_forever()`
on the *main* thread, and pynvim's asyncio event loop installs signal handlers on connect
(`set_wakeup_fd`), which only works on the main thread of the main interpreter. A
`ThreadingHTTPServer` would run each handler — and thus each `pynvim.attach` — on a worker
thread, where the attach raises and every `/tools`/`/call` reports disconnected. Serializing
on the main thread is also correct for a single shared nvim socket (concurrent `exec_lua`
on one socket is itself unsafe).

Because that one thread serves everything, connections must not be held open. Under HTTP/1.1
keep-alive (the default), `BaseHTTPRequestHandler.handle()` loops `handle_one_request()` and
BLOCKS reading the next request off the same socket — so a single *idle* persistent
connection (e.g. the VM shim's pooled httpx connection) would park the only serving thread
and stop new connections from being accepted at all (a concurrent host-side `curl /health`
would connect at the TCP layer but never get a byte). Every response therefore forces
`Connection: close` (`self.close_connection = True` + the header) so each request is a
short-lived connection and the thread returns to the accept loop immediately. The shim just
reconnects per call — free at host-local volume — and this preserves the single-thread /
main-thread invariant above (still **not** a `ThreadingHTTPServer`).

Error discipline (PROTOCOL.md §4, §5.3): expected conditions never 500. No active
instance → `no_active_instance` envelope; a dead socket → clear the slot and report the
same; malformed JSON / bad body → 400 `bad_request`; only an unexpected crash → 500
`internal_error`. Every response is a JSON object.
"""

from __future__ import annotations

import json
import logging
from http.server import BaseHTTPRequestHandler, HTTPServer
from typing import Any, Dict, Tuple
from urllib.parse import urlparse

from .nvim_client import NvimClient, NvimUnreachable
from .state import ServerState

logger = logging.getLogger("braille_server")

# Lua entry points the server relays to (PROTOCOL.md §5.2). The plugin owns their bodies.
_MANIFEST_LUA = "return require('braille.rpc').manifest()"
_DISPATCH_LUA = "return require('braille.rpc').dispatch(...)"

Response = Tuple[int, Dict[str, Any]]


def _bad_request() -> Response:
    return 400, {"ok": False, "error": "bad_request"}


def _no_active_envelope() -> Dict[str, Any]:
    return {"ok": False, "result": None, "warnings": [], "error": "no_active_instance"}


def _coerce_envelope(value: Any) -> Dict[str, Any]:
    """Pass the plugin's envelope straight through, guarding against a non-dict result.

    `dispatch()` is contracted to return `{ok, result, warnings, error}` (§5.1); pynvim
    hands that back as a dict. Anything else means the plugin misbehaved — surface a clean
    `internal_error` envelope rather than letting it become a 500.
    """
    if isinstance(value, dict):
        return value
    return {"ok": False, "result": None, "warnings": [], "error": "internal_error"}


# ── Endpoint handlers (pure; testable without a socket) ──────────────────────────


def handle_health(state: ServerState) -> Response:
    """`GET /health` — liveness. `active` reflects only the slot, never touches nvim."""
    return 200, {"ok": True, "active": state.active is not None}


def handle_register(state: ServerState, body: Dict[str, Any]) -> Response:
    """`POST /register {servername, cwd}` — become the sole active instance.

    Logs the new identity at INFO (host-operator visibility; the logfile lives on the host
    and never reaches the VM, so this does not breach invariant #3).
    """
    servername = body.get("servername")
    cwd = body.get("cwd")
    if not isinstance(servername, str) or not servername:
        return _bad_request()
    if not isinstance(cwd, str) or not cwd:
        return _bad_request()
    previous = state.register(servername, cwd)
    logger.info(
        "registered instance servername=%s cwd=%s (previous=%s)", servername, cwd, previous
    )
    return 200, {"ok": True, "previous": previous}


def handle_deregister(state: ServerState, body: Dict[str, Any]) -> Response:
    """`POST /deregister {servername}` — clear the slot iff it matches. Idempotent."""
    servername = body.get("servername")
    if not isinstance(servername, str) or not servername:
        return _bad_request()
    active = state.active
    state.deregister(servername)
    if active is not None and active.servername == servername:
        logger.info("deregistered instance servername=%s cwd=%s", servername, active.cwd)
    return 200, {"ok": True}


def handle_tools(state: ServerState, nvim: NvimClient) -> Response:
    """`GET /tools` — the live manifest, or `{connected:false, tools:[]}`.

    No active instance, or a registered socket that's gone, both report disconnected; the
    dead-socket case also clears the slot (PROTOCOL.md §4.4, §8).
    """
    active = state.active
    if active is None:
        return 200, {"connected": False, "tools": []}
    try:
        tools = nvim.exec_lua(active.servername, _MANIFEST_LUA)
    except NvimUnreachable:
        state.clear()
        logger.info("active instance unreachable — cleared servername=%s", active.servername)
        return 200, {"connected": False, "tools": []}
    state.touch()
    return 200, {"connected": True, "tools": tools if isinstance(tools, list) else []}


def handle_call(state: ServerState, nvim: NvimClient, body: Dict[str, Any]) -> Response:
    """`POST /call {tool, args}` — dispatch to the plugin and pass the envelope through.

    No active instance (or a dead socket) → the server synthesizes the
    `no_active_instance` envelope. Tool-level errors come from the plugin verbatim.
    """
    tool = body.get("tool")
    args = body.get("args", {})
    if args is None:
        args = {}
    if not isinstance(tool, str) or not tool or not isinstance(args, dict):
        return 400, {"ok": False, "result": None, "warnings": [], "error": "bad_request"}

    active = state.active
    if active is None:
        return 200, _no_active_envelope()
    try:
        envelope = nvim.exec_lua(active.servername, _DISPATCH_LUA, tool, args)
    except NvimUnreachable:
        state.clear()
        logger.info("active instance unreachable — cleared servername=%s", active.servername)
        return 200, _no_active_envelope()
    state.touch()
    return 200, _coerce_envelope(envelope)


# ── HTTP plumbing ────────────────────────────────────────────────────────────────


class _BrailleHandler(BaseHTTPRequestHandler):
    """Routes requests to the `handle_*` functions. `state`/`nvim` are bound per-server."""

    # Bound by `make_handler`; declared here for clarity.
    state: ServerState
    nvim: NvimClient

    server_version = "braille-server/0.1"
    # HTTP/1.1 for proper status lines / Content-Length framing, but every response forces
    # `Connection: close` (see `_send` and the module docstring): the single serving thread
    # must never park on a keep-alive socket waiting for that client's next request.
    protocol_version = "HTTP/1.1"

    def _send(self, status: int, payload: Dict[str, Any]) -> None:
        body = json.dumps(payload).encode("utf-8")
        # Force a fresh connection per response so `handle()` does not loop on this socket:
        # one parked keep-alive connection would otherwise starve all other clients on the
        # single serving thread (see module docstring). The flag stops the server-side loop;
        # the header tells the client (httpx reconnects transparently).
        self.close_connection = True
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Connection", "close")
        self.end_headers()
        self.wfile.write(body)

    def _read_json(self) -> Any:
        """Read and parse the JSON body. Raises ValueError on malformed input."""
        length = int(self.headers.get("Content-Length") or 0)
        raw = self.rfile.read(length) if length > 0 else b""
        if not raw:
            return {}
        return json.loads(raw)

    def do_GET(self) -> None:  # noqa: N802 (http.server naming)
        path = urlparse(self.path).path
        try:
            if path == "/health":
                self._send(*handle_health(self.state))
            elif path == "/tools":
                self._send(*handle_tools(self.state, self.nvim))
            else:
                self._send(404, {"ok": False, "error": "not_found"})
        except Exception:  # never leak a stack trace as a dropped connection
            logger.exception("internal error handling GET %s", path)
            self._send(500, {"ok": False, "error": "internal_error"})

    def do_POST(self) -> None:  # noqa: N802
        path = urlparse(self.path).path
        try:
            body = self._read_json()
        except ValueError:
            self._send(*_bad_request())
            return
        if not isinstance(body, dict):
            self._send(*_bad_request())
            return
        try:
            if path == "/register":
                self._send(*handle_register(self.state, body))
            elif path == "/deregister":
                self._send(*handle_deregister(self.state, body))
            elif path == "/call":
                self._send(*handle_call(self.state, self.nvim, body))
            else:
                self._send(404, {"ok": False, "error": "not_found"})
        except Exception:
            logger.exception("internal error handling POST %s", path)
            self._send(500, {"ok": False, "error": "internal_error"})

    def log_message(self, fmt: str, *args: Any) -> None:
        # Route access logs through the module logger (debug) instead of stderr.
        logger.debug("%s - %s", self.address_string(), fmt % args)


def make_handler(state: ServerState, nvim: NvimClient):
    """Build a handler class with `state`/`nvim` bound (BaseHTTPRequestHandler is a class)."""
    return type("BrailleHandler", (_BrailleHandler,), {"state": state, "nvim": nvim})


def create_server(
    state: ServerState,
    nvim: NvimClient,
    *,
    host: str = "127.0.0.1",
    port: int = 8801,
) -> HTTPServer:
    """Build (but don't start) the single-threaded HTTP server bound to `host:port`.

    `daemon.py` owns starting it (`serve_forever`) and the idle-timeout loop that reads
    `state.idle_seconds()`. It is deliberately *not* a `ThreadingHTTPServer`: handlers run
    on the `serve_forever` (main) thread so pynvim's `attach` succeeds — see the module
    docstring.
    """
    return HTTPServer((host, port), make_handler(state, nvim))
