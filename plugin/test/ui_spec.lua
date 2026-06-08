-- Headless assertions for the :BrailleTools control panel (task 00013): the panel lists
-- every registered tool with the right enabled mark, toggling drives the live manifest
-- (and dispatch), get_state can never be disabled, and setup({tools={...}}) overrides the
-- initial state. Run by run.sh; exits nonzero via `:cq` on failure, prints "ALL PASS".

local ui = require('braille.ui')
local tools = require('braille.tools')
local rpc = require('braille.rpc')

local function fail(msg)
  io.stderr:write('FAIL: ' .. msg .. '\n')
  vim.cmd('cq') -- exit nonzero
end

-- Find the buffer line a given tool was rendered on (nil if absent).
local function line_of(buf, name)
  for lnum, tname in pairs(ui._line_tool[buf] or {}) do
    if tname == name then
      return lnum
    end
  end
  return nil
end

-- 1. The panel opens and lists every registered tool with a correct enabled mark.
local buf, win = ui.open()
if not (vim.api.nvim_buf_is_valid(buf) and vim.api.nvim_win_is_valid(win)) then
  return fail('open() should return a valid buffer and window')
end
local lines = vim.api.nvim_buf_get_lines(buf, 0, -1, false)
io.stdout:write('panel:\n' .. table.concat(lines, '\n') .. '\n')

-- Status banner at the top names the active state and configured server.
if not lines[1]:match('^Active instance: no, server .+:%d+$') then
  return fail('status line should report active state and server, got: ' .. tostring(lines[1]))
end

-- Every tool in the manifest must appear as a row, with a checkbox matching `enabled`.
for _, t in ipairs(rpc.manifest()) do
  local lnum = line_of(buf, t.name)
  if not lnum then
    return fail('panel is missing a row for ' .. t.name)
  end
  local want = t.enabled and '[x]' or '[ ]'
  if lines[lnum]:sub(1, 3) ~= want then
    return fail(t.name .. ' row should start with ' .. want .. ', got: ' .. lines[lnum])
  end
end

-- get_state must be shown as always-on (lockable=false → labelled, enabled).
local gs_line = lines[line_of(buf, 'get_state')]
if not (gs_line:sub(1, 3) == '[x]' and gs_line:match('always on')) then
  return fail('get_state should render as enabled and labelled always-on, got: ' .. gs_line)
end

-- 2. Toggling `reload` off via the UI flips the live manifest AND makes dispatch refuse it.
if tools.get('reload').enabled ~= true then
  return fail('precondition: reload should start enabled')
end
vim.api.nvim_win_set_cursor(win, { line_of(buf, 'reload'), 0 })
ui.toggle_under_cursor()

local function manifest_enabled(name)
  for _, t in ipairs(rpc.manifest()) do
    if t.name == name then
      return t.enabled
    end
  end
  return nil
end

if manifest_enabled('reload') ~= false then
  return fail('after toggle, manifest should report reload enabled=false')
end
-- The rendered row must now show an empty checkbox.
local reload_line = vim.api.nvim_buf_get_lines(buf, 0, -1, false)[line_of(buf, 'reload')]
if reload_line:sub(1, 3) ~= '[ ]' then
  return fail('reload row should show [ ] after toggling off, got: ' .. reload_line)
end
-- And dispatch must refuse the disabled tool with tool_disabled (not tool_unknown).
local disp = rpc.dispatch('reload', {})
if disp.ok ~= false or disp.error ~= 'tool_disabled' then
  return fail("dispatch('reload') should now be tool_disabled, got: " .. vim.json.encode(disp))
end

-- Toggling back on restores it.
ui.toggle_under_cursor()
if manifest_enabled('reload') ~= true then
  return fail('toggling reload again should re-enable it')
end

-- 3. get_state cannot be toggled off: the UI toggle leaves it enabled and set_enabled refuses.
vim.api.nvim_win_set_cursor(win, { line_of(buf, 'get_state'), 0 })
ui.toggle_under_cursor()
if manifest_enabled('get_state') ~= true then
  return fail('get_state must stay enabled after a toggle attempt')
end
local okset, reason = tools.set_enabled('get_state', false)
if okset ~= false or reason ~= 'not_lockable' then
  return fail('set_enabled(get_state,false) should return false, not_lockable')
end

ui.close()
if vim.api.nvim_win_is_valid(win) then
  return fail('close() should close the panel window')
end

-- 4. setup({ tools = { reload = false } }) sets the initial enabled state at startup.
require('braille').setup({ tools = { reload = false } })
if manifest_enabled('reload') ~= false then
  return fail('setup({tools={reload=false}}) should leave reload disabled in the manifest')
end
local disp2 = rpc.dispatch('reload', {})
if disp2.error ~= 'tool_disabled' then
  return fail("after setup override, dispatch('reload') should be tool_disabled")
end
tools.set_enabled('reload', true) -- restore for any later assertions

io.stdout:write('ALL PASS\n')
vim.cmd('qa!')
