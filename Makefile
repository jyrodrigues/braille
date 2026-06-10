# Build tooling for the Braille Go module. Produces two static binaries from
# ./cmd/... whose names match the old Python console scripts, so the plugin's
# default `setup({server_cmd = "braille-server"})` keeps working unchanged:
#
#   braille-server  — runs on the HOST (on the PATH NeoVim sees; auto-spawned by :Braille)
#   braille-mcp     — runs inside the VM next to Claude (registered as the MCP command)
#
# See README.md for where each binary must live. Targets:
#   build    compile both binaries into ./bin
#   install  compile both into the Go bin dir (or PREFIX/bin)
#   test     go test ./...
#   vet      go vet ./...
#   fmt      gofmt -w the tree
#   clean    remove ./bin
.PHONY: build install test vet fmt clean

GO      ?= go
GOFLAGS ?=

# CGO_ENABLED=0 forces a self-contained static binary (pure-Go net/os resolvers,
# no libc link), so a built binary drops onto any host/VM of the same OS+arch with
# no runtime deps. -s -w strip the symbol/DWARF tables to shrink the artifacts.
export CGO_ENABLED = 0
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS ?= -s -w -X main.version=$(VERSION)

# Install destination: PREFIX/bin when PREFIX is set, else the Go bin directory
# ($GOBIN, falling back to `$(go env GOPATH)/bin`). Override either to relocate.
GOBIN      := $(shell $(GO) env GOBIN)
GOPATH_BIN := $(shell $(GO) env GOPATH)/bin
BINDIR     ?= $(if $(PREFIX),$(PREFIX)/bin,$(if $(GOBIN),$(GOBIN),$(GOPATH_BIN)))

build:
	@mkdir -p bin
	$(GO) build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o bin/ ./cmd/...

install:
	@mkdir -p "$(BINDIR)"
	$(GO) build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o "$(BINDIR)/" ./cmd/...
	@echo "installed braille-server, braille-mcp -> $(BINDIR)"

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

fmt:
	gofmt -l -w .

clean:
	rm -rf bin
