---@meta
-- braille.types — the shared LuaLS type vocabulary for the plugin.
--
-- This file is annotations only (`---@meta`): it is never `require`d at runtime and
-- emits no code. lua-language-server makes every `---@class`/`---@alias` declared here
-- visible workspace-wide, so the other modules reference these shapes by name instead
-- of re-describing them ad hoc. The shapes mirror PROTOCOL.md (the wire contract) and
-- the braille-architecture domain doc; keep them in sync with PROTOCOL.md §5/§6.

--- What a tool handler returns *before* `rpc.dispatch` wraps it in an envelope. All
--- fields are optional: a bare `{}` is a valid (empty-result) success, `{ result = … }`
--- is the common success, and `{ error = code }` (optionally with a `result` diagnostic
--- payload, as `reload` does for `edit_conflict`) is a failure. See PROTOCOL.md §5/§6.
---@class BrailleHandlerResult
---@field result? table
---@field warnings? string[]
---@field error? string

--- A tool handler: takes the decoded JSON arguments table and returns a result. The
--- registry stores one per tool; `rpc.dispatch` runs it under pcall. See PROTOCOL.md §6.
---@alias BrailleHandler fun(args: table): BrailleHandlerResult

--- The argument to `tools.register`: a tool definition where `enabled`/`lockable` may be
--- omitted (both default to true). `register` resolves the defaults and stores a complete
--- `BrailleToolSpec`. See PROTOCOL.md §5.2 and invariant #1 (the plugin owns the catalog).
---@class BrailleToolDef
---@field description string
---@field input_schema table     -- JSON Schema for the tool's arguments
---@field handler BrailleHandler
---@field enabled? boolean       -- default true
---@field lockable? boolean      -- default true

--- A stored registry entry: a `BrailleToolDef` with the defaults resolved, so `enabled`
--- and `lockable` are always concrete booleans (PROTOCOL.md §5.2). `manifest()` reads
--- `enabled`; `set_enabled` honors `lockable`; `dispatch` runs `handler`.
---@class BrailleToolSpec
---@field description string
---@field input_schema table
---@field handler BrailleHandler
---@field enabled boolean        -- honored by manifest()/dispatch
---@field lockable boolean       -- false ⇒ :BrailleTools cannot disable it

--- One entry in the advertised manifest (PROTOCOL.md §4.4). The manifest deliberately
--- omits `handler` and `lockable`; it is what the server/MCP relay to Claude.
---@class BrailleToolManifestEntry
---@field name string
---@field description string
---@field input_schema table
---@field enabled boolean

--- The response envelope every `/call` and every `dispatch` returns (PROTOCOL.md §5).
--- `result`/`error` carry the `vim.NIL` JSON-null sentinel when absent so they serialize
--- as `null` rather than dropping out of the encoded object. `warnings` is the list of
--- non-fatal codes riding alongside a success; `error` is a single fatal code or null.
---@class BrailleEnvelope
---@field ok boolean
---@field result table|nil
---@field warnings string[]
---@field error string|nil

--- The cursor position in the state object (1-based line, 0-based column).
---@class BrailleCursor
---@field line integer
---@field col integer

--- One listed buffer in the state object's `buffers` array. `file` is the buffer's
--- root-relative path, or the vim.NIL null sentinel when unnamed/outside the root.
---@class BrailleBufferInfo
---@field file string|nil
---@field modified boolean

--- The canonical state object (PROTOCOL.md §6.0): everything "what does the user see".
--- This is `get_state`'s result and every other tool's `result`. The `file`/
--- `absolute_file`/`unsaved_diff` fields hold the vim.NIL null sentinel when absent (an
--- unnamed buffer, a path outside the root, or a clean buffer). `visible_range` is the
--- inclusive `{ first_visible_line, last_visible_line }` pair.
---@class BrailleState
---@field root string
---@field file string|nil
---@field absolute_file string|nil
---@field cursor BrailleCursor
---@field visible_range integer[]
---@field line_count integer
---@field modified boolean
---@field unsaved_diff string|nil
---@field buffers BrailleBufferInfo[]

--- The resolved plugin configuration (PROTOCOL.md §3), produced by `config.setup`.
--- `server_cmd` is the command used to spawn the daemon detached: a string (split on
--- whitespace) or an argv list. `tools` is the initial per-tool enabled overrides.
---@class BrailleConfig
---@field host string
---@field port integer
---@field server_cmd string|string[]
---@field tools table<string, boolean>

--- One highlight/select block: an inclusive 1-based line range (PROTOCOL.md §6.4/§6.5).
--- `end` is a Lua keyword, so the field is spelled with the bracket form.
---@class BrailleBlock
---@field start integer
---@field ["end"] integer
