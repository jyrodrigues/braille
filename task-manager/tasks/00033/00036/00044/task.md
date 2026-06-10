---
id: "00044"
title: 'braille-mcp: HTTP client to braille-server (internal/shim/client.go)'
state: done
priority: 1
parent: "00036"
blocked-by:
    - "00038"
domains:
    - braille-architecture
files:
    - internal/shim/client.go
    - internal/shim/client_test.go
    - mcp/braille_mcp/client.py
    - PROTOCOL.md
history:
    - at: 2026-06-10T03:48:16.416192994-03:00
      commit: 818d2c1
      change:
        - created
      editor: ff38ed9a-a22a-401d-88da-2e44ca7caa56
    - at: 2026-06-10T04:07:24.343668553-03:00
      commit: eee5dc7
      change:
        - claimed
      editor: 185e865e-a697-41e0-a9e2-42897bf593af
    - at: 2026-06-10T04:12:23.597146622-03:00
      commit: bfa17c0
      change:
        - state:done
      editor: 185e865e-a697-41e0-a9e2-42897bf593af
completion-summary: 'Ported mcp/braille_mcp/client.py to Go as internal/shim/client.go: a VM-side HTTP client to braille-server speaking GET /tools (FetchManifest -> Manifest{Connected,Tools}) and POST /call (Call -> protocol.Envelope verbatim). Transport faults wrap ErrServerUnreachable (errors.Is-able); a reachable-but-malformed/odd body degrades — manifest to {connected:false,tools:[]}, call to an internal_error envelope — rather than crashing the shim. Nil args sent as {}. Reuses one *http.Client (10s timeout), injectable via WithHTTPClient. ToolDescriptor.input_schema is opaque json.RawMessage (plugin is the schema authority). Decode uses a shared decodeObject helper mirroring Python''s isinstance(body, dict) guard (rejects non-JSON, arrays, scalars, null, and type-mismatched objects). Added Config() accessor (M2 needs host:port for prose) — a small, justified addition beyond the Python surface. Tests (client_test.go) use an http.RoundTripper fake (Go analog of httpx.MockTransport): manifest parse incl. disabled-kept, transport->unreachable, malformed-degrade, POST body shape, nil-args->{}, verbatim ok/warning/edit_conflict, all fatal codes incl. 400/500 pass-through, non-JSON->internal_error, and env->config->base-URL wiring (defaults/overrides/bad-port). All pass; full go build ./... and go test ./... green. The render/prose-translation tests in test_shim.py belong to M2 (envelope translation), not this client.'
---
Port `mcp/braille_mcp/client.py` to Go: the VM-side HTTP client to braille-server. Read the
source + `task-manager/tasks/00021/00030/go-migration-findings.md`. It speaks the two endpoints
the shim needs and does NOT interpret the envelope (translation lives in M2). Uses
`internal/config` for `BRAILLE_HOST`/`BRAILLE_PORT` (PROTOCOL.md §3).

## What to build (`internal/shim/client.go`)
```go
package shim

import "errors"

// ErrServerUnreachable mirrors Python's ServerUnreachable: transport fault reaching
// BRAILLE_HOST:BRAILLE_PORT (refused/DNS/timeout). Translated to server_unreachable in M2.
var ErrServerUnreachable = errors.New("braille server unreachable")

type Client struct{ /* config.Config, *http.Client (timeout 10s), base URL */ }

func NewClient(cfg config.Config, opts ...ClientOption) *Client // WithHTTPClient for tests

// FetchManifest does GET /tools -> {connected, tools}. Transport fault -> ErrServerUnreachable.
// A reachable-but-malformed body decodes to {"connected":false,"tools":[]} (degrade, don't error).
func (c *Client) FetchManifest(ctx context.Context) (Manifest, error)

// Call does POST /call {tool,args} -> envelope (PROTOCOL.md §5.1). Transport fault ->
// ErrServerUnreachable. Tool-level errors (200 + error set) and 400/500 JSON envelopes are
// returned as-is for M2 to translate. Non-JSON/odd body -> internal_error envelope.
func (c *Client) Call(ctx context.Context, tool string, args map[string]any) (protocol.Envelope, error)
```
- `Manifest` = `{Connected bool; Tools []ToolDescriptor}` where `ToolDescriptor` has
  `name, description, input_schema (json.RawMessage), enabled` (matches PROTOCOL.md §4.4).
- Reuse one `*http.Client` (timeout 10s, default). Inject it for tests
  (`httptest`/`RoundTripper`) so no real socket is needed — mirror Python's
  `httpx.MockTransport` tests.
- `args` nil -> send `{}`.

## Acceptance criteria (mirror mcp/tests/test_shim.py client paths + config tests)
- [ ] `FetchManifest`: parses `{connected,tools}`; transport error -> `errors.Is(err,
      ErrServerUnreachable)`; malformed body -> `{connected:false,tools:[]}` (no error).
- [ ] `Call`: posts `{tool,args}`; returns the envelope as-is for ok/warning/error cases;
      transport error -> ErrServerUnreachable; non-JSON body -> internal_error envelope.
- [ ] Config from env (via `internal/config`): defaults `127.0.0.1:8801`; overrides; bad port ->
      8801. (These mirror `test_config_from_env_*`.)

## Tests (`internal/shim/client_test.go`)
Inject a fake `RoundTripper` / `httptest.Server` returning canned `/tools` and `/call`
responses (success, warning, edit_conflict, error codes, malformed). No braille-server needed.
