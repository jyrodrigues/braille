# Build tooling for the Braille Go module. Produces two static binaries from
# ./cmd/... whose names match the old Python console scripts, so the plugin's
# default `setup({server_cmd = "braille-server"})` keeps working unchanged:
#
#   braille-server  — runs on the HOST (on the PATH NeoVim sees; auto-spawned by :Braille)
#   braille-mcp     — runs inside the VM next to Claude (registered as the MCP command)
#
# See README.md for where each binary must live. Recipes:
#   (default) list the available recipes
#   build    compile both binaries into ./bin
#   install  build, then copy both into the Go bin dir (or PREFIX/bin)
#   test     go test ./...
#   vet      go vet ./...
#   fmt      gofmt -w the tree
#   clean    remove ./bin
#
# Override a variable per-invocation, e.g. `just go=go1.22 build` or with the
# matching env var (GO, GOFLAGS, LDFLAGS, VERSION). PREFIX/BINDIR (env) relocate
# the install destination.

go      := env_var_or_default("GO", "go")
goflags := env_var_or_default("GOFLAGS", "")

# CGO_ENABLED=0 forces a self-contained static binary (pure-Go net/os resolvers,
# no libc link), so a built binary drops onto any host/VM of the same OS+arch with
# no runtime deps. -s -w strip the symbol/DWARF tables to shrink the artifacts.
export CGO_ENABLED := "0"
version := env_var_or_default("VERSION", `git describe --tags --always --dirty 2>/dev/null || echo dev`)
ldflags := env_var_or_default("LDFLAGS", "-s -w -X main.version=" + version)

# Running `just` with no recipe lists what's available.
_default:
    @just --list

# Compile both static binaries (braille-server, braille-mcp) into ./bin.
build:
    @mkdir -p bin
    {{go}} build {{goflags}} -ldflags "{{ldflags}}" -o bin/ ./cmd/...

# Install destination: PREFIX/bin when PREFIX is set, else the Go bin directory
# ($GOBIN, falling back to `$(go env GOPATH)/bin`). Override BINDIR to relocate.
# Depends on `build`, then copies the freshly-built binaries from ./bin.

# Build, then copy both binaries into the Go bin dir (or PREFIX/bin).
install: build
    #!/usr/bin/env bash
    set -euo pipefail
    bindir="${BINDIR:-}"
    if [ -z "$bindir" ]; then
        if [ -n "${PREFIX:-}" ]; then
            bindir="${PREFIX}/bin"
        else
            gobin="$({{go}} env GOBIN)"
            bindir="${gobin:-$({{go}} env GOPATH)/bin}"
        fi
    fi
    mkdir -p "$bindir"
    cp bin/braille-server bin/braille-mcp "$bindir/"
    echo "installed braille-server, braille-mcp -> $bindir"

# Run the full Go test suite (go test ./...).
test:
    {{go}} test ./...

# Report suspicious constructs with go vet across the module.
vet:
    {{go}} vet ./...

# Format the whole tree in place with gofmt.
fmt:
    gofmt -l -w .

# Remove the ./bin build output.
clean:
    rm -rf bin
