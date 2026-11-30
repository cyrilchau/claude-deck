SHELL := /bin/bash
export GOTOOLCHAIN := local

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X main.version=$(VERSION)

.PHONY: dev build web run test lint check

web/node_modules: web/package.json web/package-lock.json
	cd web && npm ci
	@touch web/node_modules

dev: web/node_modules
	@trap 'kill 0' EXIT; \
	CLAUDE_DECK_DEV=1 go run -ldflags "$(LDFLAGS)" ./cmd/claude-deck serve & \
	(cd web && npm run dev) & \
	wait

# Vite builds to web/dist; copying keeps the committed dist/.gitkeep in place.
web: web/node_modules
	cd web && npm run build
	find internal/server/dist -mindepth 1 ! -name .gitkeep -delete
	cp -R web/dist/. internal/server/dist/

build: web
	go build -ldflags "$(LDFLAGS)" -o bin/claude-deck ./cmd/claude-deck

run: build
	./bin/claude-deck serve

test:
	go test ./...

lint: web/node_modules
	go vet ./...
	@out=$$(gofmt -l cmd internal); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi
	cd web && npm run lint && npm run typecheck

check: lint test build
