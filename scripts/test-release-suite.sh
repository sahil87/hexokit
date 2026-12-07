#!/usr/bin/env bash
set -euo pipefail

# scripts/test-release-suite.sh — Run the release tooling tests.
#
# Each suite runs in its own process: test-release.sh puts a fake git on PATH,
# and the tag lookup test must see real git tag sorting.

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
"$script_dir/test-release.sh"
"$script_dir/test-latest-release-tag.sh"
