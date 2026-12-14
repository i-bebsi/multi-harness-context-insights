#!/usr/bin/env bash
# Smoke test per run mode. Exits non-zero if any enabled mode fails.
# Usage: scripts/smoke-test.sh [--skip-desktop] [--keep]
#   (default)  test script mode + docker mode; desktop build if docker/desktop toolchain present
#   --skip-desktop   skip the desktop (Tauri) build check
#   --keep           leave built docker container/image around for inspection
set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

SKIP_DESKTOP=0
KEEP=0
for arg in "$@"; do
  case "$arg" in
    --skip-desktop) SKIP_DESKTOP=1 ;;
    --keep) KEEP=1 ;;
    -h|--help) sed -n '2,12p' "$0" | grep '^#' | sed 's/^# //'; exit 0 ;;
    *) echo "unknown arg: $arg" >&2; exit 1 ;;
  esac
done

PASS=0
FAIL=0
ok()   { printf '  \033[32m✓\033[0m %s\n' "$1"; PASS=$((PASS+1)); }
bad()  { printf '  \033[31m✗\033[0m %s\n' "$1"; FAIL=$((FAIL+1)); }

# Pick a free-ish port for the docker smoke test.
PORT="${SMOKE_PORT:-9199}"

echo "=== (a) script mode: build + --version ==="
if ./build.sh >/tmp/smoke-build.log 2>&1; then
  if ./bin/agent-context-insights --version >/tmp/smoke-ver.log 2>&1; then
    ok "build.sh + --version ($(cat /tmp/smoke-ver.log))"
  else
    bad "build.sh produced binary but --version failed"; cat /tmp/smoke-ver.log
  fi
else
  bad "build.sh failed"; tail -20 /tmp/smoke-build.log
fi

echo "=== (b) docker mode: build + run + /api/health ==="
if command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then
  if docker build -t harness-insights:smoke . >/tmp/smoke-docker-build.log 2>&1; then
    cid="$(docker run -d -p ${PORT}:9120 -v /tmp/smoke-data:/data harness-insights:smoke 2>/tmp/smoke-run.err || true)"
    if [ -z "$cid" ]; then
      bad "docker run failed"; cat /tmp/smoke-run.err
    else
      # wait for health
      healthy=0
      for _ in $(seq 1 30); do
        if curl -sf --max-time 2 "http://127.0.0.1:${PORT}/api/health" >/tmp/smoke-health.json 2>/dev/null; then
          healthy=1; break
        fi
        sleep 1
      done
      if [ "$healthy" -eq 1 ]; then
        ok "docker build+run+/api/health ($(grep -o '"version":"[^"]*"' /tmp/smoke-health.json))"
      else
        bad "docker container did not become healthy"; cat /tmp/smoke-health.json 2>/dev/null || true
      fi
      if [ "$KEEP" -eq 0 ]; then docker rm -f "$cid" >/dev/null 2>&1 || true; fi
    fi
    if [ "$KEEP" -eq 0 ]; then docker rmi harness-insights:smoke >/dev/null 2>&1 || true; fi
  else
    bad "docker build failed"; tail -20 /tmp/smoke-docker-build.log
  fi
else
  echo "  (skip) docker not available"
fi

echo "=== (c) desktop mode: build engine + tauri build (if toolchain) ==="
if [ "$SKIP_DESKTOP" -eq 0 ]; then
  if command -v cargo >/dev/null 2>&1 && command -v rustc >/dev/null 2>&1 && command -v npm >/dev/null 2>&1; then
    export PATH="$HOME/.cargo/bin:$PATH"
    if bash desktop/src-tauri/build-engine.sh >/tmp/smoke-engine.log 2>&1; then
      ok "build-engine.sh (frontend + Go sidecar)"
    else
      bad "build-engine.sh failed"; tail -20 /tmp/smoke-engine.log
    fi
    # Full tauri build is slower and produces installers; run in CI, skip here by default.
    if [ "${SMOKE_DESKTOP_FULL:-0}" = "1" ]; then
      if (cd desktop && npm run build >/tmp/smoke-tauri.log 2>&1); then
        ok "tauri build (installer)"
      else
        bad "tauri build failed"; tail -20 /tmp/smoke-tauri.log
      fi
    else
      echo "  (skip) full tauri installer build (set SMOKE_DESKTOP_FULL=1 to enable; normally done in CI)"
    fi
  else
    echo "  (skip) rust/cargo/npm not available"
  fi
else
  echo "  (skip) desktop (--skip-desktop)"
fi

echo
echo "=== summary: ${PASS} passed, ${FAIL} failed ==="
[ "$FAIL" -eq 0 ]
