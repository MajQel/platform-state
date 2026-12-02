VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o platform_state .

test:
	go vet ./... && go test ./...

install: build
	install -d $(HOME)/.local/bin && install -m 755 platform_state $(HOME)/.local/bin/platform_state

.PHONY: build test install
