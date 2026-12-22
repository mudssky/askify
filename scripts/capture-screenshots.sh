#!/usr/bin/env bash
# Reproducible real-app screenshot generator for askify website & README.
# Spins up an isolated ephemeral askify server with zero private data,
# seeds representative demo items via scripts/demo.sh, and drives headless Chrome
# over CDP (via Node 24 native WebSocket, zero external packages) so SSE never stalls capture.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
OUT_DIR="${OUT_DIR:-${ROOT_DIR}/site/public/screenshots}"
CHROME_BIN="${CHROME_BIN:-}"

if [[ -z "${CHROME_BIN}" ]]; then
  for cand in google-chrome chromium chromium-browser; do
    if command -v "${cand}" >/dev/null 2>&1; then
      CHROME_BIN="$(command -v "${cand}")"
      break
    fi
  done
fi
if [[ -z "${CHROME_BIN}" ]]; then
  echo "error: Chrome/Chromium not found on PATH (set CHROME_BIN=/path/to/chrome)." >&2
  exit 1
fi

mkdir -p "${OUT_DIR}"
TMP_DIR="$(mktemp -d)"
SRV_PID=""
CHROME_PID=""
cleanup() {
  if [[ -n "${CHROME_PID}" ]]; then
    kill "${CHROME_PID}" 2>/dev/null || true
    wait "${CHROME_PID}" 2>/dev/null || true
  fi
  if [[ -n "${SRV_PID}" ]]; then
    kill "${SRV_PID}" 2>/dev/null || true
    wait "${SRV_PID}" 2>/dev/null || true
  fi
  rm -rf "${TMP_DIR}"
}
trap cleanup EXIT

echo "==> Building ephemeral askify binary..."
(cd "${ROOT_DIR}" && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=0.4.0-demo" -o "${TMP_DIR}/askify" ./cmd/askify)

PORT=41985
CDP_PORT=41986
BASE_URL="http://127.0.0.1:${PORT}"
"${TMP_DIR}/askify" serve \
  --listen "127.0.0.1:${PORT}" \
  --data-dir "${TMP_DIR}/data" \
  --config "${TMP_DIR}/config.json" >"${TMP_DIR}/srv.log" 2>&1 &
SRV_PID=$!

for _ in $(seq 1 30); do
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

echo "==> Starting headless Chrome CDP on 127.0.0.1:${CDP_PORT}..."
"${CHROME_BIN}" \
  --headless=new \
  --disable-gpu \
  --no-sandbox \
  --disable-dev-shm-usage \
  --hide-scrollbars \
  --remote-debugging-address=127.0.0.1 \
  --remote-debugging-port="${CDP_PORT}" \
  --user-data-dir="${TMP_DIR}/chrome-profile" \
  about:blank >"${TMP_DIR}/chrome.log" 2>&1 &
CHROME_PID=$!

for _ in $(seq 1 30); do
  if curl -fsS "http://127.0.0.1:${CDP_PORT}/json/version" >/dev/null 2>&1; then
    break
  fi
  sleep 0.2
done

OUT_DIR="${OUT_DIR}" BASE_URL="${BASE_URL}" COMPARE_ID="${COMPARE_ID}" PROTO_ID="${PROTO_ID}" CDP_PORT="${CDP_PORT}" node - <<'NODE'
import { writeFileSync } from 'node:fs'
import { join } from 'node:path'

const { OUT_DIR, BASE_URL, COMPARE_ID, PROTO_ID, CDP_PORT } = process.env

const targets = await (await fetch(`http://127.0.0.1:${CDP_PORT}/json/list`)).json()
const pageTarget = targets.find((t) => t.type === 'page')
if (!pageTarget?.webSocketDebuggerUrl) {
  throw new Error('No CDP page target found')
}

const ws = new WebSocket(pageTarget.webSocketDebuggerUrl)
await new Promise((resolve, reject) => {
  ws.addEventListener('open', resolve, { once: true })
  ws.addEventListener('error', reject, { once: true })
})

let nextId = 1
const pending = new Map()
ws.addEventListener('message', (ev) => {
  const msg = JSON.parse(String(ev.data))
  if (msg.id && pending.has(msg.id)) {
    const { resolve, reject } = pending.get(msg.id)
    pending.delete(msg.id)
    if (msg.error) reject(new Error(msg.error.message))
    else resolve(msg.result)
  }
})

function send(method, params = {}) {
  const id = nextId++
  ws.send(JSON.stringify({ id, method, params }))
  return new Promise((resolve, reject) => pending.set(id, { resolve, reject }))
}

await send('Page.enable')
await send('Emulation.setDeviceMetricsOverride', {
  width: 1440,
  height: 900,
  deviceScaleFactor: 2,
  mobile: false,
})

const shots = [
  ['workbench-compare-sepia.png', `${BASE_URL}/?tab=workbench&item=${COMPARE_ID}&theme=sepia&lang=zh-CN`],
  ['workbench-compare-darkroom.png', `${BASE_URL}/?tab=workbench&item=${COMPARE_ID}&theme=darkroom&lang=zh-CN`],
  ['workbench-prototype-sepia.png', `${BASE_URL}/?tab=workbench&item=${PROTO_ID}&theme=sepia&lang=zh-CN`],
  ['artifacts-library-sepia.png', `${BASE_URL}/?tab=artifacts&theme=sepia&lang=zh-CN`],
]

for (const [file, url] of shots) {
  console.log(`==> Capturing ${file} ...`)
  await send('Page.navigate', { url })
  await new Promise((r) => setTimeout(r, 1800))
  const { data } = await send('Page.captureScreenshot', { format: 'png' })
  writeFileSync(join(OUT_DIR, file), Buffer.from(data, 'base64'))
}

ws.close()
NODE

ls -lh "${OUT_DIR}"/*.png
