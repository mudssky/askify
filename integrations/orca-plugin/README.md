# Askify Tasks & Roadmap — Orca Sidebar Panel Plugin

A thin, zero-build Orca `trusted-worker` + custom HTML sidebar panel plugin (styled with Orca's native `--orca-*` tokens) that brings your **Askify** pending Asks, multi-source tasks (Built-in projects, local FernFlow/Trellis workspaces, GitLab / GitHub / Gitea / Forgejo Issues), and roadmap progress into Orca's right sidebar with **native worktree + Agent dispatch**.

## Key Interactions

- **Compact Orca-native list**: status dots, color-coded priority pills (`P0`/`P1`/`P2`), live search box, segmented status tabs, collapsible roadmap progress bar, and hover-reveal quick dispatch button.
- **Click any task for Orca-native dispatch**:
  - **Create new Worktree & launch Agent** (`workspace.create` with customizable branch/worktree name, target Orca project, and Agent `claude`/`codex`/`opencode`);
  - **Launch Agent in current focused workspace** (`agent.launch`);
  - **Open original Issue / Askify view** in your browser.
- **3-layer Task Source Control (zero duplicate platform tokens)**:
  1. Inherits enabled sources from Askify `GET /api/workspaces`.
  2. Orca Settings (`Settings → Plugins → Askify Tasks & Roadmap`): set `sourceFilter`, `workspaceAllowlist`, `profile`, and `defaultAgent`.
  3. Instant in-panel switching for Profile, Source, Workspace, and Status (persisted in `orca.storage`).

## Verification & Local Install

```bash
orca plugin validate integrations/orca-plugin
orca plugin test integrations/orca-plugin

orca plugin install integrations/orca-plugin
# Re-run with the --approve <fingerprint> shown by Orca
orca plugin open local.askify-panel
```
