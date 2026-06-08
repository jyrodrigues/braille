# braille-server

Host-side daemon for Braille — a thin HTTP router between the VM-side MCP and the active
NeoVim instance, plus the daemon lifecycle owner (auto-started, single-instance, idle
self-terminating).

Implements the host side of the wire contract in [`../PROTOCOL.md`](../PROTOCOL.md):
the five HTTP endpoints (§4), the active-instance slot, and relaying
`manifest()`/`dispatch()` to the plugin via pynvim `exec_lua` (§5.2). Owns no tool logic.

Skeleton only at this stage; implementation lands in `braille_server/daemon.py`.

```sh
uv run braille-server --host 127.0.0.1 --port 8801 --idle-timeout 300
```
