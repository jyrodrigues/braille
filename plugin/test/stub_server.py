#!/usr/bin/env python3
"""Minimal stand-in for braille-server, used by register_spec.lua.

Serves just the two endpoints `:Braille` touches — `/health` (§4.1) and `/register`
(§4.2), plus an idempotent `/deregister` (§4.3) — tracking the single active instance so
`/register` returns the previous `cwd` (null on the first call). Accepts `--host`/`--port`
exactly like the real daemon so it can stand in for `config.server_cmd` in the auto-start
test. Appends each register payload to `--log` (or `$BRAILLE_STUB_LOG`) so the spec can
assert the servername+cwd it received. Self-terminates after `--lifetime` seconds so a
detached instance from the auto-start path never leaks.
"""

from __future__ import annotations

import argparse
import json
import os
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


def make_handler(state: dict, logpath: str | None):
    class Handler(BaseHTTPRequestHandler):
        protocol_version = "HTTP/1.1"

        def _send(self, payload: dict) -> None:
            body = json.dumps(payload).encode("utf-8")
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def _read_body(self) -> dict:
            length = int(self.headers.get("Content-Length") or 0)
            raw = self.rfile.read(length) if length else b""
            return json.loads(raw or b"{}")

        def do_GET(self) -> None:  # noqa: N802
            if self.path == "/health":
                self._send({"ok": True, "active": state["cwd"] is not None})
            else:
                self.send_response(404)
                self.end_headers()

        def do_POST(self) -> None:  # noqa: N802
            body = self._read_body()
            if self.path == "/register":
                previous = state["cwd"]
                state["cwd"] = body.get("cwd")
                state["servername"] = body.get("servername")
                if logpath:
                    with open(logpath, "a", encoding="utf-8") as f:
                        f.write(json.dumps(
                            {"servername": body.get("servername"), "cwd": body.get("cwd")}
                        ) + "\n")
                self._send({"ok": True, "previous": previous})
            elif self.path == "/deregister":
                if body.get("servername") == state.get("servername"):
                    state["cwd"] = None
                    state["servername"] = None
                self._send({"ok": True})
            else:
                self.send_response(404)
                self.end_headers()

        def log_message(self, *_args) -> None:  # silence access logging
            pass

    return Handler


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--host", default="127.0.0.1")
    ap.add_argument("--port", type=int, default=8801)
    ap.add_argument("--lifetime", type=float, default=10.0)
    ap.add_argument("--log", default=os.environ.get("BRAILLE_STUB_LOG"))
    args = ap.parse_args()

    state = {"cwd": None, "servername": None}
    srv = ThreadingHTTPServer((args.host, args.port), make_handler(state, args.log))
    # Hard lifetime cap: a detached instance (auto-start test) cleans itself up.
    threading.Timer(args.lifetime, srv.shutdown).start()
    srv.serve_forever()


if __name__ == "__main__":
    main()
