# Contributing to askify

Thank you for your interest in contributing to **askify**!

## Development Prerequisites

- **Go** `1.26+` (pure Go, zero CGO for the server & CLI)
- **Node.js** `24+` and **pnpm** `10+` (for `web/`)
- Optional quality tools:
  - [`golangci-lint`](https://golangci-lint.run/) v2 (Go formatting & lint)
  - [`betterleaks`](https://github.com/betterleaks/betterleaks) v2 (`2.0.3+`, secret scanning in pre-commit hooks)

## Repository Layout

- `cmd/askify/` — Single-binary CLI & server entrypoint (`serve`, `ask`, `push`, `notify`, `wait`, `collect`, `artifact`, `workspace`, `task-source`, `mcp`).
- `internal/` — Core domain state machine (`core`), storage (`blob`), content-addressed cache (`cache`), pure-Go desktop runtime (`desktop`), read-only adapters (`adapters`), and HTTP/SSE/MCP server (`server`).
- `web/` — React + TypeScript + Vite SPA embedded into the Go binary via `web/embed.go`.
- `desktop/` — Standalone Wails v3.1.0 desktop shell Go module (`desktop/go.mod`), isolated from the root module.

## Architectural Guardrails

Please keep these core boundaries intact in every PR:

1. **Single control plane**: `askify serve` is the single source of truth for disk writes and state transitions.
2. **Zero desktop coupling in `web/`**: The frontend communicates exclusively over standard HTTP + SSE. Do not add Wails-specific JavaScript bindings so browser and desktop remain 100% identical.
3. **Isolated desktop module**: Keep Wails v3 and CGO confined to `desktop/go.mod`. Put cross-platform desktop runtime logic in pure Go under `internal/desktop/` so it stays testable via `go test -race ./...` in headless environments.
4. **Reference-first security**: Local file references must always be validated against the registered `item_id + asset_id` table, `filepath.Clean`, root allowlists, and symlink escape checks.
5. **Read-only external adapters**: Never write back to external issue trackers (GitLab, GitHub, Gitea, Forgejo) or external workspace schemas.
6. **Design system**: Follow [`DESIGN.md`](DESIGN.md) tokens, color restraint, and typography scales instead of hardcoding ad-hoc colors.

## Local Workflow

```bash
# Install frontend dependencies
cd web && pnpm install && cd ..

# Run backend in dev mode (serves embedded dist or pair with Vite dev server)
go run ./cmd/askify serve

# In another terminal, run Vite HMR dev server (proxies API & SSE to :4173)
cd web && pnpm dev
```

### Enable Local Git Hooks (Optional)

```bash
git config core.hooksPath .githooks
```

## Testing & Quality Checks

Before opening a pull request, run the full local QA suite:

```bash
make qa             # Go format/lint + Web Biome/typecheck/Vitest + Go race tests
make desktop-check  # Verify desktop/go.mod and zero-CGO Windows cross-compilation
```

### Test Focus

- **Go**: Cover state transitions, path-whitelist security checks, SSE broadcasting, auth middleware, HTTP/MCP handlers, and adapter parsing with `go test -race ./...`.
- **Frontend**: Focus Vitest tests on pure utilities, state/routing logic, filters, and key interactive helpers rather than static CSS or layout snapshots.

## Contributing Translations (i18n)

`askify` supports English (`en`, fallback) and Simplified Chinese (`zh-CN`). To add a locale:

1. Copy `web/src/i18n/locales/en.json` to `web/src/i18n/locales/<locale>.json` and translate the values while preserving every `{{placeholder}}` token.
2. Register the locale in `web/src/i18n/index.ts`.
3. Run `cd web && pnpm test && pnpm typecheck` — the i18n parity test automatically verifies key completeness and placeholder consistency.

## Submitting Pull Requests

- Keep PRs focused on a single feature, fix, or improvement.
- Describe the motivation, user-facing impact, and verification commands run.
- Never commit private hostnames, LAN IP addresses, personal absolute paths, or credentials.
