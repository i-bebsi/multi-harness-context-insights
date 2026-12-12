#!/usr/bin/env bash
# Build (unless asked) and run the Agent Context Insights dashboard.
set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
BIN="$ROOT/bin/agent-context-insights"

BUILD=1
BUILD_ONLY=0
APP_ARGS=()

usage() {
    cat <<EOF
Usage: ./run.sh [options] [app flags...]

Builds the frontend and Go binary, then starts the dashboard.

Options:
  --build-only   Build the frontend/binary and exit
  --no-build     Skip the build; use the existing bin/agent-context-insights
  -h, --help     Show this help

Other flags are passed to the app, for example:
  ./run.sh --host 192.168.1.13 --port 9120
  ./run.sh --once
EOF
}

for arg in "$@"; do
    case "$arg" in
        --build-only)
            BUILD=0
            BUILD_ONLY=1
            ;;
        --no-build)
            BUILD=0
            ;;
        -h|--help)
            usage
            exit 0
            ;;
        *)
            APP_ARGS+=("$arg")
            ;;
    esac
done

if [ "$BUILD_ONLY" -eq 1 ]; then
    "$ROOT/build.sh"
    exit 0
fi

if [ "$BUILD" -eq 1 ]; then
    "$ROOT/build.sh"
fi

if [ ! -x "$BIN" ]; then
    printf 'error: binary not found or not executable: %s\n' "$BIN" >&2
    printf 'Run ./run.sh without --no-build first.\n' >&2
    exit 1
fi

if [ "${#APP_ARGS[@]}" -gt 0 ]; then
    exec "$BIN" "${APP_ARGS[@]}"
fi
exec "$BIN"