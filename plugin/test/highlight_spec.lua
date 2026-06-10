-- Headless assertions for the highlighting handlers: highlight and select (both
-- persistent extmarks, replace-on-call), clear, and the passive <C-l> persistent-clear
-- observer. The distinction tested: select moves the cursor, highlight does not.
-- Run by run.sh against a fixture dir containing src/big.lua (100 lines). Exits nonzero
-- via `:cq` on failure; prints "ALL PASS" and exits 0 on success.

local rpc = require('braille.rpc')
local highlight = require('braille.highlight')

local function fail(msg)
  io.stderr:write('FAIL: ' .. msg .. '\n')
  vim.cmd('cq') -- exit nonzero
end

-- The three handlers must be advertised in the manifest.
local manifest = rpc.manifest()
local seen = {}
for _, t in ipairs(manifest) do
  seen[t.name] = t
end
if not (seen.highlight and seen.select and seen.clear) then
  return fail('manifest must advertise highlight, select and clear')
end
-- The empty clear schema must serialize as a JSON object, not an array.
if not vim.json.encode(seen.clear.input_schema):match('"properties":{}') then
  return fail('clear input_schema.properties should encode as {}')
end

-- Both highlight and select draw persistent extmarks in the shared `braille` namespace.
local ns_select = highlight.ns_select

local function select_extmarks()
  local bufnr = vim.api.nvim_get_current_buf()
  return vim.api.nvim_buf_get_extmarks(bufnr, ns_select, 0, -1, {})
end

-- Open the 100-line fixture so blocks at lines 10-12 / 40-42 are valid.
local opened = rpc.dispatch('open', { path = 'src/big.lua' })
if opened.ok ~= true or opened.result.line_count ~= 100 then
  return fail('setup: open src/big.lua should give a 100-line buffer')
end

-- 1. select two blocks -> cursor lands on the top of the top-most block, extmarks at both.
local sel = rpc.dispatch('select', { blocks = { { start = 10, ['end'] = 12 }, { start = 40, ['end'] = 42 } } })
io.stdout:write('select: ' .. vim.json.encode(sel) .. '\n')
if sel.ok ~= true or sel.error ~= vim.NIL then
  return fail('select envelope should be ok')
end
if sel.result.cursor.line ~= 10 then
  return fail('cursor should move to line 10 (top of top-most block), got ' .. tostring(sel.result.cursor.line))
end
local marks = select_extmarks()
if #marks ~= 2 then
  return fail('select should create 2 persistent extmarks, got ' .. #marks)
end
-- Collect the 0-based start rows; expect lines 10 and 40 (rows 9 and 39).
local rows = { marks[1][2], marks[2][2] }
table.sort(rows)
if not (rows[1] == 9 and rows[2] == 39) then
  return fail('extmarks should anchor at rows 9 and 39, got ' .. rows[1] .. ' and ' .. rows[2])
end

-- 2. clear -> all persistent extmarks removed.
local cleared = rpc.dispatch('clear', {})
if cleared.ok ~= true then
  return fail('clear envelope should be ok')
end
if #select_extmarks() ~= 0 then
  return fail('clear should remove all persistent extmarks')
end

-- 3. passive <C-l>: re-select, set up an independent search highlight, then feed <C-l>.
--    Braille's persistent highlights must vanish while the user's matchadd survives —
--    proving the observer is passive (does not consume the key or clobber other state).
rpc.dispatch('select', { blocks = { { start = 10, ['end'] = 12 } } })
if #select_extmarks() ~= 1 then
  return fail('re-select should create a persistent extmark before the <C-l> test')
end
local match_id = vim.fn.matchadd('Search', 'line 5')
vim.cmd('let v:hlsearch = 1')

local ctrl_l = vim.api.nvim_replace_termcodes('<C-l>', true, false, true)
vim.api.nvim_feedkeys(ctrl_l, 'nx', false)
vim.wait(200, function()
  return #select_extmarks() == 0
end)

if #select_extmarks() ~= 0 then
  return fail('<C-l> should passively clear persistent braille highlights')
end
-- The user's own highlight (matchadd) and normal handling are untouched: the observer
-- did not consume the key, so <C-l>'s normal redraw and the search highlight still work.
local survived = false
for _, m in ipairs(vim.fn.getmatches()) do
  if m.id == match_id then
    survived = true
  end
end
if not survived then
  return fail('<C-l> observer must be passive: the user search highlight should survive')
end

-- 4. select spanning more than the window height -> selection_exceeds_window warning.
local win_h = vim.api.nvim_win_get_height(0)
local wide = rpc.dispatch('select', { blocks = { { start = 1, ['end'] = math.min(100, win_h + 5) } } })
io.stdout:write('select_wide: ' .. vim.json.encode(wide) .. '\n')
if wide.ok ~= true then
  return fail('wide select envelope should still be ok')
end
local has_warning = false
for _, w in ipairs(wide.warnings) do
  if w == 'selection_exceeds_window' then
    has_warning = true
  end
end
if not has_warning then
  return fail('a select taller than the window should warn selection_exceeds_window')
end

-- 5. highlight is now PERSISTENT and shares the select namespace, but does NOT move the
--    cursor. Park the cursor away from the block and confirm it stays put.
rpc.dispatch('clear', {})
vim.api.nvim_win_set_cursor(0, { 50, 0 })
local hl = rpc.dispatch('highlight', { blocks = { { start = 20, ['end'] = 22 } } })
if hl.ok ~= true then
  return fail('highlight envelope should be ok')
end
if #select_extmarks() ~= 1 then
  return fail('highlight should create 1 persistent extmark in the braille namespace, got ' .. #select_extmarks())
end
if vim.api.nvim_win_get_cursor(0)[1] ~= 50 then
  return fail('highlight must not move the cursor, but it moved to ' .. vim.api.nvim_win_get_cursor(0)[1])
end

-- 6. Replace-on-call: a second highlight/select clears the previous marks before drawing
--    new ones, so only the latest call's marks survive (no timer involved).
local replaced = rpc.dispatch('select', { blocks = { { start = 30, ['end'] = 31 }, { start = 60, ['end'] = 61 } } })
if replaced.ok ~= true then
  return fail('replace-on-call select envelope should be ok')
end
local marks2 = select_extmarks()
if #marks2 ~= 2 then
  return fail('replace-on-call should leave only the latest 2 marks, got ' .. #marks2)
end
local rows2 = { marks2[1][2], marks2[2][2] }
table.sort(rows2)
if not (rows2[1] == 29 and rows2[2] == 59) then
  return fail('after replace, extmarks should anchor at rows 29 and 59, got ' .. rows2[1] .. ' and ' .. rows2[2])
end

io.stdout:write('ALL PASS\n')
vim.cmd('qa!')
