# askify

**English** | [简体中文](README.zh-CN.md) · [Website & Interactive Demo](https://mudssky.github.io/askify/) · [Product Video (2 min)](https://mudssky.github.io/askify/#video-tour)

**A standalone human-in-the-loop review desk and centralized Ask/notification hub for multi-agent AI workflows (CLI: `askify`).**

Give AI agents running across terminals, desktops, or remote servers (Claude Code, Codex, OpenCode, or any MCP/CLI-enabled agent) a single human-first **visual comparison & decision desk**, a **non-intrusive desktop quick-reply hub**, and **eye-friendly long-form reading** with bilingual (`en` / `zh-CN`) UI support.

Built for software engineers and anyone running multiple AI agents in parallel who wants one calm place to answer agent questions, compare drafts, and sign off on visual output.

> Single Go binary · Zero CGO · Agent-agnostic · Web + Wails v3 Desktop share 100% of the same frontend · [MIT License](LICENSE)

<p align="center">
  <img src="site/public/screenshots/workbench-compare-sepia.png" alt="Askify Before/After visual comparison workbench in warm paper mode" width="920" />
</p>

> **Bilingual Product Video (2 min)**: [Watch Online (EN / 中文)](https://mudssky.github.io/askify/#video-tour) · [Download MP4 (720p EN, 5.0 MB)](https://github.com/mudssky/askify/releases/download/v0.7.13/askify-intro-en-720p.mp4) · [下载中文 MP4 (720p, 4.8 MB)](https://github.com/mudssky/askify/releases/download/v0.7.13/askify-intro-zh-720p.mp4)

<details>
<summary>More real screenshots (Darkroom theme, HTML Prototype Sandbox, Unified Artifact Library)</summary>

| Darkroom Low-Glare Mode | Interactive HTML Prototype Sandbox |
| --- | --- |
| ![Askify Darkroom Mode](site/public/screenshots/workbench-compare-darkroom.png) | ![Askify HTML Prototype Sandbox](site/public/screenshots/workbench-prototype-sepia.png) |

![Askify Unified Artifact Library](site/public/screenshots/artifacts-library-sepia.png)

</details>

---

## Which Package Should I Download?

`askify` publishes two complementary artifacts under the same version on every release, plus a multi-arch Docker image:

| Artifact | Role | Best For |
| --- | --- | --- |
| **Askify Desktop** (`Askify-<ver>-windows-amd64-setup.exe` / `askify-desktop-windows-amd64-portable.zip` / `askify-desktop-darwin-arm64.app.tar.gz`) | System tray + AlwaysOnTop quick-reply popup + built-in local server | Your daily Windows / macOS computer (works standalone out of the box, or connects to a remote `askify serve` hub) |
| **`askify` CLI & Server** (`npm i -g @mudssky/askify` or `askify_<ver>_<os>_<arch>.tar.gz` / `.zip`) | Terminal CLI (`ask` / `push` / `notify` / `wait` / `mcp`) + headless server (`serve`) | Every machine running AI agents (local, WSL, remote Linux servers — supports Linux/macOS/Windows on amd64 & arm64, zero `postinstall` scripts) |
| **Docker Image** (`ghcr.io/mudssky/askify`, `linux/amd64` + `linux/arm64`) | Self-hosted central control plane | Always-on LAN / Tailscale / NAS / cloud hub via [`compose.example.yml`](compose.example.yml) |

---

## Why askify?

When you run multiple AI agents in parallel across windows or machines, the real bottleneck is rarely generation speed—it is **the last mile of human handoff and visual sign-off**:

- **Hard to compare visual & interactive output**: Before/after screenshots, multiple UI or design drafts, and interactive HTML prototypes scatter across directories without a structured way to send precise feedback back to the agent.
- **Prompts get buried, while one-way notifications lack action**: Agents block silently waiting for decisions, whereas plain OS notifications disappear without a clearable inbox.
- **High-contrast terminal walls of text cause eye strain**: Reviewing long plans, specs, and Markdown reports in dense terminal windows for hours is exhausting.
- **Constant context switching**: Jumping back across sessions to remember what each agent was asking breaks flow.

`askify` brings **structured Ask cards**, **side-by-side / wipe visual comparison**, **image bounding-box annotations**, **configurable AlwaysOnTop desktop routing & popups**, **a unified Artifact Library**, and **a multi-source Task & Roadmap board** into one calm workspace.

---

## Core Highlights

### 1. Visual Comparison, Image Annotations, Micro-App Bridge & Unified Artifacts
- **5 comparison modes**: Grid Gallery (2/3 columns), Flip, Vertical Snap, Horizontal Gallery, and 1v1 PK with **interactive Wipe slider** (`←/→` to navigate, `1–5` to switch views).
- **Bounding-box image annotations**: Draw numbered boxes (`1 / 2 / 3`) directly on screenshots to send structured coordinates and composited annotated PNGs back to your agent.
- **Interactive Micro-App Bridge (`window.askify.submit`)**: Sandboxed HTML prototypes receive live `--askify-*` theme CSS variables and submit structured JSON payloads directly back to blocked `askify push --wait` agents (with automatic secret redaction and one-click save to pinned Micro-Tools).
- **Rich heterogeneous previews & true fullscreen**: Images (zoom/pan/1:1/rotate/backdrop lightbox), multi-viewport HTML prototypes (`Full` / `1280` / `820` / `390`), `100vw × 100vh` true fullscreen preview with native Fullscreen API, Markdown (GFM, KaTeX math, Mermaid diagrams), Code syntax highlighting, PDF, CSV/TSV/XLSX tables, and lazy-loaded `.docx` / `.pptx` viewers.
- **Unified Artifact Library**: Centralized gallery (auto-loading stream) and detail table (server-paginated) with virtual folders, archive downloads, cross-instance copy (`askify artifact copy --to <profile>`), cross-item comparison, and one-click jump back to the originating Ask.
- **Built-in conversation context**: Automatically displays recent agent conversation turns alongside the review card.

### 2. Centralized Notification Hub, Public Share Links & Desktop Window Routing
- **Blocking queue vs. one-way notices**: Decisions use `askify ask` / `askify push --wait` in a clearable pending queue; progress alerts use `askify notify` (plus inbound webhooks & Windows WinRT notification capture) without cluttering pending counts.
- **Public Shareable Voting & Sign-off Links (`/s/{code}`)**: Physically isolated from control-plane auth, supporting interactive group polls, one-time delegated sign-off that wakes the waiting agent directly, optional passcodes/QR codes, and read-only sharing for artifacts and timelines.
- **Smart window routing & GPU entrance motion (Wails v3)**: Automatically route short text-only questions to a compact AlwaysOnTop quick-reply popup (`↑/↓` + `Enter`, `1–9`) while opening rich prototypes/comparisons directly in a maximized desktop window or browser tab, with tray-anchored GPU entrance animations and 3 one-click presets in Settings.
- **Multi-device harmony**: Exclusive multi-device popup routing, lock-screen auto-mute, local DND controls, Windows/macOS launch-at-login autostart, SHA-256 LRU local disk cache (HTTP `Range` 206), and background desktop self-updates.

### 3. Eye-Friendly Themes & Bilingual UI (`en` / `zh-CN`)
- **Three built-in themes**: `sepia` (warm paper for long reading), `sheet` (crisp light), and `darkroom` (low-glare dark), with customizable accent colors, font scale, typography, reading width, and anti-flash desktop startup.
- **Bilingual out of the box**: Instant English & Simplified Chinese switching synced across Web and desktop popups via `i18next` + `react-i18next`.

### 4. Agent-Agnostic Integration (CLI + MCP), Local Observability & Task/Roadmap Board
- **Zero framework lock-in**: Works with Claude Code, Codex, OpenCode, or custom scripts via CLI (`askify`), Streamable HTTP `/mcp` (plus stdio bridge), or offline embedded skills (`askify skill install`).
- **Proxy-safe segmented long-polling**: `askify ask` / `askify wait` uses 25-second segments with auto-reconnect to survive reverse proxies.
- **Zero-content local telemetry & append-only audit logs**: Optional local-only Agent CLI/MCP metrics (with configurable retention `7–365d` or `0` = never prune, and `ASKIFY_TELEMETRY=0` opt-out) plus append-only sensitive-action audit logs in **Settings → Observability & Audit Console** (`/observability`).
- **Multi-source Task & Roadmap Board (optional)**: Read-only sync for local FernFlow / Trellis workspaces plus GitLab, GitHub, Gitea, and Forgejo Issues, alongside built-in writable roadmaps, milestones, and Task ↔ Ask ↔ Artifact version binding.

---

## 5-Minute Quick Start

### Option A: Install CLI via Homebrew, Scoop, npm, Prebuilt Binary, or Source

```bash
# Homebrew (macOS / Linux)
brew install mudssky/tap/askify

# Scoop (Windows PowerShell)
scoop bucket add mudssky https://github.com/mudssky/scoop-bucket
scoop install mudssky/askify

# npm (downloads only the prebuilt Go binary for your OS/arch; zero postinstall scripts)
npm i -g @mudssky/askify

# Or download the prebuilt single binary directly from GitHub Releases
# https://github.com/mudssky/askify/releases/latest
curl -fsSL https://github.com/mudssky/askify/releases/download/v0.7.22/askify_0.7.22_linux_amd64.tar.gz | tar -xz
sudo mv askify /usr/local/bin/

# Or build single binary from source (pure Go, zero CGO)
make build

# Start local control plane (default 127.0.0.1:4173, no auth required on loopback)
askify serve

# Listen on LAN / Tailscale (opens first-run Single vs. Multi-User setup wizard in browser)
askify serve --listen 0.0.0.0:4173
```

Open `http://127.0.0.1:4173` in your browser (add `?embed=1` for frameless sidebar embedding or `?lang=en|zh-CN` to force UI language).

### Option B: Run with Docker / GHCR

```bash
# Pull the official multi-arch image (linux/amd64 + linux/arm64)
docker pull ghcr.io/mudssky/askify:latest

# Or deploy via Docker Compose
cp compose.example.yml compose.yml
docker compose up -d
```

### Self-Hosting Modes, Database Backends & Multi-Instance Mixing

When a fresh self-hosted instance listens on `0.0.0.0` without `ASKIFY_AUTH_MODE` or `ASKIFY_TOKEN` pinned via environment variables, opening the Web UI shows a **one-time first-run mode wizard** and saves your choice into `/data/config.json`. Localhost (`127.0.0.1`) and Desktop standalone Local mode always skip the wizard for zero-config startup.

| Dimension | Single-User Mode (`single`) | Multi-User Team Mode (`multi-user`) |
| --- | --- | --- |
| **Best For** | Personal workstation or private single-owner hub | Shared team / company control plane |
| **Auth & Isolation** | Loopback no-auth or single `ASKIFY_TOKEN`; no sign-in page or member admin UI | Argon2id accounts, invite links, batch user import, and optional DingTalk OAuth 2.0; strict per-user isolation for items, notices, artifacts, and built-in workspaces while `/s/{code}` public share links remain anonymous |
| **How to Enable** | Pick "Single-User" in first-run wizard, or set `ASKIFY_AUTH_MODE=single` / `ASKIFY_TOKEN` | Pick "Multi-User" in first-run wizard to create the first admin, or set `ASKIFY_AUTH_MODE=multi-user` (see [`docs/deploy-multi-user-dingtalk.md`](docs/deploy-multi-user-dingtalk.md)) |

- **Dual Database Backends (Zero CGO · Embedded `goose/v3` Migrations)**:
  - **SQLite** (default, `modernc.org/sqlite`, WAL + FTS5): single-file zero external dependencies;
  - **PostgreSQL** (`pgx/v5/stdlib` + `sqlc`, native `JSONB` / `TIMESTAMPTZ` / `tsvector` GIN full-text index): set `ASKIFY_DB_DRIVER=postgres` and `ASKIFY_DATABASE_URL`; migrations apply automatically on startup. Existing SQLite instances can migrate all 24 tables atomically via `askify db migrate-to-postgres --dry-run` / `--mode empty`.
- **Mixing Single-User, Multi-User & Local Instances on Desktop & CLI**:
  - Desktop and CLI share named profiles in `~/.config/askify/config.json`, allowing one-click switching between **Local standalone mode**, a **personal single-user hub**, and a **team multi-user hub**;
  - Adding a remote profile in Desktop automatically probes the server's `auth_mode`: single-user servers accept an access token, while multi-user servers support direct **username/password sign-in** or **DingTalk OAuth** to mint and store a device Personal Access Token (`askify_pat_...`). For CLI, run `askify profile add work --server <url> --token <pat> --use`.

### Try the 3-Minute Offline Demo

With `./askify serve` running locally, push 4 self-contained showcase items (a structured Ask, a Before/After SVG comparison, an interactive HTML prototype, and a Notify alert):

```bash
./scripts/demo.sh
```

### Core CLI Workflows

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

### Connect Your AI Agent & Built-in Skills

`askify` embeds two official offline Agent Skills directly inside the CLI binary—installable in one command across Claude Code, Codex, OpenCode, and other compatible hosts (`askify skill list` / `askify skill install`):

| Skill | Tier | Purpose |
| --- | --- | --- |
| **`askify`** ([`skills/askify/SKILL.md`](skills/askify/SKILL.md)) | Core (default) | Ultra-thin HITL discovery skill—teaches agents when to route questions, visual comparisons, interactive micro-apps, or shareable sign-off links to `askify` without bloating context; pulls exact syntax on demand via `askify guide`. |
| **`askify-explainer`** ([`skills/askify-explainer/SKILL.md`](skills/askify-explainer/SKILL.md)) | Optional | Zero-CDN single-file interactive HTML visual explainer generator—produces figure-first SVG architecture diagrams with bidirectional linked-hover highlighting, interactive steppers, and `sepia` / `sheet` / `darkroom` theme sync. |

```bash
askify skill install          # Install core askify skill offline
askify skill install --all    # Also install askify-explainer visual explainer skill
askify guide                  # Print concise agent cheat-sheet
askify guide snippet          # Print 2-line prompt snippet for AGENTS.md / CLAUDE.md
```

**Live interactive architecture explainer generated by `askify-explainer`** (click the preview below to open the live interactive HTML page—hover SVG nodes, click cards, and step through the 6-step wakeup flow):

<p align="center">
  <a href="https://mudssky.github.io/askify/demos/askify-architecture-explainer.html">
    <img src="site/public/screenshots/explainer-architecture-sepia.png" alt="Interactive Askify architecture explainer generated by askify-explainer skill" width="920" />
  </a>
</p>

### Build Desktop Clients (Wails v3.1.0)

```bash
# Windows x64 (pure Go cross-compilation, zero CGO)
make desktop-win
# Output: dist/askify-desktop-windows-amd64.exe

# macOS .app bundle (run on macOS)
make desktop-mac
# Output: desktop/build/bin/Askify.app
```

---

## Architecture Overview

```text
                ┌── WebUI (Browser / Wails v3 Desktop + Popup) ── HTTP + SSE ──┐
                │                                                              ▼
Scripts/Shell ──┴── CLI (ask / push / notify / wait / sync) ─── HTTP API ──▶ [ askify serve ]
                                                                               ▲
AI Agents ───────── MCP (/mcp Streamable HTTP + stdio bridge) ─────────────────┘
                                                                               │
                     SQLite (WAL+FTS5) / PostgreSQL (pgx+goose) + Local/S3 Blobs ◀───┘
```

---

## Contributing, Security & Changelog

- **Contributing & i18n Guide**: See [`CONTRIBUTING.md`](CONTRIBUTING.md) (`make qa` + `make desktop-check` + automated i18n parity tests).
- **Security Policy**: See [`SECURITY.md`](SECURITY.md) for private vulnerability reporting and our security model.
- **Changelog**: See [`CHANGELOG.md`](CHANGELOG.md).

## License

[MIT](LICENSE)
