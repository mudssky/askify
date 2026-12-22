#!/usr/bin/env bash
# Offline 3-minute showcase script for askify.
# Pushes 4 representative sample items (structured Ask, before/after visual comparison,
# interactive HTML prototype, and non-blocking Notify) to a local askify server.
#
# Usage:
#   ./scripts/demo.sh
#   ASKIFY_SERVER=http://127.0.0.1:4173 ASKIFY_BIN=./askify ./scripts/demo.sh

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
ASKIFY_SERVER="${ASKIFY_SERVER:-http://127.0.0.1:4173}"
ASKIFY_DEMO_HOST="${ASKIFY_DEMO_HOST:-demo-workstation}"
ASKIFY_BIN="${ASKIFY_BIN:-}"

if [[ -z "${ASKIFY_BIN}" ]]; then
  if [[ -x "${ROOT_DIR}/askify" ]]; then
    ASKIFY_BIN="${ROOT_DIR}/askify"
  elif command -v askify >/dev/null 2>&1; then
    ASKIFY_BIN="$(command -v askify)"
  else
    echo "error: askify binary not found. Run 'make build' first or set ASKIFY_BIN=/path/to/askify." >&2
    exit 1
  fi
fi

if ! "${ASKIFY_BIN}" healthcheck --url "${ASKIFY_SERVER%/}/api/health" >/dev/null 2>&1; then
  echo "error: askify server is not reachable at ${ASKIFY_SERVER}." >&2
  echo "Start it in another terminal first: ${ASKIFY_BIN} serve" >&2
  exit 1
fi

TMP_DIR="$(mktemp -d)"
cleanup() {
  rm -rf "${TMP_DIR}"
}
trap cleanup EXIT

# 1) Create offline before/after SVG visual fixtures (zero external dependencies)
cat > "${TMP_DIR}/before.svg" <<'EOF'
<svg xmlns="http://www.w3.org/2000/svg" width="960" height="540" viewBox="0 0 960 540">
  <rect width="960" height="540" fill="#18181b"/>
  <rect x="48" y="40" width="864" height="56" rx="10" fill="#27272a"/>
  <text x="72" y="75" fill="#e4e4e7" font-family="system-ui, sans-serif" font-size="20" font-weight="600">Before: Cramped Toolbar</text>
  <rect x="48" y="128" width="420" height="360" rx="12" fill="#27272a"/>
  <rect x="492" y="128" width="420" height="360" rx="12" fill="#27272a"/>
  <text x="80" y="180" fill="#a1a1aa" font-family="system-ui, sans-serif" font-size="16">Low visual hierarchy &amp; crowded buttons</text>
  <rect x="80" y="216" width="84" height="34" rx="6" fill="#3f3f46"/>
  <rect x="172" y="216" width="84" height="34" rx="6" fill="#3f3f46"/>
  <rect x="264" y="216" width="84" height="34" rx="6" fill="#3f3f46"/>
  <rect x="356" y="216" width="84" height="34" rx="6" fill="#3f3f46"/>
</svg>
EOF

cat > "${TMP_DIR}/after.svg" <<'EOF'
<svg xmlns="http://www.w3.org/2000/svg" width="960" height="540" viewBox="0 0 960 540">
  <rect width="960" height="540" fill="#f7f3eb"/>
  <rect x="48" y="40" width="864" height="56" rx="12" fill="#efe8db" stroke="#d9cfbd"/>
  <text x="72" y="75" fill="#2c2a26" font-family="system-ui, sans-serif" font-size="20" font-weight="700">After: Calm Warm-Paper Desk</text>
  <rect x="48" y="128" width="540" height="360" rx="14" fill="#fffdf9" stroke="#e2d9c8"/>
  <rect x="612" y="128" width="300" height="360" rx="14" fill="#efe8db" stroke="#e2d9c8"/>
  <text x="80" y="180" fill="#3f6212" font-family="system-ui, sans-serif" font-size="17" font-weight="600">Primary Split Action + Clear Hierarchy</text>
  <rect x="80" y="216" width="168" height="38" rx="8" fill="#4d7c0f"/>
  <text x="108" y="241" fill="#ffffff" font-family="system-ui, sans-serif" font-size="14" font-weight="600">+ New Review</text>
</svg>
EOF

# 2) Create a self-contained interactive HTML prototype fixture
mkdir -p "${TMP_DIR}/prototype"
cat > "${TMP_DIR}/prototype/index.html" <<'EOF'
<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>askify Demo Prototype</title>
  <style>
    body { margin: 0; font-family: system-ui, sans-serif; background: #f7f3eb; color: #2c2a26; padding: 28px; }
    .card { max-width: 680px; margin: 0 auto; background: #fffdf9; border: 1px solid #dfd6c5; border-radius: 14px; padding: 24px; }
    h1 { margin: 0 0 8px; font-size: 20px; }
    p { margin: 0 0 18px; color: #6b6459; font-size: 14px; }
    .row { display: flex; gap: 10px; flex-wrap: wrap; }
    button { border: 1px solid #cfc4b0; background: #f3ede1; color: #2c2a26; border-radius: 8px; padding: 8px 14px; cursor: pointer; font-weight: 600; }
    button.active { background: #4d7c0f; border-color: #4d7c0f; color: #fff; }
    .out { margin-top: 16px; padding: 12px 14px; border-radius: 10px; background: #f3ede1; font-size: 13px; }
  </style>
</head>
<body>
  <div class="card">
    <h1>Interactive HTML Prototype Sandbox</h1>
    <p>Switch viewports (Full / 1280 / 820 / 390) or click below to verify live DOM interactivity inside askify.</p>
    <div class="row">
      <button class="active" onclick="pick(this, 'Warm Paper (Sepia) selected')">Warm Paper</button>
      <button onclick="pick(this, 'Crisp Sheet selected')">Crisp Sheet</button>
      <button onclick="pick(this, 'Low-Glare Darkroom selected')">Darkroom</button>
    </div>
    <div id="out" class="out">Warm Paper (Sepia) selected</div>
  </div>
  <script>
    function pick(btn, text) {
      document.querySelectorAll('button').forEach((b) => b.classList.remove('active'));
      btn.classList.add('active');
      document.getElementById('out').textContent = text;
    }
  </script>
</body>
</html>
EOF

echo "==> Pushing 4 demo items to ${ASKIFY_SERVER} ..."

"${ASKIFY_BIN}" ask "Demo 1/4: Which default reading theme feels most comfortable?" \
  --server "${ASKIFY_SERVER}" \
  --project "askify-demo" \
  --no-session \
  --no-wait \
  -o "sepia:Warm Paper (sepia) — recommended for long specs" \
  -o "sheet:Crisp Light (sheet)" \
  -o "darkroom:Low-Glare Dark (darkroom)" \
  --allow-text >/dev/null

"${ASKIFY_BIN}" push \
  --server "${ASKIFY_SERVER}" \
  --host "${ASKIFY_DEMO_HOST}" \
  --project "askify-demo" \
  --title "Demo 2/4: Before vs. After Toolbar Redesign" \
  --summary "Try switching to 1v1 PK Wipe slider (press 5) or drag annotation boxes on the image." \
  --before "${TMP_DIR}/before.svg" \
  --after "${TMP_DIR}/after.svg" >/dev/null

"${ASKIFY_BIN}" push \
  --server "${ASKIFY_SERVER}" \
  --host "${ASKIFY_DEMO_HOST}" \
  --project "askify-demo" \
  --title "Demo 3/4: Interactive HTML Prototype Preview" \
  --summary "Rendered in a sandboxed iframe with Full / 1280 / 820 / 390 viewport presets and true fullscreen." \
  --file "${TMP_DIR}/prototype" >/dev/null

"${ASKIFY_BIN}" notify "Demo 4/4: Sample items are ready" \
  --server "${ASKIFY_SERVER}" \
  --host "${ASKIFY_DEMO_HOST}" \
  --project "askify-demo" \
  -m "Open ${ASKIFY_SERVER} to review the structured Ask, Before/After Wipe compare, and HTML prototype." \
  --level success >/dev/null

echo "==> Done! Open ${ASKIFY_SERVER} in your browser to explore the 4 demo items."
