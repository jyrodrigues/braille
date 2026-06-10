-- braille.tools — the tool registry (the single source of truth, invariant #1).
--
-- Each entry is keyed by tool name with the shape:
--   { description, input_schema, handler = function(args) -> {result, warnings, error},
--     enabled = true, lockable = true }
-- `manifest()` advertises the catalog (honoring `enabled`); `set_enabled()` backs the
-- :BrailleTools toggle UI. `get_state` is `lockable = false` and can never be disabled.
--
-- Concrete handlers for open/goto/highlight/select/clear/reload are registered by
-- later tasks. This module establishes the registry shape and wires `get_state`.
-- See PROTOCOL.md §5.2, §6.

local buffers = require('braille.buffers')

local M = {}

-- name -> descriptor.
---@type table<string, BrailleToolSpec>
M.registry = {}

-- Register (or replace) a tool. `enabled` and `lockable` default to true.
---@param name string
---@param spec BrailleToolDef
---@return nil
function M.register(name, spec)
  M.registry[name] = {
    description = spec.description,
    input_schema = spec.input_schema,
    handler = spec.handler,
    enabled = spec.enabled ~= false,
    lockable = spec.lockable ~= false,
  }
end

-- Look up a tool descriptor by name (nil if unknown).
---@param name string
---@return BrailleToolSpec?
function M.get(name)
  return M.registry[name]
end

-- get_state — the always-on orientation tool (PROTOCOL.md §6.1). lockable = false so
-- :BrailleTools can never disable it. Returns the canonical state object (§6.0).
M.register('get_state', {
  description = 'Return what the user currently sees in NeoVim: the open file, cursor '
    .. 'position, visible line range, modified state, unsaved buffer-vs-disk diff, and '
    .. 'the list of open buffers.',
  input_schema = {
    type = 'object',
    properties = vim.empty_dict(), -- forces a JSON `{}` rather than `[]`
    additionalProperties = false,
  },
  lockable = false,
  ---@param _args table
  ---@return BrailleHandlerResult
  handler = function(_args)
    return { result = buffers.current_state() }
  end,
})

-- The manifest: a list of `{name, description, input_schema, enabled}` for every
-- registered tool, including disabled ones (the server/MCP decide what to surface).
-- Sorted by name for a stable, deterministic order.
---@return BrailleToolManifestEntry[]
function M.manifest()
  local names = {}
  for name in pairs(M.registry) do
    names[#names + 1] = name
  end
  table.sort(names)

  local list = {}
  for _, name in ipairs(names) do
    local spec = M.registry[name]
    list[#list + 1] = {
      name = name,
      description = spec.description,
      input_schema = spec.input_schema,
      enabled = spec.enabled,
    }
  end
  return list
end

-- Enable or disable a tool. Returns true on success, or `false, reason` for an
-- unknown tool (`tool_unknown`) or an attempt to disable an unlockable tool
-- (`not_lockable`). Unlockable tools are always reported as enabled.
---@param name string
---@param enabled boolean
---@return boolean ok
---@return string? reason  -- 'tool_unknown' | 'not_lockable' when ok is false
function M.set_enabled(name, enabled)
  local spec = M.registry[name]
  if spec == nil then
    return false, 'tool_unknown'
  end
  if not spec.lockable then
    if enabled == false then
      return false, 'not_lockable'
    end
    spec.enabled = true
    return true
  end
  spec.enabled = (enabled ~= false)
  return true
end

-- Apply initial tool-enable overrides from setup({ tools = { name = bool } }).
-- Unknown/unlockable entries are skipped silently (later-task tools register at load,
-- so they are present by the time setup runs).
---@param overrides? table<string, boolean>
---@return nil
function M.apply_config(overrides)
  if type(overrides) ~= 'table' then
    return
  end
  for name, enabled in pairs(overrides) do
    M.set_enabled(name, enabled)
  end
end

return M
