# braille-server

> **Distribution note.** `braille-server` now ships as a **Go binary** built from
> `cmd/braille-server` (logic in `internal/server`). Build it from the repo root with
> `make build` / `make install` / `go install ./cmd/...` — no `uv`, no Python. The Python
> sources in this directory are **superseded** and will be removed in the cutover task; the
> wire contract is unchanged. See the root [README.md](../README.md#quickstart) for install
> and host/VM placement.

Host-side daemon for Braille — a thin HTTP router between the VM-side MCP and the active
NeoVim instance, plus the daemon lifecycle owner (auto-started, single-instance, idle
self-terminating).

Implements the host side of the wire contract in [`../PROTOCOL.md`](../PROTOCOL.md):
the five HTTP endpoints (§4), the active-instance slot, and relaying
`manifest()`/`dispatch()` to the active NeoVim instance over its socket (§5.2). Owns no
tool logic.

The daemon is the lifecycle owner (PROTOCOL.md §8): it auto-starts as a single instance
(per-port pidfile + a `/health` probe, so a second `:Braille` exits `0` without binding)
and self-terminates after `--idle-timeout` seconds with no live instance. The plugin spawns
it detached, so you never run it by hand:

```sh
braille-server --host 127.0.0.1 --port 8801 --idle-timeout 300 --log-level info
braille-server --status      # host-operator diagnostic: print the active instance and exit
```

Config precedence is *flag > env > default* (PROTOCOL.md §3):

| Flag / env                | Default     | Meaning                                                 |
|---------------------------|-------------|---------------------------------------------------------|
| `--host` / `BRAILLE_HOST` | `127.0.0.1` | Bind address.                                           |
| `--port` / `BRAILLE_PORT` | `8801`      | Listen port.                                            |
| `--idle-timeout`          | `300` (sec) | Self-terminate after N seconds with no live instance.   |
| `--log-level`             | `info`      | `debug\|info\|warning\|error\|critical`.                |
| `--status`                | —           | Print the active instance for `--port` and exit (§8).   |

A logfile is written under `$XDG_CACHE_HOME/braille/` (else `~/.cache/braille/`) to aid
debugging the detached daemon.
