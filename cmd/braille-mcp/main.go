// Command braille-mcp is the VM-side stdio MCP shim. This is a placeholder entry
// point for the Go foundation; the real wiring (HTTP client, envelope translation,
// MCP-SDK server) lands in the braille-mcp migration phase.
package main

import "fmt"

// version is the build version, overridable via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	fmt.Printf("braille-mcp %s\n", version)
}
