BINARY     := whatsar
CLI_BINARY := whatsar-cli
VERSION    ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
LDFLAGS    := -s -w -X main.version=$(VERSION)

GO      := go
GOOS    ?= $(shell go env GOOS)
GOARCH  ?= $(shell go env GOARCH)

.PHONY: all build build-cli run run-cli test css clean deps release

all: build build-cli

css:
	mkdir -p /tmp/whatsar-tw && npm --prefix /tmp/whatsar-tw install --no-save tailwindcss @tailwindcss/cli
	NODE_PATH=/tmp/whatsar-tw/node_modules /tmp/whatsar-tw/node_modules/.bin/tailwindcss -i ./web/src/input.css -o ./web/static/app.css --minify

deps:
	$(GO) mod download
	$(GO) mod tidy

build:
	$(GO) build -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/server

build-cli:
	$(GO) build -ldflags "$(LDFLAGS)" -o $(CLI_BINARY) ./cmd/cli

run:
	$(GO) run ./cmd/server

run-cli:
	$(GO) run ./cmd/cli

test:
	$(GO) test -race ./...

clean:
	rm -f $(BINARY) $(BINARY).exe

clean-dist:
	rm -rf dist/

# Cross-compile targets
dist:
	mkdir -p dist

build-linux-amd64: dist
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/$(BINARY)_linux_amd64 ./cmd/server

build-linux-arm64: dist
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/$(BINARY)_linux_arm64 ./cmd/server

build-linux-armv7: dist
	CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/$(BINARY)_linux_armv7 ./cmd/server

build-windows-amd64: dist
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/$(BINARY)_windows_amd64.exe ./cmd/server

release: build-linux-amd64 build-linux-arm64 build-linux-armv7 build-windows-amd64
	@echo "Release binaries built in dist/ — jalankan scripts/build-release.sh untuk package"

release-package:
	chmod +x scripts/build-release.sh
	./scripts/build-release.sh
