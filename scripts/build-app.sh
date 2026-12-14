#!/usr/bin/env bash
# Canonical build: frontend + Go binary with consistent flags.
# Usage: scripts/build-app.sh [--frontend-only] [<out-binary>]
#   (no mode)      Build frontend then Go binary to <out-binary> (default bin/agent-context-insights)
#   --frontend-only Build frontend only (used by Tauri build-engine.sh before staging the sidecar)
# Used by build.sh (mac/Linux), build-engine.sh (Tauri sidecar), and Dockerfile (stage 2)
# so the build steps/flags stay identical everywhere.
set -euo pipefail

# scripts/build-app.sh lives in <repo>/scripts; repo root is one level up.
ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
WEB_DIR="$ROOT/web"

FRONTEND_ONLY=0
if [ "${1:-}" = "--frontend-only" ]; then
  FRONTEND_ONLY=1
  shift
fi
OUT="${1:-$ROOT/bin/agent-context-insights}"

say() { printf '==> %s\n' "$*"; }
fail() { printf 'error: %s\n' "$*" >&2; exit 1; }

command -v go >/dev/null 2>&1 || fail "Go is not installed. Install Go 1.26+."
command -v npm >/dev/null 2>&1 || fail "npm is not installed. Install Node 20+."

export GOTOOLCHAIN="${GOTOOLCHAIN:-auto}"

NODE_MAJOR="$(node -p 'process.versions.node.split(".")[0]' 2>/dev/null || echo 0)"
if [ "$NODE_MAJOR" -lt 20 ]; then
    fail "Node 20+ is required (found $(node -v 2>/dev/null)). Upgrade from https://nodejs.org."
fi

say "Installing frontend dependencies (npm ci/install)"
if [ -f "$WEB_DIR/package-lock.json" ]; then
    (cd "$WEB_DIR" && npm ci)
else
    (cd "$WEB_DIR" && npm install)
fi

say "Building frontend (TypeScript + Vite)"
(cd "$WEB_DIR" && npm run build)

if [ "$FRONTEND_ONLY" -eq 1 ]; then
    say "Frontend build complete (--frontend-only)"
    exit 0
fi

mkdir -p "$(dirname "$OUT")"

say "Building Go binary (CGO_ENABLED=0, -trimpath -ldflags='-s -w', version injected)"
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$OUT" ./cmd/auditd

say "Built $OUT"
