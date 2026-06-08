"""pynvim bridge to the active NeoVim instance.

The server owns **no** tool logic (PROTOCOL.md §1); it relays to the plugin's Lua
`manifest()` / `dispatch()` over the NeoVim socket. This module is that relay: it attaches
to a `v:servername` socket via pynvim, caches the connection (keyed by servername), and
runs `exec_lua`. Both processes are host-local, so attaching to the socket is trivial and
the plugin stays a passive RPC target.

The one error this module raises is `NvimUnreachable`: the registered socket can't be
reached (the instance exited without `/deregister`, or the connection went stale).
`app.py` maps that to `no_active_instance` and clears the slot, so Claude gets a clean
"no instance connected" message instead of a 500 (PROTOCOL.md §8, dead-socket handling).
"""

from __future__ import annotations

import threading
from typing import Any, Callable, Dict, Optional


class NvimUnreachable(Exception):
    """The active NeoVim socket could not be reached or the RPC call failed mid-flight.

    Raised on attach failure or when an `exec_lua` on an established connection errors
    (the instance is gone / the socket died). The caller treats this as
    `no_active_instance` and clears the active slot.
    """


def _default_attach(servername: str):
    # Imported lazily so this module (and `app.py`) stay importable for unit tests on a
    # box without pynvim; the real attach only happens when an instance is reached.
    import pynvim

    return pynvim.attach("socket", path=servername)


class NvimClient:
    """Caches one pynvim connection per servername; reconnects once on failure.

    `attach` is injectable for tests (a fake returning a stub Nvim). Connections are
    cached because a single registered instance is reached repeatedly; on any RPC failure
    the cached connection is evicted and one fresh attach is attempted before giving up —
    this rides over a connection that went stale without a live instance change.
    """

    def __init__(self, attach: Callable[[str], Any] = _default_attach) -> None:
        self._attach = attach
        self._lock = threading.Lock()
        self._conns: Dict[str, Any] = {}

    def _get(self, servername: str) -> Any:
        with self._lock:
            conn = self._conns.get(servername)
        if conn is not None:
            return conn
        try:
            conn = self._attach(servername)
        except Exception as exc:  # connection refused, missing socket, …
            raise NvimUnreachable(str(exc)) from exc
        with self._lock:
            self._conns[servername] = conn
        return conn

    def exec_lua(self, servername: str, code: str, *args: Any) -> Any:
        """Run `code` (with `args`) on `servername` via pynvim `exec_lua`.

        Tries the cached connection first; on failure evicts it and attempts exactly one
        fresh attach. A second failure surfaces as `NvimUnreachable`.
        """
        try:
            return self._get(servername).exec_lua(code, *args)
        except NvimUnreachable:
            raise
        except Exception:
            # The cached connection is dead — drop it and try once more from scratch.
            self.close(servername)
        try:
            return self._get(servername).exec_lua(code, *args)
        except NvimUnreachable:
            raise
        except Exception as exc:
            self.close(servername)
            raise NvimUnreachable(str(exc)) from exc

    def close(self, servername: str) -> None:
        with self._lock:
            conn = self._conns.pop(servername, None)
        if conn is not None:
            try:
                conn.close()
            except Exception:
                pass

    def close_all(self) -> None:
        with self._lock:
            conns = list(self._conns.values())
            self._conns.clear()
        for conn in conns:
            try:
                conn.close()
            except Exception:
                pass
