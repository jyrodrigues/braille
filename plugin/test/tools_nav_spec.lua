-- Headless assertions for the navigation/viewport handlers (task 00009): open + goto.
-- Run by run.sh against a fixture dir containing src/a.lua (opened) and src/big.lua
-- (100 lines). Exits nonzero via `:cq` on failure; prints "ALL PASS" and exits 0.

local rpc = require('braille.rpc')

local function fail(msg)
  io.stderr:write('FAIL: ' .. msg .. '\n')
  vim.cmd('cq') -- exit nonzero
end

-- open/goto are registered into the manifest by setup().
local manifest = rpc.manifest()
local seen = {}
for _, t in ipairs(manifest) do
  seen[t.name] = t
end
if not seen.open or not seen.goto then
  return fail('manifest must advertise open and goto')
end
-- input_schema.required must serialize as a JSON array (not an object).
if not vim.json.encode(seen.goto.input_schema):match('"required":%["line_start"%]') then
  return fail('goto input_schema.required should encode as ["line_start"]')
end

-- 1. open switches the current window to the requested file.
local env = rpc.dispatch('open', { path = 'src/big.lua' })
io.stdout:write('open: ' .. vim.json.encode(env) .. '\n')
if env.ok ~= true or env.error ~= vim.NIL then
  return fail('open envelope should be ok')
end
if env.result.file ~= 'src/big.lua' then
  return fail('open should focus src/big.lua, got ' .. tostring(env.result.file))
end
if env.result.line_count ~= 100 then
  return fail('big.lua should have 100 lines, got ' .. tostring(env.result.line_count))
end

-- 2. open rejects a path escape with path_escape (no result).
local esc = rpc.dispatch('open', { path = '../etc/passwd' })
if esc.ok ~= false or esc.error ~= 'path_escape' then
  return fail('open of ../etc/passwd should yield path_escape, got ' .. tostring(esc.error))
end

-- 3. goto positions line_start ~10 from the top of the window.
local g = rpc.dispatch('goto', { line_start = 40 })
io.stdout:write('goto40: ' .. vim.json.encode(g) .. '\n')
if g.ok ~= true then
  return fail('goto envelope should be ok')
end
local vr = g.result.visible_range
local top, bottom = vr[1], vr[2]
if not (top <= 40 and 40 <= bottom) then
  return fail('line 40 should be visible, got range [' .. top .. ',' .. bottom .. ']')
end
local from_top = 40 - top
if from_top < 8 or from_top > 12 then
  return fail('line_start should sit ~10 from top; was ' .. from_top .. ' (top=' .. top .. ')')
end
if g.result.cursor.line ~= 40 then
  return fail('cursor should land on line 40, got ' .. tostring(g.result.cursor.line))
end
-- A span of one line must NOT warn.
if #g.warnings ~= 0 then
  return fail('a single-line goto should carry no warnings, got ' .. vim.json.encode(g.warnings))
end

-- 4. goto with a span taller than the window warns selection_exceeds_window.
local win_h = vim.api.nvim_win_get_height(0)
local wide = rpc.dispatch('goto', { line_start = 1, line_end = win_h + 5 })
io.stdout:write('goto_wide: ' .. vim.json.encode(wide) .. '\n')
if wide.ok ~= true then
  return fail('wide goto envelope should still be ok')
end
local has_warning = false
for _, w in ipairs(wide.warnings) do
  if w == 'selection_exceeds_window' then
    has_warning = true
  end
end
if not has_warning then
  return fail('a span taller than the window should warn selection_exceeds_window')
end

io.stdout:write('ALL PASS\n')
vim.cmd('qa!')
