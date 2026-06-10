-- braille.rpc — the dispatch contract the server calls via pynvim `exec_lua`.
--
-- The server attaches to this instance's socket and calls exactly:
--   require('braille.rpc').manifest()        -> tool descriptor list (PROTOCOL.md §4.4)
--   require('braille.rpc').dispatch(t, args) -> envelope {ok, result, warnings, error}
-- Both return plain, JSON-encodable Lua tables; the server json-encodes them as-is.
-- See PROTOCOL.md §5 (envelope & taxonomy).

local tools = require('braille.tools')

local M = {}

-- JSON-null sentinel (a bare Lua nil would drop the key from the encoded object).
local NULL = vim.NIL

-- Build an envelope. `error` nil/NULL means success.
---@param result table|nil   -- the handler result, or the vim.NIL sentinel
---@param warnings string[]?  -- non-fatal codes (defaults to {})
---@param err string|nil      -- a fatal code, or nil/vim.NIL for success
---@return BrailleEnvelope
local function envelope(result, warnings, err)
  local has_error = err ~= nil and err ~= NULL
  return {
    ok = not has_error,
    result = result ~= nil and result or NULL,
    warnings = warnings or {},
    error = has_error and err or NULL,
  }
end

-- Return the live tool manifest (the §4.4 `tools` array).
---@return BrailleToolManifestEntry[]
function M.manifest()
  return tools.manifest()
end

-- Dispatch one tool call. Resolves the tool, enforces the `enabled` flag, runs the
-- handler under pcall, and normalizes its `{result, warnings, error}` return into the
-- standard envelope. Unknown -> `tool_unknown`; disabled -> `tool_disabled`; a handler
-- crash -> `internal_error`.
---@param tool string  -- the tool name to dispatch
---@param args table?  -- the tool's arguments (defaults to {})
---@return BrailleEnvelope
function M.dispatch(tool, args)
  local spec = tools.get(tool)
  if spec == nil then
    return envelope(NULL, {}, 'tool_unknown')
  end
  if not spec.enabled then
    return envelope(NULL, {}, 'tool_disabled')
  end

  local ok, ret = pcall(spec.handler, args or {})
  if not ok then
    return envelope(NULL, {}, 'internal_error')
  end

  ret = ret or {}
  return envelope(ret.result, ret.warnings, ret.error)
end

return M
