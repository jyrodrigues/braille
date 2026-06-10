-- braille.tools_nav — navigation/viewport handlers: `open` and `goto`.
--
-- Registers two tools into the braille.tools registry (invariant #1: the plugin owns
-- the catalog). Both reuse braille.paths for §7 root confinement and braille.buffers
-- for the never-clobber display rule (invariant #4) and the §6.0 state object.
-- See PROTOCOL.md §6.2 (open) and §6.3 (goto).

local tools = require('braille.tools')
local buffers = require('braille.buffers')
local paths = require('braille.paths')

-- How far below the top of the window `goto`/the open-then-position step parks the
-- target line, so the user sees ~10 lines of leading context (clamped at file start).
local CONTEXT_ABOVE = 10

-- Park `target` ~CONTEXT_ABOVE lines from the top of the current window with the cursor
-- on it. Drives the topline directly via winrestview (the deterministic equivalent of
-- prior art's `zt` then scroll-down): topline = target - CONTEXT_ABOVE, clamped to the
-- file start. `target` is clamped into [1, line_count] first. Returns the clamped line.
---@param target integer
---@param line_count integer
---@return integer  -- the clamped target line
local function position(target, line_count)
  target = math.max(1, math.min(target, math.max(line_count, 1)))
  vim.fn.winrestview({
    topline = math.max(target - CONTEXT_ABOVE, 1),
    lnum = target,
    col = 0,
    leftcol = 0,
  })
  return target
end

-- open(args={path, reload=true}): resolve `path` under root, bring its buffer to the
-- front of the current window (reload-if-clean, never clobbering a dirty buffer), and
-- return the new state. On a path escape returns `{error='path_escape'}` (§7.2).
---@param args table  -- { path: string, reload?: boolean }
---@return BrailleHandlerResult
local function open_handler(args)
  args = args or {}
  local abspath, err = paths.resolve(args.path)
  if abspath == nil then
    return { error = err }
  end
  buffers.find_or_open(abspath, { reload = args.reload ~= false })
  return { result = buffers.current_state(), warnings = {} }
end

-- goto(args={path?, line_start, line_end?, reload=true}): open `path` first when given
-- (else reload-if-clean the current buffer in place), then position the viewport so
-- `line_start` sits ~10 lines from the top with the cursor on it. When the intended
-- span line_start..line_end is taller than the window, adds `selection_exceeds_window`.
---@param args table  -- { path?: string, line_start: integer, line_end?: integer, reload?: boolean }
---@return BrailleHandlerResult
local function goto_handler(args)
  args = args or {}
  local reload = args.reload ~= false

  if args.path ~= nil then
    local abspath, err = paths.resolve(args.path)
    if abspath == nil then
      return { error = err }
    end
    buffers.find_or_open(abspath, { reload = reload })
  else
    -- No path: reload-if-clean the current buffer without clobbering edits.
    local bufnr = vim.api.nvim_get_current_buf()
    if reload and not buffers.is_modified(bufnr) then
      vim.cmd('silent! edit')
    end
  end

  local line_start = math.max(1, args.line_start or 1)
  position(line_start, vim.api.nvim_buf_line_count(0))

  -- Window-fit check: a span taller than the window means the user cannot see all of
  -- the intended range at once (mirrors the same check `select` applies — §6.5).
  local warnings = {}
  local span = (args.line_end or line_start) - line_start + 1
  if span > vim.api.nvim_win_get_height(0) then
    warnings[#warnings + 1] = 'selection_exceeds_window'
  end

  return { result = buffers.current_state(), warnings = warnings }
end

tools.register('open', {
  description = 'Open (or focus) a root-relative file in the current NeoVim window, '
    .. 'bringing it to the front. A clean buffer is re-read from disk; a buffer with '
    .. 'unsaved edits is shown as-is and never overwritten.',
  input_schema = {
    type = 'object',
    properties = {
      path = { type = 'string', description = 'Root-relative file path.' },
      reload = {
        type = 'boolean',
        default = true,
        description = 'Re-read from disk if the buffer is clean.',
      },
    },
    required = { 'path' },
    additionalProperties = false,
  },
  handler = open_handler,
})

tools.register('goto', {
  description = 'Bring a line into view: open the given file (or stay on the current '
    .. 'one), move the cursor to line_start, and scroll so it sits ~10 lines from the '
    .. 'top of the window. Warns if the line_start..line_end span is taller than the '
    .. 'window.',
  input_schema = {
    type = 'object',
    properties = {
      path = {
        type = 'string',
        description = 'Root-relative file path (optional; current file if omitted).',
      },
      line_start = {
        type = 'integer',
        minimum = 1,
        description = 'Line to bring into view and place the cursor on.',
      },
      line_end = {
        type = 'integer',
        minimum = 1,
        description = 'End of the intended span (optional; defaults to line_start).',
      },
      reload = { type = 'boolean', default = true },
    },
    required = { 'line_start' },
    additionalProperties = false,
  },
  handler = goto_handler,
})

return {}
