#!/usr/bin/env bash
# Build the Go engine (sidecar) + frontend for the CURRENT platform and stage the
# engine under desktop/src-tauri/binaries/ using Tauri's sidecar naming convention
# (<name>-<target-triple> on unix, <name>-<target-triple>.exe on windows).
#
# Used by Tauri (beforeBuildCommand). Requires: node/npm, go, rustc (host triple).
set -euo pipefail
# This script lives in desktop/src-tauri; repo root is two levels up.
ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

echo "==> Building frontend (via canonical build-app.sh --frontend-only)"
"$ROOT/scripts/build-app.sh" --frontend-only

echo "==> Building Go engine sidecar (CGO_ENABLED=0, -trimpath -ldflags='-s -w')"
mkdir -p binary_work desktop/src-tauri/binaries
# remove stale sidecars from prior builds so only the current triple remains
rm -f desktop/src-tauri/binaries/auditd*
TRIPLE="$(rustc -vV | sed -n 's/^host: //p')"
if [ "$(go env GOOS)" = "windows" ]; then
  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" \
    -o binary_work/auditd.exe ./cmd/auditd
  BUNDLE_NAME="auditd-${TRIPLE}.exe"
  cp binary_work/auditd.exe "binary_work/${BUNDLE_NAME}"
else
  CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o binary_work/auditd ./cmd/auditd
  BUNDLE_NAME="auditd-${TRIPLE}"
  cp binary_work/auditd "binary_work/${BUNDLE_NAME}"
fi
cp "binary_work/${BUNDLE_NAME}" "desktop/src-tauri/binaries/${BUNDLE_NAME}"
rm -rf binary_work
echo "==> engine staged at desktop/src-tauri/binaries/${BUNDLE_NAME}"
