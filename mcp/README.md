# braille-mcp

> **Distribution note.** `braille-mcp` now ships as a **Go binary** built from
> `cmd/braille-mcp` (logic in `internal/shim`). Build it from the repo root with
> `make build` / `make install` / `go install ./cmd/...` — no `uv`, no Python. The Python
> sources in this directory are **superseded** and will be removed in the cutover task; the
> wire contract is unchanged. See the root [README.md](../README.md#quickstart).

VM-side stdio MCP shim for Braille. Exposes curated MCP tools to Claude, re-fetches the
live manifest over HTTP on every `list_tools`, forwards `call_tool` to `braille-server`,
and translates the response envelope (especially the error/warning taxonomy) into clear
Claude-facing prose. Owns no tool logic.

Implements the VM side of the wire contract in [`../PROTOCOL.md`](../PROTOCOL.md).
Configured by `BRAILLE_HOST` (host gateway IP from inside the VM) and `BRAILLE_PORT`
(default `8801`) — see [§3](../PROTOCOL.md#3-configuration--environment).

## Run it directly

```sh
BRAILLE_HOST=10.0.2.2 BRAILLE_PORT=8801 braille-mcp
```

It speaks the MCP stdio protocol on stdin/stdout; all logs go to **stderr** (stdout is
reserved for the protocol). It exits cleanly on stdin EOF.

## Register with Claude Code

The shim runs **inside the VM**, next to Claude. Register it as a stdio MCP server with
`command = braille-mcp` and the host gateway IP / port in the environment. Set
`BRAILLE_HOST` to the host's address as seen from the VM (the VM's default-route gateway,
e.g. `10.0.2.2` for many NAT setups).

Via the CLI:

```sh
claude mcp add braille -e BRAILLE_HOST=10.0.2.2 -e BRAILLE_PORT=8801 -- braille-mcp
```

Or as JSON in `.mcp.json` (project scope) / your Claude Code MCP settings:

```json
{
  "mcpServers": {
    "braille": {
      "command": "braille-mcp",
      "env": {
        "BRAILLE_HOST": "10.0.2.2",
        "BRAILLE_PORT": "8801"
      }
    }
  }
}
```

If `braille-mcp` isn't on `PATH`, point `command` at the built binary by absolute path
(e.g. `/path/to/braille/bin/braille-mcp` after `make build`, or the Go bin dir after
`make install`).

The shim re-fetches the live tool manifest on **every** `tools/list`, so toggling a tool
with `:BrailleTools` on the host changes what Claude sees with no restart. When the host
daemon is unreachable or no NeoVim instance is connected, the only tool surfaced is
`braille_status` — its description states the problem and calling it re-checks the
connection.

## Tests

```sh
make test                  # from the repo root; or: go test ./internal/shim/...
```

The Go suite drives the shim against a stub `braille-server`, covering the manifest
reflection and every error/warning branch of the
[§5 taxonomy](../PROTOCOL.md#5-response-envelope--taxonomy).
