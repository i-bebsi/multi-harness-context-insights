#!/usr/bin/env bash
# Build the Go engine (sidecar) + frontend for the CURRENT platform and stage the
# engine under desktop/src-tauri/binaries/auditd (or auditd.exe on Windows).
#
# Used by Tauri (beforeBuildCommand). Run from anywhere.
set -euo pipefail
# This script lives in desktop/src-tauri; repo root is two levels up.
ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

echo "==> Building frontend (npm ci + build; writes internal/api/static/dist)"
(cd web && npm ci && npm run build)

echo "==> Building Go engine (CGO_ENABLED=0, static)"
mkdir -p binary_work desktop/src-tauri/binaries
if [ "$(go env GOOS)" = "windows" ]; then
  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" \
    -o binary_work/auditd.exe ./cmd/auditd
  BUNDLE_NAME="auditd.exe"
else
  CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o binary_work/auditd ./cmd/auditd
  TRIPLE="$(rustc -vV | sed -n 's/^host: //p')"
  BUNDLE_NAME="auditd-${TRIPLE}"
  cp binary_work/auditd "binary_work/${BUNDLE_NAME}"
fi
cp "binary_work/${BUNDLE_NAME}" "desktop/src-tauri/binaries/${BUNDLE_NAME}"
rm -rf binary_work
echo "==> engine staged at desktop/src-tauri/binaries/${BUNDLE_NAME}"
