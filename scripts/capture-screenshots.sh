#!/usr/bin/env bash
# Reproducible real-app screenshot generator for askify website & README.
# Spins up an isolated ephemeral askify server with zero private data,
# seeds representative demo items via scripts/demo.sh, and drives headless
# Chromium via Playwright (web/e2e/capture-screenshots.mjs) so SSE never stalls capture.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
OUT_DIR="${OUT_DIR:-${ROOT_DIR}/site/public/screenshots}"

mkdir -p "${OUT_DIR}"
TMP_DIR="$(mktemp -d)"
SRV_PID=""
cleanup() {
  if [[ -n "${SRV_PID}" ]]; then
    kill "${SRV_PID}" 2>/dev/null || true
    wait "${SRV_PID}" 2>/dev/null || true
  fi
  rm -rf "${TMP_DIR}"
}
trap cleanup EXIT

if [[ ! -f "${ROOT_DIR}/web/dist/index.html" || "${REBUILD_WEB:-0}" == "1" ]]; then
  echo "==> Building embedded web UI..."
  (cd "${ROOT_DIR}/web" && pnpm build)
fi

echo "==> Building ephemeral askify binary..."
(cd "${ROOT_DIR}" && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=0.5.0-demo" -o "${TMP_DIR}/askify" ./cmd/askify)

PORT="${PORT:-41985}"
BASE_URL="http://127.0.0.1:${PORT}"
"${TMP_DIR}/askify" serve \
  --listen "127.0.0.1:${PORT}" \
  --data-dir "${TMP_DIR}/data" \
  --config "${TMP_DIR}/config.json" >"${TMP_DIR}/srv.log" 2>&1 &
SRV_PID=$!

for _ in $(seq 1 50); do
  if "${TMP_DIR}/askify" healthcheck --url "${BASE_URL}/api/health" >/dev/null 2>&1; then
    break
  fi
  sleep 0.2
done

echo "==> Seeding clean synthetic demo items..."
ASKIFY_BIN="${TMP_DIR}/askify" ASKIFY_SERVER="${BASE_URL}" "${ROOT_DIR}/scripts/demo.sh"

IDS_JSON="$(curl -fsS "${BASE_URL}/api/items")"
COMPARE_ID="$(printf '%s' "${IDS_JSON}" | python3 -c 'import json,sys; d=json.load(sys.stdin); items=d if isinstance(d,list) else d.get("items",[]); print(next((i["id"] for i in items if "Before vs. After" in i.get("title","")), ""))')"
PROTO_ID="$(printf '%s' "${IDS_JSON}" | python3 -c 'import json,sys; d=json.load(sys.stdin); items=d if isinstance(d,list) else d.get("items",[]); print(next((i["id"] for i in items if "Prototype" in i.get("title","")), ""))')"

echo "==> Running Playwright dual-theme screenshot generator..."
OUT_DIR="${OUT_DIR}" \
  BASE_URL="${BASE_URL}" \
  COMPARE_ID="${COMPARE_ID}" \
  PROTO_ID="${PROTO_ID}" \
  node "${ROOT_DIR}/web/e2e/capture-screenshots.mjs"

ls -lh "${OUT_DIR}"/*.png
