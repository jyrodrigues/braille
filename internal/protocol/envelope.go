// Package protocol holds the wire SHAPES and CODES shared by braille-server and
// braille-mcp, mirroring PROTOCOL.md §5–§6. It deliberately contains no tool logic:
// the Lua plugin is the single source of truth for tools (architecture invariant #1).
// This package exists only so the two Go binaries stay in lockstep with the contract.
package protocol

import "encoding/json"

// Envelope is the single response shape returned by every /call and every Lua
// dispatch() (PROTOCOL.md §5.1). The invariant ok == (error == null) always holds:
// when OK is false, Error is a non-nil fatal code and Result is null (except
// edit_conflict, which carries a diagnostic result).
//
// Wire guarantees (see MarshalJSON):
//   - "error" is present as JSON null when there is no error (matching the Python
//     server's {"error": null}), never omitted.
//   - "warnings" always serializes as an array, never null.
type Envelope struct {
	OK       bool     `json:"ok"`
	Result   any      `json:"result"`   // tool-specific payload, or null on error
	Warnings []string `json:"warnings"` // non-fatal codes (§5.4); always an array on the wire
	Error    *string  `json:"error"`    // a single fatal code (§5.3), or null when no error
}

// MarshalJSON encodes the envelope to the exact wire shape the Python server emits.
// It guarantees "warnings" is rendered as [] rather than null even for a zero-value
// or decode-passthrough envelope, regardless of how the struct was built. "error"
// stays null when Error is nil because the field is a pointer with no omitempty.
func (e Envelope) MarshalJSON() ([]byte, error) {
	type alias Envelope // shed the custom marshaller to avoid infinite recursion
	a := alias(e)
	if a.Warnings == nil {
		a.Warnings = []string{}
	}
	return json.Marshal(a)
}

// OK builds a successful envelope (ok:true, error:null). Any warning codes ride
// alongside the result; warnings always serialize as [] when none are given.
func OK(result any, warnings ...string) Envelope {
	if warnings == nil {
		warnings = []string{}
	}
	return Envelope{OK: true, Result: result, Warnings: warnings, Error: nil}
}

// Err builds a failed envelope carrying a single fatal code (§5.3). Result is null
// and warnings serialize as []. For edit_conflict (the only error with a diagnostic
// result) the server/shim populate Result on the decoded envelope directly.
func Err(code string) Envelope {
	return Envelope{OK: false, Result: nil, Warnings: []string{}, Error: &code}
}
