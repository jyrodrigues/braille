package shim

// Tests for the envelope→prose layer (translate.go), mirroring the render paths in
// mcp/tests/test_shim.py. They are pure: every case builds a protocol.Envelope and asserts
// the exact Claude-facing prose + the isError flag, with no client, network, or MCP loop.
// The Python suite drives these branches through dispatch()/a stub server; here we hit
// RenderEnvelope directly (M3 owns the dispatch wiring those tests also exercise).

import (
	"strings"
	"testing"

	"braille/internal/config"
	"braille/internal/protocol"
)

// CFG mirrors test_shim.py's Config(host="10.0.2.2", port=8801).
var cfg = config.Config{Host: "10.0.2.2", Port: 8801}

// state mirrors test_shim.py's STATE: a representative get_state result payload.
var state = map[string]any{
	"root":          "/home/me/projects/braille",
	"file":          "src/main.py",
	"cursor":        map[string]any{"line": 42, "col": 0},
	"visible_range": []any{33, 80},
	"modified":      false,
}

// errPtr returns a *string for a fatal code, matching the Envelope.Error pointer field.
func errPtr(code string) *string { return &code }

// ── success paths ─────────────────────────────────────────────────────────────

// test_plain_ok_returns_state: a clean success renders the state JSON, isError=false.
func TestPlainOKReturnsState(t *testing.T) {
	env := protocol.Envelope{OK: true, Result: state, Warnings: []string{}, Error: nil}
	text, isError := RenderEnvelope(env, "get_state", cfg.Host, cfg.Port)
	if isError {
		t.Fatalf("isError = true, want false")
	}
	if !strings.Contains(text, "succeeded") {
		t.Errorf("missing success copy in %q", text)
	}
	if !strings.Contains(text, `"file": "src/main.py"`) {
		t.Errorf("state payload not rendered as JSON in %q", text)
	}
}

// test_warning_rides_along_with_success: a non-fatal warning prefixes a still-successful
// result; both the note and the result JSON are present.
func TestWarningRidesAlongWithSuccess(t *testing.T) {
	env := protocol.Envelope{
		OK:       true,
		Result:   state,
		Warnings: []string{protocol.WarnSelectionExceedsWindow},
		Error:    nil,
	}
	text, isError := RenderEnvelope(env, "goto", cfg.Host, cfg.Port)
	if isError {
		t.Fatalf("isError = true, want false")
	}
	if !strings.Contains(text, "taller than the NeoVim window") {
		t.Errorf("warning prose missing in %q", text)
	}
	if !strings.Contains(text, `"root"`) {
		t.Errorf("result should ride along with the warning, got %q", text)
	}
	if !strings.HasPrefix(text, "Note: ") {
		t.Errorf("warning note should come first, got %q", text)
	}
}

// test_unknown_warning_passes_through: an unrecognized warning code is surfaced as a
// generic "<code> (non-fatal)" note, never swallowed and never an error.
func TestUnknownWarningPassesThrough(t *testing.T) {
	env := protocol.Envelope{
		OK:       true,
		Result:   state,
		Warnings: []string{"brand_new_warning"},
		Error:    nil,
	}
	text, isError := RenderEnvelope(env, "goto", "h", 1)
	if isError {
		t.Fatalf("isError = true, want false")
	}
	if !strings.Contains(text, "brand_new_warning (non-fatal)") {
		t.Errorf("unknown warning not passed through in %q", text)
	}
}

// test_edit_conflict_is_success_shaped_with_diff: edit_conflict carries the unsaved diff in
// a ```diff block, is NOT an error, and tells Claude to ask before force=true.
func TestEditConflictIsSuccessShapedWithDiff(t *testing.T) {
	env := protocol.Envelope{
		OK:       false,
		Result:   map[string]any{"unsaved_diff": "--- a/src/main.py\n+++ b/src/main.py\n-old\n+new\n"},
		Warnings: []string{},
		Error:    errPtr(protocol.CodeEditConflict),
	}
	text, isError := RenderEnvelope(env, "reload", cfg.Host, cfg.Port)
	if isError {
		t.Fatalf("edit_conflict should be success-shaped (isError=false), got true")
	}
	if !strings.Contains(strings.ToLower(text), "unsaved") {
		t.Errorf("missing unsaved-edits copy in %q", text)
	}
	if !strings.Contains(text, "force=true") {
		t.Errorf("missing force=true guidance in %q", text)
	}
	if !strings.Contains(text, "+new") {
		t.Errorf("diff should ride along in %q", text)
	}
	if !strings.Contains(text, "```diff") {
		t.Errorf("diff should be in a fenced diff block in %q", text)
	}
}

// edit_conflict with no/garbled result falls back to the "(no diff available)" placeholder
// instead of panicking — the result field isn't guaranteed to carry a string diff.
func TestEditConflictMissingDiffFallsBack(t *testing.T) {
	env := protocol.Envelope{
		OK:       false,
		Result:   nil,
		Warnings: []string{},
		Error:    errPtr(protocol.CodeEditConflict),
	}
	text, isError := RenderEnvelope(env, "reload", cfg.Host, cfg.Port)
	if isError {
		t.Fatalf("edit_conflict should be success-shaped, got isError=true")
	}
	if !strings.Contains(text, "(no diff available)") {
		t.Errorf("missing diff placeholder in %q", text)
	}
}

// ── fatal codes (exact prose, isError=true) ───────────────────────────────────

// Table over every fatal §5.3 code, asserting the exact ported prose and isError=true,
// mirroring the per-code message tests in test_shim.py.
func TestFatalCodeMessages(t *testing.T) {
	cases := []struct {
		name string
		code string
		tool string
		want string
	}{
		{
			name: "tool_disabled",
			code: protocol.CodeToolDisabled,
			tool: "disabled_tool",
			want: `The user has disabled the "disabled_tool" tool in NeoVim.`,
		},
		{
			name: "tool_unknown",
			code: protocol.CodeToolUnknown,
			tool: "nope",
			want: `Unknown tool "nope".`,
		},
		{
			name: "path_escape",
			code: protocol.CodePathEscape,
			tool: "escape",
			want: "Path is outside the NeoVim project root; only root-relative paths are allowed.",
		},
		{
			name: "no_active_instance",
			code: protocol.CodeNoActiveInstance,
			tool: "no_inst",
			want: "No NeoVim instance is currently connected. Ask the user to run :Braille in " +
				"the instance they want you to control.",
		},
		{
			name: "server_unreachable",
			code: protocol.CodeServerUnreachable,
			tool: "get_state",
			want: "The braille server is not reachable at 10.0.2.2:8801. " +
				"Is the daemon running and the port open from the VM?",
		},
		{
			name: "bad_request",
			code: protocol.CodeBadRequest,
			tool: "goto",
			want: `The braille server rejected the "goto" request as malformed (bad_request).`,
		},
		{
			name: "internal_error",
			code: protocol.CodeInternalError,
			tool: "whatever",
			want: "The braille server hit an internal error.",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := protocol.Envelope{OK: false, Result: nil, Warnings: []string{}, Error: errPtr(tc.code)}
			text, isError := RenderEnvelope(env, tc.tool, cfg.Host, cfg.Port)
			if !isError {
				t.Errorf("isError = false, want true for %s", tc.code)
			}
			if text != tc.want {
				t.Errorf("text = %q, want %q", text, tc.want)
			}
		})
	}
}

// test_unknown_error_code_is_generic_not_crash: an unrecognized fatal code yields a generic
// message and isError=true (no panic, no map miss crash).
func TestUnknownErrorCodeIsGeneric(t *testing.T) {
	env := protocol.Envelope{OK: false, Result: nil, Warnings: []string{}, Error: errPtr("something_weird")}
	text, isError := RenderEnvelope(env, "get_state", cfg.Host, cfg.Port)
	if !isError {
		t.Fatalf("isError = false, want true")
	}
	if text != `Braille returned an unexpected error code "something_weird".` {
		t.Errorf("text = %q", text)
	}
}

// ── diagnostic-reason helpers (M3 surface) ────────────────────────────────────

// unreachableReason formats server_unreachable for the configured host/port.
func TestUnreachableReason(t *testing.T) {
	got := unreachableReason(cfg)
	want := "The braille server is not reachable at 10.0.2.2:8801. " +
		"Is the daemon running and the port open from the VM?"
	if got != want {
		t.Errorf("unreachableReason = %q, want %q", got, want)
	}
}

// noInstanceReason returns the no_active_instance prose verbatim.
func TestNoInstanceReason(t *testing.T) {
	got := noInstanceReason()
	want := "No NeoVim instance is currently connected. Ask the user to run :Braille in " +
		"the instance they want you to control."
	if got != want {
		t.Errorf("noInstanceReason = %q, want %q", got, want)
	}
}
