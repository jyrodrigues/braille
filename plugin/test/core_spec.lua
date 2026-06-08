-- Headless assertions for the plugin core (task 00008). Run by run.sh against a
-- fixture dir containing src/a.lua, with that file opened. Exits nonzero on failure
-- (`:cq`) so run.sh / CI can detect it; prints "ALL PASS" and exits 0 on success.

local rpc = require('braille.rpc')
local paths = require('braille.paths')

local function fail(msg)
  io.stderr:write('FAIL: ' .. msg .. '\n')
  vim.cmd('cq') -- exit nonzero
end

-- 1. manifest() advertises get_state.
local manifest = rpc.manifest()
io.stdout:write('manifest: ' .. vim.json.encode(manifest) .. '\n')
local get_state_desc
for _, t in ipairs(manifest) do
  if t.name == 'get_state' then
    get_state_desc = t
  end
end
if not get_state_desc then
  return fail('manifest does not contain get_state')
end
if get_state_desc.enabled ~= true then
  return fail('get_state should be enabled in the manifest')
end
-- input_schema.properties must serialize as a JSON object {}, not [].
if not vim.json.encode(get_state_desc.input_schema):match('"properties":{}') then
  return fail('get_state input_schema.properties should encode as {}')
end

-- 2. dispatch('get_state') returns ok=true with a populated state for the open file.
-- Position the cursor deterministically (headless startup leaves it unset until the
-- main loop runs; the server always calls into a live, settled instance).
vim.api.nvim_win_set_cursor(0, { 2, 0 })
local env = rpc.dispatch('get_state', {})
io.stdout:write('get_state: ' .. vim.json.encode(env) .. '\n')
if env.ok ~= true then
  return fail('get_state envelope not ok')
end
if env.error ~= vim.NIL then
  return fail('get_state error should be null')
end
local state = env.result
if type(state) ~= 'table' then
  return fail('get_state result is not a state object')
end
if state.file ~= 'src/a.lua' then
  return fail('state.file expected src/a.lua, got ' .. tostring(state.file))
end
if state.line_count ~= 3 then
  return fail('state.line_count expected 3, got ' .. tostring(state.line_count))
end
if state.modified ~= false then
  return fail('state.modified expected false for a freshly opened file')
end
if type(state.cursor) ~= 'table' or state.cursor.line ~= 2 or state.cursor.col ~= 0 then
  return fail('state.cursor expected {line=2,col=0}, got ' .. vim.json.encode(state.cursor))
end
if type(state.visible_range) ~= 'table' or #state.visible_range ~= 2 then
  return fail('state.visible_range should be a [top, bottom] pair')
end
if type(state.root) ~= 'string' then
  return fail('state.root should be the absolute root path')
end

-- 3. path confinement (§7).
if select(2, paths.resolve('../etc/passwd')) ~= 'path_escape' then
  return fail('../etc/passwd should be path_escape')
end
if select(2, paths.resolve('/etc/passwd')) ~= 'path_escape' then
  return fail('/etc/passwd should be path_escape')
end
local resolved = paths.resolve('src/a.lua')
if type(resolved) ~= 'string' or not resolved:match('src/a%.lua$') then
  return fail('src/a.lua should resolve under root, got ' .. tostring(resolved))
end

-- 4. dispatch errors: unknown vs disabled.
local unknown = rpc.dispatch('no_such_tool', {})
if unknown.ok ~= false or unknown.error ~= 'tool_unknown' then
  return fail('unknown tool should yield tool_unknown')
end

-- 5. unsaved_diff: a dirty buffer reports modified=true and a non-empty unified diff.
vim.api.nvim_buf_set_lines(0, 0, 1, false, { 'line one CHANGED' })
local dirty = rpc.dispatch('get_state', {}).result
if dirty.modified ~= true then
  return fail('edited buffer should report modified=true')
end
if type(dirty.unsaved_diff) ~= 'string' or not dirty.unsaved_diff:match('CHANGED') then
  return fail('unsaved_diff should be a unified diff containing the edit')
end

io.stdout:write('ALL PASS\n')
vim.cmd('qa!')
