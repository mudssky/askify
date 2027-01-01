.PHONY: web-build build desktop-win desktop-mac desktop-check test test-fast test-go test-go-fast test-web test-e2e screenshots fmt-check lint lint-go lint-web qa clean

VERSION ?= 0.7.22-dev
LINT_BASE_REV ?=

web-build:
	cd web && pnpm install --frozen-lockfile && pnpm build
	touch web/dist/.gitkeep

build: web-build
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=$(VERSION)" -o askify ./cmd/askify

desktop-win: web-build
	mkdir -p dist
	cd desktop && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -tags "production,nopostgres" -trimpath \
		-ldflags="-H windowsgui -s -w -X main.version=$(VERSION)" \
		-o ../dist/askify-desktop-windows-amd64.exe .

desktop-mac: web-build
	VERSION="$(VERSION)" bash desktop/scripts/build-macos-app.sh

desktop-check:
	mkdir -p web/dist && touch web/dist/.gitkeep
	cd desktop && go mod verify && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -tags "production,nopostgres" -trimpath -o /dev/null .

fmt-check:
	golangci-lint fmt --diff

lint-go:
	@if [ -n "$(LINT_BASE_REV)" ]; then \
		golangci-lint run --new-from-rev=$(LINT_BASE_REV) ./...; \
	else \
		golangci-lint run ./...; \
	fi

lint-web:
	cd web && pnpm lint && pnpm typecheck

lint: fmt-check lint-go lint-web

test-go-fast:
	go test -count=1 ./...

test-go:
	go test -race ./...

test-web:
	cd web && pnpm test

test-e2e:
	cd web && ASKIFY_E2E_REBUILD_WEB=1 pnpm test:e2e

screenshots:
	bash scripts/capture-screenshots.sh

test-fast: test-go-fast test-web

test: test-go test-web

qa: fmt-check lint-go lint-web test

clean:
	rm -f askify askify.exe
	rm -rf dist desktop/build/bin
