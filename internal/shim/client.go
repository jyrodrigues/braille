// Package shim holds the VM-side braille-mcp logic: the thin stdio MCP server
// that forwards Claude's tool calls to braille-server over HTTP. This file is the
// HTTP client (a port of mcp/braille_mcp/client.py) — the only piece that touches
// the host↔VM transport boundary.
//
// The client speaks exactly the two endpoints the shim needs — GET /tools (the
// live manifest) and POST /call (forward one tool call) — and does NOT interpret
// the response envelope; that translation lives in the envelope-to-prose layer
// (M2). Its only opinion is the transport boundary: a connection that cannot be
// reached is surfaced as ErrServerUnreachable (M2 maps it to server_unreachable,
// PROTOCOL.md §5.3). Everything else — tool-level errors, bad_request, 500s —
// comes back as a JSON envelope and is passed through verbatim.
//
// Config (BRAILLE_HOST/BRAILLE_PORT, PROTOCOL.md §3) comes from internal/config.
package shim

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"braille/internal/config"
	"braille/internal/protocol"
)

// defaultTimeout bounds every request to braille-server, mirroring the Python
// client's httpx timeout of 10s.
const defaultTimeout = 10 * time.Second

// ErrServerUnreachable mirrors the Python client's ServerUnreachable: a
// transport-layer fault reaching BRAILLE_HOST:BRAILLE_PORT (connection refused,
// DNS failure, timeout) — i.e. the host daemon isn't running or the port isn't
// open from the VM. M2 translates this into the server_unreachable message for
// Claude (PROTOCOL.md §5.3). Every transport fault wraps it with %w so callers can
// errors.Is(err, ErrServerUnreachable).
var ErrServerUnreachable = errors.New("braille server unreachable")

// ToolDescriptor is one entry of the live manifest (PROTOCOL.md §4.4). input_schema
// stays opaque (json.RawMessage) because the plugin is the single schema authority
// (architecture invariant #1) — the shim forwards it without inspecting it.
type ToolDescriptor struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
	Enabled     bool            `json:"enabled"`
}

// Manifest is the GET /tools response (PROTOCOL.md §4.4): the full tool catalog the
// active instance advertises (including disabled tools), or {connected:false,
// tools:[]} when no instance is reachable.
type Manifest struct {
	Connected bool             `json:"connected"`
	Tools     []ToolDescriptor `json:"tools"`
}

// Client is the VM-side HTTP client to braille-server. It reuses one *http.Client
// (10s timeout) across calls; tests inject their own via WithHTTPClient so no real
// socket is needed (mirroring Python's httpx.MockTransport tests).
type Client struct {
	cfg     config.Config
	baseURL string
	http    *http.Client
}

// ClientOption customizes a Client at construction.
type ClientOption func(*Client)

// WithHTTPClient injects a custom *http.Client — used by tests to supply a fake
// RoundTripper / httptest transport returning canned /tools and /call responses.
func WithHTTPClient(h *http.Client) ClientOption {
	return func(c *Client) { c.http = h }
}

// NewClient builds a Client targeting cfg's braille-server (PROTOCOL.md §3). By
// default it owns a single *http.Client with a 10s timeout; pass WithHTTPClient to
// override it in tests.
func NewClient(cfg config.Config, opts ...ClientOption) *Client {
	c := &Client{
		cfg:     cfg,
		baseURL: cfg.BaseURL(),
		http:    &http.Client{Timeout: defaultTimeout},
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// Config returns the resolved host/port this client targets. M2 needs it to render
// the "server_unreachable at host:port" prose and the disconnected diagnostic tool.
func (c *Client) Config() config.Config { return c.cfg }

// FetchManifest does GET /tools and decodes {connected, tools} (PROTOCOL.md §4.4).
// A transport fault is surfaced as ErrServerUnreachable. A reachable-but-malformed
// body (non-JSON, or not a JSON object) degrades to {connected:false, tools:[]}
// rather than erroring, so list_tools never throws inside the MCP loop.
func (c *Client) FetchManifest(ctx context.Context) (Manifest, error) {
	body, err := c.do(ctx, http.MethodGet, "/tools", nil)
	if err != nil {
		return Manifest{}, err
	}
	var m Manifest
	if !decodeObject(body, &m) {
		return disconnectedManifest(), nil
	}
	return m, nil
}

// Call does POST /call {tool, args} and returns the response envelope (PROTOCOL.md
// §5.1) verbatim. A transport fault is surfaced as ErrServerUnreachable. Tool-level
// errors (HTTP 200 with error set) and HTTP-layer faults carrying a JSON envelope
// (400/500) are returned as-is for M2 to translate. A non-JSON / non-object body
// degrades to an internal_error envelope rather than crashing the shim. A nil args
// map is sent as {}.
func (c *Client) Call(ctx context.Context, tool string, args map[string]any) (protocol.Envelope, error) {
	if args == nil {
		args = map[string]any{}
	}
	payload, err := json.Marshal(callRequest{Tool: tool, Args: args})
	if err != nil {
		// Unmarshalable args are a caller (M2) bug, not a transport fault; degrade
		// to internal_error rather than crashing the shim.
		return protocol.Err(protocol.CodeInternalError), nil
	}
	body, err := c.do(ctx, http.MethodPost, "/call", payload)
	if err != nil {
		return protocol.Envelope{}, err
	}
	var env protocol.Envelope
	if !decodeObject(body, &env) {
		return protocol.Err(protocol.CodeInternalError), nil
	}
	return env, nil
}

// callRequest is the POST /call body (PROTOCOL.md §4.5): {tool, args}.
type callRequest struct {
	Tool string         `json:"tool"`
	Args map[string]any `json:"args"`
}

// do performs one request to braille-server and returns the raw response body.
// Every fault that prevents completing the HTTP round trip — building the request,
// dialing, or reading the body — is wrapped as ErrServerUnreachable, mirroring
// Python's broad `except httpx.HTTPError`. Non-2xx statuses are NOT errors here:
// the body (a JSON envelope) is returned for the caller to decode, matching httpx's
// no-raise_for_status behavior.
func (c *Client) do(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, rdr)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrServerUnreachable, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrServerUnreachable, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrServerUnreachable, err)
	}
	return data, nil
}

// decodeObject unmarshals body into v iff body is a JSON object that decodes
// cleanly, returning false otherwise. It mirrors the Python clients' isinstance(
// body, dict) guard: anything that isn't a well-formed JSON object (non-JSON, a
// list, a scalar, null, or a type-mismatched object) is rejected so the caller can
// degrade gracefully instead of crashing.
func decodeObject(body []byte, v any) bool {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return false
	}
	return json.Unmarshal(trimmed, v) == nil
}

// disconnectedManifest is the graceful-degrade manifest: no instance, no tools.
func disconnectedManifest() Manifest {
	return Manifest{Connected: false, Tools: []ToolDescriptor{}}
}
