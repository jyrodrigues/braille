# braille-server

Host-side daemon for Braille — a thin HTTP router between the VM-side MCP and the active
NeoVim instance, plus the daemon lifecycle owner (auto-started, single-instance, idle
self-terminating).

Implements the host side of the wire contract in [`../PROTOCOL.md`](../PROTOCOL.md):
the five HTTP endpoints (§4), the active-instance slot, and relaying
`manifest()`/`dispatch()` to the plugin via pynvim `exec_lua` (§5.2). Owns no tool logic.

`braille_server/daemon.py` is the lifecycle owner (PROTOCOL.md §8): it auto-starts as a
single instance (per-port `flock` pidfile + a `/health` probe, so a second `:Braille`
exits `0` without binding) and self-terminates after `--idle-timeout` seconds with no
live instance.

```sh
uv run braille-server --host 127.0.0.1 --port 8801 --idle-timeout 300 --log-level info
```

Config precedence is *flag > env > default* (PROTOCOL.md §3): `--host`/`--port` fall back
to `BRAILLE_HOST`/`BRAILLE_PORT`. A logfile is written under
`$XDG_CACHE_HOME/braille/braille-server.log` (the plugin spawns the daemon detached, so
the logfile aids debugging).
