// Command braille-server is the host-side HTTP router + lifecycle owner. This is a
// placeholder entry point for the Go foundation; the real wiring (state, router,
// daemon lifecycle, nvim connector) lands in the braille-server migration phase.
package main

import "fmt"

// version is the build version, overridable via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	fmt.Printf("braille-server %s\n", version)
}
