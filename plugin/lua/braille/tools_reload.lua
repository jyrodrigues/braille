-- braille.tools_reload — the `reload` handler: re-read a buffer from disk.
--
-- This is the only tool that raises `edit_conflict` (PROTOCOL.md §6.7, §5.3) and the
-- sharp end of the never-clobber rule (invariant #4): ordinary display tools (open/goto)
-- never destroy unsaved edits, and reload destroys them only on an explicit force=true
-- (issued after the user has agreed). A dirty buffer without force is refused, carrying
-- the buffer-vs-disk diff so Claude can show the user exactly what would be lost.
-- Reuses braille.buffers (unsaved_diff, is_modified, find_or_open) and braille.paths.

local tools = require('braille.tools')
local buffers = require('braille.buffers')
local paths = require('braille.paths')

local uv = vim.loop
local NULL = vim.NIL

-- The root-relative path for an absolute buffer name, or NULL if unnamed/outside root.
---@param name string?
---@return string|nil  -- root-relative path, or the vim.NIL null sentinel
local function rel_or_null(name)
  if name == nil or name == '' then
    return NULL
  end
  local rel = paths.to_relative(uv.fs_realpath(name) or name)
  if rel == nil or rel == '' then
    return NULL
  end
  return rel
end

-- reload(args={path?, force=false}): re-read a buffer from disk.
--   * path given → resolve under root (path_escape on escape) and bring its buffer to
--     the front WITHOUT clobbering; no path → operate on the current buffer.
--   * clean buffer → re-read, return state.
--   * dirty + not force → refuse with `edit_conflict`, carrying {unsaved_diff, file} so
--     Claude can show the user what would be lost. No reload happens.
--   * dirty + force=true → discard the edits, re-read, return state.
---@param args table  -- { path?: string, force?: boolean }
---@return BrailleHandlerResult
local function reload_handler(args)
  args = args or {}

  local bufnr
  if args.path ~= nil then
    local abspath, err = paths.resolve(args.path)
    if abspath == nil then
      return { error = err }
    end
    -- Bring the target to the front without re-reading (reload=false), so a dirty
    -- buffer is never silently overwritten before we get a chance to refuse.
    bufnr = buffers.find_or_open(abspath, { reload = false })
  else
    bufnr = vim.api.nvim_get_current_buf()
  end

  local force = args.force == true

  if buffers.is_modified(bufnr) and not force then
    local diff = buffers.unsaved_diff(bufnr)
    return {
      error = 'edit_conflict',
      result = {
        unsaved_diff = diff ~= nil and diff or NULL,
        file = rel_or_null(vim.api.nvim_buf_get_name(bufnr)),
      },
    }
  end

  -- Clean, or force=true: re-read from disk. `:edit!` discards in-memory edits (a no-op
  -- when the buffer is already clean). The buffer is current here (find_or_open switched
  -- to it, or it already was), so this reloads exactly the target.
  vim.cmd('silent! edit!')

  return { result = buffers.current_state(), warnings = {} }
end

tools.register('reload', {
  description = 'Re-read a file from disk into its buffer. If the buffer has unsaved '
    .. 'edits this is refused with an edit_conflict (carrying the buffer-vs-disk diff) so '
    .. 'the edits are never lost silently; pass force=true to discard them and reload '
    .. 'anyway. A clean buffer always reloads.',
  input_schema = {
    type = 'object',
    properties = {
      path = {
        type = 'string',
        description = 'Root-relative file path (optional; current file if omitted).',
      },
      force = {
        type = 'boolean',
        default = false,
        description = 'Discard unsaved edits and reload anyway.',
      },
    },
    additionalProperties = false,
  },
  handler = reload_handler,
})

return {}
