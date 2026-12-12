#!/usr/bin/env bash
# Build the frontend and the Go binary on macOS/Linux.
set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
cd "$ROOT"

BIN_DIR="$ROOT/bin"
BIN="$BIN_DIR/agent-context-insights"
WEB_DIR="$ROOT/web"

say() { printf '==> %s\n' "$*"; }
fail() { printf 'error: %s\n' "$*" >&2; exit 1; }

command -v go >/dev/null 2>&1 ||
    fail "Go is not installed. Install Go 1.26+ from https://go.dev/dl or your OS package manager."
command -v node >/dev/null 2>&1 ||
    fail "Node.js is not installed. Install Node 20+ from https://nodejs.org."
command -v npm >/dev/null 2>&1 ||
    fail "npm is not installed. Install Node 20+ (it includes npm)."

# Let a Go older than go.mod fetch the required toolchain (if needed).
export GOTOOLCHAIN="${GOTOOLCHAIN:-auto}"

NODE_MAJOR="$(node -p 'process.versions.node.split(".")[0]')"
if [ "$NODE_MAJOR" -lt 20 ]; then
    fail "Node 20+ is required (found $(node -v)). Upgrade from https://nodejs.org."
fi

mkdir -p "$BIN_DIR"

if [ -f "$WEB_DIR/package-lock.json" ]; then
    say "Installing frontend dependencies (npm ci)"
    (cd "$WEB_DIR" && npm ci)
else
    say "Installing frontend dependencies (npm install)"
    (cd "$WEB_DIR" && npm install)
fi

say "Building frontend (TypeScript + Vite)"
(cd "$WEB_DIR" && npm run build)

say "Building Go binary (CGO_ENABLED=0)"
CGO_ENABLED=0 go build -trimpath -o "$BIN" ./cmd/auditd

say "Built $BIN"
printf 'Run: %s\n' "$BIN"