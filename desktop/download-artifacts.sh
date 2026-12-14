#!/usr/bin/env bash
# Download the latest successful Desktop build artifacts from GitHub Actions into
# ./dist (relative to repo root) so the installers are easy to grab.
#
# Usage:
#   ./desktop/download-artifacts.sh            # latest successful run for this branch
#   ./desktop/download-artifacts.sh <run_id>   # a specific run
# Requires: gh CLI authenticated (repo scope) and the workflow to have artifacts.
set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
OUT="$ROOT/dist"
mkdir -p "$OUT"

if ! command -v gh >/dev/null 2>&1; then
  echo "error: gh CLI not found. Install it: https://cli.github.com/" >&2
  exit 1
fi
if ! gh auth status >/dev/null 2>&1; then
  echo "error: gh not authenticated. Run: gh auth login" >&2
  exit 1
fi

if [ "${1:-}" != "" ]; then
  RUN_ID="$1"
else
  RUN_ID="$(gh run list --workflow desktop.yml --branch "$(git -C "$ROOT" rev-parse --abbrev-ref HEAD 2>/dev/null || echo main)" \
    --status success --limit 1 --json databaseId -q '.[0].databaseId' 2>/dev/null || true)"
  if [ -z "${RUN_ID:-}" ]; then
    echo "error: no successful desktop.yml run found. Pass a run id: $0 <run_id>" >&2
    exit 1
  fi
fi
echo "==> Downloading artifacts from run $RUN_ID into $OUT"

# Both matrix jobs produce artifacts; download by name.
for ART in \
  "harness-insights-desktop-windows-amd64:windows" \
  "harness-insights-desktop-macos-arm64:macos"; do
  NAME="${ART%%:*}"
  SUB="${ART##*:}"
  echo "--- $NAME -> $OUT/$SUB"
  # Remove any previous extraction so gh can overwrite cleanly.
  rm -rf "${OUT:?}/${SUB:?}"
  if gh run download "$RUN_ID" --name "$NAME" --dir "$OUT/$SUB" >/dev/null 2>&1; then
    echo "    ok"
  else
    echo "    (no such artifact in this run; skipping)" >&2
  fi
done

echo "==> Result:"
find "$OUT" -type f -exec ls -la {} \; 2>/dev/null || true
echo "Done."
