# Braille

Braille lets a **VM-sandboxed Claude** drive a **single host NeoVim instance** through a
curated, read-mostly set of *display* tools — open/focus a file, jump to lines, highlight,
select, reload — so the human watching that NeoVim sees what Claude is pointing at.

A tool call travels **down** the chain across the VM↔host boundary; the response envelope
travels **back up** it, translated to prose only at the top:

```
        VM (sandboxed)                ┊                   HOST
                                      ┊
  Claude        braille-mcp           ┊          braille-server            nvim + braille.nvim
 (agent)        (thin shim)           ┊          (thin router)             (all the brains)
    │                 │               ┊             │                       │
    │  call_tool      │  POST /call   ┊             │                       │
    │  {tool,args}    │  {tool,args}  ┊             │  exec_lua dispatch    │
    ├────────────────▶├───────────────╂────────────▶├──────────────────────▶│
    │    stdio        │   HTTP / JSON ┊             │  msgpack-RPC          │ handler runs:
    │    (MCP)        │  BRAILLE_HOST ┊             │  v:servername sock    │ path-confined,
    │                 │  :BRAILLE_PORT┊             │                       │ never clobbers edits
    │                 │               ┊             │                       │
    │  prose          │  envelope     ┊             │  envelope             │
    │◀───────────────◀┤───────────────╂────────────◀┤───────────────────────┤ {ok, result,
    │ (translated)    │  (verbatim)   ┊             │  (verbatim)           │ warnings, error}
    │                 │               ┊             │                       │
```

The server and shim pass the envelope through verbatim; the tool catalog instead flows the
*other* way — `list_tools` reflects the plugin's `manifest()` up the chain on every call, so
it is never stored below the plugin. See
[PROTOCOL.md §1](PROTOCOL.md#1-architecture) for the manifest-reflection and
[§9](PROTOCOL.md#9-the-braille-handoff--end-to-end-example) for the `:Braille` handoff
diagrams. Each hop has exactly one job:

| Component        | Path        | Runs on | Role                                                                  |
|------------------|-------------|---------|----------------------------------------------------------------------|
| **`braille-mcp`**| `cmd/braille-mcp`      | VM      | thin stdio MCP shim next to Claude; relays the live tool manifest and forwards calls over HTTP. Owns no tool logic. |
| **`braille-server`** | `cmd/braille-server`| host  | thin HTTP router + daemon lifecycle; attaches to the active NeoVim socket via its own msgpack-RPC connector (`internal/nvimrpc`). Owns no tool logic. |
| **`braille.nvim`** | `plugin/` | host    | the Lua plugin; **all the brains** — the tool registry, every handler, path confinement, `:Braille`/`:BrailleTools`, the passive `<C-l>` clear. |

## Design goals

Braille is a deliberate redesign of the older `prior-art/braille`. Four decisions shape it,
and several capabilities were **removed on purpose**:

- **The plugin is the single source of truth for tools.** Each tool's name, description,
  JSON schema, behavior, and `enabled` flag lives only in `plugin/lua/braille/tools.lua`.
  The server and MCP own no tool definitions — they relay whatever the plugin advertises
  via `manifest()`. Toggling a tool in `:BrailleTools` instantly changes what Claude sees,
  with no redeploy.
- **Exactly one active instance, ever.** Running `:Braille` in an instance makes *that* one
  the sole controlled instance and revokes the previous. There is **no instance
  addressing** anywhere — Claude never names, sees, or chooses an instance, and there is
  **no socket discovery/enumeration**.
- **Curated, root-scoped display tools are the security boundary** (see below).
- **Display tools never destroy unsaved user edits.** Conflicts are reported back up with a
  diff; only an explicit `reload force=true` discards edits.

Explicitly **out of scope** (and removed from the prior art): tmux awareness of any kind;
discovering/enumerating NeoVim sockets; arbitrary `nvim --remote-expr`/`--remote-send` or
raw-command passthrough; controlling more than one instance at a time; a "draft" scratch
tool (Claude writes real files visible across the shared mount and focuses them instead).

## The contract

The authoritative wire contract — every HTTP endpoint, the Lua dispatch contract, the tool
catalog schemas, and the error/warning taxonomy — lives in **[PROTOCOL.md](PROTOCOL.md)**.
All three components implement against it; read it first if you're changing wire shapes.
Architecture rationale and invariants live in
`task-manager/domain-knowledge/braille-architecture.md`.

## Quickstart

Three pieces in two places. The full runbook (with failure drills) is
**[TESTING.md](TESTING.md)**; this is the short path.

**Prerequisites:** the **Go toolchain** (≥ 1.25, per `go.mod`) on both host and VM to build
the binaries; **[`just`](https://github.com/casey/just)** for the build recipes (or use
`go install ./cmd/...` directly); and **NeoVim 0.9.5+** on the host. No `uv`, no Python.

### 1. Host — install the plugin and make the daemon runnable

Point your plugin manager at the repo's `plugin/` subdirectory and call `setup{}`. With
**lazy.nvim**:

```lua
{
  dir = "/path/to/braille/plugin",   -- the plugin/ subdir, NOT the repo root
  config = function() require("braille").setup({}) end,
}
```

The plugin auto-starts `braille-server`, so that binary must be on the `PATH` NeoVim
sees (or point `setup({ server_cmd = ... })` at it). Build it from the repo root with the
Go toolchain — no `uv`, no Python:

```bash
cd /path/to/braille
just install                 # builds braille-server + braille-mcp into the Go bin dir
# or: go install ./cmd/...   # same destination ($GOBIN, else $(go env GOPATH)/bin)
# or: just build && cp bin/braille-server ~/.local/bin/   # any dir on PATH works
```

`just install` drops **both** static binaries in the Go bin dir; ensure that dir (or
wherever you placed `braille-server`) is on the `PATH` NeoVim sees. Only `braille-server`
needs to be on the **host** — `braille-mcp` belongs in the **VM** (step 3).

See **[plugin/README.md](plugin/README.md)** for `setup()` options (host/port/server_cmd/
initial tool states), packer, and the `<C-l>` clear.

### 2. Host — open NeoVim at the project root and run `:Braille`

```bash
cd /path/to/project        # the PROJECT ROOT, not a subdirectory
nvim src/main.py
```

```vim
:Braille
```

You'll see *“This NeoVim instance can now be controlled by Claude (braille).”* (first
registration) or *“Braille control switched to this instance (revoked: …).”* `:Braille`
health-checks and auto-starts the daemon detached; you never run `braille-server` by hand.

> ⚠️ **Open NeoVim at the project root.** Tool paths are project-root-relative; host and VM
> paths line up only because both are rooted at the same project mount. `get_state` reports
> `root`, but the simplest fix for mismatched paths is to start NeoVim at the root.

### 3. VM — register the MCP with Claude

Find the host gateway IP as seen from the VM, then register `braille-mcp` (build it in the
VM first with the Go toolchain — `just install` or `go install ./cmd/braille-mcp`, and make
sure the Go bin dir is on `PATH`):

```bash
HOST_IP=$(ip route | awk '/default/ {print $3}')        # e.g. 10.0.2.2
curl -s http://$HOST_IP:8801/health                     # → {"ok": true, "active": true}
claude mcp add braille --env BRAILLE_HOST=$HOST_IP --env BRAILLE_PORT=8801 -- braille-mcp
```

Now ask Claude “what file is open in NeoVim?” and watch it call `get_state`. See
[TESTING.md §5](TESTING.md#5-scripted-happy-path-walkthrough) for a full walkthrough.

## Configuration

| Name             | Component   | Default     | Meaning                                                            |
|------------------|-------------|-------------|--------------------------------------------------------------------|
| `BRAILLE_HOST`   | MCP, server | `127.0.0.1` | Host address. **In the VM, set to the host gateway IP** (see step 3); `127.0.0.1` is correct on the host. |
| `BRAILLE_PORT`   | MCP, server | `8801`      | Host TCP port the server listens on.                               |
| `--host`         | server flag | env/default | Bind address (overrides `BRAILLE_HOST`).                           |
| `--port`         | server flag | env/default | Listen port (overrides `BRAILLE_PORT`).                            |
| `--idle-timeout` | server flag | `300` (sec) | Self-terminate after this many seconds with no live instance.      |
| `--log-level`    | server flag | `info`      | `debug\|info\|warning\|error\|critical`.                           |

- **Precedence:** explicit flag > environment variable > default.
- **Server auto-start.** The plugin spawns the daemon **detached** when `GET /health`
  fails, appending `--host`/`--port` so it binds where the plugin expects. It is
  single-instance (a `flock`ed per-port pidfile under `~/.cache/braille/`, plus a
  port-in-use check), so two `:Braille` calls never spawn two servers, and it
  **self-terminates** after `--idle-timeout` seconds with no registered/reachable instance.
  Any `:Braille` resets the clock. You never run `braille-server` by hand.
- The plugin holds the spawn command (`setup({ server_cmd = ... })`) and any initial
  tool-enable overrides (`setup({ tools = { ... } })`). See
  [PROTOCOL.md §3](PROTOCOL.md#3-configuration--environment) and
  [§8](PROTOCOL.md#8-daemon-lifecycle-server).

## Security model

**The host↔VM network port is an open trust boundary.** Safety does not come from locking
the port down — it comes from *capability restriction*: the only things Claude can do are
the curated display tools below, and that set is small, read-mostly, and root-scoped.

- **Curated tools only.** Claude sees nothing but the §"Tools" catalog. There is **no code
  execution, no shell, no arbitrary `nvim` command, no `--remote-expr`/`--remote-send`
  passthrough**, no buffer mutation beyond the documented display actions, and no
  socket/instance IDs ever cross the wire.
- **Root-scoped paths.** Every `path` argument is **root-relative** and resolved against the
  active instance's NeoVim cwd. Absolute paths and `..` escapes (even via symlinks) are
  rejected with `path_escape` — Claude cannot read or focus anything outside the project
  root. (See [PROTOCOL.md §7](PROTOCOL.md#7-path-confinement).)
- **Unsaved edits are never clobbered.** `open`/`goto` reload from disk only when the buffer
  is clean; a dirty buffer is shown as-is, never overwritten. Only `reload` reports
  `edit_conflict` (with a diff), and only `reload force=true` — issued *after* the user
  agrees — discards in-progress work.
- **The human stays in control of the surface.** `:BrailleTools` lets the watching human
  toggle any tool off live; a disabled tool vanishes from Claude's next `list_tools` and a
  stale call resolves cleanly as `tool_disabled`. `get_state` is the one unlockable tool.

**Why this is safer than the old raw-passthrough/tmux model.** The prior art exposed raw
`nvim` remote commands and tmux control to the agent: the attack surface was “anything
NeoVim/tmux can do,” bounded only by what the agent chose to send. Braille inverts that —
the surface is a fixed, auditable list of display verbs with no escape hatch, every path is
confined to one project root, and there is no instance enumeration to pivot through. The
boundary is a *capability whitelist enforced in one place* (the plugin), not a hope that the
passthrough won't be misused.

## Tools

The plugin is the source of truth; full schemas and the error/warning taxonomy are in
[PROTOCOL.md §5–§6](PROTOCOL.md#5-response-envelope--taxonomy). Unless noted, **every tool
returns the current state object** (open file, cursor, visible range, root-relative path,
`modified` flag, buffer-vs-disk `unsaved_diff`, and the buffer list) so Claude re-orients
after each action.

| Tool        | Args                                              | Behavior                                                                                   | Can warn / error |
|-------------|---------------------------------------------------|--------------------------------------------------------------------------------------------|------------------|
| `get_state` | *(none)*                                          | Orientation snapshot. **Always enabled** (`lockable=false`) — cannot be turned off.        | —                |
| `open`      | `path` (req), `reload`=true                        | Open/focus a root-relative file in the current window. Clean buffer re-read from disk; a dirty one is shown as-is, never overwritten. | `path_escape` |
| `goto`      | `line_start` (req), `path`, `line_end`, `reload`=true | Open (or stay), move the cursor to `line_start`, scroll it ~10 lines from the top.       | `selection_exceeds_window`; `path_escape` |
| `highlight` | `blocks` (req: `[{start,end},…]`), `path`         | **Persistent** highlight of one or more ranges via extmarks; no auto-clear timer. Does not move the cursor. Cleared by `clear`, the next `highlight`/`select`, or `<C-l>`. | `path_escape` |
| `select`    | `blocks` (req), `path`                            | **Persistent** highlight via extmarks; cursor moves to the top of the top-most block. Cleared by `clear`, the next `select`, or `<C-l>`. | `selection_exceeds_window`; `path_escape` |
| `clear`     | *(none)*                                          | Clear all persistent braille highlights (the `BrailleSelect` extmarks set by `highlight`/`select`). | —                |
| `reload`    | `path`, `force`=false                              | Re-read a buffer from disk. The **only** tool that raises `edit_conflict`: a dirty buffer is refused (with a diff) unless `force=true`. | `edit_conflict`; `path_escape` |

**Cross-cutting errors** any call can surface (from the transport, not a specific tool):
`no_active_instance` (nothing registered, or the instance is gone — “run `:Braille`”),
`server_unreachable` (the MCP can't reach `BRAILLE_HOST:BRAILLE_PORT`), `tool_disabled`
(toggled off in `:BrailleTools`), `tool_unknown`, `bad_request`, `internal_error`. When the
host is unreachable or no instance is connected, the MCP surfaces a single synthetic
`braille_status` tool whose description states the problem, so Claude can re-check after the
human fixes it. The full Claude-facing prose for each code is in
[PROTOCOL.md §5.3–§5.4](PROTOCOL.md#53-error-codes-fatal--at-most-one-per-envelope).

## Testing

- **[TESTING.md](TESTING.md)** — the manual runbook (real VM↔host setup, happy-path
  walkthrough, and a failure drill for every error/warning).
- **`go test ./...`** — the automated suite, including a live-nvim integration test that
  drives the whole host-side chain (HTTP → router → msgpack-RPC connector → real NeoVim
  with `braille.nvim`) plus a full VM↔host shim test, both headless on `127.0.0.1`.

## Repository layout

```
braille/
├── PROTOCOL.md     ← the wire contract (shapes)
├── README.md       ← this file (overview)
├── TESTING.md      ← manual runbook
├── go.mod, go.sum  ← single Go module `braille`
├── justfile        ← build / install / test / vet / fmt / clean
├── .goreleaser.yaml← static release builds for both binaries
├── cmd/            ← Go entry points: braille-server, braille-mcp
├── internal/       ← Go implementation (server, shim, nvimrpc, protocol, config)
└── plugin/         ← braille.nvim (Lua, host) — see plugin/README.md
```
