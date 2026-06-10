-- braille.ui — the `:BrailleTools` control panel.
--
-- Opens a floating scratch window listing every registered tool with its enabled
-- mark `[x]`/`[ ]` and a one-line description, and lets the user toggle tools on/off
-- live. A toggle calls `tools.set_enabled()`, which feeds `tools.manifest()` — so the
-- server and MCP (which re-fetch the manifest) reflect the change immediately, with no
-- redeploy. This is invariant #1: the plugin is the single source of truth for tools.
--
-- Toggles are IN-MEMORY for the session only; there is no persistence. They last until
-- NeoVim restarts, at which point defaults come from `setup({ tools = { ... } })`.
-- `get_state` has `lockable = false`: it is shown but can never be toggled off.
--
-- Buffer-local keymaps: <CR>/<Space> toggle the tool under the cursor (re-rendering in
-- place), `q`/<Esc> close. See the braille-architecture domain doc and PROTOCOL.md §6.

local tools = require('braille.tools')
local config = require('braille.config')

local M = {}

-- Max display width of a tool's one-line description before it is ellipsized. The full
-- description still lives in the registry/manifest; the panel shows a single line.
local DESC_MAX = 72

-- bufnr -> { [line_number] = tool_name } for the rows currently rendered in that buffer.
-- Header/footer lines have no entry, so the toggle is a no-op there. Rebuilt on render.
---@type table<integer, table<integer, string>>
M._line_tool = {}

--- One rendered catalog row: the manifest fields plus `lockable` (which the manifest
--- omits) so the panel can mark always-on tools.
---@class BrailleToolRow
---@field name string
---@field enabled boolean
---@field lockable boolean
---@field description string

-- Pull the live, ordered catalog: each row carries the manifest fields plus `lockable`
-- (which the manifest omits) so the UI can mark always-on tools. Ordered by name, like
-- `manifest()`, for a stable layout across re-renders.
---@return BrailleToolRow[]
local function tool_rows()
  local rows = {}
  for _, t in ipairs(tools.manifest()) do
    local spec = tools.get(t.name)
    rows[#rows + 1] = {
      name = t.name,
      enabled = t.enabled == true,
      lockable = spec ~= nil and spec.lockable ~= false,
      description = t.description or '',
    }
  end
  return rows
end

-- Collapse whitespace/newlines to single spaces and ellipsize to `n` display columns,
-- so each tool occupies exactly one line however long its registry description is.
---@param s string  -- text to collapse/ellipsize
---@param n integer -- max display columns
---@return string
local function one_line(s, n)
  s = tostring(s):gsub('%s+', ' '):gsub('^%s+', ''):gsub('%s+$', '')
  if vim.fn.strdisplaywidth(s) <= n then
    return s
  end
  return s:sub(1, n - 1) .. '…'
end

-- The status banner: whether this NeoVim is the active (registered) instance, and the
-- host:port the daemon is configured for. Best-effort — never errors the panel open.
---@return string
local function status_line()
  local opts = config.get()
  local ok, active = pcall(function()
    return require('braille').is_active()
  end)
  local yn = (ok and active) and 'yes' or 'no'
  return string.format('Active instance: %s, server %s:%d', yn, opts.host, opts.port)
end

-- Render the catalog into `buf`: a status banner, one line per tool, and a key hint.
-- Rebuilds `M._line_tool[buf]` mapping each tool row's line number to its name. The
-- buffer is briefly made modifiable so it can be rewritten in place on every toggle.
---@param buf integer
---@return nil
local function render(buf)
  local rows = tool_rows()

  -- Width of the name column, so checkboxes and descriptions line up.
  local namew = 0
  for _, r in ipairs(rows) do
    namew = math.max(namew, #r.name)
  end

  local lines = { status_line(), '' }
  local map = {}
  for _, r in ipairs(rows) do
    local mark = r.enabled and '[x]' or '[ ]'
    local desc = r.description
    if not r.lockable then
      desc = '(always on) ' .. desc
    end
    lines[#lines + 1] = string.format('%s %-' .. namew .. 's  %s', mark, r.name, one_line(desc, DESC_MAX))
    map[#lines] = r.name -- this tool's 1-based line number
  end
  lines[#lines + 1] = ''
  lines[#lines + 1] = '<CR>/<Space> toggle   q close'

  vim.bo[buf].modifiable = true
  vim.api.nvim_buf_set_lines(buf, 0, -1, false, lines)
  vim.bo[buf].modifiable = false
  M._line_tool[buf] = map
end

-- The first buffer line that carries a tool (so the cursor opens on a togglable row).
---@param buf integer
---@return integer?  -- 1-based line number of the first tool row, or nil if none
local function first_tool_line(buf)
  local map = M._line_tool[buf]
  if not map then
    return nil
  end
  local first
  for lnum in pairs(map) do
    if first == nil or lnum < first then
      first = lnum
    end
  end
  return first
end

-- Ensure the concrete handlers are registered even if the user opened the panel before
-- calling `setup()` — otherwise the catalog would show only `get_state`. Each module
-- registers its tools at load; requiring them is idempotent (cached after the first).
---@return nil
local function ensure_tools_loaded()
  pcall(require, 'braille.tools_nav')
  pcall(require, 'braille.tools_reload')
  pcall(require, 'braille.highlight')
end

-- Toggle the tool on the cursor line via `tools.set_enabled`, then re-render in place.
-- A no-op on header/footer lines. `get_state` (lockable=false) reports `not_lockable`
-- and stays on — surfaced to the user rather than silently ignored.
---@return nil
function M.toggle_under_cursor()
  local win = vim.api.nvim_get_current_win()
  local buf = vim.api.nvim_win_get_buf(win)
  local lnum = vim.api.nvim_win_get_cursor(win)[1]
  local name = (M._line_tool[buf] or {})[lnum]
  if not name then
    return
  end

  local spec = tools.get(name)
  local enabled = spec ~= nil and spec.enabled == true
  local ok, reason = tools.set_enabled(name, not enabled)
  if not ok then
    if reason == 'not_lockable' then
      vim.notify('braille: ' .. name .. ' is always on and cannot be disabled.', vim.log.levels.WARN)
    else
      vim.notify('braille: cannot toggle ' .. name .. ' (' .. tostring(reason) .. ').', vim.log.levels.WARN)
    end
    return
  end

  render(buf)
  -- Layout is deterministic (sorted, fixed header), so the line still maps to `name`.
  pcall(vim.api.nvim_win_set_cursor, win, { lnum, 0 })
end

-- Close the panel window (and wipe its scratch buffer via bufhidden=wipe).
---@return nil
function M.close()
  local win = vim.api.nvim_get_current_win()
  if vim.api.nvim_win_is_valid(win) then
    vim.api.nvim_win_close(win, true)
  end
end

-- Install the buffer-local keymaps for the panel.
---@param buf integer
---@return nil
local function set_keymaps(buf)
  local opts = { buffer = buf, nowait = true, silent = true }
  ---@param lhs string         -- the key sequence to bind
  ---@param fn function        -- the callback to run
  local function map(lhs, fn)
    vim.keymap.set('n', lhs, fn, opts)
  end
  map('<CR>', M.toggle_under_cursor)
  map('<Space>', M.toggle_under_cursor)
  map('q', M.close)
  map('<Esc>', M.close)
end

-- Open the :BrailleTools panel: a centered, minimal, bordered floating window over a
-- throwaway scratch buffer. Returns (bufnr, winid). Each call opens a fresh panel.
---@return integer bufnr
---@return integer winid
function M.open()
  ensure_tools_loaded()

  local buf = vim.api.nvim_create_buf(false, true) -- unlisted scratch buffer
  vim.bo[buf].bufhidden = 'wipe'
  vim.bo[buf].filetype = 'braille-tools'
  render(buf)

  local width = 0
  for _, l in ipairs(vim.api.nvim_buf_get_lines(buf, 0, -1, false)) do
    width = math.max(width, vim.fn.strdisplaywidth(l))
  end
  width = math.max(math.min(width + 2, vim.o.columns - 4), 30)
  local height = math.max(math.min(vim.api.nvim_buf_line_count(buf), vim.o.lines - 4), 1)

  local win = vim.api.nvim_open_win(buf, true, {
    relative = 'editor',
    width = width,
    height = height,
    row = math.floor((vim.o.lines - height) / 2),
    col = math.floor((vim.o.columns - width) / 2),
    style = 'minimal',
    border = 'rounded',
    title = ' Braille Tools ',
  })
  vim.wo[win].cursorline = true
  vim.wo[win].wrap = false

  local first = first_tool_line(buf)
  if first then
    vim.api.nvim_win_set_cursor(win, { first, 0 })
  end

  set_keymaps(buf)
  return buf, win
end

return M
