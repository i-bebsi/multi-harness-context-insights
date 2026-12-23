#!/usr/bin/env bash
# Bump the application version across all locations (single source of truth).
# Usage: scripts/bump-version.sh <x.y.z> [--changelog "<body>"]
#   Updates: VERSION, internal/api/api.go (Version var), desktop/package.json,
#            desktop/src-tauri/Cargo.toml, desktop/src-tauri/tauri.conf.json,
#            web/package.json, and CHANGELOG.md.
# Commits nothing; review, then commit/tag yourself.
set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

NEW_VERSION=""
CHANGELOG_BODY=""

usage() {
  cat <<EOF
Usage: $0 <x.y.z> [--changelog "<body>"]

Bumps VERSION and updates every location that carries the version:
  - VERSION
  - internal/api/api.go        (var Version = "...")
  - desktop/package.json       ("version": "...")
  - desktop/src-tauri/Cargo.toml (version = "...")
  - desktop/src-tauri/tauri.conf.json ("version": "...")
  - web/package.json           ("version": "...")
  - CHANGELOG.md               (adds a [x.y.z] entry under Unreleased)

Options:
  --changelog "<text>"   body for the new changelog entry (optional)
  -h, --help             show this help
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --changelog) CHANGELOG_BODY="${2:-}"; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    -*) echo "unknown option: $1" >&2; usage; exit 1 ;;
    *) NEW_VERSION="$1"; shift ;;
  esac
done

if ! [[ "$NEW_VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+([-.][0-9A-Za-z.-]+)?$ ]]; then
  echo "error: version must look like x.y.z (got: '${NEW_VERSION}')" >&2
  exit 1
fi

echo "==> Bumping version to $NEW_VERSION"
python3 - "$NEW_VERSION" "$CHANGELOG_BODY" <<'PY'
import datetime
import re
import sys
from pathlib import Path

new = sys.argv[1]
body = sys.argv[2]

# 1) VERSION
Path("VERSION").write_text(new + "\n")

# 2) internal/api/api.go  (var Version = "...")
api = Path("internal/api/api.go")
s = api.read_text()
s2, n = re.subn(r'^(var Version = ")[^"]*(".*)$', rf'\g<1>{new}\g<2>', s, count=1, flags=re.M)
if n != 1:
    sys.exit("error: could not locate 'var Version = ...' in internal/api/api.go")
api.write_text(s2)

# 3) desktop/package.json  ("version": "...")  -- first occurrence only
pj = Path("desktop/package.json")
s = pj.read_text()
s2, n = re.subn(r'("version": ")\d+\.\d+\.\d+([" \n])', rf'\g<1>{new}\g<2>', s, count=1)
if n != 1:
    sys.exit("error: could not locate version in desktop/package.json")
pj.write_text(s2)

# 4) desktop/src-tauri/Cargo.toml  (version = "...")  -- first occurrence only
ct = Path("desktop/src-tauri/Cargo.toml")
s = ct.read_text()
s2, n = re.subn(r'^(version = ")[^"]*(".*)$', rf'\g<1>{new}\g<2>', s, count=1, flags=re.M)
if n != 1:
    sys.exit("error: could not locate version in desktop/src-tauri/Cargo.toml")
ct.write_text(s2)

# 5) desktop/src-tauri/tauri.conf.json  ("version": "...")  -- first occurrence only
tc = Path("desktop/src-tauri/tauri.conf.json")
s = tc.read_text()
s2, n = re.subn(r'("version": ")\d+\.\d+\.\d+(["\s])', rf'\g<1>{new}\g<2>', s, count=1)
if n != 1:
    sys.exit("error: could not locate version in desktop/src-tauri/tauri.conf.json")
tc.write_text(s2)

# 6) web/package.json  ("version": "...")  -- first occurrence only
wp = Path("web/package.json")
s = wp.read_text()
s2, n = re.subn(r'("version": ")\d+\.\d+\.\d+(["\s])', rf'\g<1>{new}\g<2>', s, count=1)
if n != 1:
    sys.exit("error: could not locate version in web/package.json")
wp.write_text(s2)

# 7) CHANGELOG.md — ensure [Unreleased], then add the new version entry under it.
ch = Path("CHANGELOG.md")
if not ch.exists():
    ch.write_text("# Changelog\n\nAll notable changes to this project.\n\n## [Unreleased]\n\n")
s = ch.read_text()
if not re.search(r"^## \[Unreleased\]", s, flags=re.M):
    s = re.sub(r"^## \[", "## [Unreleased]\n\n\\0", s, count=1, flags=re.M)
if re.search(rf"^## \[{re.escape(new)}\]", s, flags=re.M):
    print(f"    changelog: entry [{new}] already present; leaving as-is")
else:
    today = datetime.date.today().isoformat()
    lines = [f"## [{new}] - {today}", ""]
    lines.append(body.rstrip("\n") if body else f"### Added\n- (describe changes for {new})")
    lines.append("")
    block = "\n".join(lines)
    ur = s.find("## [Unreleased]")
    line_end = s.find("\n", ur) + 1
    s = s[:line_end] + "\n" + block + s[line_end:]
    ch.write_text(s)
PY

echo "==> Done. New version: $NEW_VERSION"
echo "    Verify: grep -R \"$NEW_VERSION\" VERSION internal/api/api.go desktop/package.json desktop/src-tauri/Cargo.toml desktop/src-tauri/tauri.conf.json web/package.json CHANGELOG.md"