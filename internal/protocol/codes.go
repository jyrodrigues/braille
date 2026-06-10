package protocol

// Error codes (PROTOCOL.md §5.3) — fatal, at most one per envelope. These are the
// only values that ever appear in Envelope.Error. The MCP shim maps each to prose;
// the server never invents codes.
const (
	CodeNoActiveInstance  = "no_active_instance" // nothing registered, or the registered instance is gone
	CodeServerUnreachable = "server_unreachable" // MCP cannot reach BRAILLE_HOST:BRAILLE_PORT
	CodeToolDisabled      = "tool_disabled"      // tool exists but toggled off in :BrailleTools
	CodeToolUnknown       = "tool_unknown"       // no tool with that name exists
	CodePathEscape        = "path_escape"        // path is absolute or escapes the root via .. (§7)
	CodeEditConflict      = "edit_conflict"      // unsaved edits would be clobbered; result carries {unsaved_diff}
	CodeBadRequest        = "bad_request"        // malformed/invalid HTTP request body (HTTP 400)
	CodeInternalError     = "internal_error"     // unexpected failure (HTTP 500)
)

// Warning codes (PROTOCOL.md §5.4) — non-fatal, zero or more per envelope. They
// accompany an otherwise successful (ok:true) result. Unknown warning codes must be
// passed through by the MCP as generic non-fatal notes, never treated as failures.
const (
	WarnSelectionExceedsWindow = "selection_exceeds_window" // requested span is taller than the window
)
