#!/usr/bin/env bash
# Validate CHANGELOG.md is consistent with the current version / release tag.
# Usage: scripts/changelog-check.sh [--tag vX.Y.Z] [--expect-unreleased-empty]
#   default: check that CHANGELOG has an entry for the version in VERSION
#   --tag X.Y.Z   check that specific version instead of VERSION
#   --expect-unreleased-empty   require the [Unreleased] section to be empty (pre-release cleanup)
# Exit non-zero (fail) if the changelog is inconsistent. Used by release.yml + `make changelog-check`.
set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

TAG_VERSION=""
EXPECT_EMPTY=0
while [ $# -gt 0 ]; do
  case "$1" in
    --tag) TAG_VERSION="${2:-}"; shift 2 ;;
    --expect-unreleased-empty) EXPECT_EMPTY=1; shift ;;
    -h|--help) sed -n '2,12p' "$0" | grep '^#' | sed 's/^# //'; exit 0 ;;
    *) echo "unknown arg: $1" >&2; exit 1 ;;
  esac
done

CHANGELOG="CHANGELOG.md"
[ -f "$CHANGELOG" ] || { echo "changelog-check: no $CHANGELOG" >&2; exit 1; }

VERSION_FILE="$(cat VERSION 2>/dev/null || true)"
CHECK_VERSION="${TAG_VERSION:-$VERSION_FILE}"

fail() { printf 'changelog-check: %s\n' "$*" >&2; exit 1; }

[ -n "$CHECK_VERSION" ] || fail "no version to check (VERSION empty and no --tag)"

# 1) There must be a released entry for the checked version.
if ! grep -qE "^## \[${CHECK_VERSION}\]" "$CHANGELOG"; then
  fail "CHANGELOG has no entry for version [$CHECK_VERSION] (VERSION=${VERSION_FILE:-?}). Add a '## [$CHECK_VERSION] - YYYY-MM-DD' section."
fi

# 2) The entry should not be empty of content (at least one subsection/bullet under it).
#    Find the block from this heading to the next '## [' heading.
block="$(awk -v v="[$CHECK_VERSION]" 'index($0, "## " v)==1{f=1} f{print} f && /^## \[/ && !index($0,"## " v){exit}' "$CHANGELOG")"
if [ -z "$block" ] || ! printf '%s' "$block" | grep -qE '^\s*[-*]|^### '; then
  fail "CHANGELOG entry [$CHECK_VERSION] has no content (no bullet/subsection)."
fi

# 3) Optional: require Unreleased to be empty (clean before cutting a release).
if [ "$EXPECT_EMPTY" -eq 1 ]; then
  unreleased="$(awk '/^## \[Unreleased\]/{f=1;next} /^## \[/{f=0} f' "$CHANGELOG")"
  if [ -n "$(printf '%s' "$unreleased" | tr -d '[:space:]')" ]; then
    fail "CHANGELOG [Unreleased] is not empty; move items into [$CHECK_VERSION] before releasing."
  fi
fi

echo "changelog-check: OK (version [$CHECK_VERSION] present with content; Unreleased $([ "$EXPECT_EMPTY" -eq 1 ] && echo empty || echo 'not enforced'))"
