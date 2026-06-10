-- Headless assertions for the `:Braille` register handoff (task 00012). Driven by
-- run.sh inside a fixture dir. Stands up `stub_server.py` (a minimal /health + /register
-- daemon) and drives `require('braille.register').enter()` against it:
--   * already-running server, previous=null  → "now controlled" message
--   * second register, previous=<cwd>         → "switched (revoked: …)" message
--   * no server + a server_cmd that starts the stub → auto-start path reaches /health
--     then registers (previous=null again on a fresh port).
-- Asserts the POSTed servername+cwd via the stub's --log. Exits nonzero (`:cq`) on failure.

local register = require('braille.register')
local config = require('braille.config')

local function fail(msg)
  io.stderr:write('FAIL: ' .. msg .. '\n')
  vim.cmd('cq')
end

local root = assert(vim.env.BRAILLE_PLUGIN_ROOT, 'BRAILLE_PLUGIN_ROOT not set')
local stub = root .. '/test/stub_server.py'
local host = '127.0.0.1'
local cwd = vim.fn.getcwd()
local servername = vim.v.servername

-- Capture vim.notify so we can assert the exact user-facing message.
local notes = {}
local orig_notify = vim.notify
vim.notify = function(msg, level) -- luacheck: ignore
  notes[#notes + 1] = { msg = msg, level = level }
end
local function last_note()
  return notes[#notes] and notes[#notes].msg or '<none>'
end

-- Count the `VimLeavePre` deregister autocmds armed under the BrailleRegister augroup. The
-- group may not exist yet (before any enter()), so pcall and treat that as zero.
local function vimleave_count()
  local ok, autocmds = pcall(vim.api.nvim_get_autocmds, { group = 'BrailleRegister', event = 'VimLeavePre' })
  return ok and #autocmds or 0
end

-- An ephemeral free port (bind :0, read it back, release). Small race window, fine here.
local function free_port()
  local tcp = vim.loop.new_tcp()
  tcp:bind(host, 0)
  local name = tcp:getsockname()
  tcp:close()
  return name.port
end

-- Read the stub's register log and decode the last payload it recorded.
local function last_register(logpath)
  if vim.fn.filereadable(logpath) == 0 then
    return nil
  end
  local lines = vim.fn.readfile(logpath)
  if #lines == 0 then
    return nil
  end
  local ok, decoded = pcall(vim.json.decode, lines[#lines])
  return ok and decoded or nil
end

-- ── Part 1 & 2: server already running ──────────────────────────────────────────
-- Pre-start the stub (non-detached: it dies with nvim) and wait for it to listen.
local port1 = free_port()
local log1 = vim.fn.tempname()
local job1 = vim.fn.jobstart(
  { 'python3', stub, '--host', host, '--port', tostring(port1), '--log', log1, '--lifetime', '15' },
  { detach = false }
)
if job1 <= 0 then
  return fail('could not start stub server for part 1')
end
local up = vim.wait(5000, function()
  return register._health_ok(host, port1, 300)
end, 100)
if not up then
  return fail('stub server never became healthy on port ' .. port1)
end

config.setup({ host = host, port = port1, server_cmd = 'this-should-not-run' })

-- Part 1: first register → previous is null → "now controlled".
notes = {}
if register.enter() ~= true then
  return fail('enter() should succeed against a healthy server (part 1)')
end
local expected1 = 'This NeoVim instance can now be controlled by Claude (braille).'
if last_note() ~= expected1 then
  return fail('part 1 message expected "' .. expected1 .. '", got "' .. last_note() .. '"')
end
local reg1 = last_register(log1)
if not reg1 then
  return fail('stub recorded no register payload (part 1)')
end
if reg1.servername ~= servername then
  return fail('registered servername expected ' .. servername .. ', got ' .. tostring(reg1.servername))
end
if reg1.cwd ~= cwd then
  return fail('registered cwd expected ' .. cwd .. ', got ' .. tostring(reg1.cwd))
end
io.stdout:write('part1 OK: ' .. last_note() .. '\n')

-- Part 2: a *different* instance taking over. `:Braille` is now idempotent-aware (task
-- 00027) — re-running it on the SAME already-active instance short-circuits with an
-- "already controlled" notice (covered in part 4). To exercise the "switched (revoked: …)"
-- path we clear the local active root, simulating a fresh instance registering while the
-- server still holds the previous one, so /register returns the previous cwd.
require('braille').clear_root()
notes = {}
if register.enter() ~= true then
  return fail('enter() should succeed on the second register (part 2)')
end
local expected2 = 'Braille control switched to this instance (revoked: ' .. cwd .. ').'
if last_note() ~= expected2 then
  return fail('part 2 message expected "' .. expected2 .. '", got "' .. last_note() .. '"')
end
io.stdout:write('part2 OK: ' .. last_note() .. '\n')

vim.fn.jobstop(job1)

-- ── Part 3: no server → auto-start via server_cmd ────────────────────────────────
local port2 = free_port()
local log2 = vim.fn.tempname()
-- Sanity: nothing is listening on the fresh port yet.
if register._health_ok(host, port2, 300) then
  return fail('port ' .. port2 .. ' unexpectedly already healthy before auto-start')
end
config.setup({
  host = host,
  port = port2,
  -- server_cmd a list; enter() appends --host/--port. The stub stands in for braille-server.
  server_cmd = { 'python3', stub, '--log', log2, '--lifetime', '8' },
})

-- Clear the active root left by part 2 so the idempotent `:Braille` guard doesn't
-- short-circuit before the auto-start path runs.
require('braille').clear_root()
notes = {}
if register.enter() ~= true then
  return fail('enter() should auto-start the server and register (part 3): last note "' .. last_note() .. '"')
end
if last_note() ~= expected1 then
  return fail('part 3 message expected "' .. expected1 .. '", got "' .. last_note() .. '"')
end
if not register._health_ok(host, port2, 300) then
  return fail('server should be healthy after auto-start (part 3)')
end
local reg3 = last_register(log2)
if not reg3 or reg3.servername ~= servername or reg3.cwd ~= cwd then
  return fail('auto-started server did not record the expected register payload (part 3)')
end
io.stdout:write('part3 OK: auto-started server on port ' .. port2 .. ' and registered\n')

-- ── Part 4: :BrailleStop (leave) deregisters without quitting (task 00027) ───────────
-- Stand up a fresh stub, register, then leave() and assert: the deregister POST reaches the
-- server (a later re-register sees previous=null), the local root is cleared, the
-- VimLeavePre deregister is dropped, and re-running :Braille re-arms it exactly once.
local port3 = free_port()
local log3 = vim.fn.tempname()
local job3 = vim.fn.jobstart(
  { 'python3', stub, '--host', host, '--port', tostring(port3), '--log', log3, '--lifetime', '15' },
  { detach = false }
)
if job3 <= 0 then
  return fail('could not start stub server for part 4')
end
if not vim.wait(5000, function() return register._health_ok(host, port3, 300) end, 100) then
  return fail('stub server never became healthy on port ' .. port3 .. ' (part 4)')
end
config.setup({ host = host, port = port3, server_cmd = 'this-should-not-run' })

-- Clean slate: this nvim may still be 'active' from earlier parts.
require('braille').clear_root()

-- Register, then assert we are active and the VimLeavePre deregister is armed exactly once.
notes = {}
if register.enter() ~= true then
  return fail('enter() should register against the healthy stub (part 4)')
end
if not require('braille').is_active() then
  return fail('is_active() should be true after enter() (part 4)')
end
if vimleave_count() ~= 1 then
  return fail('expected exactly one VimLeavePre deregister after enter(), got ' .. vimleave_count())
end

-- Idempotent `:Braille` while active → "already controlled" notice, no switch/re-register.
notes = {}
if register.enter() ~= true then
  return fail('enter() while already active should still return true (part 4)')
end
local expected_active = 'Braille: this instance is already the controlled one (:BrailleStop to release).'
if last_note() ~= expected_active then
  return fail('already-active notice expected "' .. expected_active .. '", got "' .. last_note() .. '"')
end

-- leave(): deregister, clear root, drop the autocmd, notify.
notes = {}
if register.leave() ~= true then
  return fail('leave() should succeed while active (part 4)')
end
local expected_stop = 'Braille: this instance is no longer controlled.'
if last_note() ~= expected_stop then
  return fail('stop message expected "' .. expected_stop .. '", got "' .. last_note() .. '"')
end
if require('braille').is_active() then
  return fail('is_active() should be false after leave() (part 4)')
end
if vimleave_count() ~= 0 then
  return fail('VimLeavePre deregister should be cleared after leave(), got ' .. vimleave_count())
end

-- leave() while not controlled → friendly no-op notice, returns false.
notes = {}
if register.leave() ~= false then
  return fail('leave() while inactive should return false (part 4)')
end
local expected_noop = 'braille: this instance is not currently controlled.'
if last_note() ~= expected_noop then
  return fail('inactive-stop message expected "' .. expected_noop .. '", got "' .. last_note() .. '"')
end

-- Re-register after stop: the server slot was cleared by the deregister POST, so previous is
-- null again ("now controlled"), and the VimLeavePre deregister is re-armed exactly once.
notes = {}
if register.enter() ~= true then
  return fail('enter() should re-register cleanly after leave() (part 4)')
end
if last_note() ~= expected1 then
  return fail('re-register after stop expected "' .. expected1 .. '", got "' .. last_note() .. '"')
end
if vimleave_count() ~= 1 then
  return fail('VimLeavePre deregister should be re-armed exactly once after re-enter(), got ' .. vimleave_count())
end
io.stdout:write('part4 OK: leave() deregistered, cleared root + autocmd, and re-register was clean\n')

vim.fn.jobstop(job3)

vim.notify = orig_notify
io.stdout:write('ALL PASS\n')
vim.cmd('qa!')
