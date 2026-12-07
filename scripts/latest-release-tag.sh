#!/usr/bin/env bash
set -euo pipefail

# scripts/latest-release-tag.sh — Print the newest stable release tag.
#
# The What's new Pages build publishes release posts through this tag. Only
# plain vMAJOR.MINOR.PATCH tags qualify: version sort puts v3.29.10 above
# v3.29.1, and prerelease tags such as v3.30.0-rc1 are skipped. A repository
# without one fails closed rather than publishing an unbounded feed.

latest="$(git tag -l 'v*' --sort=-v:refname | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | head -n1)" || true
if [ -z "$latest" ]; then
  echo "no release tag found" >&2
  exit 1
fi
printf '%s\n' "$latest"
