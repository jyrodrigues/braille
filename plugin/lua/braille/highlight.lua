-- braille.highlight — the highlighting/selection handlers: highlight/select/clear,
-- plus the passive <C-l> persistent-clear observer.
--
-- All highlighting uses EXTMARKS, never real Vim visual mode (decision: extmarks for
-- both single and multi-block, since Vim has only one true visual selection). Both
-- `highlight` and `select` are PERSISTENT and REPLACE-ON-CALL: every call first clears
-- the previous braille marks, then draws its own, so only the latest call is visible.
-- They share one namespace:
--   * `braille` — persistent BrailleSelect extmarks for both highlight and select.
--                 Cleared by `clear`, by the next highlight/select, and passively by <C-l>.
-- The only difference between the two tools is cursor movement: `select` moves the cursor
-- to the top of the top-most block (and warns when the span exceeds the window);
-- `highlight` leaves the cursor where it is. There is no auto-clear timer anymore — marks
-- stay put until something replaces or clears them. See PROTOCOL.md §6.4 (highlight),
-- §6.5 (select), §6.6 (clear), and the braille-architecture domain doc.

local tools = require('braille.tools')
local buffers = require('braille.buffers')
local paths = require('braille.paths')

local M = {}

-- The shared persistent-highlight extmark namespace, plus the observer namespace for
-- the passive <C-l> handler.
---@type integer
local ns_select = vim.api.nvim_create_namespace('braille')
---@type integer
local ns_onkey = vim.api.nvim_create_namespace('braille_onkey')

M.ns_select = ns_select

-- Link the BrailleSelect group to a sensible, user-overridable default. `default = true`
-- means a user's own `:highlight BrailleSelect ...` wins and survives. Re-applied on
-- ColorScheme because `:colorscheme` clears highlight groups, which would otherwise drop
-- our link and make persistent highlights silently invisible.
---@return nil
local function ensure_highlight_groups()
  vim.api.nvim_set_hl(0, 'BrailleSelect', { link = 'Visual', default = true })
end

-- Clamp `n` (an integer line) into [lo, hi].
---@param n integer
---@param lo integer
---@param hi integer
---@return integer
local function clamp(n, lo, hi)
  if n < lo then
    return lo
  end
  if n > hi then
    return hi
  end
  return n
end

-- Normalize one {start, end} block to in-buffer 1-based inclusive lines, clamped to
-- [1, line_count] and reordered if reversed. (`end` is a Lua keyword -> block['end'].)
---@param block BrailleBlock
---@param line_count integer
---@return integer s  -- normalized start line (1-based inclusive)
---@return integer e  -- normalized end line (1-based inclusive)
local function block_bounds(block, line_count)
  local hi = math.max(line_count, 1)
  local s = clamp(math.floor(block.start or 1), 1, hi)
  local e = clamp(math.floor(block['end'] or s), 1, hi)
  if e < s then
    s, e = e, s
  end
  return s, e
end

-- Add a single full-line extmark covering lines s..e (1-based inclusive) under `ns`
-- with highlight group `group`. `hl_eol` extends the highlight across the EOL so whole
-- lines read as a solid block. When the block reaches the last line there is no next
-- row to anchor to, so we end at the last line's text column instead.
---@param bufnr integer
---@param ns integer        -- extmark namespace
---@param group string      -- highlight group name
---@param s integer         -- start line (1-based inclusive)
---@param e integer         -- end line (1-based inclusive)
---@param line_count integer
---@return integer          -- the new extmark id
local function set_block_extmark(bufnr, ns, group, s, e, line_count)
  local opts = { hl_group = group, hl_eol = true }
  if e < line_count then
    opts.end_row = e -- 0-based row just past line e -> covers line e's EOL
    opts.end_col = 0
  else
    local last = vim.api.nvim_buf_get_lines(bufnr, e - 1, e, false)[1] or ''
    opts.end_row = e - 1
    opts.end_col = #last
  end
  return vim.api.nvim_buf_set_extmark(bufnr, ns, s - 1, 0, opts)
end

-- Resolve+open an optional `path` arg under root before highlighting. Returns
-- `true` (opened or no path), or `nil, 'path_escape'` on a §7 escape.
---@param args table       -- { path?: string, ... }
---@return boolean? ok     -- true when opened (or no path); nil on a path escape
---@return string? err     -- 'path_escape' when ok is nil
local function open_if_path(args)
  if args.path == nil then
    return true
  end
  local abspath, err = paths.resolve(args.path)
  if abspath == nil then
    return nil, err
  end
  buffers.find_or_open(abspath, { reload = true })
  return true
end

-- Delete all persistent braille (BrailleSelect) extmarks across every loaded buffer.
-- A previous `select` may live in a buffer other than the current one, so we sweep all.
---@return nil
function M.clear_persistent()
  for _, b in ipairs(vim.api.nvim_list_bufs()) do
    if vim.api.nvim_buf_is_loaded(b) then
      vim.api.nvim_buf_clear_namespace(b, ns_select, 0, -1)
    end
  end
end

-- Shared replace-on-call core for both highlight and select (PROTOCOL.md §6.4/§6.5).
-- Optionally opens `path`, clears the previous persistent braille highlights everywhere
-- (replace-on-call), then adds BrailleSelect extmarks for every block in the current
-- buffer. When `move_cursor` is true (select) the cursor moves to the top of the top-most
-- block (min start); if the full span (min start .. max end) is taller than the window it
-- warns selection_exceeds_window so Claude knows the human cannot see the whole span at
-- once. When false (highlight) the cursor is left untouched and no warning is produced.
---@param args table         -- { blocks: BrailleBlock[], path?: string }
---@param move_cursor boolean -- true for select, false for highlight
---@return BrailleHandlerResult
local function apply_persistent(args, move_cursor)
  args = args or {}
  local ok, err = open_if_path(args)
  if ok == nil then
    return { error = err }
  end

  local bufnr = vim.api.nvim_get_current_buf()
  local line_count = vim.api.nvim_buf_line_count(bufnr)

  -- Replace-on-call: a new highlight/select supersedes the previous marks (everywhere).
  M.clear_persistent()

  local top, bottom
  for _, block in ipairs(args.blocks or {}) do
    local s, e = block_bounds(block, line_count)
    set_block_extmark(bufnr, ns_select, 'BrailleSelect', s, e, line_count)
    if top == nil or s < top then
      top = s
    end
    if bottom == nil or e > bottom then
      bottom = e
    end
  end

  local warnings = {}
  if move_cursor and top ~= nil then
    -- Cursor to the top of the top-most block (blocks sorted by start -> min start).
    vim.api.nvim_win_set_cursor(0, { top, 0 })
    local span = bottom - top + 1
    if span > vim.api.nvim_win_get_height(0) then
      warnings[#warnings + 1] = 'selection_exceeds_window'
    end
  end

  return { result = buffers.current_state(), warnings = warnings }
end

-- highlight(args={blocks, path?}) — PERSISTENT highlight that does NOT move the cursor
-- (PROTOCOL.md §6.4). Replace-on-call; never warns.
---@param args table  -- { blocks: BrailleBlock[], path?: string }
---@return BrailleHandlerResult
local function highlight_handler(args)
  return apply_persistent(args, false)
end

-- select(args={blocks, path?}) — PERSISTENT highlight that moves the cursor to the top of
-- the top-most block (PROTOCOL.md §6.5). Replace-on-call; warns selection_exceeds_window
-- when the span is taller than the window.
---@param args table  -- { blocks: BrailleBlock[], path?: string }
---@return BrailleHandlerResult
local function select_handler(args)
  return apply_persistent(args, true)
end

-- clear(args={}) — remove all persistent BrailleSelect extmarks (PROTOCOL.md §6.6).
-- The explicit fallback when no further highlight/select will replace the marks.
-- Returns current state.
---@param _args table
---@return BrailleHandlerResult
local function clear_handler(_args)
  M.clear_persistent()
  return { result = buffers.current_state(), warnings = {} }
end

-- One-time wiring, called from braille.setup(): define highlight groups (re-defining on
-- ColorScheme) and register the passive <C-l> observer. vim.on_key OBSERVES keys without
-- remapping or consuming them, so the user's normal <C-l> (redraw / :nohl mapping) still
-- runs — we only piggyback on it to clear persistent braille highlights.
---@return nil
function M.setup()
  ensure_highlight_groups()

  local group = vim.api.nvim_create_augroup('braille_highlight', { clear = true })
  vim.api.nvim_create_autocmd('ColorScheme', {
    group = group,
    callback = ensure_highlight_groups,
  })

  if not M._onkey_registered then
    local ctrl_l = vim.api.nvim_replace_termcodes('<C-l>', true, false, true)
    vim.on_key(function(key)
      if key == ctrl_l then
        -- Passive: do NOT consume the key. Defer the clear out of the key-handling
        -- context so buffer mutation is always allowed.
        vim.schedule(function()
          pcall(M.clear_persistent)
        end)
      end
    end, ns_onkey)
    M._onkey_registered = true
  end
end

-- The block-list input schema shared by highlight and select (PROTOCOL.md §6.4/§6.5).
---@return table  -- a JSON Schema object for { blocks: BrailleBlock[], path?: string }
local function blocks_schema()
  return {
    type = 'object',
    properties = {
      blocks = {
        type = 'array',
        minItems = 1,
        items = {
          type = 'object',
          properties = {
            start = { type = 'integer', minimum = 1 },
            ['end'] = { type = 'integer', minimum = 1 },
          },
          required = { 'start', 'end' },
          additionalProperties = false,
        },
      },
      path = { type = 'string', description = 'Root-relative file path (optional).' },
    },
    required = { 'blocks' },
    additionalProperties = false,
  }
end

tools.register('highlight', {
  description = 'Persistently highlight one or more line ranges (blocks) in a file via '
    .. 'extmarks, WITHOUT moving the cursor. The marks stay put until replaced or cleared — '
    .. 'the user can scroll and navigate freely and they remain. Replace-on-call: each '
    .. 'highlight/select first clears the previous braille highlights, so only the latest '
    .. 'call is visible. Cleared by `clear`, by the next highlight/select, or when the user '
    .. 'presses <C-l>. Use `select` instead when you also want the cursor moved to the marks.',
  input_schema = blocks_schema(),
  handler = highlight_handler,
})

tools.register('select', {
  description = 'Persistently highlight one or more line ranges (blocks) in a file via '
    .. 'extmarks, and move the cursor to the top of the top-most block. The marks stay put '
    .. 'until replaced or cleared. Replace-on-call: each select/highlight first clears the '
    .. 'previous braille highlights. Warns if the full span is taller than the window. '
    .. 'Cleared by `clear`, by the next select/highlight, or when the user presses <C-l>. '
    .. 'Use `highlight` instead when you do NOT want the cursor moved.',
  input_schema = blocks_schema(),
  handler = select_handler,
})

tools.register('clear', {
  description = 'Clear all persistent braille highlights created by `highlight` or `select`.',
  input_schema = {
    type = 'object',
    properties = vim.empty_dict(), -- forces a JSON `{}` rather than `[]`
    additionalProperties = false,
  },
  handler = clear_handler,
})

return M
