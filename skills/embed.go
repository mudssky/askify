package skills

import "embed"

// Files embeds the official skill catalog and bundled skill directories.
// Dev-only files such as tests/ and __pycache__/ are filtered out by internal/skills during installation.
//
//go:embed catalog.json askify askify-explainer
var Files embed.FS
