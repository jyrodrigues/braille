-- Headless assertions for the reload handler (task 00011): the never-clobber rule.
-- Run by run.sh against a fixture dir with src/a.lua opened (3 lines). Exits nonzero
-- via `:cq` on failure; prints "ALL PASS" and exits 0.

local rpc = require('braille.rpc')

local function fail(msg)
  io.stderr:write('FAIL: ' .. msg .. '\n')
  vim.cmd('cq') -- exit nonzero
end

-- reload is registered into the manifest by setup().
local manifest = rpc.manifest()
local seen = {}
for _, t in ipairs(manifest) do
  seen[t.name] = t
end
if not seen.reload then
  return fail('manifest must advertise reload')
end

-- 1. A clean buffer reloads with no error.
local clean = rpc.dispatch('reload', {})
io.stdout:write('reload_clean: ' .. vim.json.encode(clean) .. '\n')
if clean.ok ~= true or clean.error ~= vim.NIL then
  return fail('reload on a clean buffer should be ok with no error')
end

-- 2. Modify the buffer in-memory (no write), then reload without force -> edit_conflict.
vim.api.nvim_buf_set_lines(0, 0, -1, false, { 'DIRTY edit one', 'DIRTY edit two' })
if vim.bo.modified ~= true then
  return fail('buffer should be modified after nvim_buf_set_lines')
end

local conflict = rpc.dispatch('reload', {})
io.stdout:write('reload_conflict: ' .. vim.json.encode(conflict) .. '\n')
if conflict.ok ~= false or conflict.error ~= 'edit_conflict' then
  return fail('dirty reload without force should yield edit_conflict, got ' .. tostring(conflict.error))
end
if type(conflict.result) ~= 'table' then
  return fail('edit_conflict must carry a non-null result')
end
if type(conflict.result.unsaved_diff) ~= 'string' or conflict.result.unsaved_diff == '' then
  return fail('edit_conflict result.unsaved_diff must be a non-empty string')
end
if conflict.result.file ~= 'src/a.lua' then
  return fail('edit_conflict result.file should be the root-relative path, got '
    .. tostring(conflict.result.file))
end
-- A refused reload must NOT clobber: the in-memory edits must remain.
local after_refusal = vim.api.nvim_buf_get_lines(0, 0, -1, false)
if after_refusal[1] ~= 'DIRTY edit one' or vim.bo.modified ~= true then
  return fail('a refused reload must leave the dirty buffer untouched')
end

-- 3. force=true discards the edits, reloads, and the buffer matches disk again.
local forced = rpc.dispatch('reload', { force = true })
io.stdout:write('reload_forced: ' .. vim.json.encode(forced) .. '\n')
if forced.ok ~= true or forced.error ~= vim.NIL then
  return fail('reload force=true should be ok with no error')
end
if vim.bo.modified ~= false then
  return fail('buffer should be clean after a forced reload')
end
local disk = vim.fn.readfile(vim.api.nvim_buf_get_name(0))
local now = vim.api.nvim_buf_get_lines(0, 0, -1, false)
if not vim.deep_equal(disk, now) then
  return fail('buffer should match disk after a forced reload')
end

io.stdout:write('ALL PASS\n')
vim.cmd('qa!')
