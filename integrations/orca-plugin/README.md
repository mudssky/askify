# Askify Tasks & Roadmap — Orca Sidebar Panel Plugin

A thin, zero-build Orca `worker-panel` plugin that brings your **Askify** pending Asks, multi-source tasks (Built-in projects, local FernFlow/Trellis workspaces, GitLab / GitHub / Gitea / Forgejo Issues), and roadmap progress into Orca's right sidebar with one-click Agent dispatch.

## Controlling Which Task Sources Appear in Orca

You have **three complementary layers** — zero duplicate platform tokens required:

1. **Inherit Askify Server Visibility (Zero Config)**: The plugin queries Askify's `GET /api/workspaces`, so only sources enabled in your Askify Settings appear by default.
2. **Plugin Settings Defaults (Orca Settings → Plugins → Askify Tasks & Roadmap)**:
   - **Default Task Source (`sourceFilter`)**: Lock Orca to `all`, `builtin`, `local` (FernFlow/Trellis), `external`, `gitlab`, `github`, `gitea`, or `forgejo`.
   - **Allowed Workspace IDs (`workspaceAllowlist`)**: Optional comma-separated list of Askify workspace IDs (e.g. `agents/askify,src-workorders`) to pin only specific repos/boards in Orca.
   - **Askify Profile (`profile`)**: Optional named profile key or label from `~/.config/askify/config.json` (e.g. `work` / `公司`), or leave blank to follow `active_profile`.
3. **In-Panel Instant Filter**: Switch **Instance Profile**, **Task Source**, **Workspace**, and **Status** right at the top of the Orca sidebar; choices persist automatically in plugin storage.

## Local Verification & Installation

```bash
# 1. Validate manifest, capabilities, and render scenarios
orca plugin validate integrations/orca-plugin
orca plugin check integrations/orca-plugin
orca plugin test integrations/orca-plugin

# 2. Live dev hot-reload inside Orca
orca plugin dev watch integrations/orca-plugin

# 3. Install & approve locally
orca plugin install integrations/orca-plugin
orca plugin enable askify-panel --approve
```
