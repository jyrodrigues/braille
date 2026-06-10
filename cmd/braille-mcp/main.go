// Command braille-mcp is the VM-side stdio MCP shim: it exposes Braille's display
// tools to a VM-sandboxed Claude and forwards every call to braille-server over HTTP
// (PROTOCOL.md). It owns no tool logic — the live manifest and the response envelopes
// flow through from the host, translated to Claude-facing prose only here.
package main

import (
	"context"
	"log"
	"os"

	"braille/internal/config"
	"braille/internal/shim"
)

// version is the build version, overridable via -ldflags "-X main.version=...". It is
// propagated into the shim package so the MCP Implementation advertises it at initialize.
var version = "dev"

func main() {
	// Logs MUST go to stderr: stdout is the MCP stdio transport, so any stray byte on it
	// corrupts the JSON-RPC stream. log defaults to stderr; pin it explicitly.
	log.SetOutput(os.Stderr)
	log.SetFlags(log.LstdFlags | log.Lmsgprefix)
	log.SetPrefix("braille-mcp: ")

	shim.Version = version

	cfg := config.FromEnv()
	log.Printf("starting; forwarding to %s", cfg.BaseURL())

	client := shim.NewClient(cfg)
	if err := shim.Serve(context.Background(), client); err != nil {
		log.Fatalf("serve: %v", err)
	}
}
