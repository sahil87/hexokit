#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
lookup="$repo_root/scripts/latest-release-tag.sh"
test_root="$(mktemp -d)"
trap 'rm -rf -- "$test_root"' EXIT

fail() {
  echo "$*" >&2
  exit 1
}

make_repo() {
  local dir="$1"
  mkdir -p "$dir"
  git -C "$dir" init -q
  git -C "$dir" -c user.name=test -c user.email=test@example.com commit -q --allow-empty -m init
}

tag() {
  git -C "$1" tag "$2"
}

repo="$test_root/releases"
make_repo "$repo"
tag "$repo" v3.9.0
tag "$repo" v3.29.1
tag "$repo" v3.29.10
tag "$repo" v4
tag "$repo" v4.0.0.1
tag "$repo" nightly

output="$(cd "$repo" && "$lookup")"
[[ "$output" == "v3.29.10" ]] || fail "latest tag = '$output', want v3.29.10"

# A prerelease above the newest stable tag does not win.
tag "$repo" v3.30.0-rc1
output="$(cd "$repo" && "$lookup")"
[[ "$output" == "v3.29.10" ]] || fail "prerelease tag selected: '$output'"

empty="$test_root/empty"
make_repo "$empty"
if output="$(cd "$empty" && "$lookup" 2>&1)"; then
  fail "expected the lookup to fail in a repository without release tags"
fi
[[ "$output" == *"no release tag found"* ]] || fail "missing no-tag message: $output"

prerelease="$test_root/prerelease"
make_repo "$prerelease"
tag "$prerelease" v3.30.0-rc1
if output="$(cd "$prerelease" && "$lookup" 2>&1)"; then
  fail "expected the lookup to fail with only prerelease tags"
fi
[[ "$output" == *"no release tag found"* ]] || fail "missing no-tag message for prerelease-only tags: $output"

echo "Verified latest release tag selection"
