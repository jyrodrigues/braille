# Testing Braille

Two ways to test the whole system:

- **[Automated end-to-end](#automated-end-to-end-teste2esh)** — `test/e2e.sh` drives all
  three components headless on `127.0.0.1` and asserts the happy path plus every failure
  mode. Run this first; it proves the wiring without a VM or a human.
- **[Manual runbook](#manual-runbook-the-real-setup)** — the real setup, where a
  VM-sandboxed Claude drives a NeoVim a human is watching on the host. The automated
  harness stands in the VM↔host boundary with `127.0.0.1`; this section is how that maps
  to an actual VM, and how to reproduce the happy path and each failure drill by hand.

The wire contract behind all of it is [`PROTOCOL.md`](PROTOCOL.md); the architecture and
rationale are in `task-manager/domain-knowledge/braille-architecture.md`.

---

## Automated end-to-end (`test/e2e.sh`)

### What it proves

`test/e2e.sh` exercises the **real** path on every tool call — nothing is mocked except the
VM boundary (which becomes `127.0.0.1`):

```
fake_mcp_client.py → braille-mcp (stdio/MCP) → HTTP → braille-server → pynvim → nvim + braille.nvim
```

`test/fake_mcp_client.py` stands in for Claude: it spawns the real `braille-mcp`, does the
real MCP stdio handshake, runs one `list-tools` or `call`, and prints the result as one
JSON line. So the harness tests the MCP layer, not just the HTTP hop.

It runs in three phases:

- **Phase A — happy path + reachability errors.** Auto-start the daemon via `:Braille`;
  assert `/health` is `ok` + `active:true`; then through the MCP layer: `list_tools`
  reflects the manifest and a live `:BrailleTools` toggle, `get_state` returns the open
  file/cursor/root, `open`/`goto` move the viewport (with the too-tall
  `selection_exceeds_window` warning), `select` of multiple blocks lands the cursor at the
  top of the first block, `<C-l>` clears persistent highlights, and a dirty buffer makes
  `reload` refuse with `edit_conflict` + diff until `force=true`. Then the two reachability
  errors: a dead instance → `no_active_instance`; the daemon down → `server_unreachable`.
- **Phase B — idle self-termination.** A daemon started with `--idle-timeout 2` and no
  registered instance exits on its own.
- **Phase C — single active instance.** A second `:Braille` revokes the first and retargets
  `/tools` + `/call` to the second instance (the revoke message names the first's cwd).

### Prerequisites

- `nvim` (0.9.5) and `curl` on `PATH`.
- The server and MCP virtualenvs built with `uv` (the harness uses their binaries directly):

  ```bash
  cd server && uv sync && cd ..
  cd mcp    && uv sync && cd ..
  ```

  This creates `server/.venv/bin/braille-server` and `mcp/.venv/bin/python`, which the
  harness expects. The plugin needs no build — it runs straight from `plugin/` on the
  runtimepath.

### Run it

```bash
test/e2e.sh
```

Exit `0` and a final `=== SUMMARY: 46 passed, 0 failed ===` / `e2e PASSED` mean green. Any
failure prints `FAIL <id> …` to stderr and the script exits `1`; a missing prerequisite
exits `2`. The harness isolates the daemon's pidfile/log under a temp `XDG_CACHE_HOME` and
always cleans up its spawned nvims, daemons, and temp dirs on exit, so it never touches your
real `~/.cache` or a long-running daemon.

> The harness picks free ports per phase and a headless window height at runtime, so it is
> safe to run repeatedly and in parallel with a real session on the default port `8801`.

---

## Manual runbook (the real setup)

Here Claude runs **inside a VM** and drives **one NeoVim on the host** that you are
watching. The pieces and where they run:

| Component       | Runs on | Role                                                                |
|-----------------|---------|---------------------------------------------------------------------|
| `braille.nvim`  | host    | the plugin in your NeoVim; owns the tools; `:Braille` / `:BrailleTools` |
| `braille-server`| host    | HTTP daemon; auto-started by the plugin; routes to NeoVim via pynvim   |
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
      -- tools = { reload = { enabled = false } },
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
that console script must be on the `PATH` NeoVim sees. With `uv`:

```bash
cd /path/to/braille/server && uv sync
# then either install it on PATH, e.g.:
uv tool install .            # exposes `braille-server`
# …or point the plugin at the venv binary instead:
#   require('braille').setup({ server_cmd = "/path/to/braille/server/.venv/bin/braille-server" })
```

You never run `braille-server` by hand — `:Braille` starts it detached, keeps it a single
instance, and lets it self-terminate when idle.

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

Inside the VM, find the host gateway IP (the address the VM reaches the host on):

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

Register `braille-mcp` with Claude Code (it must be installed in the VM — `cd mcp && uv tool
install .`):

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

### How the harness maps to this setup

| Real setup (this runbook)                    | `test/e2e.sh` stand-in                              |
|----------------------------------------------|-----------------------------------------------------|
| Claude in the VM                             | `test/fake_mcp_client.py` (real MCP stdio handshake)|
| `BRAILLE_HOST` = host gateway IP             | `BRAILLE_HOST=127.0.0.1` (no VM boundary)           |
| You opening NeoVim and running `:Braille`    | a headless `nvim` calling `require('braille.register').enter()` |
| Default port `8801`                          | a fresh free port per phase                         |
| You watching highlights/viewport move        | assertions on `get_state` + extmark counts          |
| The shared project mount                     | a generated fixture dir both sides resolve against  |

Everything from registration through every tool call and every failure code runs over the
same code in both; the only thing the harness does not exercise is the physical VM↔host
network, which `127.0.0.1` replaces.
