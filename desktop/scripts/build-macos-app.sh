#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
DESKTOP_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
ROOT_DIR="$(cd "${DESKTOP_DIR}/.." && pwd)"

if [[ "$(uname -s)" != "Darwin" ]]; then
  echo "error: build-macos-app.sh must run on macOS (Cocoa/WKWebView requires native CGO)." >&2
  exit 1
fi

VERSION="${VERSION:-0.7.11-dev}"
OUT_DIR="${DESKTOP_DIR}/build/bin"
APP_BUNDLE="${OUT_DIR}/Askify.app"
CONTENTS_DIR="${APP_BUNDLE}/Contents"
MACOS_DIR="${CONTENTS_DIR}/MacOS"
RESOURCES_DIR="${CONTENTS_DIR}/Resources"

if [[ "${SKIP_WEB_BUILD:-0}" != "1" ]]; then
  echo "==> Building embedded web UI..."
  (cd "${ROOT_DIR}/web" && pnpm install --frozen-lockfile && pnpm build)
fi

echo "==> Compiling Wails v3 macOS binary (version=${VERSION})..."
mkdir -p "${MACOS_DIR}" "${RESOURCES_DIR}"
(
  cd "${DESKTOP_DIR}"
  CGO_ENABLED=1 go build \
    -tags "production,nopostgres" \
    -trimpath \
    -ldflags="-s -w -X main.version=${VERSION}" \
    -o "${MACOS_DIR}/askify" \
    .
)

echo "==> Assembling Askify.app bundle..."
cp "${DESKTOP_DIR}/build/darwin/Info.plist" "${CONTENTS_DIR}/Info.plist"
if command -v /usr/libexec/PlistBuddy >/dev/null 2>&1; then
  /usr/libexec/PlistBuddy -c "Set :CFBundleShortVersionString ${VERSION}" "${CONTENTS_DIR}/Info.plist" || true
  /usr/libexec/PlistBuddy -c "Set :CFBundleVersion ${VERSION}" "${CONTENTS_DIR}/Info.plist" || true
fi

# Generate AppIcon.icns from 1024x1024 appicon.png when macOS icon tools are available
ICON_SRC="${DESKTOP_DIR}/assets/appicon.png"
if [[ -f "${ICON_SRC}" ]] && command -v sips >/dev/null 2>&1 && command -v iconutil >/dev/null 2>&1; then
  TMP_ICONSET="$(mktemp -d)/AppIcon.iconset"
  mkdir -p "${TMP_ICONSET}"
  for size in 16 32 64 128 256 512; do
    sips -z "${size}" "${size}" "${ICON_SRC}" --out "${TMP_ICONSET}/icon_${size}x${size}.png" >/dev/null
    double=$((size * 2))
    if [[ "${double}" -le 1024 ]]; then
      sips -z "${double}" "${double}" "${ICON_SRC}" --out "${TMP_ICONSET}/icon_${size}x${size}@2x.png" >/dev/null
    fi
  done
  iconutil -c icns "${TMP_ICONSET}" -o "${RESOURCES_DIR}/AppIcon.icns"
  rm -rf "$(dirname "${TMP_ICONSET}")"
fi

echo "==> Applying ad-hoc codesign (required for macOS UNUserNotificationCenter)..."
codesign --force --deep --sign - "${APP_BUNDLE}"

echo "==> Built: ${APP_BUNDLE}"
