#!/usr/bin/env bash
# Sync the Harness Insights snapshot into the Docker data dir and restart the
# container so the dashboard shows the latest ingested data.
#
# Snapshot mode: the server/container only SERVES a copy of the data. The real
# DB lives on the machine that ingests the harnesses. This script copies the
# source DB (and optional pricing.json) into ./data (or a remote target) and
# restarts the container.
#
# Usage:
#   ./sync.sh                     # local: copy source DB -> ./data, restart compose
#   ./sync.sh --once              # copy only, do NOT restart
#   ./sync.sh --source PATH       # custom source DB (default ~/.agent-context-insights/insights.db)
#   ./sync.sh --remote user@host  # copy via scp to a remote server, then restart there
#   ./sync.sh --help              # this help
set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
cd "$ROOT"

SOURCE_DB="${AGENT_CONTEXT_INSIGHTS_DB:-$HOME/.agent-context-insights/insights.db}"
SOURCE_PRICING="$HOME/.agent-context-insights/pricing.json"
REMOTE=""
RESTART=1
DATA_DIR="$ROOT/data"

usage() { sed -n '2,20p' "$0" | grep '^#' | sed 's/^# //'; exit 0; }

for arg in "$@"; do
    case "$arg" in
        --once)    RESTART=0 ;;
        --source=*) SOURCE_DB="${arg#--source=}" ;;
        --remote=*) REMOTE="${arg#--remote=}" ;;
        -h|--help) usage ;;
        *) echo "unknown arg: $arg" >&2; usage ;;
    esac
done

if ! command -v sqlite3 >/dev/null 2>&1; then
    echo "error: sqlite3 is required." >&2
    exit 1
fi
if [ ! -f "$SOURCE_DB" ]; then
    echo "error: source DB not found: $SOURCE_DB" >&2
    echo "Set AGENT_CONTEXT_INSIGHTS_DB or pass --source=PATH if it's elsewhere." >&2
    exit 1
fi

echo "==> Harness Insights sync"
echo "    source : $SOURCE_DB"

# On the source machine the app may keep the DB in WAL mode: a plain `cp` of the
# main file can miss un-checkpointed rows. Taking a live backup gives a consistent
# snapshot and works even while the source app is running.
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
echo "    backup : taking consistent SQLite backup..."
sqlite3 "$SOURCE_DB" ".backup '$TMP/insights.db'"

if [ -n "$REMOTE" ]; then
    echo "    target : $REMOTE:$DATA_DIR (scp)"
    ssh "$REMOTE" "mkdir -p '$DATA_DIR'"
    scp -q "$TMP/insights.db" "$REMOTE:$DATA_DIR/insights.db"
    if [ -f "$SOURCE_PRICING" ]; then
        scp -q "$SOURCE_PRICING" "$REMOTE:$DATA_DIR/pricing.json"
    fi
    if [ "$RESTART" -eq 1 ]; then
        echo "    restart: restarting remote container..."
        ssh "$REMOTE" "cd '$ROOT' && docker compose restart harness-insights"
    fi
else
    echo "    target : $DATA_DIR (local)"
    mkdir -p "$DATA_DIR"
    cp "$TMP/insights.db" "$DATA_DIR/insights.db"
    if [ -f "$SOURCE_PRICING" ]; then
        cp "$SOURCE_PRICING" "$DATA_DIR/pricing.json"
    fi
    if [ "$RESTART" -eq 1 ]; then
        if ! docker ps --format '{{.Names}}' | grep -qx harness-insights; then
            echo "    warn   : container 'harness-insights' not running; starting it."
            docker compose up -d
        else
            echo "    restart: docker compose restart harness-insights"
            docker compose restart harness-insights
        fi
    else
        echo "    done   : copied (--once); restart skipped."
    fi
fi

echo "==> done"
