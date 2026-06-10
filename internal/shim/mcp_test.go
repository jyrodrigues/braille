package shim

// mcp_test.go drives the M3 MCP wiring — fetch_tools / dispatch / diagnose and the
// middleware-built server — with the M1 fake transport (the roundTripFunc helpers in
// client_test.go: newTestClient, serverHandler, manifestJSON, callEnvelopes, unreachable).
// The render→prose assertions themselves live in translate_test.go (M2); here we assert
// the M3-specific behavior: the STABLE full catalog (disabled kept + marked, names stable
// across a toggle), the diagnostic-tool swaps, dispatch routing, and that the
// middleware-built server genuinely serves tools/list + tools/call over a real MCP session.

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// manifestAllEnabledJSON is manifestJSON (client_test.go) with `reload` flipped to
// enabled — the "before" state for the toggle-stability regression.
const manifestAllEnabledJSON = `{
  "connected": true,
  "tools": [
    {"name": "get_state", "description": "Return what the user currently sees in NeoVim.",
     "input_schema": {"type": "object", "properties": {}, "additionalProperties": false}, "enabled": true},
    {"name": "goto", "description": "Open + position the viewport at a line.",
     "input_schema": {"type": "object", "properties": {"line_start": {"type": "integer"}}}, "enabled": true},
    {"name": "reload", "description": "Re-read a buffer from disk.",
     "input_schema": {"type": "object"}, "enabled": true}
  ]
}`

// manifestEmptyJSON is the unexpected connected-but-empty manifest (get_state is meant to
// be unlockable, so an empty catalog should still surface the diagnostic).
const manifestEmptyJSON = `{"connected": true, "tools": []}`

// manifestClient builds a Client whose GET /tools returns the given manifest body and
// fails any /call (these tests exercise the list path).
func manifestClient(body string) *Client {
	return newTestClient(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return jsonResponse(200, body), nil
	}))
}

// toolNames extracts the tool name list from a fetched catalog.
func toolNames(tools []*mcp.Tool) []string {
	names := make([]string, len(tools))
	for i, t := range tools {
		names[i] = t.Name
	}
	return names
}

// findTool returns the named tool from a catalog, or nil.
func findTool(tools []*mcp.Tool, name string) *mcp.Tool {
	for _, t := range tools {
		if t.Name == name {
			return t
		}
	}
	return nil
}

// ── fetch_tools: the stable full catalog ────────────────────────────────────────

// TestFetchToolsExposesFullCatalogIncludingDisabled: the disabled `reload` is NOT
// dropped, so the name set never flaps (mirrors test_shim.py
// test_list_tools_exposes_full_catalog_including_disabled).
func TestFetchToolsExposesFullCatalogIncludingDisabled(t *testing.T) {
	tools := fetchTools(context.Background(), newTestClient(serverHandler(t)))
	if got := strings.Join(toolNames(tools), ","); got != "get_state,goto,reload" {
		t.Errorf("tool names = %q, want get_state,goto,reload (disabled kept)", got)
	}
	// An enabled tool's description and opaque schema are untouched.
	state := findTool(tools, "get_state")
	if state == nil || state.Description != "Return what the user currently sees in NeoVim." {
		t.Errorf("get_state description mutated: %+v", state)
	}
	schema, ok := state.InputSchema.(json.RawMessage)
	if !ok || !strings.Contains(string(schema), "additionalProperties") {
		t.Errorf("get_state input_schema should ride through opaquely, got %v", state.InputSchema)
	}
}

// TestFetchToolsDisabledKeepsNameGainsMarker: a disabled tool keeps its name/schema and
// only its description gains the marker (test_disabled_tool_is_present_with_marker).
func TestFetchToolsDisabledKeepsNameGainsMarker(t *testing.T) {
	tools := fetchTools(context.Background(), newTestClient(serverHandler(t)))
	reload := findTool(tools, "reload")
	if reload == nil {
		t.Fatal("reload should be present even though disabled")
	}
	if !strings.HasSuffix(reload.Description, DisabledMarker) {
		t.Errorf("reload description should end with the disabled marker, got %q", reload.Description)
	}
	if !strings.Contains(reload.Description, "tool_disabled") {
		t.Errorf("disabled marker should mention tool_disabled, got %q", reload.Description)
	}
	if reload.InputSchema == nil {
		t.Error("disabled tool should keep its input schema")
	}
}

// TestFetchToolsNameSetStableAcrossToggle is the key regression: flipping `reload` from
// enabled to disabled must NOT change the set of tool names Claude sees
// (test_tool_name_set_is_stable_across_toggle).
func TestFetchToolsNameSetStableAcrossToggle(t *testing.T) {
	enabled := toolNames(fetchTools(context.Background(), manifestClient(manifestAllEnabledJSON)))
	toggled := toolNames(fetchTools(context.Background(), newTestClient(serverHandler(t)))) // reload disabled
	if strings.Join(enabled, ",") != strings.Join(toggled, ",") {
		t.Errorf("name set changed across toggle: enabled=%v toggled=%v", enabled, toggled)
	}
}

// TestFetchToolsDisconnectedYieldsDiagnostic: connected:false collapses the catalog to a
// single braille_status (test_list_tools_disconnected_yields_diagnostic).
func TestFetchToolsDisconnectedYieldsDiagnostic(t *testing.T) {
	tools := fetchTools(context.Background(), manifestClient(`{"connected": false, "tools": []}`))
	assertSoleDiagnostic(t, tools, noInstanceReason())
}

// TestFetchToolsUnreachableYieldsDiagnostic: a transport fault collapses the catalog to a
// single braille_status whose reason is the server_unreachable message
// (test_list_tools_unreachable_yields_diagnostic).
func TestFetchToolsUnreachableYieldsDiagnostic(t *testing.T) {
	tools := fetchTools(context.Background(), newTestClient(unreachable()))
	assertSoleDiagnostic(t, tools, unreachableReason(testCfg))
}

// TestFetchToolsConnectedButEmptyYieldsDiagnostic: connected:true with an empty manifest
// is unexpected (get_state is unlockable) — still surface the diagnostic.
func TestFetchToolsConnectedButEmptyYieldsDiagnostic(t *testing.T) {
	tools := fetchTools(context.Background(), manifestClient(manifestEmptyJSON))
	assertSoleDiagnostic(t, tools, noInstanceReason())
}

// assertSoleDiagnostic checks the catalog is exactly [braille_status] and its description
// embeds the expected reason.
func assertSoleDiagnostic(t *testing.T, tools []*mcp.Tool, wantReason string) {
	t.Helper()
	if len(tools) != 1 {
		t.Fatalf("want a single diagnostic tool, got %d: %v", len(tools), toolNames(tools))
	}
	if tools[0].Name != DiagnosticTool {
		t.Errorf("sole tool = %q, want %q", tools[0].Name, DiagnosticTool)
	}
	if !strings.Contains(tools[0].Description, wantReason) {
		t.Errorf("diagnostic description %q should contain reason %q", tools[0].Description, wantReason)
	}
}

// ── dispatch: routing + translation ─────────────────────────────────────────────

// callDispatch runs one dispatch and unwraps the single TextContent + isError flag.
func callDispatch(t *testing.T, c *Client, name string, args json.RawMessage) (string, bool) {
	t.Helper()
	res := dispatch(context.Background(), c, &mcp.CallToolParamsRaw{Name: name, Arguments: args})
	if len(res.Content) != 1 {
		t.Fatalf("want exactly one content block, got %d", len(res.Content))
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("content[0] = %T, want *mcp.TextContent", res.Content[0])
	}
	return tc.Text, res.IsError
}

// TestDispatchForwardsAndRenders: a normal call forwards to braille-server and renders the
// success envelope (the render copy itself is M2's; here we assert routing + non-error).
func TestDispatchForwardsAndRenders(t *testing.T) {
	text, isError := callDispatch(t, newTestClient(serverHandler(t)), "get_state", nil)
	if isError {
		t.Errorf("get_state should not be an error, got isError=true: %q", text)
	}
	if !strings.Contains(text, "Braille `get_state` succeeded") {
		t.Errorf("rendered text should report success, got %q", text)
	}
}

// TestDispatchForwardsArgsUntouched: dispatch decodes the raw args and forwards the exact
// {tool, args} to braille-server (validate_input=false — the plugin is the schema owner).
func TestDispatchForwardsArgsUntouched(t *testing.T) {
	var gotTool string
	var gotArgs map[string]any
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/call" {
			var body struct {
				Tool string         `json:"tool"`
				Args map[string]any `json:"args"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("call body not JSON: %v", err)
			}
			gotTool, gotArgs = body.Tool, body.Args
		}
		return jsonResponse(200, callEnvelopes["get_state"]), nil
	})
	callDispatch(t, newTestClient(rt), "goto", json.RawMessage(`{"line_start": 42}`))
	if gotTool != "goto" {
		t.Errorf("forwarded tool = %q, want goto", gotTool)
	}
	if gotArgs["line_start"] != float64(42) {
		t.Errorf("forwarded args = %v, want {line_start:42}", gotArgs)
	}
}

// TestDispatchServerUnreachableDoesNotCrash: a transport fault synthesizes the
// server_unreachable envelope and renders an error rather than crashing the loop
// (test_server_unreachable_does_not_crash).
func TestDispatchServerUnreachableDoesNotCrash(t *testing.T) {
	text, isError := callDispatch(t, newTestClient(unreachable()), "get_state", nil)
	if !isError {
		t.Error("server-unreachable dispatch should be marked isError")
	}
	if !strings.Contains(text, "not reachable at 10.0.2.2:8801") {
		t.Errorf("text should carry the unreachable message, got %q", text)
	}
}

// TestDispatchDiagnosticReportsStateWhenConnected: calling braille_status while connected
// reports the connection and the ENABLED tool names (reload is disabled, so excluded)
// (test_diagnostic_tool_call_reports_state_when_connected).
func TestDispatchDiagnosticReportsStateWhenConnected(t *testing.T) {
	text, isError := callDispatch(t, newTestClient(serverHandler(t)), DiagnosticTool, nil)
	if isError {
		t.Errorf("braille_status is always non-error, got isError=true: %q", text)
	}
	if !strings.Contains(text, "Braille is connected") {
		t.Errorf("status text should report connected, got %q", text)
	}
	if !strings.Contains(text, "get_state, goto") {
		t.Errorf("status should list enabled tools get_state, goto, got %q", text)
	}
	if strings.Contains(text, "reload") {
		t.Errorf("disabled reload should not be listed as available, got %q", text)
	}
}

// TestDispatchDiagnosticWhenUnreachable: braille_status while the host is down reports the
// unreachable reason, still non-error so Claude can re-probe.
func TestDispatchDiagnosticWhenUnreachable(t *testing.T) {
	text, isError := callDispatch(t, newTestClient(unreachable()), DiagnosticTool, nil)
	if isError {
		t.Errorf("braille_status is always non-error, got isError=true: %q", text)
	}
	if !strings.Contains(text, "not reachable at 10.0.2.2:8801") {
		t.Errorf("status should report the unreachable host, got %q", text)
	}
}

// ── end-to-end through the middleware-built server ──────────────────────────────

// connectServer wires BuildServer(client) to an in-memory MCP client session, so the test
// exercises the real tools/list + tools/call path (capability advertisement, middleware
// interception) — not just the helpers in isolation.
func connectServer(t *testing.T, brailleClient *Client) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	serverT, clientT := mcp.NewInMemoryTransports()
	if _, err := BuildServer(brailleClient).Connect(ctx, serverT, nil); err != nil {
		t.Fatalf("server connect: %v", err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

// TestServerListToolsOverSession proves the middleware-built server advertises the tools
// capability and serves the full live catalog (including the marked disabled tool) to a
// real MCP client.
func TestServerListToolsOverSession(t *testing.T) {
	cs := connectServer(t, newTestClient(serverHandler(t)))
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if got := strings.Join(toolNames(res.Tools), ","); got != "get_state,goto,reload" {
		t.Errorf("listed tools = %q, want get_state,goto,reload", got)
	}
	if reload := findTool(res.Tools, "reload"); reload == nil || !strings.Contains(reload.Description, "tool_disabled") {
		t.Errorf("disabled reload should be listed with the marker, got %+v", reload)
	}
}

// TestServerCallToolOverSession proves tools/call is forwarded through the middleware: a
// normal tool renders success, and braille_status (never declared, but always callable)
// reports connection state.
func TestServerCallToolOverSession(t *testing.T) {
	cs := connectServer(t, newTestClient(serverHandler(t)))
	ctx := context.Background()

	got, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_state"})
	if err != nil {
		t.Fatalf("CallTool get_state: %v", err)
	}
	if got.IsError || !strings.Contains(textOf(t, got), "succeeded") {
		t.Errorf("get_state call should render success, got isError=%v %q", got.IsError, textOf(t, got))
	}

	status, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: DiagnosticTool})
	if err != nil {
		t.Fatalf("CallTool braille_status: %v", err)
	}
	if !strings.Contains(textOf(t, status), "Braille is connected") {
		t.Errorf("braille_status should report connected, got %q", textOf(t, status))
	}
}

// textOf unwraps the first TextContent from a CallToolResult.
func textOf(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if len(res.Content) == 0 {
		t.Fatal("result carried no content")
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("content[0] = %T, want *mcp.TextContent", res.Content[0])
	}
	return tc.Text
}

// TestBuildServerIsNonNil is a minimal smoke test that wiring the server doesn't panic.
func TestBuildServerIsNonNil(t *testing.T) {
	if BuildServer(newTestClient(serverHandler(t))) == nil {
		t.Fatal("BuildServer returned nil")
	}
}
