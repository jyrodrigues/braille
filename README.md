# Braille

Braille lets a **VM-sandboxed Claude** drive a **single host NeoVim instance** through a
curated, read-mostly set of *display* tools — open/focus a file, jump to lines, highlight,
select, reload — so the human watching that NeoVim sees what Claude is pointing at.

```
[VM]   Claude ──stdio──▶ braille-mcp ──HTTP(BRAILLE_HOST:BRAILLE_PORT)──▶
[HOST] braille-server ──msgpack-rpc(v:servername socket)──▶ nvim + braille.nvim
```

## Components

| Path        | What                                                                 | Runs on |
|-------------|---------------------------------------------------------------------|---------|
| `plugin/`   | `braille.nvim` — the Lua plugin; single source of truth for tools.  | host    |
| `server/`   | `braille-server` — thin HTTP router + daemon lifecycle.             | host    |
| `mcp/`      | `braille-mcp` — stdio MCP shim exposing tools to Claude.            | VM      |

## The contract

The authoritative wire contract — every HTTP endpoint, the Lua dispatch contract, the
tool catalog schemas, and the error/warning taxonomy — lives in **[PROTOCOL.md](PROTOCOL.md)**.
All three components implement against it. Read it first.

## Key ideas

- **One active NeoVim instance.** `:Braille` in any instance makes *that* one the sole
  controlled instance and revokes the previous. Claude never names or chooses instances.
- **The plugin owns the tools.** Names, schemas, behavior, and enable/disable flags live
  only in `plugin/`. The server and MCP relay whatever the plugin advertises.
- **Curated, root-scoped tools are the security boundary.** Claude only ever sees the
  display tools; every path is resolved relative to the NeoVim root with escapes rejected.
- **Display never clobbers unsaved edits.** Conflicts are reported back (with a diff);
  only an explicit `reload force=true` discards edits.

## Configuration

`BRAILLE_HOST` (default `127.0.0.1`; in the VM, the host gateway IP) and `BRAILLE_PORT`
(default `8801`) configure the VM↔host link. See [PROTOCOL.md §3](PROTOCOL.md#3-configuration--environment).
