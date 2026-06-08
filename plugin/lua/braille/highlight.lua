-- braille.highlight — the highlighting/selection handlers: highlight/select/clear,
-- plus the passive <C-l> persistent-clear observer.
--
-- All highlighting uses EXTMARKS, never real Vim visual mode (decision: extmarks for
-- both single and multi-block, since Vim has only one true visual selection). Two
-- namespaces keep the lifetimes independent:
--   * `braille`       — persistent `select` highlights (BrailleSelect). Cleared by
--                       `clear`, by the next `select`, and passively by <C-l>.
--   * `braille_flash` — temporary `highlight` flashes (BrailleFlash). Auto-cleared on a
--                       timer; never touched by `clear`/<C-l>.
-- A separate flash namespace is what lets `clear` (§6.6) remove *only* the persistent
-- BrailleSelect extmarks while leaving an in-flight flash alone. See PROTOCOL.md §6.4
-- (highlight), §6.5 (select), §6.6 (clear), and the braille-architecture domain doc.

local tools = require('braille.tools')
local buffers = require('braille.buffers')
local paths = require('braille.paths')

local M = {}

-- Persistent (select) and temporary (flash) extmark namespaces, plus the observer
-- namespace for the passive <C-l> handler.
local ns_select = vim.api.nvim_create_namespace('braille')
local ns_flash = vim.api.nvim_create_namespace('braille_flash')
local ns_onkey = vim.api.nvim_create_namespace('braille_onkey')

M.ns_select = ns_select
M.ns_flash = ns_flash

-- How long a flash stays on screen before it auto-clears (PROTOCOL.md §6.4).
local FLASH_TIMEOUT_MS = 1500

-- Monotonic flash generation: each `highlight` call bumps it so a stale auto-clear
-- timer never wipes a *newer* flash (it clears only when its generation still matches).
M._flash_generation = 0

-- Link the BrailleFlash/BrailleSelect groups to sensible, user-overridable defaults.
-- `default = true` means a user's own `:highlight BrailleSelect ...` wins and survives.
-- Re-applied on ColorScheme because `:colorscheme` clears highlight groups, which would
-- otherwise drop our links and make persistent highlights silently invisible.
local function ensure_highlight_groups()
  vim.api.nvim_set_hl(0, 'BrailleFlash', { link = 'Search', default = true })
  vim.api.nvim_set_hl(0, 'BrailleSelect', { link = 'Visual', default = true })
end

-- Clamp `n` (an integer line) into [lo, hi].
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
function M.clear_persistent()
  for _, b in ipairs(vim.api.nvim_list_bufs()) do
    if vim.api.nvim_buf_is_loaded(b) then
      vim.api.nvim_buf_clear_namespace(b, ns_select, 0, -1)
    end
  end
end

-- highlight(args={blocks, path?}) — TEMPORARY flash (PROTOCOL.md §6.4). Optionally open
-- `path` first, drop BrailleFlash extmarks for each block in the flash namespace, and
-- schedule an auto-clear after FLASH_TIMEOUT_MS. Does not move the cursor, never warns.
local function highlight_handler(args)
  args = args or {}
  local ok, err = open_if_path(args)
  if ok == nil then
    return { error = err }
  end

  local bufnr = vim.api.nvim_get_current_buf()
  local line_count = vim.api.nvim_buf_line_count(bufnr)

  -- Start a fresh flash: clear any prior flash in this buffer and bump the generation.
  vim.api.nvim_buf_clear_namespace(bufnr, ns_flash, 0, -1)
  M._flash_generation = M._flash_generation + 1
  local generation = M._flash_generation

  for _, block in ipairs(args.blocks or {}) do
    local s, e = block_bounds(block, line_count)
    set_block_extmark(bufnr, ns_flash, 'BrailleFlash', s, e, line_count)
  end

  vim.defer_fn(function()
    -- Only clear if no newer flash has superseded us, and the buffer still exists.
    if M._flash_generation == generation and vim.api.nvim_buf_is_valid(bufnr) then
      vim.api.nvim_buf_clear_namespace(bufnr, ns_flash, 0, -1)
    end
  end, FLASH_TIMEOUT_MS)

  return { result = buffers.current_state(), warnings = {} }
end

-- select(args={blocks, path?}) — PERSISTENT highlight (PROTOCOL.md §6.5). Optionally
-- open `path`, clear previous persistent highlights, then add BrailleSelect extmarks for
-- every block. The cursor moves to the top of the top-most block (min start). If the
-- full span (min start .. max end) is taller than the window, warns selection_exceeds_window
-- so Claude knows the human cannot see the whole intended selection at once.
local function select_handler(args)
  args = args or {}
  local ok, err = open_if_path(args)
  if ok == nil then
    return { error = err }
  end

  local bufnr = vim.api.nvim_get_current_buf()
  local line_count = vim.api.nvim_buf_line_count(bufnr)

  -- A new select supersedes the previous persistent highlights (everywhere).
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
  if top ~= nil then
    -- Cursor to the top of the top-most block (blocks sorted by start -> min start).
    vim.api.nvim_win_set_cursor(0, { top, 0 })
    local span = bottom - top + 1
    if span > vim.api.nvim_win_get_height(0) then
      warnings[#warnings + 1] = 'selection_exceeds_window'
    end
  end

  return { result = buffers.current_state(), warnings = warnings }
end

-- clear(args={}) — remove all persistent BrailleSelect extmarks (PROTOCOL.md §6.6).
-- Leaves any in-flight flash untouched (separate namespace). Returns current state.
local function clear_handler(_args)
  M.clear_persistent()
  return { result = buffers.current_state(), warnings = {} }
end

-- One-time wiring, called from braille.setup(): define highlight groups (re-defining on
-- ColorScheme) and register the passive <C-l> observer. vim.on_key OBSERVES keys without
-- remapping or consuming them, so the user's normal <C-l> (redraw / :nohl mapping) still
-- runs — we only piggyback on it to clear persistent braille highlights.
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
  description = 'Briefly flash one or more line ranges (blocks) in a file, auto-clearing '
    .. 'after a moment. Ephemeral and non-persistent; does not move the cursor. Use to '
    .. 'draw a quick eye to spans without a lasting selection.',
  input_schema = blocks_schema(),
  handler = highlight_handler,
})

tools.register('select', {
  description = 'Persistently highlight one or more line ranges (blocks) in a file via '
    .. 'extmarks. Moves the cursor to the top of the top-most block. Warns if the full '
    .. 'span is taller than the window. Cleared by `clear`, by the next `select`, or when '
    .. 'the user presses <C-l>.',
  input_schema = blocks_schema(),
  handler = select_handler,
})

tools.register('clear', {
  description = 'Clear all persistent braille highlights created by `select`.',
  input_schema = {
    type = 'object',
    properties = vim.empty_dict(), -- forces a JSON `{}` rather than `[]`
    additionalProperties = false,
  },
  handler = clear_handler,
})

return M
