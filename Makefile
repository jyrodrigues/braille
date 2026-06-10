# Build tooling for the Braille Go module. Produces two static binaries
# (braille-server, braille-mcp) under bin/.
.PHONY: build test vet fmt

build:
	@mkdir -p bin
	go build -o bin/ ./cmd/...

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -l -w .
