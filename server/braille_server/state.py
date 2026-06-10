"""The single active-instance slot.

braille-server controls **at most one** NeoVim instance at a time (PROTOCOL.md
invariant #2). This module owns that one slot — who is registered, when, and when it was
last reached — and nothing else. It has no knowledge of HTTP or pynvim; `app.py` drives
it and `daemon.py` (the lifecycle owner) reads `idle_seconds()` to decide when to
self-terminate.

All access is guarded by a lock because two threads touch this state concurrently: the
request-handling thread (the single-threaded `HTTPServer`'s `serve_forever` thread, which
runs `/register`/`/call`/…) and `daemon.py`'s background idle-watch thread, which reads
`active`/`idle_seconds()` to decide when to self-terminate.
"""

from __future__ import annotations

import threading
import time
from dataclasses import dataclass
from typing import Callable, Optional


@dataclass(frozen=True)
class ActiveInstance:
    """The currently controlled NeoVim instance.

    `servername` is its `v:servername` socket path (what pynvim attaches to); `cwd` is its
    root (`getcwd()`), used both for `previous` reporting and as the path-confinement root.
    `registered_at` is a wall-clock timestamp, for logging/diagnostics only.
    """

    servername: str
    cwd: str
    registered_at: float


class ServerState:
    """Thread-safe holder of the one active-instance slot plus an idle clock.

    The idle clock uses an injectable monotonic `clock` (defaulting to
    `time.monotonic`) so the lifecycle's idle-timeout and its tests are deterministic.
    Every successful registration or reach of the instance `touch()`es it, resetting the
    idle countdown (PROTOCOL.md §8).

    An optional `on_change(active)` callback fires whenever the slot *changes* (register,
    or a deregister/clear that actually emptied it), passing the new `ActiveInstance` or
    `None`. `daemon.py` uses it to mirror the identity to a host-only status file for
    `braille-server --status`; it is invoked outside the lock (the single request thread is
    the only writer, so there is no interleaving) and must not raise.
    """

    def __init__(
        self,
        *,
        clock: Callable[[], float] = time.monotonic,
        on_change: Optional[Callable[[Optional[ActiveInstance]], None]] = None,
    ) -> None:
        self._clock = clock
        self._on_change = on_change
        self._lock = threading.RLock()
        self._active: Optional[ActiveInstance] = None
        self._last_activity = clock()

    @property
    def active(self) -> Optional[ActiveInstance]:
        with self._lock:
            return self._active

    def _notify(self, active: Optional[ActiveInstance]) -> None:
        if self._on_change is not None:
            self._on_change(active)

    def register(self, servername: str, cwd: str) -> Optional[str]:
        """Make `servername` the sole active instance, revoking any previous.

        Returns the *previous* instance's `cwd` (or `None` if there was none) so the
        plugin can print "now controlling" vs. "switched (revoked: …)". Resets the idle
        clock.
        """
        with self._lock:
            previous = self._active.cwd if self._active else None
            self._active = ActiveInstance(
                servername=servername, cwd=cwd, registered_at=time.time()
            )
            self._last_activity = self._clock()
            new_active = self._active
        self._notify(new_active)
        return previous

    def deregister(self, servername: str) -> None:
        """Clear the slot iff `servername` is the active one. Idempotent otherwise.

        Deregistering a non-active or unknown servername is a no-op (PROTOCOL.md §4.3).
        """
        with self._lock:
            changed = (
                self._active is not None and self._active.servername == servername
            )
            if changed:
                self._active = None
        if changed:
            self._notify(None)

    def clear(self) -> None:
        """Drop the active instance unconditionally (used when its socket is found dead)."""
        with self._lock:
            changed = self._active is not None
            self._active = None
        if changed:
            self._notify(None)

    def touch(self) -> None:
        """Reset the idle clock — called on every successful reach of the instance."""
        with self._lock:
            self._last_activity = self._clock()

    def idle_seconds(self) -> float:
        """Seconds since the last registration or successful reach of the instance."""
        with self._lock:
            return self._clock() - self._last_activity
