#!/usr/bin/env bash
# Build the frontend and the Go binary on macOS/Linux.
set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
BIN="$ROOT/bin/agent-context-insights"

# Delegate the build (frontend + Go, consistent flags + tool checks) to the canonical script.
exec "$ROOT/scripts/build-app.sh" "$BIN"