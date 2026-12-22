# Changelog

All notable changes to **askify** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- **Core Review Desk & CLI/MCP Control Plane**:
  - Single-binary pure-Go `askify serve` (embedded React SPA, SQLite WAL + FTS5, HTTP API, SSE bus, Streamable HTTP `/mcp` + stdio bridge).
  - CLI workflows: `ask`, `push`, `notify`, `wait`, `collect`, `artifact`, `workspace`, `task-source`, `guide`, and `healthcheck`.
  - Five comparison views (Grid Gallery, Flip, Vertical Snap, Horizontal Gallery, 1v1 PK with interactive Wipe slider) and heterogeneous previews (Images, multi-viewport HTML prototypes, Markdown with KaTeX/Mermaid, Code, PDF, CSV/TSV/XLSX, DOCX/PPTX).
  - Reference-first local file proxy with allowlist + symlink escape protection, plus local blob deduplication and S3/RustFS/OSS presigned direct upload.
- **Unified Artifact Library & Visual Annotation**:
  - Dedicated Artifact Library with type/project/task filters, cross-item comparison workbench, hybrid auto-load gallery + server-paginated detail table, and `100vw x 100vh` true fullscreen preview with native Fullscreen API.
  - Interactive image bounding-box annotations (`1/2/3` numbered boxes) with structured coordinate feedback and composited annotated PNG upload.
- **Desktop Client (Wails v3.1.0)**:
  - Standalone `desktop/` Go module sharing 100% of the same frontend via a pure-Go loopback gateway (`internal/desktop/`).
  - System tray, native OS notifications, frameless AlwaysOnTop quick-reply popup, multi-device exclusive popup routing, lock-screen auto-mute, content-addressed SHA-256 LRU disk cache (with HTTP `Range` 206), and background self-updater.
  - Configurable desktop window routing & GPU-composited entrance motion (large-window target, smart simple/rich split policy, interrupt mode, tray/center/none animation, 3 one-click presets, and live preview in Settings).
- **Multi-Source Task & Roadmap Board**:
  - Read-only local workspace tracking (FernFlow / Trellis) with hash-based incremental sync, plus external Issue aggregation for GitLab, GitHub, Gitea, and Forgejo.
  - Built-in writable projects, tasks, roadmaps, and milestones alongside Task ↔ Ask ↔ Artifact version binding.
- **Themes, Bilingual UI & Open-Source Tooling**:
  - `sepia` (warm paper), `sheet` (crisp light), and `darkroom` (low-glare dark) themes with typography controls and anti-flash desktop startup.
  - English (`en`) and Simplified Chinese (`zh-CN`) UI with automated key/placeholder parity checks.
  - Cross-platform GitHub Release workflow, CI desktop cross-build gate, `compose.example.yml`, and offline `scripts/demo.sh`.
