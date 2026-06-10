-- braille.register — the `:Braille` handoff: health-check, auto-start, register.
--
-- `enter()` makes *this* NeoVim the sole instance Claude controls (PROTOCOL.md §9):
--   1. determine this instance (`v:servername` socket + `getcwd()` root) and store the
--      root for path confinement (`require('braille').set_root`).
--   2. `GET /health`; if the daemon is down, spawn it DETACHED via `config.server_cmd`
--      (with `--host`/`--port` appended) and poll `/health` for ~2s.
--   3. `POST /register {servername, cwd}` and report `previous` (null → "now controlled",
--      else → "switched (revoked: …)").
--   4. arm a `VimLeavePre` autocmd to best-effort `POST /deregister {servername}`.
--
-- HTTP is done by shelling `curl` (present on the host; NeoVim 0.9.5 has no `vim.system`),
-- so this module stays dependency-free. Every failure path notifies the user in NeoVim —
-- the single-active semantics live server-side; the plugin only reports what comes back.

local config = require('braille.config')

local M = {}

-- Timeouts (ms). Health probes are snappy; the spawn poll is generous (§8 auto-start).
local HEALTH_TIMEOUT_MS = 300
local REGISTER_TIMEOUT_MS = 2000
local SPAWN_WAIT_MS = 2000
local POLL_INTERVAL_MS = 100

-- Run curl with `args` (a list), returning (exit_code, stdout). Never shells out through
-- a shell: `vim.fn.system` with a list argv avoids quoting pitfalls.
---@param args string[]   -- curl arguments appended after `curl -s -S`
---@return integer code   -- curl's exit code (vim.v.shell_error)
---@return string out     -- curl's stdout
local function curl(args)
  local cmd = { 'curl', '-s', '-S' }
  vim.list_extend(cmd, args)
  local out = vim.fn.system(cmd)
  return vim.v.shell_error, out
end

-- `GET /health`. Healthy iff curl succeeds and the body parses to `{ok=true, ...}`.
-- A short `--max-time` keeps `:Braille` responsive when the port is dead.
---@param host string
---@param port integer
---@param timeout_ms integer
---@return boolean
local function health_ok(host, port, timeout_ms)
  local url = string.format('http://%s:%d/health', host, port)
  local code, out = curl({ '--max-time', string.format('%.3f', timeout_ms / 1000), url })
  if code ~= 0 then
    return false
  end
  local ok, decoded = pcall(vim.json.decode, out)
  return ok and type(decoded) == 'table' and decoded.ok == true
end

-- `POST <path>` with a JSON body. Returns (decoded_table) on success, or (nil, reason)
-- when unreachable / the response is not JSON.
---@param host string
---@param port integer
---@param path string         -- request path, e.g. '/register'
---@param body table          -- JSON-encodable request body
---@param timeout_ms integer
---@return table? decoded     -- the decoded JSON response, or nil on failure
---@return string? reason     -- 'unreachable' | 'bad_response' when decoded is nil
local function post(host, port, path, body, timeout_ms)
  local url = string.format('http://%s:%d%s', host, port, path)
  local code, out = curl({
    '--max-time', string.format('%.3f', timeout_ms / 1000),
    '-X', 'POST',
    '-H', 'Content-Type: application/json',
    '--data', vim.json.encode(body),
    url,
  })
  if code ~= 0 then
    return nil, 'unreachable'
  end
  local ok, decoded = pcall(vim.json.decode, out)
  if not ok or type(decoded) ~= 'table' then
    return nil, 'bad_response'
  end
  return decoded
end

-- Build the detached spawn argv from `config.server_cmd`, appending `--host`/`--port`
-- so the daemon binds where the plugin expects it (§3 precedence: flags win). Accepts a
-- string (split on whitespace) or an argv list.
---@param opts BrailleConfig  -- needs server_cmd, host, port
---@return string[]           -- the detached spawn argv, with --host/--port appended
local function build_server_cmd(opts)
  local argv
  if type(opts.server_cmd) == 'table' then
    argv = vim.deepcopy(opts.server_cmd)
  else
    argv = vim.split(tostring(opts.server_cmd), '%s+', { trimempty = true })
  end
  vim.list_extend(argv, { '--host', tostring(opts.host), '--port', tostring(opts.port) })
  return argv
end

-- Arm the best-effort deregister on exit. Cleared+recreated each `enter()` so re-running
-- `:Braille` never stacks duplicate autocmds.
---@param host string
---@param port integer
---@param servername string  -- this instance's v:servername
---@return nil
local function arm_deregister(host, port, servername)
  local group = vim.api.nvim_create_augroup('BrailleRegister', { clear = true })
  vim.api.nvim_create_autocmd('VimLeavePre', {
    group = group,
    desc = 'braille: deregister this instance from the server',
    callback = function()
      pcall(post, host, port, '/deregister', { servername = servername }, REGISTER_TIMEOUT_MS)
    end,
  })
end

-- The `:Braille` body. Returns true on success, false (after notifying) on any failure.
---@return boolean
function M.enter()
  -- Idempotent: if this instance already holds control, say so and stop. Releasing is an
  -- explicit `:BrailleStop` (M.leave) — we never silently re-register or toggle off here,
  -- which would risk an accidental disconnect (task 00027).
  if require('braille').is_active() then
    vim.notify(
      'Braille: this instance is already the controlled one (:BrailleStop to release).',
      vim.log.levels.INFO
    )
    return true
  end

  local opts = config.get()
  local host, port = opts.host, opts.port

  -- 1. Determine this instance. `v:servername` is always present (no --listen needed).
  local servername = vim.v.servername
  local cwd = vim.fn.getcwd()
  if not servername or servername == '' then
    vim.notify('braille: this NeoVim has no servername socket; cannot register.', vim.log.levels.ERROR)
    return false
  end
  -- Store the root so paths.lua confines tool paths to this instance (§7).
  require('braille').set_root(cwd)

  -- 2/3. Health-check; spawn the daemon detached and poll if it is down (§8).
  if not health_ok(host, port, HEALTH_TIMEOUT_MS) then
    local argv = build_server_cmd(opts)
    local job = vim.fn.jobstart(argv, { detach = true })
    if job <= 0 then
      vim.notify('braille: failed to launch server (' .. table.concat(argv, ' ') .. ').', vim.log.levels.ERROR)
      return false
    end
    vim.wait(SPAWN_WAIT_MS, function()
      return health_ok(host, port, HEALTH_TIMEOUT_MS)
    end, POLL_INTERVAL_MS)
  end

  -- 4. Still unreachable → give up with a clear message.
  if not health_ok(host, port, HEALTH_TIMEOUT_MS) then
    vim.notify('braille server failed to start', vim.log.levels.ERROR)
    return false
  end

  -- 5. Register this instance. The server drops any previous one and returns its cwd.
  local resp, err = post(host, port, '/register', { servername = servername, cwd = cwd }, REGISTER_TIMEOUT_MS)
  if not resp then
    vim.notify('braille: register failed (' .. tostring(err) .. ').', vim.log.levels.ERROR)
    return false
  end
  if resp.ok ~= true then
    vim.notify('braille: server rejected register (' .. tostring(resp.error) .. ').', vim.log.levels.ERROR)
    return false
  end

  local previous = resp.previous
  if previous == nil or previous == vim.NIL then
    vim.notify('This NeoVim instance can now be controlled by Claude (braille).', vim.log.levels.INFO)
  else
    vim.notify('Braille control switched to this instance (revoked: ' .. tostring(previous) .. ').', vim.log.levels.INFO)
  end

  -- 6. Deregister on exit (best-effort).
  arm_deregister(host, port, servername)

  return true
end

-- The `:BrailleStop` body: release control of this instance without quitting NeoVim.
-- POSTs `/deregister {servername}` (idempotent server-side, §4.3), forgets the local active
-- root, and clears the `BrailleRegister` augroup so the now-redundant `VimLeavePre`
-- deregister no longer lingers (it is re-armed on the next `:Braille`). Returns true when it
-- released control, false (with a notice) when this instance was not controlled.
---@return boolean
function M.leave()
  if not require('braille').is_active() then
    vim.notify('braille: this instance is not currently controlled.', vim.log.levels.INFO)
    return false
  end

  local opts = config.get()
  local servername = vim.v.servername

  -- Best-effort deregister; the server's /deregister is idempotent, so a dead/absent daemon
  -- is fine. Local state is cleared regardless of whether the POST reaches a live server.
  if servername and servername ~= '' then
    pcall(post, opts.host, opts.port, '/deregister', { servername = servername }, REGISTER_TIMEOUT_MS)
  end

  -- Forget the active root so path confinement / get_state fall back to the cwd default.
  require('braille').clear_root()

  -- Drop the VimLeavePre deregister; redundant now and re-armed (clear+recreate) on :Braille.
  vim.api.nvim_create_augroup('BrailleRegister', { clear = true })

  vim.notify('Braille: this instance is no longer controlled.', vim.log.levels.INFO)
  return true
end

-- Internal helpers exposed for headless tests (not part of the public API).
M._health_ok = health_ok
M._post = post
M._build_server_cmd = build_server_cmd

return M
