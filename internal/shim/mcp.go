package shim

// mcp.go wires the VM-side stdio shim onto the official Go MCP SDK
// (github.com/modelcontextprotocol/go-sdk/mcp). It is the M3 layer: it owns NO tool
// logic (architecture invariant #1) — it re-fetches the live manifest on every
// tools/list and forwards arbitrary {tool, args} on every tools/call, leaning on M1
// (client.go) for the HTTP hop and M2 (translate.go) for the envelope→prose render.
// It is a port of the non-pure parts of mcp/braille_mcp/server.py (fetch_tools,
// diagnose, dispatch, build_server, main).
//
// Dynamic tool list — receiving middleware (approach A, the recommended path in
// task-manager/tasks/00021/00030/go-migration-findings.md Step 1). The SDK's
// Server.AddReceivingMiddleware intercepts incoming JSON-RPC methods before they reach
// the built-in handlers, so we synthesize the tools/list response from the live
// manifest on EVERY call and forward EVERY tools/call by name. This preserves the
// "stable full catalog, disabled-annotated, never flapping" policy (PROTOCOL.md §4.4):
// AddTool/RemoveTools would instead CHANGE the visible name set on a :BrailleTools
// toggle and emit notifications/tools/list_changed, which our policy forbids (keeping
// the tool *names* constant avoids busting the LLM prompt cache).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"braille/internal/protocol"
)

// Version is the braille-mcp build version, surfaced in the MCP Implementation the
// server advertises at initialize. Overridable via -ldflags "-X braille/internal/
// shim.Version=...". main wires its own -X main.version into this before serving.
var Version = "dev"

// serverName is the MCP server name Claude sees (PROTOCOL.md: server name "braille").
const serverName = "braille"

// DiagnosticTool is the synthetic tool the shim "owns" — it carries no display
// capability, only connection state. It is the single tool surfaced when Braille is
// unreachable or no NeoVim instance is connected, so the failure is visible the moment
// Claude tries to act. Ported from server.py's DIAGNOSTIC_TOOL.
const DiagnosticTool = "braille_status"

// JSON-RPC method names this shim intercepts (MCP spec; stable wire constants). The SDK
// keeps these unexported, so we spell them out here.
const (
	methodListTools = "tools/list"
	methodCallTool  = "tools/call"
)

// emptyObjectSchema is the fallback input schema for a tool whose manifest entry carries
// no input_schema, mirroring server.py's `desc.get("input_schema") or {"type": "object"}`.
var emptyObjectSchema = json.RawMessage(`{"type":"object"}`)

// diagnosticInputSchema is the diagnostic tool's no-arg schema (server.py's _EMPTY_SCHEMA).
var diagnosticInputSchema = json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)

// BuildServer wires the tools/list + tools/call handlers onto a fresh MCP Server via
// receiving middleware. HasTools:true makes the server advertise the `tools` capability
// at initialize even though we register no static tools (the catalog is computed live in
// the middleware). The plugin is the single schema authority, so we never validate args.
func BuildServer(client *Client) *mcp.Server {
	server := mcp.NewServer(
		&mcp.Implementation{Name: serverName, Version: Version},
		&mcp.ServerOptions{HasTools: true},
	)
	server.AddReceivingMiddleware(toolsMiddleware(client))
	return server
}

// Serve runs the MCP server over the stdio transport until the client disconnects. This
// is the Go analog of server.py's _serve: build the server, run the stdio loop.
func Serve(ctx context.Context, client *Client) error {
	return BuildServer(client).Run(ctx, &mcp.StdioTransport{})
}

// toolsMiddleware intercepts tools/list (return the live catalog) and tools/call (forward
// by name), passing every other method (initialize, ping, notifications…) through to the
// SDK's default handlers. Ports server.py's @server.list_tools()/@server.call_tool().
func toolsMiddleware(client *Client) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			switch method {
			case methodListTools:
				return &mcp.ListToolsResult{Tools: fetchTools(ctx, client)}, nil
			case methodCallTool:
				params, ok := req.GetParams().(*mcp.CallToolParamsRaw)
				if !ok {
					// Shouldn't happen for tools/call; defer to the SDK rather than panic.
					return next(ctx, method, req)
				}
				return dispatch(ctx, client, params), nil
			default:
				return next(ctx, method, req)
			}
		}
	}
}

// fetchTools builds a STABLE MCP tool list from the live manifest (PROTOCOL.md §4.4,
// ported from server.py's fetch_tools).
//
//   - Connected: expose the FULL catalog — every tool, enabled or not. A disabled tool
//     stays in the list with its NAME UNCHANGED; only its description gets DisabledMarker
//     appended. Holding the name set constant across :BrailleTools toggles avoids busting
//     the LLM prompt cache and stops tools flapping in/out between turns.
//   - Unreachable / no active instance / connected-but-empty manifest: a single
//     braille_status diagnostic tool whose description states the problem, so Claude can
//     call it to re-check after the user fixes things.
func fetchTools(ctx context.Context, client *Client) []*mcp.Tool {
	cfg := client.Config()
	manifest, err := client.FetchManifest(ctx)
	if err != nil {
		// Only ErrServerUnreachable ever escapes FetchManifest (client.go); any transport
		// fault → the unreachable diagnostic.
		return []*mcp.Tool{diagnosticTool(unreachableReason(cfg))}
	}
	if !manifest.Connected {
		return []*mcp.Tool{diagnosticTool(noInstanceReason())}
	}

	var tools []*mcp.Tool
	for _, desc := range manifest.Tools {
		if desc.Name == "" {
			continue
		}
		description := desc.Description
		if !desc.Enabled {
			description += DisabledMarker // visible but annotated, not dropped
		}
		tools = append(tools, &mcp.Tool{
			Name:        desc.Name,
			Description: description,
			InputSchema: toolSchema(desc.InputSchema),
		})
	}
	if len(tools) == 0 {
		// Connected but the manifest is empty (get_state is meant to be unlockable, so
		// this is unexpected) — still give Claude the diagnostic so the state is
		// explainable.
		return []*mcp.Tool{diagnosticTool(noInstanceReason())}
	}
	return tools
}

// dispatch forwards one tool call and translates the result into a CallToolResult, ported
// from server.py's dispatch. braille_status routes to diagnose; everything else forwards
// the (untouched) args to braille-server and renders the response envelope (M2). A
// transport fault synthesizes the server_unreachable envelope rather than crashing the
// loop (PROTOCOL.md §5.3).
func dispatch(ctx context.Context, client *Client, params *mcp.CallToolParamsRaw) *mcp.CallToolResult {
	name := params.Name
	if name == DiagnosticTool {
		text, isError := diagnose(ctx, client)
		return textResult(text, isError)
	}
	cfg := client.Config()
	env, err := client.Call(ctx, name, decodeArgs(params.Arguments))
	if err != nil {
		// client.Call only ever returns ErrServerUnreachable; synthesize the §5.3
		// envelope for it and degrade anything unforeseen to internal_error.
		if errors.Is(err, ErrServerUnreachable) {
			env = protocol.Err(protocol.CodeServerUnreachable)
		} else {
			env = protocol.Err(protocol.CodeInternalError)
		}
	}
	text, isError := RenderEnvelope(env, name, cfg.Host, cfg.Port)
	return textResult(text, isError)
}

// diagnose re-probes the host and reports connection state — the braille_status handler.
// Ported from server.py's diagnose; always non-error (isError=false).
func diagnose(ctx context.Context, client *Client) (text string, isError bool) {
	cfg := client.Config()
	manifest, err := client.FetchManifest(ctx)
	if err != nil {
		return unreachableReason(cfg), false
	}
	if !manifest.Connected {
		return noInstanceReason(), false
	}
	var names []string
	for _, t := range manifest.Tools {
		if t.Enabled && t.Name != "" {
			names = append(names, t.Name)
		}
	}
	listed := "(none enabled)"
	if len(names) > 0 {
		listed = strings.Join(names, ", ")
	}
	return "Braille is connected. Available tools: " + listed + ". They appear in your tool " +
		"list on the next refresh.", false
}

// diagnosticTool builds the synthetic braille_status tool with the given reason. Ported
// from server.py's _diagnostic_tool.
func diagnosticTool(reason string) *mcp.Tool {
	return &mcp.Tool{
		Name: DiagnosticTool,
		Description: "Braille is currently unavailable: " + reason + " Call this tool to re-check " +
			"the connection after the daemon is started or :Braille is run.",
		InputSchema: diagnosticInputSchema,
	}
}

// textResult wraps prose + the error flag into the CallToolResult the SDK marshals back
// to Claude (server.py builds types.CallToolResult with one TextContent).
func textResult(text string, isError bool) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: text}},
		IsError: isError,
	}
}

// decodeArgs turns the raw tools/call arguments into the map client.Call expects. Empty,
// absent, or null arguments become nil (client.Call sends {} for nil); a non-object body
// also degrades to nil rather than erroring, since the plugin is the schema authority and
// will reject genuinely malformed input.
func decodeArgs(raw json.RawMessage) map[string]any {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(trimmed, &m); err != nil {
		return nil
	}
	return m
}

// toolSchema picks the input schema to advertise for a manifest tool: its opaque
// input_schema verbatim, or the {"type":"object"} fallback when absent/null. Mirrors
// server.py's `desc.get("input_schema") or {"type": "object"}`. The SDK marshals the
// json.RawMessage straight through (we bypass AddTool, so no schema validation runs).
func toolSchema(raw json.RawMessage) any {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return emptyObjectSchema
	}
	return raw
}
