"""HTTP client to braille-server (the host daemon), seen from inside the VM.

A thin wrapper over httpx that speaks the two endpoints the MCP shim needs:
`GET /tools` (the live manifest) and `POST /call` (forward one tool call). It does
*not* interpret the response envelope — that translation lives in `server.py`. Its
only opinion is the host↔VM transport boundary: a connection that cannot be reached
is surfaced as `ServerUnreachable`, which `server.py` maps to the `server_unreachable`
code in PROTOCOL.md §5.3. Everything else (tool-level errors, bad_request, 500s) comes
back as a JSON envelope and is passed through verbatim.

Config is read from `BRAILLE_HOST` (host gateway IP as seen from the VM, default
`127.0.0.1`) and `BRAILLE_PORT` (default `8801`) per PROTOCOL.md §3.
"""

from __future__ import annotations

import os
from dataclasses import dataclass
from typing import Any, Mapping, Optional

import httpx

DEFAULT_HOST = "127.0.0.1"
DEFAULT_PORT = 8801
DEFAULT_TIMEOUT = 10.0


class ServerUnreachable(Exception):
    """braille-server could not be reached at BRAILLE_HOST:BRAILLE_PORT.

    Raised for transport-layer faults (connection refused, DNS failure, timeout) —
    i.e. the host daemon isn't running or the port isn't open from the VM. The shim
    translates this into the `server_unreachable` message for Claude.
    """


@dataclass(frozen=True)
class Config:
    """Resolved MCP configuration. See PROTOCOL.md §3."""

    host: str = DEFAULT_HOST
    port: int = DEFAULT_PORT
    timeout: float = DEFAULT_TIMEOUT

    @property
    def base_url(self) -> str:
        return f"http://{self.host}:{self.port}"

    @classmethod
    def from_env(cls, env: Optional[Mapping[str, str]] = None) -> "Config":
        env = os.environ if env is None else env
        host = env.get("BRAILLE_HOST") or DEFAULT_HOST
        port_raw = env.get("BRAILLE_PORT")
        try:
            port = int(port_raw) if port_raw else DEFAULT_PORT
        except (TypeError, ValueError):
            port = DEFAULT_PORT
        return cls(host=host, port=port)


def _as_envelope(body: Any) -> dict:
    """Coerce a /call response body into the standard envelope shape.

    The server is supposed to always return `{ok, result, warnings, error}` (even for
    400/500, where it sends `{ok:false, error:...}`). We stay lenient: anything that
    isn't a JSON object is treated as an internal error rather than crashing the shim.
    """
    if not isinstance(body, dict):
        return {"ok": False, "result": None, "warnings": [], "error": "internal_error"}
    return body


class BrailleClient:
    """Async HTTP client for the two endpoints the shim uses.

    A single `httpx.AsyncClient` is created lazily and reused. Tests inject their own
    client (e.g. one backed by `httpx.MockTransport`) so no real socket is needed.
    """

    def __init__(self, config: Config, client: Optional[httpx.AsyncClient] = None):
        self._config = config
        self._client = client
        self._owns_client = client is None

    @property
    def config(self) -> Config:
        return self._config

    def _http(self) -> httpx.AsyncClient:
        if self._client is None:
            self._client = httpx.AsyncClient(
                base_url=self._config.base_url, timeout=self._config.timeout
            )
        return self._client

    async def fetch_manifest(self) -> dict:
        """GET /tools → `{connected, tools}`.

        Raises `ServerUnreachable` on transport failure. A reachable-but-malformed
        response is treated as "not connected" so `list_tools` degrades gracefully
        rather than throwing inside the MCP loop.
        """
        try:
            resp = await self._http().get("/tools")
        except httpx.HTTPError as exc:
            raise ServerUnreachable(str(exc)) from exc
        try:
            body = resp.json()
        except ValueError:
            return {"connected": False, "tools": []}
        if not isinstance(body, dict):
            return {"connected": False, "tools": []}
        return body

    async def call(self, tool: str, args: dict) -> dict:
        """POST /call → the response envelope (PROTOCOL.md §5.1).

        Raises `ServerUnreachable` on transport failure. Tool-level errors (200 with
        `error` set) and HTTP-layer faults (400/500 with a JSON envelope) are returned
        as-is for `server.py` to translate.
        """
        try:
            resp = await self._http().post("/call", json={"tool": tool, "args": args})
        except httpx.HTTPError as exc:
            raise ServerUnreachable(str(exc)) from exc
        try:
            body = resp.json()
        except ValueError:
            body = None
        return _as_envelope(body)

    async def aclose(self) -> None:
        if self._client is not None and self._owns_client:
            await self._client.aclose()
            self._client = None
