.PHONY: web-build build desktop-win desktop-mac test test-go test-web fmt-check lint lint-go lint-web qa clean

VERSION ?= 0.2.0-dev
LINT_BASE_REV ?=

web-build:
	cd web && pnpm install --frozen-lockfile && pnpm build
	touch web/dist/.gitkeep

build: web-build
	CGO_ENABLED=0 go build -o abench ./cmd/abench

desktop-win: web-build
	mkdir -p dist
	cd desktop && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -tags production -trimpath \
		-ldflags="-H windowsgui -s -w -X main.version=$(VERSION)" \
		-o ../dist/agent-bench-desktop-windows-amd64.exe .

desktop-mac: web-build
	bash desktop/scripts/build-macos-app.sh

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

test-go:
	go test -race ./...

test-web:
	cd web && pnpm test

test: test-go test-web

qa: fmt-check lint-go lint-web test

clean:
	rm -f abench abench.exe
	rm -rf dist desktop/build/bin
