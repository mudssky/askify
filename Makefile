.PHONY: web-build build test test-go test-web clean

web-build:
	cd web && pnpm install --frozen-lockfile && pnpm build
	touch web/dist/.gitkeep

build: web-build
	CGO_ENABLED=0 go build -o abench ./cmd/abench

test-go:
	go test -race ./...

test-web:
	cd web && pnpm test

test: test-go test-web

clean:
	rm -f abench abench.exe
