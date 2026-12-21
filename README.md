# askify

**English** | [简体中文](README.zh-CN.md)

**A standalone human-in-the-loop review desk and centralized notification hub for multi-agent coding workflows (CLI: `askify`).**

Give coding agents running across multiple terminals and machines (Claude Code, Codex, OpenCode, and more) a single human-first **visual comparison & decision desk**, a **non-intrusive yet impossible-to-miss desktop notification hub**, and **eye-friendly long-form reading** with bilingual (`en` / `zh-CN`) UI support.

> Single Go binary · Zero CGO · Agent-agnostic · Web + Wails v3 Desktop share 100% of the same frontend · [MIT License](LICENSE)

---

## Why askify?

When you run multiple coding agents in parallel across terminals or remote machines, the real bottleneck is rarely code generation—it is **the last mile of human handoff and visual sign-off**:

- **Hard to compare visual & interactive output**: Before/after screenshots, multiple UI drafts, and interactive HTML prototypes scatter across directories and temp ports without a structured way to send precise feedback back to the agent.
- **Terminal prompts get buried, while one-way notifications lack action**: Agents block silently in background terminals waiting for decisions, whereas plain OS notifications disappear without a clearable inbox.
- **Terminal walls of text cause eye strain**: Reviewing long architecture specs and Markdown plans on high-contrast dark terminals for hours is exhausting.
- **Constant context switching**: Jumping back into terminals to remember what an agent was doing breaks flow.

`askify` brings **structured Ask cards**, **side-by-side / wipe visual comparison**, **AlwaysOnTop desktop quick-reply popups**, **an Artifact Library**, and **a read-only multi-source Task & Roadmap board** into one calm workspace.

---

## Core Highlights

### 1. Visual Comparison & Interactive Review UI
- **5 comparison modes**: Grid Gallery (2/3 columns), Flip, Vertical Snap, Horizontal Gallery, and 1v1 PK with **interactive Wipe slider** (`←/→` to navigate, `1–5` to switch views).
- **Rich heterogeneous previews**: Images (with zoom/pan/1:1/rotate/backdrop lightbox), multi-viewport HTML prototypes (`Full` / `1280` / `820` / `390`), Markdown (GFM, KaTeX math, Mermaid diagrams via Pele), Code syntax highlighting, PDF, CSV/TSV/XLSX tables, and lazy-loaded `.docx` / `.pptx` viewers.
- **Built-in conversation context**: Automatically displays recent agent conversation turns alongside the review card.

### 2. Centralized Notification Hub & Desktop Quick-Reply
- **Blocking queue vs. one-way notices**: Decisions use `askify ask` / `askify push --wait` in a clearable pending queue; progress alerts use `askify notify` without cluttering pending counts.
- **Wails v3 AlwaysOnTop popup overlay**: Frameless edge-positioned popup with 9-grid placement, keyboard quick-reply (`↑/↓` + `Enter`, `1–9`), multi-device exclusive popup routing, lock-screen auto-mute, and local DND controls.
- **Content-addressed local disk cache & self-updater**: SHA-256 LRU cache with HTTP `Range` (206) support and background desktop self-updates.

### 3. Eye-Friendly Themes & Bilingual UI (`en` / `zh-CN`)
- **Three built-in themes**: `sheet` (crisp light), `sepia` (warm paper for long reading), and `darkroom` (low-glare dark), with customizable accent colors, font scale, typography, and reading width.
- **Bilingual out of the box**: Instant English & Simplified Chinese switching in the top bar and Settings, synced across Web and desktop popups via `i18next` + `react-i18next`.

### 4. Agent-Agnostic Integration (CLI + MCP)
- **Zero framework lock-in**: Works with Claude Code, Codex, OpenCode, or custom scripts via CLI (`askify`), Streamable HTTP `/mcp`, or the lightweight discovery Skill in [`skills/askify/SKILL.md`](skills/askify/SKILL.md).
- **Proxy-safe segmented long-polling**: `askify ask` / `askify wait` uses 25-second segments with auto-reconnect to survive reverse proxies.
- **Multi-source Task & Roadmap Board (optional)**: Read-only sync for local FernFlow / Trellis workspaces plus GitLab, GitHub, Gitea, and Forgejo Issues, alongside built-in writable roadmaps and tasks.

---

## 5-Minute Quick Start

### 1. Build and start the server

```bash
# Build single binary with embedded React frontend (pure Go, zero CGO)
make build

# Start local control plane (default 127.0.0.1:4173, no auth required on loopback)
./askify serve

# Listen on LAN / Tailscale (auto-generates access token)
./askify serve --listen 0.0.0.0:4173
```

Open `http://127.0.0.1:4173` in your browser (or add `?embed=1` for frameless sidebar embedding and `?lang=en|zh-CN` to force UI language).

### 2. Try core CLI workflows

```bash
# 1) Ask a structured question (blocks until answered and returns JSON)
./askify ask "Which storage backend should we use?" \
  -o "s3:S3 / RustFS presigned direct upload (recommended)" \
  -o "local:Server local blobs directory" \
  --allow-text

# 2) Push before/after screenshots for side-by-side & wipe comparison
./askify push --title "Homepage visual fix" --before ./before.png --after ./after.png --wait

# 3) Push a static HTML prototype directory
./askify push --title "Checkout prototype" --file ./dist-preview --wait

# 4) Send a non-blocking notification
./askify notify "Build succeeded" -m "Desktop packages are ready" --level success --project askify
```

### 3. Connect your coding agent

```bash
./askify guide          # Print concise agent cheat-sheet
./askify guide snippet  # Print 2-line prompt snippet for AGENTS.md / CLAUDE.md
```

### 4. Build desktop clients (Wails v3.1.0)

```bash
# Windows x64 (pure Go cross-compilation, zero CGO)
make desktop-win
# Output: dist/askify-desktop-windows-amd64.exe

# macOS .app bundle (run on macOS)
make desktop-mac
# Output: desktop/build/bin/Askify.app
```

---

## Contributing Translations (i18n PR Guide)

`askify` ships with English (`en`, fallback) and Simplified Chinese (`zh-CN`). Adding a new locale (such as `zh-TW`, `ja`, `ko`, etc.) takes just 3 steps:

1. Copy [`web/src/i18n/locales/en.json`](web/src/i18n/locales/en.json) to `web/src/i18n/locales/<locale>.json` and translate the values while keeping all `{{placeholder}}` variable names intact.
2. Register the locale in [`web/src/i18n/index.ts`](web/src/i18n/index.ts) (`SUPPORTED_LOCALES`, `LOCALE_OPTIONS`, `normalizeLocale`, and `resources`).
3. Run `cd web && pnpm test && pnpm typecheck` — automated tests verify 100% key parity and placeholder consistency across all locales.

---

## Architecture Overview

```text
                ┌── WebUI (Browser / Wails v3 Desktop + Popup) ── HTTP + SSE ──┐
                │                                                              ▼
Scripts/Shell ──┴── CLI (ask / push / notify / wait / sync) ─── HTTP API ──▶ [ askify serve ]
                                                                               ▲
Coding Agents ───── MCP (/mcp Streamable HTTP + stdio bridge) ─────────────────┘
                                                                               │
                             SQLite WAL + FTS5 / Local Blobs or S3 Direct ◀────┘
```

## License

[MIT](LICENSE)
