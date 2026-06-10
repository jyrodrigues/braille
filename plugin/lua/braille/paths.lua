-- braille.paths — root-relative path confinement.
--
-- Implements PROTOCOL.md §7: every tool `path` argument is root-relative and is
-- resolved against the active instance's root (its NeoVim cwd). Absolute paths and
-- any `..` escape are rejected with `path_escape`. Symlink escapes are caught by
-- canonicalizing the deepest existing ancestor of the candidate.
--
-- The security boundary (invariant #3) lives here: Claude can never read or focus
-- anything outside the project root, regardless of `..` tricks or symlinks.

local uv = vim.loop

local M = {}

-- The active root, fetched lazily to avoid a load-time require cycle with init.lua.
---@return string
local function get_root()
  return require('braille').get_root()
end

-- True for absolute paths (POSIX, home, Windows drive, UNC) — all rejected per §7.2.
---@param p string
---@return boolean
local function is_absolute(p)
  if p:sub(1, 1) == '/' then
    return true
  end
  if p:sub(1, 1) == '~' then
    return true
  end
  if p:match('^%a:[/\\]') then -- C:\ or C:/
    return true
  end
  if p:sub(1, 2) == '\\\\' then -- \\server\share (UNC)
    return true
  end
  return false
end

-- Split a path into its non-empty components.
---@param path string
---@return string[]
local function split(path)
  local parts = {}
  for seg in path:gmatch('[^/]+') do
    parts[#parts + 1] = seg
  end
  return parts
end

-- Lexically join `rel` onto the canonical absolute `root`, resolving `.`/`..`
-- against the component stack. Returns the normalized absolute path, or nil if the
-- path would pop above the root (an escape). Because `..` can never reduce the stack
-- below the root's own components, the result is always root or a descendant.
---@param root string  -- canonical absolute root
---@param rel string   -- root-relative path to join on
---@return string?     -- the normalized absolute path, or nil if it escapes above root
local function lexical_join(root, rel)
  local stack = split(root)
  local root_depth = #stack
  for _, seg in ipairs(split(rel)) do
    if seg == '.' then
      -- current dir, ignore
    elseif seg == '..' then
      if #stack <= root_depth then
        return nil -- escapes above root
      end
      stack[#stack] = nil
    else
      stack[#stack + 1] = seg
    end
  end
  return '/' .. table.concat(stack, '/')
end

-- Verify the candidate stays within root even after symlink resolution: realpath
-- the deepest *existing* ancestor (the candidate's leaf may not exist yet) and
-- require it to be `root` or a descendant at a component boundary.
---@param root_real string  -- canonical absolute root (symlinks resolved)
---@param candidate string  -- lexically-joined absolute candidate path
---@return boolean
local function within_root_after_symlinks(root_real, candidate)
  local probe = candidate
  while probe and probe ~= '' do
    local real = uv.fs_realpath(probe)
    if real then
      return real == root_real or real:sub(1, #root_real + 1) == root_real .. '/'
    end
    local parent = probe:match('^(.*)/[^/]+$')
    if parent == nil or parent == probe then
      break
    end
    if parent == '' then
      parent = '/'
    end
    probe = parent
  end
  -- Nothing along the path existed; lexical_join already guaranteed containment.
  return true
end

-- Resolve a root-relative path to a canonical absolute path under the active root.
-- On success returns the absolute path. On rejection returns `nil, 'path_escape'`.
---@param rel string         -- the tool's root-relative path argument
---@return string? abspath   -- canonical absolute path under root, or nil on rejection
---@return string? err       -- 'path_escape' when abspath is nil
function M.resolve(rel)
  if type(rel) ~= 'string' or is_absolute(rel) then
    return nil, 'path_escape'
  end
  local root_real = uv.fs_realpath(get_root()) or get_root()
  local candidate = lexical_join(root_real, rel)
  if candidate == nil then
    return nil, 'path_escape'
  end
  if not within_root_after_symlinks(root_real, candidate) then
    return nil, 'path_escape'
  end
  return candidate
end

-- Inverse of resolve, for state reporting: given an absolute path, return its
-- root-relative form, or nil if it is outside the root (reported as JSON null).
---@param abs string?
---@return string?  -- root-relative path, '' for the root itself, or nil if outside root
function M.to_relative(abs)
  if type(abs) ~= 'string' or abs == '' then
    return nil
  end
  local root_real = uv.fs_realpath(get_root()) or get_root()
  local real = uv.fs_realpath(abs) or abs
  if real == root_real then
    return ''
  end
  local prefix = root_real .. '/'
  if real:sub(1, #prefix) == prefix then
    return real:sub(#prefix + 1)
  end
  return nil
end

-- Self-tests for the §7 confinement rules, run when BRAILLE_TEST is set. These rely
-- on the process cwd as the root, so run them from a fixture containing src/a.lua.
if vim.env.BRAILLE_TEST and vim.env.BRAILLE_TEST ~= '' then
  assert(select(2, M.resolve('/etc/passwd')) == 'path_escape', 'absolute path must be rejected')
  assert(select(2, M.resolve('../etc/passwd')) == 'path_escape', 'parent escape must be rejected')
  assert(select(2, M.resolve('a/../../etc')) == 'path_escape', 'net-upward escape must be rejected')
  local within = M.resolve('src/a.lua')
  assert(type(within) == 'string' and within:match('src/a%.lua$'), 'in-root path must resolve')
  local nested = M.resolve('a/../b.lua')
  assert(type(nested) == 'string' and nested:match('/b%.lua$'), 'in-root `..` must normalize, not escape')
end

return M
