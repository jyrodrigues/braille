"""The lifecycle owner — CLI entry point, single-instance guard, idle self-kill.

`braille-server` is auto-started **detached** by the plugin (`:Braille` → spawn via
`setup({server_cmd=...})`) and is expected to behave like a well-mannered daemon
(PROTOCOL.md §8): it must be *idempotent* (two `:Braille` calls never spawn two servers)
and it must *clean up after itself* (exit once no instance has been live for a while, so a
forgotten daemon doesn't linger).

This module wires the pure pieces from `app.py`/`state.py`/`nvim_client.py` into a running
process:

- **Config (PROTOCOL.md §3).** `--host`/`--port`/`--idle-timeout`/`--log-level`, with
  precedence *flag > env (`BRAILLE_HOST`/`BRAILLE_PORT`) > default*. argparse defaults are
  seeded from the environment, so an explicit flag always wins.
- **Single instance (§8).** A per-port pidfile under the cache dir is `flock`-ed
  exclusively; if another live instance holds it we exit `0` quietly. A `/health` probe
  before binding makes the common "second `:Braille`" path exit `0` *without binding*, and
  an `EADDRINUSE` on bind is the race backstop.
- **Idle self-termination (§8).** A background watcher checks every ~10s; once **no**
  instance is registered/reachable for `--idle-timeout` seconds (default 300) the process
  shuts down cleanly. Any `/register` or successful reach of the instance resets the clock
  (handled in `state.py`); a registered instance keeps the daemon alive. A dead socket is
  cleared both reactively (a failed `/tools`/`/call`) and proactively (each watcher tick
  probes the registered socket and clears the slot if it's gone); either way the idle clock
  then runs and reaps the daemon even if Claude never calls again.

`main()` returns the process exit code (`0` on a clean run or a no-op duplicate launch).
"""

from __future__ import annotations

import argparse
import errno
import fcntl
import json
import logging
import os
import signal
import socket
import sys
import threading
import time
import urllib.request
from http.server import HTTPServer
from pathlib import Path
from typing import List, Optional

from .app import create_server
from .nvim_client import NvimClient
from .state import ActiveInstance, ServerState

logger = logging.getLogger("braille_server")

DEFAULT_HOST = "127.0.0.1"
DEFAULT_PORT = 8801
DEFAULT_IDLE_TIMEOUT = 300.0
DEFAULT_LOG_LEVEL = "info"

# The watcher samples the idle clock on this cadence. Capped at ~10s (PROTOCOL.md §8) but
# halved for short timeouts so a small `--idle-timeout` (e.g. in tests) still exits promptly.
_MAX_CHECK_INTERVAL = 10.0
_MIN_CHECK_INTERVAL = 0.5

_LOG_LEVELS = {
    "debug": logging.DEBUG,
    "info": logging.INFO,
    "warning": logging.WARNING,
    "error": logging.ERROR,
    "critical": logging.CRITICAL,
}


# ── Configuration (PROTOCOL.md §3) ────────────────────────────────────────────────


def _env(name: str, default: str) -> str:
    """Read an env var, treating an empty string the same as unset (matches the plugin)."""
    value = os.environ.get(name)
    return value if value not in (None, "") else default


def parse_args(argv: Optional[List[str]] = None) -> argparse.Namespace:
    """Parse the daemon flags. Defaults come from the environment so *flag > env > default*.

    `--host`/`--port` fall back to `BRAILLE_HOST`/`BRAILLE_PORT` then the hard defaults;
    `--idle-timeout`/`--log-level` are flag-only (no documented env) per PROTOCOL.md §3.
    """
    parser = argparse.ArgumentParser(
        prog="braille-server",
        description="Braille host daemon: thin HTTP router + lifecycle owner.",
    )
    parser.add_argument(
        "--host",
        default=_env("BRAILLE_HOST", DEFAULT_HOST),
        help="Bind address (default: $BRAILLE_HOST or 127.0.0.1).",
    )
    parser.add_argument(
        "--port",
        type=int,
        default=int(_env("BRAILLE_PORT", str(DEFAULT_PORT))),
        help="Listen port (default: $BRAILLE_PORT or 8801).",
    )
    parser.add_argument(
        "--idle-timeout",
        type=float,
        default=DEFAULT_IDLE_TIMEOUT,
        dest="idle_timeout",
        help="Self-terminate after this many seconds with no live instance (default: 300).",
    )
    parser.add_argument(
        "--log-level",
        default=DEFAULT_LOG_LEVEL,
        dest="log_level",
        help="Log verbosity: debug|info|warning|error|critical (default: info).",
    )
    parser.add_argument(
        "--status",
        action="store_true",
        help=(
            "Host-operator diagnostic: print the active instance "
            "(servername, cwd, idle, live/dead socket) for --port and exit. "
            "Reads the daemon's status file; never queries the VM-facing API."
        ),
    )
    return parser.parse_args(argv)


# ── Cache dir, logging ────────────────────────────────────────────────────────────


def _cache_dir() -> Path:
    """The Braille cache dir: `$XDG_CACHE_HOME/braille` or `~/.cache/braille`.

    Holds the per-port pidfile and the daemon logfile — both useful because the plugin
    spawns the daemon detached, with no terminal to watch.
    """
    base = os.environ.get("XDG_CACHE_HOME") or os.path.join(os.path.expanduser("~"), ".cache")
    return Path(base) / "braille"


def setup_logging(level_name: str) -> None:
    """Configure the `braille_server` logger: stderr always, plus a logfile if writable.

    Replaces existing handlers so repeated `main()` calls (e.g. under test) don't stack
    them. The file handler is best-effort — a read-only cache dir must not stop the daemon.
    """
    level = _LOG_LEVELS.get(level_name.lower(), logging.INFO)
    fmt = logging.Formatter("%(asctime)s %(levelname)s %(name)s: %(message)s")

    root = logging.getLogger("braille_server")
    root.setLevel(level)
    root.propagate = False
    for handler in list(root.handlers):
        root.removeHandler(handler)

    stream = logging.StreamHandler()  # stderr
    stream.setFormatter(fmt)
    root.addHandler(stream)

    try:
        cache = _cache_dir()
        cache.mkdir(parents=True, exist_ok=True)
        file_handler = logging.FileHandler(cache / "braille-server.log")
        file_handler.setFormatter(fmt)
        root.addHandler(file_handler)
    except OSError:
        logger.debug("could not open logfile under %s; stderr only", _cache_dir())


# ── Host-operator status file (`braille-server --status`) ─────────────────────────
#
# "Who is connected?" for the *host* operator. The active instance's identity
# (`servername` socket path, `cwd`) must NEVER reach the VM (invariant #3 / PROTOCOL.md
# §1, §7 — "no socket discovery"), so this is deliberately a host-only side channel:
# the running daemon mirrors its `ActiveInstance` to a per-port file under the cache dir
# on every register/clear (via `ServerState.on_change`), and a separate short-lived
# `braille-server --status` invocation reads that file. No new HTTP surface is added, so
# the VM-facing attack surface (`/tools`, `/call`) is unchanged — the chosen mechanism
# over a `/status` endpoint, which the VM could reach (the server binds the host gateway
# IP, not loopback) without a fragile source-address guard.


def _status_path(port: int) -> Path:
    """Per-*port* status file, mirroring the pidfile so it tracks the right daemon."""
    return _cache_dir() / f"braille-server-{port}.status"


def _write_status_file(path: Path, instance: Optional[ActiveInstance]) -> None:
    """Mirror (or clear) the active-instance identity for `--status`. Best-effort.

    Writes `{servername, cwd, registered_at}` atomically on register, removes the file on
    clear/deregister. Bound as `ServerState.on_change`, so it runs on the request thread;
    a failure here must never disturb request handling — hence the broad `OSError` guard.
    """
    try:
        if instance is None:
            path.unlink(missing_ok=True)
            return
        path.parent.mkdir(parents=True, exist_ok=True)
        payload = json.dumps(
            {
                "servername": instance.servername,
                "cwd": instance.cwd,
                "registered_at": instance.registered_at,
            }
        )
        tmp = path.with_name(path.name + ".tmp")
        tmp.write_text(payload, encoding="utf-8")
        tmp.replace(path)  # atomic swap so a reader never sees a half-written file
    except OSError:
        logger.debug("could not update status file %s", path, exc_info=True)


def _socket_reachable(servername: str, timeout: float = 0.5) -> bool:
    """True iff the NeoVim `v:servername` (a host-local AF_UNIX socket) accepts a connect.

    A raw connect — no pynvim import — mirrors the dead-socket detection elsewhere and lets
    `--status` distinguish a live instance from one that exited without deregistering.
    """
    if not isinstance(servername, str) or not servername:
        return False
    if not hasattr(socket, "AF_UNIX"):  # non-POSIX host: can't probe a unix socket
        return False
    sock = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    try:
        sock.settimeout(timeout)
        sock.connect(servername)
        return True
    except OSError:
        return False
    finally:
        sock.close()


def _print_status(port: int) -> int:
    """Print the active-instance diagnostic for the host operator; always returns `0`.

    Reads the per-port status file the running daemon maintains and probes the recorded
    socket so a daemon that died (or an instance that vanished) reads as unreachable rather
    than as falsely connected.
    """
    path = _status_path(port)
    try:
        raw = path.read_text(encoding="utf-8")
    except OSError:
        raw = ""

    data: Optional[dict] = None
    if raw.strip():
        try:
            parsed = json.loads(raw)
        except ValueError:
            parsed = None
        if isinstance(parsed, dict):
            data = parsed

    if not data or not isinstance(data.get("servername"), str):
        print("braille-server: no active instance is registered.")
        return 0

    servername = data["servername"]
    cwd = data.get("cwd")
    registered_at = data.get("registered_at")
    reachable = _socket_reachable(servername)

    print(f"servername: {servername}")
    print(f"cwd:        {cwd}")
    if isinstance(registered_at, (int, float)):
        idle = max(0.0, time.time() - registered_at)
        when = time.strftime("%Y-%m-%d %H:%M:%S", time.localtime(registered_at))
        print(f"registered: {when}")
        print(f"idle:       {idle:.0f}s (since register)")
    print(
        "socket:     "
        + ("reachable" if reachable else "unreachable (instance gone?)")
    )
    return 0


# ── Single-instance guard (PROTOCOL.md §8) ────────────────────────────────────────


def _pidfile_path(port: int) -> Path:
    """Per-*port* pidfile, so single-instance is enforced per listen port."""
    return _cache_dir() / f"braille-server-{port}.pid"


class PidFileLock:
    """An exclusive `flock` on a pidfile — held for the process lifetime.

    `acquire()` returns `False` (rather than raising) when another live process holds the
    lock, so the caller can exit `0` quietly. The kernel drops the `flock` automatically
    when the holder dies, so a crashed daemon never wedges the next start — only a stale
    file remains, which we re-lock and overwrite.
    """

    def __init__(self, path: Path) -> None:
        self._path = path
        self._fd: Optional[int] = None

    def acquire(self) -> bool:
        self._path.parent.mkdir(parents=True, exist_ok=True)
        fd = os.open(str(self._path), os.O_RDWR | os.O_CREAT, 0o644)
        try:
            fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except OSError:
            os.close(fd)
            return False
        self._fd = fd
        return True

    def write_pid(self) -> None:
        """Record our pid (diagnostics only — the lock, not the contents, is the guard)."""
        if self._fd is None:
            return
        os.ftruncate(self._fd, 0)
        os.write(self._fd, f"{os.getpid()}\n".encode("utf-8"))
        os.fsync(self._fd)

    def release(self) -> None:
        if self._fd is None:
            return
        fd, self._fd = self._fd, None
        try:
            try:
                os.unlink(str(self._path))
            except OSError:
                pass
            fcntl.flock(fd, fcntl.LOCK_UN)
        finally:
            os.close(fd)


def _health_ok(host: str, port: int, timeout: float = 0.5) -> bool:
    """`GET /health` against `host:port`; True iff it answers `200` with `ok:true`.

    Used to make the common "second `:Braille`" path exit `0` *without binding*: if a
    server is already serving the port, this daemon is redundant.
    """
    probe_host = "127.0.0.1" if host in ("0.0.0.0", "::", "") else host
    url = f"http://{probe_host}:{port}/health"
    try:
        with urllib.request.urlopen(url, timeout=timeout) as resp:  # noqa: S310 (localhost)
            if resp.status != 200:
                return False
            return bool(json.loads(resp.read()).get("ok"))
    except Exception:
        return False


# ── Idle self-termination (PROTOCOL.md §8) ────────────────────────────────────────


def _should_self_terminate(state: ServerState, idle_timeout: float) -> bool:
    """True when there is no registered instance and the idle clock has expired.

    A registered instance keeps the daemon alive; its slot is cleared either reactively by
    a failed `/tools`/`/call` or proactively by the idle-watch liveness probe
    (`_probe_active_liveness`), after which `active` is `None` and the clock — last reset at
    that instance's last reach — runs out and this returns True.
    """
    return state.active is None and state.idle_seconds() >= idle_timeout


def _probe_active_liveness(state: ServerState) -> None:
    """If an instance is registered, verify its socket still answers; clear the slot if not.

    Without this, a NeoVim that quit/crashed without `POST /deregister` is only noticed
    *reactively* on the next `/tools`/`/call` that fails to reach it. If Claude never calls
    again the slot stays "active" forever and the daemon never reaps itself (orphan process
    pinning the port). Probing here makes detection proactive: once the slot is cleared,
    `_should_self_terminate` takes over unchanged.

    Why a raw socket connect and **not** pynvim: this runs on the idle-watch *background*
    thread, but a fresh `pynvim.attach` installs asyncio signal handlers (`set_wakeup_fd`)
    that only work on the main thread (see `app.py`'s docstring), so a worker-thread attach
    raises for the wrong reason and would false-positive a *live* instance as dead. Reusing
    the cached main-thread connection for an off-thread `exec_lua` is likewise unsafe
    (concurrent use of one nvim socket). `_socket_reachable` is a plain AF_UNIX `connect()`
    — thread-safe, and more authoritative than an `os.stat` of the socket path because a
    crash can leave a stale socket *file* that no longer accepts a connection (ECONNREFUSED).

    Deliberately does NOT `touch()` the idle clock on success: a liveness probe is not user
    activity. A registered+reachable instance already keeps the daemon alive
    (`_should_self_terminate` requires `active is None`), so touching would buy nothing while
    it lives and would only push back the reap once it dies (the clock should reflect the
    last *real* reach, not the last probe).
    """
    active = state.active
    if active is None:
        return
    if not _socket_reachable(active.servername):
        state.clear()
        logger.info(
            "active instance socket unreachable on idle-watch — cleared servername=%s",
            active.servername,
        )


def _idle_watch(
    state: ServerState,
    server: HTTPServer,
    stop: threading.Event,
    idle_timeout: float,
) -> None:
    """Background loop: probe the registered instance, then shut down once idle past the timeout."""
    interval = min(_MAX_CHECK_INTERVAL, max(_MIN_CHECK_INTERVAL, idle_timeout / 2.0))
    while not stop.wait(interval):
        _probe_active_liveness(state)  # clear a silently-dead instance before checking idle
        if _should_self_terminate(state, idle_timeout):
            logger.info(
                "no active instance for >=%ss — self-terminating", idle_timeout
            )
            server.shutdown()  # safe: we are not the serve_forever() thread
            return


def _install_signal_handlers(server: HTTPServer) -> None:
    """Shut down cleanly on SIGTERM/SIGINT. No-op when not on the main thread (tests)."""

    def handler(signum, frame):  # noqa: ANN001
        logger.info("received signal %s — shutting down", signum)
        # shutdown() blocks until serve_forever() returns; the signal runs on the main
        # thread *inside* serve_forever, so it must be dispatched to a helper thread.
        threading.Thread(target=server.shutdown, daemon=True).start()

    for sig in (signal.SIGTERM, signal.SIGINT):
        try:
            signal.signal(sig, handler)
        except ValueError:
            # signal.signal only works on the main thread; harmless to skip elsewhere.
            pass


def run(
    server: HTTPServer,
    state: ServerState,
    nvim: NvimClient,
    *,
    idle_timeout: float,
) -> None:
    """Serve until shutdown (idle timeout or signal), then tear everything down."""
    stop = threading.Event()
    _install_signal_handlers(server)
    watcher = threading.Thread(
        target=_idle_watch,
        args=(state, server, stop, idle_timeout),
        name="braille-idle-watch",
        daemon=True,
    )
    watcher.start()
    try:
        server.serve_forever()
    finally:
        stop.set()
        nvim.close_all()
        server.server_close()


# ── Entry point ───────────────────────────────────────────────────────────────────


def main(argv: Optional[List[str]] = None) -> int:
    """Start the daemon. Returns the process exit code (`0` for a clean / no-op run)."""
    args = parse_args(argv)

    # `--status` is a short-lived host-operator query, not a daemon start: print the active
    # instance from the status file and exit before any logging/lock/bind side effects.
    if args.status:
        return _print_status(args.port)

    setup_logging(args.log_level)

    # Already serving this port? Then we are redundant — exit without binding (§8).
    if _health_ok(args.host, args.port):
        logger.info(
            "braille-server already healthy on %s:%d — nothing to do", args.host, args.port
        )
        return 0

    # Single-instance lock guards the start-time race (two `:Braille` before either is up).
    lock = PidFileLock(_pidfile_path(args.port))
    if not lock.acquire():
        logger.info("another braille-server is starting on port %d — exiting", args.port)
        return 0

    status_path = _status_path(args.port)
    try:
        # Mirror the active instance to the host-only status file on every register/clear.
        state = ServerState(
            on_change=lambda inst: _write_status_file(status_path, inst)
        )
        nvim = NvimClient()
        try:
            server = create_server(state, nvim, host=args.host, port=args.port)
        except OSError as exc:
            if exc.errno == errno.EADDRINUSE:
                logger.info("port %d already bound — exiting", args.port)
                return 0  # another daemon owns the port (and its status file): leave it
            raise
        lock.write_pid()
        logger.info(
            "braille-server listening on %s:%d (idle-timeout %ss)",
            args.host,
            args.port,
            args.idle_timeout,
        )
        run(server, state, nvim, idle_timeout=args.idle_timeout)
        # Clean exit of the owning daemon: drop our stale identity so `--status` is honest.
        _write_status_file(status_path, None)
        return 0
    finally:
        lock.release()


if __name__ == "__main__":  # pragma: no cover
    sys.exit(main())
