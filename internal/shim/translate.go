package shim

// translate.go is the envelope→prose layer (a port of the pure translation logic in
// mcp/braille_mcp/server.py: render_envelope, ERROR_TEXT, WARNING_TEXT, DISABLED_MARKER,
// and the diagnostic-reason helpers). It is deliberately side-effect-free: no network,
// no MCP loop, no I/O — M3 wires these onto the Go MCP SDK. The client (client.go) hands
// back a protocol.Envelope verbatim (PROTOCOL.md §5.1); this file is the single place
// that turns one into the Claude-facing text and the isError flag for a CallToolResult.
//
// The error/warning copy below is part of the CONTRACT SURFACE: PROTOCOL.md §5.3/§5.4
// fix the taxonomy, and the exact wording is what Claude reads, so the strings are ported
// byte-for-byte from server.py and exercised against the same cases as mcp/tests/test_shim.py.

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"

	"braille/internal/config"
	"braille/internal/protocol"
)

// DisabledMarker is appended to a tool's description when the user has toggled it off in
// :BrailleTools. The tool stays in the list (so the tool *names* the model sees are
// stable) and a call still returns a clean tool_disabled; this just tells the model why.
// Used by M3's fetch_tools. Ported verbatim from server.py's DISABLED_MARKER.
const DisabledMarker = "\n\n(Currently DISABLED by the user in NeoVim — calling it will return " +
	"tool_disabled until they re-enable it.)"

// errorText maps each fatal code (PROTOCOL.md §5.3) to its Claude-facing prose. The
// templates carry {host}/{port}/{tool} placeholders; formatError substitutes them and
// tolerates a message that doesn't use all three (mirroring Python's str.format, which
// ignores unused keyword args). Keyed by the protocol code constants so the two binaries
// stay in lockstep with the taxonomy. Strings are ported verbatim from server.py.
var errorText = map[string]string{
	protocol.CodeServerUnreachable: "The braille server is not reachable at {host}:{port}. " +
		"Is the daemon running and the port open from the VM?",
	protocol.CodeNoActiveInstance: "No NeoVim instance is currently connected. Ask the user to run :Braille in " +
		"the instance they want you to control.",
	protocol.CodeToolDisabled:  `The user has disabled the "{tool}" tool in NeoVim.`,
	protocol.CodeToolUnknown:   `Unknown tool "{tool}".`,
	protocol.CodePathEscape:    "Path is outside the NeoVim project root; only root-relative paths are allowed.",
	protocol.CodeBadRequest:    `The braille server rejected the "{tool}" request as malformed (bad_request).`,
	protocol.CodeInternalError: "The braille server hit an internal error.",
}

// warningText maps known non-fatal codes (PROTOCOL.md §5.4) to prose. Unknown codes are
// passed through verbatim (see renderWarnings) so new warnings degrade to a generic note
// rather than being swallowed. Ported verbatim from server.py's WARNING_TEXT.
var warningText = map[string]string{
	protocol.WarnSelectionExceedsWindow: "the intended span is taller than the NeoVim window, so the user cannot see all " +
		"of it at once",
}

// RenderEnvelope translates a /call envelope (PROTOCOL.md §5.1) into Claude-facing prose.
// It returns (text, isError) — isError marks the MCP CallToolResult as an error. The
// envelope is the standard {ok, result, warnings, error}, or the shim-synthesized
// server_unreachable envelope. This is a 1:1 port of server.py's render_envelope.
func RenderEnvelope(env protocol.Envelope, tool, host string, port int) (text string, isError bool) {
	// Success — possibly carrying non-fatal warnings.
	if env.Error == nil {
		var parts []string
		if len(env.Warnings) > 0 {
			parts = append(parts, renderWarnings(env.Warnings))
		}
		parts = append(parts, "Braille `"+tool+"` succeeded. Current NeoVim state:")
		parts = append(parts, jsonBlock(env.Result))
		return strings.Join(parts, "\n\n"), false
	}

	code := *env.Error

	// edit_conflict is "success-shaped": the buffer has unsaved edits and Braille
	// deliberately refused to clobber them. Show the diff and tell Claude to ask first.
	if code == protocol.CodeEditConflict {
		diff := ""
		if m, ok := env.Result.(map[string]any); ok {
			if d, ok := m["unsaved_diff"].(string); ok {
				diff = d
			}
		}
		if diff == "" {
			diff = "(no diff available)"
		}
		text := "The buffer has unsaved user edits, so Braille did not reload it (it never " +
			"silently discards in-progress work). Show the user this diff and ask before " +
			"retrying with force=true, which discards their unsaved edits:\n\n" +
			"```diff\n" + diff + "\n```"
		return text, false
	}

	// Other fatal codes.
	template, ok := errorText[code]
	if !ok {
		return `Braille returned an unexpected error code "` + code + `".`, true
	}
	return formatError(template, tool, host, port), true
}

// renderWarnings turns a list of non-fatal codes into a single "Note: …" sentence, mapping
// known codes to prose and passing UNKNOWN codes through as "<code> (non-fatal)" so a new
// warning is never swallowed. Ports server.py's _render_warnings.
func renderWarnings(warnings []string) string {
	notes := make([]string, len(warnings))
	for i, code := range warnings {
		if text, ok := warningText[code]; ok {
			notes[i] = text
		} else {
			notes[i] = code + " (non-fatal)"
		}
	}
	return "Note: " + strings.Join(notes, "; ") + "."
}

// jsonBlock renders a value as a fenced ```json block, mirroring server.py's _json_block:
// indent=2 and ensure_ascii=False (so non-ASCII stays literal). HTML escaping is disabled
// to match Python — Go's json escapes <, >, & by default, which Python does not.
func jsonBlock(value any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(value); err != nil {
		return "```json\nnull\n```"
	}
	// Encoder appends a trailing newline; drop it so the fence hugs the JSON.
	return "```json\n" + strings.TrimRight(buf.String(), "\n") + "\n```"
}

// formatError substitutes {host}/{port}/{tool} into a §5.3 template. Unlike fmt verbs, a
// template that omits a placeholder simply leaves the corresponding replacement unused —
// mirroring Python's str.format tolerating extra keyword args.
func formatError(template, tool, host string, port int) string {
	return strings.NewReplacer(
		"{host}", host,
		"{port}", strconv.Itoa(port),
		"{tool}", tool,
	).Replace(template)
}

// unreachableReason renders the server_unreachable §5.3 message for cfg's host/port. M3
// uses it for the disconnected diagnostic tool. Ports server.py's _unreachable_reason.
func unreachableReason(cfg config.Config) string {
	return formatError(errorText[protocol.CodeServerUnreachable], "", cfg.Host, cfg.Port)
}

// noInstanceReason renders the no_active_instance §5.3 message. M3 uses it for the
// disconnected diagnostic tool. Ports server.py's _no_instance_reason.
func noInstanceReason() string {
	return errorText[protocol.CodeNoActiveInstance]
}
