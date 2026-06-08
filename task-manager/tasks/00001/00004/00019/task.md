---
id: "00019"
title: 'braille-server: pynvim attach fails on ThreadingHTTPServer worker threads (set_wakeup_fd); /tools & /call always disconnected'
state: done
priority: 3
parent: "00004"
domains:
    - braille-architecture
files:
    - server/braille_server/app.py
    - server/braille_server/daemon.py
    - server/braille_server/nvim_client.py
    - server/tests/test_app.py
history:
    - at: 2026-06-07T23:11:13.802715115-03:00
      commit: 787d904
      change:
        - created
      editor: 64b5d12d-9514-4934-be1b-873d49cb54ad
    - at: 2026-06-07T23:14:13.106656361-03:00
      commit: c7afe3f
      change:
        - claimed
      editor: f3756073-5673-4d1a-aa25-8c023674a728
    - at: 2026-06-07T23:39:56.528774327-03:00
      commit: c1a0cd5
      change:
        - state:done
      editor: f3756073-5673-4d1a-aa25-8c023674a728
completion-summary: |-
    Fixed braille-server's host->nvim relay so /tools & /call work. Switched create_server from ThreadingHTTPServer to single-threaded HTTPServer (Option A): handlers, and thus pynvim attach/exec_lua, now run on daemon.run()'s main thread. Updated import + type hints in daemon.py, and the state.py docstring (lock still needed because the idle-watch thread reads state concurrently with the request thread).

    Root cause nuance vs the task body: on the installed pynvim 0.6.0 the literal set_wakeup_fd crash is guarded by an import-time 'main_thread = current_thread()' binding in pynvim base.py, so the bug only fires when pynvim is FIRST imported on a non-main (worker) thread — which is exactly what ThreadingHTTPServer did on the first /call. HTTPServer makes that first import+attach happen on the real main thread, where set_wakeup_fd succeeds. Verified necessity: e2e = 19 passed/27 failed with ThreadingHTTPServer+jget-fix vs 46 passed/0 failed with HTTPServer.

    DIVERGENCE 1: e2e was ALSO blocked by a separate pre-existing harness bug (not in the task's file list). test/e2e.sh's jget() used 'python3 - <<HEREDOC', where '-' makes Python read its program from the heredoc, shadowing the piped JSON so json.load(sys.stdin) always got an empty stream — every jget-based assertion failed regardless of the server. Fixed to 'python3 -c' so stdin stays the pipe. This was required to satisfy the task's 'e2e must go green' verification.

    DIVERGENCE 2: the obvious regression test (main-thread pynvim.attach probe to wait for nvim) silently MASKS the bug, because that main-thread import binds pynvim's main_thread and the worker-thread guard then skips signal setup. Replaced it with a subprocess-based test (server/tests/test_app.py::test_real_attach_through_serve_forever_thread) that runs the real server with serve_forever on the subprocess main thread, POSTs /call+/tools from a side thread, and waits for nvim via a raw AF_UNIX connect (never importing pynvim on the main thread). It is green on HTTPServer and fails with no_active_instance on ThreadingHTTPServer (confirmed both ways).

    Verification: server pytest 34 passed; test/e2e.sh 46 passed/0 failed end-to-end.
---
braille-server can never reach the active NeoVim instance: every /tools and /call returns {"connected":false}/no_active_instance even when an instance is registered and healthy. Discovered by the new end-to-end harness (test/e2e.sh) wiring all three components together for real.

## Root cause
app.py `create_server()` builds a `ThreadingHTTPServer`, so every request runs on a worker thread. `nvim_client.NvimClient.exec_lua` calls `pynvim.attach("socket", ...)` ON THAT WORKER THREAD. pynvim's asyncio event loop sets up signal handlers on connect/every blocking request:

    RuntimeError: set_wakeup_fd only works in main thread of the main interpreter
      ... pynvim/msgpack_rpc/event_loop/asyncio.py: _setup_signals -> add_signal_handler

`app.handle_tools`/`handle_call` catch this as `NvimUnreachable`, clear the active slot, and return disconnected. So the server is non-functional for its core job, on EVERY call. (As a side effect it also wipes the registration, which breaks single-active `previous` reporting.)

## Why unit tests missed it
server/tests inject a FAKE `attach` into NvimClient, so the real pynvim+thread interaction is never exercised. The bug only appears against a real nvim socket from the daemon process.

## Verified fix direction
pynvim must be driven from the MAIN thread (or one consistent thread that owns the loop). I verified that making requests run on the main thread fixes it completely (connected:true, 7 tools, repeated /call ok, daemon SIGTERM handler survives):

Option A (smallest): use stdlib `http.server.HTTPServer` instead of `ThreadingHTTPServer` in `create_server`. `daemon.run()` already calls `server.serve_forever()` on the main thread with the idle-watch on a side thread, so handlers then run on the main thread and pynvim attach works. Tradeoff: requests serialize — which is arguably correct for a single shared nvim socket (concurrent exec_lua on one socket is itself risky). Update the `ThreadingHTTPServer` type hints in app.py/daemon.py and the state.py/app.py docstrings that mention concurrent requests.

Option B (keep concurrency): keep ThreadingHTTPServer but marshal all pynvim work onto a single dedicated nvim-owning thread/loop (queue + futures), so attach/exec_lua always run there.

Recommend Option A unless concurrency is actually needed (it isn't for one instance).

## How to verify the fix
Run `test/e2e.sh` (committed under task 00017). It must go green end-to-end. It exercises the full path fake_mcp_client.py -> braille-mcp -> HTTP -> braille-server -> pynvim -> nvim. Also add a regression test in server/tests that drives a REAL (or main-thread) nvim attach rather than the injected fake, so threading regressions are caught in unit tests.

## Files
server/braille_server/app.py (create_server / handle_tools / handle_call), server/braille_server/daemon.py (run/serve_forever, type hints), server/braille_server/nvim_client.py (attach), server/tests/test_app.py (add real-attach regression test).
