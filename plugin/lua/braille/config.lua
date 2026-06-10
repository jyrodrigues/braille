-- braille.config — configuration + defaults.
--
-- Holds the resolved options for the plugin: the host/port the daemon listens on,
-- the command used to spawn the daemon, and any initial tool-enable overrides.
-- See PROTOCOL.md §3 (configuration & environment).
--
-- Precedence per §3 is: explicit flag (server-side) > environment variable > default.
-- The plugin only reads the environment here; the server applies its own flag layer.

local M = {}

-- Read an environment variable, treating "" the same as unset.
---@param name string
---@param default string  -- value returned when the variable is unset or empty
---@return string
local function env(name, default)
  local v = vim.env[name]
  if v == nil or v == '' then
    return default
  end
  return v
end

-- Defaults are computed at load time from the environment (§3). `setup()` merges
-- user options on top of these.
---@return BrailleConfig
function M.make_defaults()
  return {
    -- Host address the daemon binds to / the plugin talks to. On the host the
    -- default 127.0.0.1 is correct (the VM-side MCP overrides BRAILLE_HOST itself).
    host = env('BRAILLE_HOST', '127.0.0.1'),
    -- TCP port the server listens on.
    port = tonumber(env('BRAILLE_PORT', '8801')) or 8801,
    -- Command used to spawn the daemon detached (used by the auto-start task).
    -- A string or argv list; consumed by `vim.fn.jobstart` later.
    server_cmd = 'braille-server',
    -- Initial tool-enable overrides, keyed by tool name: { open = false, ... }.
    -- Applied to the registry by `require('braille').setup`.
    tools = {},
  }
end

-- The resolved options table, populated by `setup`. nil until setup runs.
---@type BrailleConfig?
M.options = nil

-- Merge `opts` over the defaults and store the result. Returns the resolved table.
---@param opts? table  -- partial config overrides (host/port/server_cmd/tools)
---@return BrailleConfig
function M.setup(opts)
  opts = opts or {}
  M.options = vim.tbl_deep_extend('force', M.make_defaults(), opts)
  return M.options
end

-- Return the resolved options, falling back to bare defaults if `setup` never ran.
---@return BrailleConfig
function M.get()
  if M.options == nil then
    M.options = M.make_defaults()
  end
  return M.options
end

return M
