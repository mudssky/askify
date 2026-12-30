# Changelog

All notable changes to **askify** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.7.22] - 2026-12-30

### Fixed

- **Ask replies (web and desktop popup)**: Empty replies can no longer be sent with a keyboard shortcut. If only some questions are answered, Askify lists the missing questions and asks for confirmation before sending. Returning to the first unanswered question preserves existing answers.
- Non-blank notes, attachments and annotations count as answers even without a selected option. The popup now updates progress while you type.

## [0.7.21] - 2026-12-30

### Changed

- **Windows Desktop Dual-Track Packaging (`release`, `desktop`)**:
  - Added a per-user NSIS installer script (`desktop/installer/windows/askify-desktop.nsi`) with `SetCompressor /SOLID lzma`, Start Menu/Desktop shortcuts, and Add/Remove Programs registration (`Askify-0.7.21-windows-amd64-setup.exe`).
  - Standardized the no-install Windows portable & fast-updater archive to `askify-desktop-windows-amd64-portable.zip` (Deflate `-9`) and stopped publishing the uncompressed raw `.exe` asset.
  - Updated `internal/desktop/updater.go` to prefer `askify-desktop-windows-<arch>-portable.zip` while retaining backwards-compatible fallback to legacy `.zip` and `.exe` assets.

## [0.7.20] - 2026-12-30

### Added

- **Roadmap Active-First Sorting & Completed Filter (`web`)**:
  - Added active-first sorting (`in_progress > planning > completed`) for roadmaps while preserving milestone version ordering inside each roadmap.
  - Folded fully completed roadmaps into a collapsible bottom section in the outline view and collapsed completed early milestones inside active roadmaps to keep focus on in-progress releases.
  - Added a persisted "Hide completed" toolbar toggle (`askify:roadmap:hide-completed`) covering both completed roadmaps and completed milestones, while treating empty draft roadmaps as incomplete.

### Fixed

- **Trellis Reuse Roadmap Discovery (`workspace`)**:
  - Updated `discoverRoadmapCandidates` (`internal/adapters/workspace/roadmaps.go`) to scan both `.fernflow/roadmaps/<slug>` and `.trellis/roadmaps/<slug>` (preferring `.fernflow` on slug collision), fixing missing roadmap sync for FernFlow `trellis: reuse` repositories.

## [0.7.19] - 2026-12-29

### Upgrade note

- **Multi-user instances:** Older public links without persisted ownership are no longer served. Recreate affected links from the original owner's account. Single-user links are unaffected.

### Fixed

- Enforced owner checks for HTTP and MCP receipt collection, MCP replies and escalation, artifact downloads, and share creation and management. Artifact details now resolve beyond the first 500 entries.
- Bound votes to the shared item. One-time signoff, link locking, and delegated decisions now commit together. Concurrent visits preserve revocation, and visitors can finish the last permitted visit within 15 minutes.
- Made batch receipt collection transactional, retried transient timeout writes, repaired interrupted local blob uploads, and prevented stale snapshots from overwriting newer content.
- Fixed missed alerts after desktop account switches, per-user quiet-hours digests, cache eviction after reads, and deleted task sources reappearing after an in-flight sync.

### Performance

- Reused stored artifact metadata, deduplicated missing metadata lookups, and added bounded concurrency and a short-lived S3 metadata cache.

## [0.7.18] - 2026-12-27

### Added

- **FernFlow Archived Outcome Mapping & Archive Outcome Filter (`workspace`, `web`)**:
  - Updated local workspace task ingestion (`internal/adapters/workspace/tasks.go`) to read `meta.fernflow.resolution` for archived tasks and map `deferred`, `cancelled`, and `superseded` outcomes to their corresponding task statuses without adding extra columns to the active 4-column kanban board.
  - Added quick outcome filter pills (`All outcomes` / `Completed` / `Deferred` / `Cancelled` / `Superseded`) alongside the month selector in the Archived Tasks view, with neutral badges, synced EN/ZH i18n, and Go + Vitest unit coverage.

## [0.7.17] - 2026-12-27

### Fixed

- **Desktop Setup Page Background Memory Mode & Settings Search Parity (`desktop`, `web`)**:
  - Added the **Background Memory Mode** configuration section to the built-in desktop setup page (`/_desktop/setup`), supporting all 4 modes (`keep`, `idle`, `aggressive`, `browser_only`), idle release duration selection (2/5/15/30 min plus custom values), popup auto-release toggle, and immediate idle memory release (`POST /_desktop/api/memory/release`).
  - Aligned the main Settings page section label (`sec-desktop-memory`), description, and EN/ZH search keywords with the desktop tray submenu so queries such as `后台内存模式` and `极简浏览器` / `browser_only` directly match the Background Memory section.

## [0.7.16] - 2026-12-27

### Added

- **Compressed Windows Desktop `.zip` Release & Zip-First Self-Updater (`desktop`, `release`)**:
  - Updated the Windows desktop release workflow to publish `askify-desktop-windows-amd64.zip` (~12–13 MB, saving ~60% download bandwidth vs. the raw ~31 MB binary) alongside the existing raw `askify-desktop-windows-amd64.exe` (preserving backwards compatibility with older self-updaters and direct-run users), with both assets covered by `SHA256SUMS.txt`.
  - Updated the desktop self-updater (`internal/desktop/updater.go`) to prefer `askify-desktop-windows-<arch>.zip` on Windows, verify its SHA-256 checksum, safely extract the `.exe` using Go stdlib `archive/zip` (with path-traversal filtering, zip-bomb limit, minimum-size and PE `MZ` header checks, plus SemVer comparison to prevent archive-hash update loops), and seamlessly fall back to `.exe` when a release has no `.zip` asset.

## [0.7.15] - 2026-12-27

### Added

- **Zero-WebView Browser-Only Memory Mode & Tray Switcher (`desktop`, `web`)**:
  - Added a 4th background memory mode `browser_only` (pure-Go tray + native OS notifications, ~15–25 MB resident, never spawns main or popup WebViews; all tray clicks, settings, and OS notification clicks open directly in the system default browser with `/?item=<id>`).
  - Added a 4-option **Background Memory Mode** submenu (`Keep Warm` / `Release on Idle` / `Release on Close` / `Browser Only (0 WebView)`) directly to both the Windows native custom-drawn tray menu and the macOS/Linux tray menu, with synced EN/ZH i18n.
- **PWA Single-Window Reuse & Web-Only Browser Notifications (`web`, `server`)**:
  - Added `manifest.webmanifest` with `launch_handler: { client_mode: ["focus-existing", "auto"] }` (served on public routes) and a `window.launchQueue` consumer so Chrome/Edge installed PWAs focus the existing window instead of opening duplicate tabs.
  - Added a **Browser Notifications** toggle in Settings (`web/src/lib/web-notify.ts`) using the standard Web Notification API so pure-WebUI users without the desktop shell still receive background alerts that focus the original tab on click.
- **Independent One-Way Notice Delivery Channel (`desktop`, `web`)**:
  - Added `notice_channel` (`native` default / `custom` / `both` / `off`) for one-way `askify notify` & Webhook notices, defaulting to low-overhead native OS notifications while keeping interactive `ask` review popups completely unaffected.

### Fixed

- **Windows Frameless Window Edge & Corner Resizing (`desktop`, `web`)**:
  - Bridged all 8 resize directions (`resize:n-resize` through `resize:nw-resize`) through `/_desktop/api/main/window` to Wails v3 `wails:resize:*` and mounted transparent 5px edge / 12px corner resize hit zones (`DesktopResizeEdges`) for non-maximised Windows/Linux frameless windows.

## [0.7.14] - 2026-12-26

### Added

- **Bilingual Product Video Showcase (`site`, `README`)**:
  - Embedded bilingual EN/ZH 2-minute product promo video (`PV-011`) with WebVTT captions, posters, and showcase theater section on the official site and READMEs.

### Fixed

- **Queue-Clear & Celebration Effect Audio Playback Reliability (`web`)**:
  - Added pure-JS zero-dependency 16-bit PCM WAV synthesis and caching (`renderTonesToWavDataUrl`) in `web/src/lib/sound.ts`, playing built-in cues via reference-managed `HTMLAudioElement` first to bypass macOS WKWebView `AudioContext` suspension/interruption/frozen-clock stalls after window hide, sleep, or audio route switches.
  - Hardened the Web Audio fallback path (eliminated duplicate `resume()` calls, added 350ms `resume()` timeout with automatic rebuild across `suspended`/`interrupted`/rejected states, frozen `currentTime` clock detection, and per-context `DynamicsCompressorNode` reuse) and protected custom uploaded audio playback against premature WebKit GC with automatic built-in fallback on `error`/`play()` failure.
  - Wired the Appearance Settings celebration preview button (`AppearancePreview`) to play the matching `clear` celebration sound variant alongside the visual effect.

## [0.7.13] - 2026-12-26

### Added

- **Workspace Telemetry Agent Feedback Resolution Status & Open-First Prioritization (`internal/adapters/workspace`, `web`)**:
  - Updated `internal/adapters/workspace` (`TelemetryFeedbackItem`, `TelemetryReport`, `computeTelemetryReport`) to fold FernFlow `feedback resolve` status events chronologically across all history (`open` / `resolved` / `wontfix`, including reopening back to `open`), surfacing `status`, `resolved_at`, `resolution_note`, and `feedback_open_count` while keeping open feedback prioritized ahead of handled entries before the 50-item cap.
  - Enhanced `WorkspaceTelemetryTab` with `All / Open / Handled` status filter pills, open/handled KPI breakdown, status badges, short `#event_id` references, visually subdued styling + resolution note footer for handled items, and raw event drill-down rendering for `feedback resolve` events.

## [0.7.12] - 2026-12-26

### Added

- **Interactive Explainer Offline Source Drawer (`skills/askify-explainer`)**:
  - Added `--root <repo-root>` support to `build_explainer.py` to safely extract and pre-inline referenced source code ranges (`data-code-src="rel/path:start-end"` and matching `.ex-code-ref` badges) into self-contained offline HTML explainers, paired with a slide-out source viewer drawer (line highlighting, copy button, and `Esc` / `←` / `→` keyboard navigation).

### Changed

- **Layered Configuration Engine Migration to `knadh/koanf/v2` (`internal/core`, `cmd/askify`, `internal/desktop`, `desktop`)**:
  - Replaced 450+ lines of hand-written `merge*` and `apply*EnvOverrides` boilerplate with a stateless 5-layer `github.com/knadh/koanf/v2` loader (`DefaultConfig < Global < Project < Env(ASKIFY_*) < Overrides`) featuring per-key origin tracking (`ConfigLoadResult.KeyOrigin`) and strict decoding (`ErrorUnused: true`, `WeaklyTypedInput: false`).
  - Unified all CLI configuration loading entry points under `loadCLIConfig*`, removed `os.Setenv` flag-passing workarounds in `desktop/main.go` in favor of explicit `desktop.Options` overrides, and eliminated redundant secondary `os.Getenv` lookups for `ASKIFY_WORKSPACES` and `ASKIFY_LISTEN`.
  - Cleaned up drifting and redundant configuration names: standardized on `ASKIFY_S3_FORCE_PATH_STYLE` (matching `compose.example.yml`), removed the duplicate `ASKIFY_OPEN_BROWSER` alias, and cleared transient `Config.Profile` after resolution so it is never written back to global `config.json`.

### Fixed

- **Desktop Layered Config Merge Completeness (`internal/core`)**:
  - Fixed layered merging of `DesktopConfig` fields that were previously skipped by hand-written merge code (`large_window_target`, `window_split_policy`, `window_interrupt_mode`, `window_motion_style`, and `update_source`), with round-trip and strict-decode unit test coverage (`internal/core/config_loader_test.go`).

## [0.7.11] - 2026-12-26

### Fixed

- **Workspace Sync Container Hostname & Cross-Host Guard (`internal/adapters/workspace`, `cmd/askify`)**:
  - Normalized ephemeral 12-character lowercase hex Docker/OCI container hostnames to a stable `local` identifier when running inside containers without a fixed hostname, and added `ASKIFY_HOST_ID` override support (`ResolveHostID`) for both server local mounts and CLI remote syncs.
  - Updated SQLite and PostgreSQL `ApplySync` cross-host guards (`isCrossHostSync`) so local mount scans (`source_mode == "local"`) can cleanly prune tasks previously recorded under ephemeral container IDs or `local` after container recreation, while preserving strict anti-stale and anti-delete protection for real cross-host `remote` tasks.

### Changed

- **Release CI**: Added an automatic retry workflow for queued/timed-out macOS desktop builds on GitHub Releases (`.github/workflows/retry-release-macos.yml`).

## [0.7.10] - 2026-12-25

### Fixed

- **macOS Queue-Clear Sound & WebKit `AudioContext` Recovery**:
  - Enabled `MacWebviewPreferences.EnableAutoplayWithoutUserAction` (`WKAudiovisualMediaTypeNone`) on both main and popup macOS desktop windows (`desktop/main_window.go`, `desktop/popup.go`), matching Windows WebView2's `--autoplay-policy=no-user-gesture-required` behavior.
  - Updated `web/src/lib/sound.ts` to handle macOS WebKit's `interrupted` and `closed` `AudioContext` states, automatically resuming or recreating a fresh context when an interrupted context fails to recover after window hide/sleep/audio-route changes, with Vitest regression coverage (`web/src/lib/sound.test.ts`).
  - Replaced one-shot `{ once: true }` gesture unlock listeners in `web/src/App.tsx` and `web/src/popup-main.ts` with capture-phase unlock guards, unlocked audio synchronously before async `submitFeedback` requests, and ensured queue-clear (`clear`) chimes play both when `auto_advance` is disabled and when finishing the final pending item inside the desktop popup.

## [0.7.9] - 2026-12-25

### Fixed

- **Windows System Tray Context Menu Reliability**:
  - Replaced Wails v3.1.0's `HWND_MESSAGE`-backed tray popup menu path on Windows (`desktop/tray_menu_windows.go`, `tray_menu_spec.go`, `tray.go`) with a dedicated hidden top-level owner window calling `SetForegroundWindow` + `TrackPopupMenuEx` at the live cursor position, with reentry guards and 180ms debounce to avoid `WM_RBUTTONUP` + `WM_CONTEXTMENU` double-fire races.
- **Windows WebView2 Complete Process Teardown on Window Release**:
  - Explicitly invoked `chromium.Close()` before closing released windows on Windows (`desktop/webview_release_reflect.go`, `webview_release_windows.go`, `main_window.go`, `popup.go`) so `ICoreWebView2Controller` and `ICoreWebView2Environment` COM references are released and all `msedgewebview2.exe` child processes exit once no WebView windows remain.

### Changed

- **Desktop Background Memory Policy & Low-RAM Optimizations**:
  - Kept `keep` as the out-of-the-box default while coupling `popup_idle_release` with the selected memory mode (`idle`: 3 min popup release; `aggressive`: 30s popup release) so switching to `idle` or `aggressive` releases both main and popup WebViews together to free the shared WebView2 runtime.
  - Skipped pre-creating the main window WebView on `--minimized` startup in non-`keep` modes, navigated hidden popups to `about:blank` after 2s to reclaim DOM/image memory early, tightened desktop Go `GOMEMLIMIT` to 96 MiB, and added leaner Chromium WebView2 flags (`--disable-background-networking`, `--disable-component-update`, `--disable-sync`, `--disable-extensions`, `--renderer-process-limit=1`).

## [0.7.8] - 2026-12-25

### Added

- **FernFlow Agent Experience Feedback in Workspace Telemetry**:
  - Extended `TelemetryReport` (`internal/adapters/workspace/types.go`, `telemetry.go`) to aggregate `action = "feedback", subaction = "add"` events into `feedback_count` and `feedbacks` (latest 50 sorted newest-first, carrying `category`, `severity`, `summary`, `cmd`, `suggestion`, `task_id`, `host`, and workspace origin), and included feedback text in telemetry event keyword search across both SQLite and PostgreSQL stores.
  - Updated `WorkspaceTelemetryTab` (`web/src/components/workspace/WorkspaceTelemetryTab.tsx`, `zh-CN` / `en` locales) with an "Agent Feedback" KPI card (click to filter `feedback add`), a dedicated "Agent Experience Feedback" section supporting cross-workspace rollup, and inline feedback summaries inside the redacted event drill-down list.

### Fixed

- **Align Spec Zero-Hit Count with FernFlow v0.7.0 `no_active_specs`**:
  - Excluded `spec match` events carrying `no_active_specs = true` from `ZeroHitCount` and `ZeroHitDirs` so workspaces without active specs do not skew zero-hit diagnostics.

## [0.7.7] - 2026-12-24

### Added

- **One-Click Copy Relative Path for Local Tasks & Docs**:
  - Added `buildWorkspaceRelativePath` and `TaskCopyPathButton` across task Kanban cards, active tree rows, archived rows, and the `WorkspaceDetailDrawer` header for local/remote-synced FernFlow & Trellis workspaces (e.g. `agents/askify/.fernflow/tasks/12-23-foo` or `.../prd.md`), automatically hidden for external Issue sources (GitLab / Gitea / GitHub) and builtin projects.

### Fixed

- **Enforce Read-Only Share Mode for Tasks & Non-Choice Asks**:
  - Enforced `mode = view` on both backend (`internal/core/share.go`) and frontend (`ShareLinkModal`, `AskShareBar`, `AskCard`, `WorkspaceView`) for `task` shares as well as terminal or non-choice `ask` items, restricting interactive `vote` / `signoff` modes strictly to pending Ask items with at least 2 options or candidates.

## [0.7.6] - 2026-12-24

### Added

- **Public HTML Artifact Shell Modes & Top-Center HUD (`frameless` / `slim`)**:
  - Single HTML/URL artifact public shares (`/s/{code}`) now default to a full-bleed `frameless` view paired with the collapsible top-center `FullscreenHud` pill (avoiding double toolbars, double scrollbars, and corner button collisions, while leaving `←`/`→` keyboard navigation free for explainer decks).
  - Added optional `shell` policy (`frameless` default | `slim` 36px full-bleed toolbar with viewport toggles `Full / 1280 / 820 / 390` and detail popover) across backend `ShareLink`, CLI `askify share create --shell`, and `ShareLinkModal`, with live shell switching that preserves iframe state without reloading.
- **In-Place Artifact Content Replacement (`PUT /api/artifacts/{id}/content`)**:
  - Added in-place content replacement (`askify artifact update <id> <path|url>` / `askify artifact push --replace <id>` and Web Artifact Library "Replace File" button) with incrementing `revision`, keeping the original `artifact_id`, folder, pinned/final state, task links, and all existing `/s/{code}` share URLs & PV/UV analytics intact.
- **Reusable `ArtifactThumbnail` Component & Lightweight Multi-Kind Previews**:
  - Extracted `web/src/components/artifacts/ArtifactThumbnail.tsx` + `web/src/lib/artifactThumb.ts` (with reserved `thumbnail_url` cover slot) and integrated it into the Artifact Library grid:
    - Fixed image cards clipping tall/light screenshots to blank white by switching to `object-contain` over a checkered contrast backdrop with subtle framing.
    - Added viewport-lazy video first-frame preview (`#t=0.1`), zero-fetch URL domain/path cards, format/size/description fallback cards, and pure-DOM mini previews for Markdown, Code, and CSV/TSV tables (backed by 4KB `Range`-bounded streaming, concurrency throttling, and `updated_at`-keyed LRU cache).
- **Audience Perspectives & Slide-Deck Mode for `askify-explainer` Skill**:
  - Expanded `skills/askify-explainer` with single-perspective audience presets (`tech` / `brief` / `eli5`) plus composable modifiers (`+ diff` / `+ external` / `+ deck`), `html[data-density="deck"]` presentation CSS, and global `←`/`→` stepper navigation.

### Changed

- **Unified Single-Row HTML Preview Header in Ask UI**:
  - Merged `ViewportPresetBar` from `PrototypeFrame` into `MediaAssetRenderer`'s top header bar, eliminating the stacked double header and duplicate "New Tab" links in Ask & Workbench HTML previews.

### Fixed

- **Share Link Clipboard Copy on Non-HTTPS (LAN / Tailnet HTTP)**:
  - Migrated `web/src/lib/clipboard.ts` onto `copy-to-clipboard` v4 and routed `ShareLinkModal` and `ShareCenterView` through `copyToClipboard`, preventing silent clipboard failures and false "Copied" toasts over plain HTTP.

## [0.7.5] - 2026-12-24

### Fixed

- **macOS Desktop Release Runner (`macos-15`)**:
  - Switched `build-desktop-macos` in `.github/workflows/release.yml` from retired `macos-14` back to `macos-15` (while keeping asynchronous attachment decoupled from the main release publish job) so `askify-desktop-darwin-arm64.app.tar.gz` builds and attaches reliably.
- **CI Lint Compliance (`funlen`)**:
  - Refactored `runUpdateWithEnv` in `cmd/askify/update.go` into focused `resolveUpdateHTTPClient` and `downloadAndReplaceCLIBinary` helpers so `golangci-lint` stays green against the repository baseline.

## [0.7.4] - 2026-12-24

### Added

- **Automatic OS System Proxy Detection for Desktop & CLI Updaters (`internal/netproxy`)**:
  - Added pure-Go, zero-CGO proxy resolution shared by `askify-desktop` (`internal/desktop/updater.go`) and `askify update` (`cmd/askify/update.go`), resolving in priority order: explicit `--proxy` / `ASKIFY_UPDATE_PROXY` → standard environment variables (`HTTPS_PROXY` / `HTTP_PROXY` / `ALL_PROXY` / `NO_PROXY`) → OS system proxy settings.
  - Automatically reads Windows Registry (`HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings`: `ProxyEnable`, single & per-scheme `ProxyServer`, `ProxyOverride` including `<local>`) and macOS `scutil --proxy` (HTTP / HTTPS / SOCKS5 + `ExceptionsList` with 15s TTL cache), fixing GitHub Releases update timeouts when users enable OS System Proxy without TUN mode.
  - Enforces unconditional loopback bypass (`localhost`, `127.0.0.1`, `::1`), honors `NO_PROXY` and OS bypass rules for LAN/self-hosted instances, and redacts proxy credentials in `--check --json` diagnostics and error messages.
- **Homebrew Tap & Scoop Bucket Automated Distribution**:
  - Published `askify.rb` to `mudssky/homebrew-tap` (`brew install mudssky/tap/askify`) and `askify.json` to `mudssky/scoop-bucket` (`scoop install mudssky/askify`), with automated CI manifest generation (`scripts/generate-pkg-manifests.mjs`) and Scoop-managed install detection in `askify update`.

### Changed

- **Faster, Non-Blocking Release Pipeline**:
  - Decoupled GitHub Release publication (`publish` + Homebrew/Scoop updates) from macOS Desktop runner queues: CLI archives and Windows Desktop now publish directly (non-draft) on `v*` tag pushes in ~2 minutes, while `build-desktop-macos` runs on `macos-14` and asynchronously attaches `askify-desktop-darwin-arm64.app.tar.gz` with a merged `SHA256SUMS.txt`.

## [0.7.3] - 2026-12-24

### Added

- **Pure CLI + Skill Link-First Delivery & Controlled Browser Opening (`browser_open`)**:
  - `askify ask`, `askify push`, and MCP `askify_ask` / `askify_push` now include `review_url` directly in JSON responses, and interactive TTY `stderr` renders clickable OSC 8 hyperlinks (clean plain text fallback in non-TTY / `NO_COLOR` / `TERM=dumb`).
  - Added layered `browser_open` policy (`never` default, `when_no_client`, `always`) across `config.json`, `.askify.json`, `ASKIFY_BROWSER_OPEN` / `ASKIFY_OPEN_BROWSER`, plus mutually exclusive `--open` / `--no-open` flags on `ask` and `push`, opt-in `--open` on `serve`, and a new `askify open [item-id]` (`--print-only`) command.
  - Added server-side real-time UI SSE client tracking (`X-Askify-Active-Clients` header on `POST /api/items`, `active_ui_clients` on `/api/health`) plus SSH / CI / headless display suppression and 60s per-origin cooldown in `when_no_client` mode to prevent browser tab storms and focus stealing.
  - Updated embedded `skills/askify/SKILL.md` and `askify guide` to instruct Agents to share clickable `review_url` links cleanly in chat for pure CLI/Web users instead of forcing browser pop-ups.

### Fixed

- **Desktop Loopback Gateway Preservation During DingTalk Re-Login & Login-Page Profile Switcher**:
  - Fixed an issue where clicking DingTalk sign-in or account binding from the multi-user login screen inside Askify Desktop navigated the WebView off the local loopback gateway (`127.0.0.1`), causing `isDesktopShell` to turn `false` and hiding the topbar instance switcher.
  - Desktop OAuth flows now open in the system browser with `desktop_callback`, the loopback gateway defensively injects `desktop_callback` on proxied `/api/auth/dingtalk/start` requests and broadcasts `desktop.auth_updated` via SSE upon completion, password re-login stays on `/_desktop/api/auth/password-login`, and `AuthGatePage` now exposes a quick instance/profile switcher directly on the login screen.

## [0.7.2] - 2026-12-24

### Added

- **Existing Account DingTalk Binding & Unbinding**:
  - Added `BindDingTalkIdentity` and `UnbindDingTalkIdentity` across both SQLite and PostgreSQL auth stores with uniqueness conflict checks and anti-lockout protection (requiring a local password before unbinding).
  - Added authenticated `POST /api/me/dingtalk/bind` (CSRF-safe authorize URL flow compatible with both Web session cookies and Desktop Bearer PATs) and `DELETE /api/me/dingtalk`, reusing the existing `/api/auth/dingtalk/callback` endpoint without requiring extra OAuth redirect URIs.
  - Added a DingTalk account binding/unbinding card in the Profile page (`web/src/components/ProfilePage.tsx`) with bilingual (`en` / `zh-CN`) status badges, callback feedback toasts, and lockout guards.
- **Built-in CLI Self-Update (`askify update` / `askify upgrade`)**:
  - Added `askify update` (alias `upgrade`) supporting `--check`, `--version <vX.Y.Z>`, `--force`, optional mirror `--download-base` with automatic GitHub Releases fallback, and `--json` output.
  - Enforces `SHA256SUMS.txt` digest verification, safe `tar.gz` / `zip` extraction with traversal and size limits, ELF / Mach-O / PE binary header validation, atomic same-directory binary replacement (Windows `.old` swap + rollback), and package-manager path protection for npm (`@mudssky/askify`) and Homebrew installations.

## [0.7.1] - 2026-12-23

### Added

- **Dual-Source Desktop Auto-Updater (Server-First → GitHub Releases Fallback)**:
  - Desktop clients now support configurable `update_source` (`auto` default, `github`, or `server`) in Settings and `config.json`.
  - In `auto` mode, connected remote clients check `{server}/api/desktop/release` first (preserving private/dev LAN distribution) and automatically fall back to GitHub Releases (`releases/latest` + `SHA256SUMS.txt` / asset digest verification) when running in standalone Local mode or when the server does not host desktop binaries.
  - Added SemVer comparison for GitHub Releases (preventing downgrades from newer dev builds and duplicate update prompts) plus verified streaming extraction of `Askify.app/Contents/MacOS/Askify` from `askify-desktop-darwin-arm64.app.tar.gz` with Mach-O header validation, `Info.plist` version sync, and ad-hoc re-signing.
  - Strict credential isolation: self-hosted Bearer tokens are never sent to GitHub release hosts.

### Changed

- **Release & Distribution**:
  - Switched GitHub Actions npm publishing (`@mudssky/askify` + 6 platform binary packages) to zero-token **OIDC Trusted Publishing** with `--provenance`.
  - Updated bilingual READMEs, CLI `guide`, and the official GitHub Pages website with `npm i -g @mudssky/askify` installation instructions and an embedded live interactive architecture explainer (`askify-architecture-explainer.html`).

## [0.7.0] - 2026-12-23

First public open-source release of **askify**.

### Added

- **Core Review Desk & CLI/MCP Control Plane**:
  - Single-binary pure-Go `askify serve` (embedded React SPA, dual-database `goose/v3` + `sqlc` storage supporting zero-config SQLite WAL + FTS5 and unified PostgreSQL via `pgx/v5`, `chi/v5` security-domain HTTP routing, SSE bus, official `modelcontextprotocol/go-sdk` Streamable HTTP `/mcp` with per-group toggles + stdio bridge).
  - Cobra-powered CLI workflows: `ask`, `push`, `notify`, `wait`, `collect`, `artifact`, `share`, `profile`, `skill`, `workspace`, `task`, `roadmap`, `milestone`, `task-source`, `storage`, `db`, `guide`, and `healthcheck`.
  - Built-in atomic SQLite → PostgreSQL migration tool (`askify db migrate-to-postgres`) with an explicit 24-table fail-closed whitelist, cross-dialect type conversion, `--dry-run`, and `--mode empty|upsert|replace`.
  - Five comparison views (Grid Gallery, Flip, Vertical Snap, Horizontal Gallery, 1v1 PK with interactive Wipe slider) and heterogeneous previews (Images, multi-viewport HTML prototypes with rendered/source toggle, Markdown with KaTeX/Mermaid, Code, PDF, CSV/TSV/XLSX, DOCX/PPTX).
  - Reference-first local file proxy with allowlist + symlink escape protection, plus local blob deduplication and S3/RustFS/OSS presigned direct upload.
- **Multi-User Team Mode, Self-Host Onboarding & Profile Management**:
  - Optional multi-user team isolation alongside zero-config single-user local/token mode: first-run self-host setup wizard, username/password auth, invite-link registration, DingTalk OAuth/SSO with optional `corpId` restriction, personal access tokens (PATs), and admin user management console.
  - Dedicated `/profile` page with offline procedural avatars (`monogram`, `bauhaus`, `orbit`, `identicon`) and custom cropped avatar upload, plus three-tier settings scoping (Synced personal / Local device / Admin instance).
  - Desktop client remote probe and direct username/password → PAT login flow for seamless multi-user onboarding.
- **Agent CLI/MCP Local Observability & Append-Only Audit Logs**:
  - Zero-content local telemetry for Agent CLI/MCP invocations (command, agent, exit/error taxonomy, duration, human wait latency, client/device metadata) with configurable retention policy (`7` / `30` / `90` / `180` / `365` days or `0` = never prune) and one-click toggle / `ASKIFY_TELEMETRY=0` opt-out.
  - Append-only sensitive operation audit logs covering auth, PAT/invite changes, share creation/sign-off, security config updates, and destructive deletes, with salted lightweight browser fingerprint hashing (`X-Askify-Device-Fp`) and automatic secret redaction.
  - Dedicated `/observability` admin console (accessed via **Settings → Admin Console** with non-admin access guard in multi-user mode) featuring `1d` / `7d` / `30d` / custom date range filters, multi-dimensional KPI & breakdown charts, and a slide-over raw JSON detail drawer.
- **Generative UI Bridge, Multi-File Explainers & Multi-Instance Collaboration**:
  - **Askify Interactive Bridge v1 (`askify.bridge.v1`)**: nonce-verified `postMessage` bridge and zero-boilerplate `window.askify.submit(payload, summary)` for interactive micro-apps inside `PrototypeFrame`, live `--askify-*` theme CSS variable sync, automatic secret redaction (`***`) on persisted `feedback.data`, and one-click save to Artifact Library.
  - **Multi-File Delivery & Inliner**: non-root archive entry paths (`--entry lessons/0001.html`), zero-dependency pure-Go single-file HTML inliner (`--bundle-single`), and MCP `files: [{path, content}]` in-memory archive bundling.
  - **CLI Offline Multi-Skill Management**: `askify skill list|install|update|uninstall` with embedded official skills (`askify`, `askify-explainer`), multi-host relative symlinks, and hash-drift protection.
  - **Named Server Profiles**: shared `profiles` + `active_profile` in `config.json`, project `.askify.json` token-free profile binding, CLI `--profile <name|label>` and `askify profile`, plus one-click hot switching in desktop tray, top bar, and Settings.
  - **Unified Artifact Export & Cross-Instance Copy**: `GET/HEAD /api/artifacts/{id}/download` (single file, `zip`/`tar.gz` directory archive, inline `.md`/`.txt`), Web UI download actions, and CLI `askify artifact download|pull` & `askify artifact copy|cp --to <profile>` with optional `--share readonly`.
- **Notification Hub, Webhooks & Shareable Voting / Read-Only Links**:
  - Persistent notification inbox with dedupe folding, quiet hours/DND, inbound multi-format webhooks (generic JSON, ntfy, Gatus, Alertmanager), outbound channels (DingTalk, generic HMAC webhook, ntfy), and Windows WinRT notification capture.
  - Public share links (`/s/{code}`) physically isolated from main control-plane auth: interactive Ask voting & one-time sign-off mode with optional passcode/QR code, full read-only sharing (artifacts, historical Asks, compare snapshots, task timelines), and visitor analytics/management center.
- **Unified Artifact Library & Visual Annotation**:
  - Dedicated Artifact Library with virtual folder hierarchy (`folder_path`), type/project/task filters, cross-item comparison workbench, hybrid auto-load gallery + server-paginated detail table, and `100vw x 100vh` true fullscreen preview with native Fullscreen API and draggable edge-snapping HUD.
  - Interactive image bounding-box annotations (`1/2/3` numbered boxes) with structured coordinate feedback and composited annotated PNG upload.
- **Desktop Client (Wails v3.1.0)**:
  - Standalone `desktop/` Go module sharing 100% of the same frontend via a pure-Go loopback gateway (`internal/desktop/`).
  - System tray, native OS notifications, frameless AlwaysOnTop quick-reply popup, multi-device exclusive popup routing, lock-screen auto-mute, Windows/macOS launch-at-login autostart, content-addressed SHA-256 LRU disk cache (with HTTP `Range` 206), one-click CLI PATH install & MCP client onboarding wizard, and wall-clock background self-updater (with Windows no-flash subprocess spawning and macOS `Info.plist` version sync).
  - Slim desktop builds via `-tags "production,nopostgres"` trimming PostgreSQL driver dependencies (~3.9 MiB smaller binaries) without affecting server/CLI builds.
  - Configurable desktop window routing & GPU-composited entrance motion, plus unified product-wide micro-motion tokens for modals, drawers, and dropdowns.
- **Multi-Source Task & Roadmap Board**:
  - Built-in writable projects, tasks, roadmaps, and milestones alongside Task ↔ Ask ↔ Artifact version binding.
  - On-demand configurable external sources: read-only local workspace tracking (FernFlow / Trellis) with dynamic mounts and hash-based incremental sync, plus GitLab, GitHub, Gitea, and Forgejo Issues aggregation.
- **Frontend Architecture, Themes, Bilingual UI & Open-Source Tooling**:
  - TanStack Router + TanStack Query with SSE-driven cache invalidation and Playwright E2E regression suite.
  - `sepia` (warm paper), `sheet` (crisp light), and `darkroom` (low-glare dark) themes with typography controls and anti-flash desktop startup.
  - English (`en`) and Simplified Chinese (`zh-CN`) UI with automated key/placeholder parity and zero-hardcoded-CJK checks.
  - Cross-platform GitHub Release workflow, npm cross-platform wrapper (`@mudssky/askify`), official static site (`site/`), CI desktop cross-build gate, `compose.example.yml`, and offline `scripts/demo.sh`.
