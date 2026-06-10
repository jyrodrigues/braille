# Testing Braille

Two ways to test the whole system:

- **[Automated tests](#automated-tests-go-test-)** — `go test ./...` is the harness. Two
  integration tests drive the real Go chain headless on `127.0.0.1` and assert the happy
  path plus the full envelope taxonomy; the unit suites cover daemon lifecycle, single-
  instance handoff, and every error code. Run this first; it proves the wiring without a VM
  or a human.
- **[Manual runbook](#manual-runbook-the-real-setup)** — the real setup, where a
  VM-sandboxed Claude drives a NeoVim a human is watching on the host. The automated tests
  stand in the VM↔host boundary with `127.0.0.1`; this section is how that maps to an
  actual VM, and how to reproduce the happy path and each failure drill by hand.

The wire contract behind all of it is [`PROTOCOL.md`](PROTOCOL.md); the architecture and
rationale are in `task-manager/domain-knowledge/braille-architecture.md`.

---

## Automated tests (`go test ./...`)

### What it proves

The suite exercises the **real** Go code on every hop — nothing is mocked except the VM
boundary (which becomes `127.0.0.1`) and, where noted, the leaf NeoVim. Two integration
tests carry the end-to-end weight; the rest are package unit suites.

**`internal/shim/integration_test.go` — the full VM↔host shim chain.** The VM-side shim
talks real HTTP to a real Go `braille-server`, which talks real msgpack-RPC to a fake nvim:

```
shim.fetchTools / dispatch → HTTP (the VM↔host boundary) → server.Router → nvimrpc.Client → fake nvim (msgpack-RPC over a unix socket)
```

It wires the genuine shim, HTTP hop, router, and connector together; only the leaf NeoVim
is a stand-in (a minimal msgpack-RPC server answering the two Lua entry points). It proves
`list_tools` carries the live manifest with disabled markers intact, a `get_state` envelope
renders to Claude-facing prose across both hops, the whole error/warning taxonomy
(`selection_exceeds_window`, `edit_conflict` + diff, `tool_disabled`, `tool_unknown`)
survives the wire with its exact prose, and many concurrent clients are all serviced. No
real NeoVim needed, so it runs everywhere.

**`internal/server/integration_test.go` — the live-nvim host chain.** The other leaf: this
exercises the whole host-side Go chain against a **real** headless NeoVim with the real
`braille.nvim` plugin loaded:

```
HTTP (net/http) → server.Router → nvimrpc.Client (msgpack-RPC) → plugin Lua → envelope
```

It is the only test that runs the real msgpack-RPC connector against a real NeoVim, so it
catches contract drift the fake-nvim tests cannot (wire encoding of `exec_lua` args, decode
of the live manifest/state, the §6.0 state shape the plugin emits). It spawns
`nvim --headless --listen <sock>` with the plugin on the runtimepath and `setup({})` run,
then asserts `manifest()`/`get_state` and concurrent calls through the full chain.

Between the two, every hop — MCP shim translation, HTTP, msgpack-RPC, and the real plugin —
is proven; each integration test replaces the opposite leaf with a stand-in. The remaining
coverage lives in the package unit suites:

- **Daemon lifecycle** (`internal/server/daemon_test.go`): single-instance pidfile lock,
  per-port pidfile path, idle self-termination, and exit-zero when the port is already
  served.
- **Single active instance** (`state_test.go`, `router_test.go`): register replaces +
  revokes the previous, a dead socket clears the slot, and `/tools` + `/call` retarget the
  newest instance — the same handoff the manual runbook's Phase C drill triggers by hand.
- **Reachability + envelope passthrough** (`router_test.go`): `no_active_instance` when
  nothing is registered, the server synthesizes/relays envelopes verbatim, bad bodies are
  `bad_request`, and a panicking handler becomes a `500`.
- **Connector** (`internal/nvimrpc`), **config precedence** (`internal/config`), and the
  **envelope wire shapes** (`internal/protocol`) each have their own focused suites.

### Prerequisites

- The **Go toolchain** (the module targets the version in `go.mod`). No `uv`, no Python.
- `nvim` (0.9.5) on `PATH` for the live-nvim integration test. It is skip-gated: with no
  `nvim` binary (or no `plugin/lua/braille/rpc.lua`) that one test self-skips and the rest
  of the suite still runs and passes. The plugin needs no build — it runs straight from
  `plugin/` on the runtimepath.

### Run it

```bash
go test ./...          # or: make test
```

`ok` for every package means green. Add `-v` to see the integration tests by name (and
whether the live-nvim test ran or skipped):

```bash
go test ./internal/server -run TestLiveNvim -v     # the real-NeoVim chain
go test ./internal/shim   -run TestFullChain -v     # the full VM↔host shim chain
```

> The integration tests pick free ports and unix sockets per run and clean up every nvim,
> server, and temp dir they spawn, so the suite is safe to run repeatedly and in parallel
> with a real session on the default port `8801` — it never touches your `~/.cache` or a
> long-running daemon.

---

## Manual runbook (the real setup)

Here Claude runs **inside a VM** and drives **one NeoVim on the host** that you are
watching. The pieces and where they run:

| Component       | Runs on | Role                                                                |
|-----------------|---------|---------------------------------------------------------------------|
| `braille.nvim`  | host    | the plugin in your NeoVim; owns the tools; `:Braille` / `:BrailleTools` |
| `braille-server`| host    | HTTP daemon; auto-started by the plugin; routes to NeoVim via its own msgpack-RPC connector (`internal/nvimrpc`) |
| `braille-mcp`   | VM      | MCP shim next to Claude; talks HTTP to the host over `BRAILLE_HOST:PORT` |

The host project directory and the VM's view of it must be the **same project mounted at
the same root**, because every tool path is project-root-relative (that's how host paths and
VM paths line up).

### 1. Host — install the plugin in NeoVim

The plugin lives in `plugin/` (standard layout: `plugin/plugin/braille.lua` defines the
commands, `plugin/lua/braille/` is the code). Point your plugin manager at that directory
and call `require('braille').setup{}`.

**lazy.nvim** (local checkout):

```lua
{
  dir = "/path/to/braille/plugin",      -- the repo's plugin/ subdir, not the repo root
  config = function()
    require("braille").setup({
      -- host/port default to 127.0.0.1:8801 and are correct on the host.
      -- server_cmd defaults to "braille-server" and must be on PATH (see step 2).
      -- Optionally start with some tools disabled:
      -- tools = { reload = false },
    })
  end,
}
```

**packer.nvim**:

```lua
use({
  "/path/to/braille/plugin",
  config = function() require("braille").setup({}) end,
})
```

`require('braille').setup{}` must run; the `:Braille` / `:BrailleTools` commands are defined
by `plugin/plugin/braille.lua` as soon as the dir is on the runtimepath.

### 2. Host — make `braille-server` runnable

The plugin auto-starts the daemon by running `server_cmd` (default `braille-server`), so
that binary must be on the `PATH` NeoVim sees. Build it from the repo root with the Go
toolchain — no `uv`, no Python:

```bash
cd /path/to/braille
make install                 # builds braille-server + braille-mcp into the Go bin dir
# or: go install ./cmd/...   # same destination ($GOBIN, else $(go env GOPATH)/bin)
# or point the plugin at a built binary instead:
#   make build               # writes ./bin/braille-server + ./bin/braille-mcp
#   require('braille').setup({ server_cmd = "/path/to/braille/bin/braille-server" })
```

`make install` drops **both** static binaries (names unchanged from the old Python console
scripts, so the `server_cmd` default still works); ensure that dir is on the `PATH` NeoVim
sees. Only `braille-server` needs to be on the **host** — `braille-mcp` belongs in the VM
(step 4). You never run `braille-server` by hand — `:Braille` starts it detached, keeps it a
single instance, and lets it self-terminate when idle.

### 3. Host — open NeoVim at the project root and run `:Braille`

```bash
cd /path/to/project        # the PROJECT ROOT, not a subdirectory
nvim src/main.py
```

> ⚠️ **Open NeoVim at the project root.** Paths only line up because host and VM are both
> rooted at the same project. If you open NeoVim in a subdirectory, Claude's
> project-relative paths won't resolve. `get_state` reports `root` so Claude can orient, but
> the simplest fix is to start NeoVim at the root.

Inside NeoVim run:

```vim
:Braille
```

You should see one of:

- **`This NeoVim instance can now be controlled by Claude (braille).`** — first registration;
  the daemon was health-checked/auto-started and this instance is now the active one.
- **`Braille control switched to this instance (revoked: <previous cwd>).`** — another
  instance was active; control moved here and the previous one was revoked.

Confirm the daemon is up and this instance is registered (from the host):

```bash
curl -s http://127.0.0.1:8801/health
# → {"ok": true, "active": true, ...}
```

`:BrailleTools` opens a panel listing every tool with an `[x]`/`[ ]` enabled mark;
`<CR>`/`<Space>` toggles the tool under the cursor (live — Claude sees it on its next
`list_tools`), `q`/`<Esc>` closes. `get_state` is unlockable and cannot be turned off.

### 4. VM — register the MCP with Claude Code

Inside the VM, build `braille-mcp` with the Go toolchain (`make install` or
`go install ./cmd/braille-mcp`, and make sure the Go bin dir is on `PATH`), then find the
host gateway IP (the address the VM reaches the host on):

```bash
ip route | awk '/default/ {print $3}'      # typical default-route gateway, e.g. 10.0.2.2
```

Confirm the host port is reachable from the VM before wiring Claude up:

```bash
curl -s http://<host-gateway-ip>:8801/health
# → {"ok": true, "active": true, ...}
```

If that hangs or refuses: the daemon isn't running (run `:Braille` on the host), the port
isn't forwarded/open across the VM boundary, or `BRAILLE_HOST` is wrong.

Register `braille-mcp` with Claude Code:

```bash
claude mcp add braille \
  --env BRAILLE_HOST=<host-gateway-ip> \
  --env BRAILLE_PORT=8801 \
  -- braille-mcp
```

On the host, `BRAILLE_HOST` defaults to `127.0.0.1` and needs no override; only the VM-side
MCP must point at the host gateway IP.

### 5. Scripted happy-path walkthrough

With the host NeoVim controlled and the MCP registered, ask Claude (in the VM) to do this,
and watch the host NeoVim move:

1. **Orient.** "What file is open in NeoVim?" → Claude calls `get_state`; it reports the
   open file, cursor, visible range, and root-relative path.
2. **Open a file.** "Open `README.md`." → `open`; the host NeoVim switches to that file. (If
   the current buffer has unsaved edits it is shown without being clobbered.)
3. **Jump to a function.** "Go to line 42 of `src/main.py`." → `goto`; the viewport scrolls
   and the cursor lands on line 42. If you ask for a span taller than the window, Claude is
   told the user can't see all of it at once (`selection_exceeds_window`).
4. **Select two blocks.** "Highlight lines 10–14 and 30–34." → `select`; both ranges get a
   persistent highlight and the cursor moves to the top of the first block. Press `<C-l>`
   in NeoVim to clear them (your normal redraw key — Braille observes it passively).
5. **Create + focus a file across the mount.** In the VM, have Claude **write a real file**
   into the shared project mount (e.g. `notes/scratch.md`), then "focus and reload it in
   NeoVim." Because the mount is shared, the host NeoVim opens the very file the VM just
   wrote. (Braille has no draft/scratch tool — Claude writes real files and focuses them.)

### 6. Failure drills

Each drill, the condition to create it, and the **exact message** the human or Claude sees.

| Drill | How to trigger | What Claude sees | What the human sees |
|-------|----------------|------------------|---------------------|
| **Daemon down** (`server_unreachable`) | Kill the daemon on the host: `kill $(cat ~/.cache/braille/braille-server-8801.pid)` — or just never run `:Braille`. | `The braille server is not reachable at <host>:<port>. Is the daemon running and the port open from the VM?` | Nothing in NeoVim — it isn't involved. Re-run `:Braille` on the host to restart it. |
| **No `:Braille` run** (`no_active_instance`) | Daemon up but no instance registered, or the registered NeoVim was closed without deregistering. | `No NeoVim instance is currently connected. Ask the user to run :Braille in the instance they want you to control.` | Run `:Braille` in the NeoVim you want controlled. |
| **Disabled tool** (`tool_disabled`) | In NeoVim, `:BrailleTools` → toggle a tool (e.g. `reload`) off. It disappears from Claude's next `list_tools`; a stale call still resolves cleanly. | `The user has disabled the "reload" tool in NeoVim.` | The tool shows `[ ]` in the `:BrailleTools` panel; toggle it back on with `<CR>`. |
| **Unsaved-edit conflict** (`edit_conflict`) | Edit a buffer in NeoVim **without saving**, then ask Claude to `reload` it. | `The buffer has unsaved user edits, so Braille did not reload it (it never silently discards in-progress work). Show the user this diff and ask before retrying with force=true…` followed by a ```diff` block. | Your unsaved edits are untouched. Claude should ask you before it retries with `force=true`, which discards them. |
| **Path outside the root** (`path_escape`) | Ask Claude to open an absolute path or one with `..` escaping the project root. | `Path is outside the NeoVim project root; only root-relative paths are allowed.` | Nothing changes in NeoVim — the path was rejected before any buffer action. |
| **Too-tall span** (`selection_exceeds_window`, a *warning*, not an error) | Ask Claude to `goto`/`select` a span taller than the window. The action still succeeds. | The normal success plus: `Note: the intended span is taller than the NeoVim window, so the user cannot see all of it at once.` | The viewport moves as asked; you just can't see the whole intended span at once. |

When in doubt about state, ask Claude to call `get_state` — it's always enabled and reports
the open file, cursor, visible range, root, the `modified` flag, and any buffer-vs-disk
`unsaved_diff`.

### How the automated tests map to this setup

| Real setup (this runbook)                    | `go test ./...` stand-in                            |
|----------------------------------------------|-----------------------------------------------------|
| Claude in the VM                             | `internal/shim` driving the real `fetchTools`/`dispatch` |
| `BRAILLE_HOST` = host gateway IP             | `BRAILLE_HOST=127.0.0.1` (no VM boundary)           |
| You opening NeoVim and running `:Braille`    | `internal/server/integration_test.go` spawning a headless `nvim` with the plugin + `setup({})` |
| The plugin's real handlers / state shape     | the live-nvim test's real plugin; the shim test's fake-nvim leaf for the hops below it |
| Default port `8801`                          | a fresh free port + unix socket per run             |
| You watching highlights/viewport move        | assertions on the `get_state` envelope crossing the chain |
| The single-active-instance handoff           | `state_test.go` / `router_test.go` register-replaces-and-revokes |
| The shared project mount                     | a generated fixture dir both sides resolve against  |

Everything from registration through every tool call and every failure code runs over the
same Go code in both; the only thing the tests do not exercise is the physical VM↔host
network, which `127.0.0.1` replaces, and (in the shim test) the leaf NeoVim, which the
live-nvim test covers against the real plugin.
