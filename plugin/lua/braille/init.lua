-- braille — plugin entry point.
--
-- Wires the modules together, exposes `setup`, and owns the "active root": the
-- canonical absolute cwd of the registered NeoVim instance. The register task
-- (`:Braille`) calls `set_root(getcwd())`; until then `get_root()` falls back to
-- the process cwd so `get_state` and path confinement work in tests and ad-hoc use.
--
-- See PROTOCOL.md §7 (path confinement) and the braille-architecture domain doc.

local config = require('braille.config')

local M = {}

-- The active root, set by the register task. nil means "not registered yet".
---@type string?
local active_root = nil

-- Resolve `path` to a canonical absolute path (symlinks resolved), per §7 step 1.
-- Falls back to the input if it cannot be canonicalized (e.g. does not exist).
---@param path string?
---@return string?
local function canonical(path)
  if not path or path == '' then
    return path
  end
  return (vim.loop.fs_realpath(path)) or path
end

-- Record the active instance's root. Called by the register task on `:Braille`.
---@param path string  -- the instance's cwd (getcwd())
---@return string?      -- the canonicalized active root
function M.set_root(path)
  active_root = canonical(path)
  return active_root
end

-- The active root, canonicalized. Falls back to the process cwd when unregistered
-- so tools remain usable before `:Braille` (and in headless tests).
---@return string  -- always resolves to some root (cwd fallback before registration)
function M.get_root()
  if active_root and active_root ~= '' then
    return active_root
  end
  -- getcwd() is always a non-empty string, so canonical() never returns nil here.
  return canonical(vim.fn.getcwd()) --[[@as string]]
end

-- Forget the active root (used by deregister/VimLeave in a later task).
---@return nil
function M.clear_root()
  active_root = nil
end

-- True iff this NeoVim has registered as the active instance (`:Braille` ran).
-- Used by the :BrailleTools status line. Distinct from `get_root`, which always
-- resolves to *some* root (cwd fallback) even before registration.
---@return boolean
function M.is_active()
  return active_root ~= nil and active_root ~= ''
end

-- Merge user options, store config, and apply initial tool-enable overrides.
-- Concrete handlers and the :Braille / :BrailleTools UI are wired by later tasks.
---@param opts? table  -- partial config overrides; see config.make_defaults / BrailleConfig
---@return table       -- the braille module (M), for convenience chaining
function M.setup(opts)
  local options = config.setup(opts)
  -- Register the concrete tool handlers (open/goto/highlight/select/clear/…) into the
  -- registry before applying overrides, so setup({ tools = { ... } }) can toggle them.
  require('braille.tools_nav')
  require('braille.tools_reload')
  local highlight = require('braille.highlight')
  -- Define highlight groups and install the passive <C-l> persistent-clear observer.
  highlight.setup()
  -- Apply any initial tool-enable overrides from setup({ tools = { ... } }).
  require('braille.tools').apply_config(options.tools)
  return M
end

-- Convenience handles to the submodules.
M.config = config

return M
