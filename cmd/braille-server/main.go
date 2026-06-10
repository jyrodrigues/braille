// Command braille-server is the host-side HTTP router + lifecycle owner: a thin,
// auto-started daemon that tracks the one active NeoVim instance, relays the
// manifest/dispatch contract to it, and self-terminates when idle (PROTOCOL.md §3,
// §8). All the lifecycle and routing logic lives in internal/server; this entry
// point just hands argv to server.Main and returns its exit code.
package main

import (
	"os"

	"braille/internal/server"
)

func main() {
	os.Exit(server.Main(os.Args[1:]))
}
