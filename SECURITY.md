# Security Policy

## Reporting a Vulnerability

Please **do not** open a public GitHub issue for security vulnerabilities.

Instead, report security issues privately via **GitHub Security Advisories** (`Security` → `Advisories` → `Report a vulnerability` on this repository).

Please include:

- A clear description of the vulnerability and affected component (`server`, `cli`, `web`, `desktop`, `adapters`, etc.).
- Minimal reproduction steps or proof-of-concept payload.
- Impact assessment and any suggested remediation if known.

We aim to acknowledge reports within 72 hours and coordinate a fix before public disclosure.

## Security Model Overview

`askify` is designed primarily as a self-hosted personal or LAN/Tailscale workstation review desk. Key built-in boundaries include:

1. **Loopback vs. Network Access**:
   - Binding to loopback (`127.0.0.1:4173`, default) disables authentication for zero-friction local usage.
   - Binding to any non-loopback address (e.g. `0.0.0.0:4173`) automatically requires access token / HTTP-only cookie authentication.
2. **Local Asset Proxy Protection**:
   - Reference-first local assets are served only after validating the registered `item_id + asset_id` record, canonicalizing paths with `filepath.Clean`, enforcing configured root allowlists, and rejecting symlink traversal escapes.
3. **HTML Prototype Sandboxing**:
   - Previewed HTML prototypes are isolated inside sandboxed iframes rather than rendered directly into the host SPA DOM.
4. **Credential Handling**:
   - External issue-tracker tokens and S3 credentials are stored in server configuration and redacted from HTTP status endpoints (API responses expose presence flags such as `has_token` instead of plaintext secrets).
   - Direct S3 uploads use short-lived server-minted presigned PUT URLs so worker machines do not require object-storage credentials.
5. **Read-Only External Adapters**:
   - Workspace and external Issue integrations are strictly read-only projections and never write back to external repositories or trackers.
