SHELL := /bin/bash
export GOTOOLCHAIN := local

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X main.version=$(VERSION)

.PHONY: dev build web run test lint check app install-app install-tmux-host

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

APP := build/Claude Deck.app
APP_VERSION := $(shell git describe --tags --always 2>/dev/null || echo 0)

# Self-contained bundle: the launcher runs the bundled binary's `open`.
app: build
	rm -rf "$(APP)" build/AppIcon.iconset
	mkdir -p "$(APP)/Contents/MacOS" "$(APP)/Contents/Resources" build/AppIcon.iconset
	cp bin/claude-deck "$(APP)/Contents/Resources/claude-deck"
	printf '#!/bin/sh\nexec "$$(dirname "$$0")/../Resources/claude-deck" open\n' > "$(APP)/Contents/MacOS/claude-deck-launcher"
	chmod 755 "$(APP)/Contents/MacOS/claude-deck-launcher"
	go run ./tools/icon -o build/icon-1024.png
	for s in 16 32 128 256 512; do \
		sips -z $$s $$s build/icon-1024.png --out build/AppIcon.iconset/icon_$${s}x$${s}.png >/dev/null; \
		sips -z $$((s*2)) $$((s*2)) build/icon-1024.png --out build/AppIcon.iconset/icon_$${s}x$${s}@2x.png >/dev/null; \
	done
	iconutil -c icns build/AppIcon.iconset -o "$(APP)/Contents/Resources/AppIcon.icns"
	sed 's/@VERSION@/$(APP_VERSION)/' tools/app/Info.plist.in > "$(APP)/Contents/Info.plist"
	plutil -lint "$(APP)/Contents/Info.plist"

install-app: app
	mkdir -p "$(HOME)/Applications"
	rm -rf "$(HOME)/Applications/Claude Deck.app"
	cp -R "$(APP)" "$(HOME)/Applications/Claude Deck.app"
	@echo "installed $(HOME)/Applications/Claude Deck.app"

# Separate from install-app: rebuilding the tmux host can drop its Documents permission, so it only rebuilds when its script changed.
install-tmux-host:
	sh tools/tmuxhost/install.sh
