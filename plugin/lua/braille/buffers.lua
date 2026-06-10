-- braille.buffers — centralized buffer/disk reasoning.
--
-- All "what does the user see" and "is the buffer dirty vs disk" logic lives here so
-- the never-clobber rule (invariant #4) is enforced identically across get_state,
-- open, goto, and reload. See PROTOCOL.md §6.0 (the state object) and §6.7 (reload).

local paths = require('braille.paths')

local uv = vim.loop

local M = {}

-- JSON-null sentinel: used for optional fields so they serialize as `null` rather
-- than vanishing from the table (a bare Lua nil drops the key entirely).
local NULL = vim.NIL

-- Whether the buffer has unsaved changes.
---@param bufnr integer
---@return boolean
function M.is_modified(bufnr)
  return vim.bo[bufnr].modified
end

-- The buffer's lines as a list (no trailing newline element).
---@param bufnr integer
---@return string[]
function M.buffer_lines(bufnr)
  return vim.api.nvim_buf_get_lines(bufnr, 0, -1, false)
end

-- The buffer's text as a single string, honoring the buffer's `eol` so it matches
-- how the file would be written to disk (and thus produces clean diffs).
---@param bufnr integer
---@return string
function M.buffer_text(bufnr)
  local text = table.concat(M.buffer_lines(bufnr), '\n')
  if vim.bo[bufnr].eol then
    text = text .. '\n'
  end
  return text
end

-- Raw on-disk contents of `path` (absolute), or nil if the file is missing/unreadable.
---@param path string?
---@return string?
function M.disk_text(path)
  if not path or path == '' then
    return nil
  end
  local fd = uv.fs_open(path, 'r', 420) -- 0644; mode is ignored for an existing file
  if not fd then
    return nil
  end
  local stat = uv.fs_fstat(fd)
  if not stat then
    uv.fs_close(fd)
    return nil
  end
  local data = uv.fs_read(fd, stat.size, 0)
  uv.fs_close(fd)
  return data
end

-- On-disk contents of `path` as a line list (NeoVim-style), or nil if missing.
---@param path string?
---@return string[]?
function M.disk_lines(path)
  if not path or path == '' or uv.fs_stat(path) == nil then
    return nil
  end
  return vim.fn.readfile(path)
end

-- Unified diff of buffer-vs-disk for `bufnr`, or nil when the buffer is clean (or
-- unnamed). Used for the state object's `unsaved_diff` and for reload's conflict
-- diagnostic. A buffer whose file no longer exists on disk diffs against empty.
---@param bufnr integer
---@return string?  -- unified diff text, or nil when the buffer is clean/unnamed
function M.unsaved_diff(bufnr)
  if not M.is_modified(bufnr) then
    return nil
  end
  local name = vim.api.nvim_buf_get_name(bufnr)
  if name == '' then
    return nil
  end
  local disk = M.disk_text(name) or ''
  local diff = vim.diff(disk, M.buffer_text(bufnr), { result_type = 'unified', ctxlen = 3 })
  if diff == nil or diff == '' then
    return nil
  end
  return diff
end

-- The root-relative path for an absolute buffer name, or NULL if unnamed/outside root.
---@param name string
---@return string|nil  -- root-relative path, or the vim.NIL null sentinel
local function rel_or_null(name)
  if name == '' then
    return NULL
  end
  local rel = paths.to_relative(uv.fs_realpath(name) or name)
  if rel == nil or rel == '' then
    return NULL
  end
  return rel
end

-- Find a loaded buffer for the absolute `abspath`, comparing canonical paths.
---@param abspath string
---@return integer?  -- the matching buffer number, or nil if none is loaded
local function find_buffer(abspath)
  local target = uv.fs_realpath(abspath) or abspath
  for _, b in ipairs(vim.api.nvim_list_bufs()) do
    if vim.api.nvim_buf_is_loaded(b) then
      local name = vim.api.nvim_buf_get_name(b)
      if name ~= '' and (uv.fs_realpath(name) or name) == target then
        return b
      end
    end
  end
  return nil
end

-- Display `abspath` in the current window: reuse its buffer if already loaded, else
-- `:edit` it. Honors the never-clobber rule (invariant #4): a clean buffer is
-- re-read from disk when `opts.reload` is not false; a dirty buffer is shown as-is
-- and never overwritten. Returns the buffer number. Shared by open/goto/reload.
---@param abspath string
---@param opts? table  -- { reload?: boolean } (default reload = true)
---@return integer  -- the buffer number now shown in the current window
function M.find_or_open(abspath, opts)
  opts = opts or {}
  local reload = opts.reload ~= false
  local existing = find_buffer(abspath)
  if existing then
    vim.cmd('buffer ' .. existing)
    if reload and not M.is_modified(existing) then
      vim.cmd('silent! edit') -- safe: only reached when the buffer is clean
    end
    return existing
  end
  vim.cmd('edit ' .. vim.fn.fnameescape(abspath))
  return vim.api.nvim_get_current_buf()
end

-- Build the canonical state object (PROTOCOL.md §6.0): root, current file (relative
-- and absolute), cursor, visible range, line count, modified flag, unsaved diff, and
-- the listed-buffer summary. This is `get_state`'s result and every tool's `result`.
---@return BrailleState
function M.current_state()
  local root = require('braille').get_root()
  local bufnr = vim.api.nvim_get_current_buf()
  local name = vim.api.nvim_buf_get_name(bufnr)

  local file = NULL
  local absolute_file = NULL
  if name ~= '' then
    absolute_file = uv.fs_realpath(name) or name
    local rel = paths.to_relative(absolute_file)
    file = (rel ~= nil and rel ~= '') and rel or NULL
  end

  local cursor = vim.api.nvim_win_get_cursor(0)
  local diff = M.unsaved_diff(bufnr)

  ---@type BrailleBufferInfo[]
  local buffers = {}
  for _, b in ipairs(vim.api.nvim_list_bufs()) do
    if vim.fn.buflisted(b) == 1 then
      buffers[#buffers + 1] = {
        file = rel_or_null(vim.api.nvim_buf_get_name(b)),
        modified = M.is_modified(b),
      }
    end
  end

  return {
    root = root,
    file = file,
    absolute_file = absolute_file,
    cursor = { line = cursor[1], col = cursor[2] },
    visible_range = { vim.fn.line('w0'), vim.fn.line('w$') },
    line_count = vim.api.nvim_buf_line_count(bufnr),
    modified = M.is_modified(bufnr),
    unsaved_diff = diff ~= nil and diff or NULL,
    buffers = buffers,
  }
end

return M
