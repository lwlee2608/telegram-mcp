GO = $(shell which go 2>/dev/null)

APP             := telegram-mcp
VERSION         ?= v$(shell jq -r .version .claude-plugin/plugin.json)
LDFLAGS         := -ldflags "-s -w -X main.AppVersion=$(VERSION)"
PLATFORMS       := darwin/amd64 darwin/arm64 linux/amd64 linux/arm64

.PHONY: all build clean dist run test

all: clean build

clean:
	$(GO) clean -testcache
	$(RM) -rf bin/* dist
build:
	$(GO) build -o bin/$(APP) $(LDFLAGS) cmd/$(APP)/*.go
dist:
	$(RM) -rf dist && mkdir -p dist
	for p in $(PLATFORMS); do \
		GOOS=$${p%/*} GOARCH=$${p#*/} CGO_ENABLED=0 $(GO) build -trimpath $(LDFLAGS) -o dist/$(APP)_$${p%/*}_$${p#*/} ./cmd/$(APP) || exit 1; \
	done
	cd dist && shasum -a 256 $(APP)_* > checksums.txt
run:
	$(GO) run $(LDFLAGS) cmd/$(APP)/*.go
test:
	$(GO) test -v ./...
