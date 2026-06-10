---
id: "00023"
title: Fix single-threaded server starvation under HTTP/1.1 keep-alive
state: done
priority: 1
parent: "00021"
domains:
    - braille-architecture
files:
    - server/braille_server/app.py
    - server/braille_server/daemon.py
    - server/tests/test_app.py
    - mcp/braille_mcp/client.py
history:
    - at: 2026-06-10T01:13:26.445022797-03:00
      commit: 9c0de87
      change:
        - created
      editor: 1c87fb18-8f4f-4cc9-b226-95168bac86e5
    - at: 2026-06-10T02:39:24.31604541-03:00
      commit: 3b0d652
      change:
        - claimed
      editor: b174ec40-cf74-40a2-9e7f-68394a71fe61
    - at: 2026-06-10T02:44:05.763274782-03:00
      commit: "03142e0"
      change:
        - state:done
      editor: b174ec40-cf74-40a2-9e7f-68394a71fe61
completion-summary: |-
    Implemented option 1 (disable keep-alive), the recommended fix. In _BrailleHandler._send, set self.close_connection=True and send a 'Connection: close' header on every response, so BaseHTTPRequestHandler.handle() returns after one request instead of looping/blocking on the same socket's next request. This frees the single serving thread to accept new connections, removing the starvation while keeping plain HTTPServer (NOT ThreadingHTTPServer) — so the main-thread pynvim-attach invariant is untouched. Updated the module docstring + a class comment to explain the keep-alive decision alongside the existing main-thread rationale.

    No change needed to mcp/client.py: httpx transparently reconnects on Connection: close (verified live — 5 pooled calls, no errors, reconnects after server-side close).

    Tests: added two regression tests to test_app.py — test_http_response_forces_connection_close (asserts the header + that the server drops the socket, recv hits EOF) and test_idle_keepalive_connection_does_not_starve_new_client (held-open client A must not block client B on the one thread). Both fail (time out) against the pre-fix code and pass after, confirming they are real guards. Full suite green: 36 server tests (incl. live-nvim + the serve_forever ThreadingHTTPServer regression guard) + 18 mcp tests.
---
# Fix single-threaded server starvation under HTTP/1.1 keep-alive

## Problem
`server/braille_server/app.py` serves on a single-threaded `HTTPServer` with
`_BrailleHandler.protocol_version = "HTTP/1.1"`. With HTTP/1.1, connections default to
keep-alive, so `BaseHTTPRequestHandler.handle()` loops `handle_one_request()` and BLOCKS
on the next request from that same socket. Because the server is single-threaded
(`serve_forever` on the main thread), one client that holds a persistent connection parks
the only serving thread — and any OTHER client's connection is never accepted/serviced.

Reproduced this session: the in-VM shim (httpx, which keeps a pooled keep-alive
connection) was connected, and a separate host-side `curl http://127.0.0.1:8801/health`
established TCP but received 0 bytes and timed out.

## Why the obvious fix is wrong
Do NOT switch to `ThreadingHTTPServer`. The single-main-thread design is deliberate and
required: `daemon.py` runs `serve_forever()` on the **main thread** because pynvim's
asyncio loop installs signal handlers (`set_wakeup_fd`) on attach, which only works on the
main thread of the main interpreter. Running handlers (and thus `pynvim.attach`) on worker
threads breaks every `/tools`/`/call`. See the module docstring in `app.py` (lines ~12-18)
and the bug history (task 00019).

Also note: concurrent `exec_lua` on one nvim socket is itself unsafe, so we WANT request
handling serialized w.r.t. nvim — the bug is specifically that an *idle* keep-alive
connection blocks *accepting* new ones.

## Options (evaluate, pick one, justify in the summary)
1. **Disable keep-alive (simplest).** Force `Connection: close` on every response so each
   request uses a fresh short-lived connection and the handler returns promptly, freeing
   the thread to accept the next connection. Concretely: set
   `self.close_connection = True` (or send the `Connection: close` header and ensure
   `protocol_version`/handler closes) so `handle()` does not loop. Cost: the shim
   re-establishes a connection per call — fine for this low call volume, all host-local.
2. **Selector/poll loop.** Replace the blocking serve with a `selectors`-based accept loop
   that interleaves accepting new connections with reading from parked keep-alive ones,
   still dispatching nvim work serially on the main thread. More code; only do this if (1)
   is somehow insufficient.

Recommendation: start with option 1 (disable keep-alive); it directly removes the
starvation with minimal risk and preserves the single-thread/main-thread invariant.

## Changes
- `server/braille_server/app.py`: implement the chosen fix in `_BrailleHandler` (and/or
  `create_server`). Keep `HTTPServer` (not threading). Update the module docstring to
  explain the keep-alive decision alongside the existing main-thread rationale.
- If option 1: verify the shim (`mcp/braille_mcp/client.py`, httpx) still works when the
  server closes connections each response (httpx will reconnect; confirm no errors).

## Acceptance criteria
- With the shim connected and actively used, a concurrent host-side
  `curl http://127.0.0.1:8801/health` returns `{"ok":true,...}` promptly (no 0-byte
  timeout).
- `/tools` and `/call` still work end-to-end (manifest fetch + a real tool call).
- Single-thread + main-thread-serving invariant preserved (no `ThreadingHTTPServer`).
- `server/tests/test_app.py` still passes; add a test or a documented manual repro for the
  concurrency fix.

## Test
`cd server && uv run pytest` (see `server/README.md` for the exact runner). Plus the manual
two-client curl repro described above.

## Cross-reference
Relates to the host-side diagnostic task (the `--status`/curl probes there assume a
host client can reach the server while the shim is connected — this fix is what makes that
reliable).
