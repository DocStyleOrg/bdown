BINARY  := bdown
PKG     := github.com/DocStyleOrg/bdown
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X $(PKG)/internal/cli.Version=$(VERSION)

.PHONY: build install test vet fmt check clean

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/$(BINARY) .

install:
	go install -trimpath -ldflags "$(LDFLAGS)" .

test:
	go test -race ./...

vet:
	go vet ./...

fmt:
	gofmt -l -w .

# What CI runs.
check:
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed:"; gofmt -l .; exit 1)
	go vet ./...
	go test -race ./...

clean:
	rm -rf bin dist
