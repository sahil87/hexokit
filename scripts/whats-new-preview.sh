#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
preview_dir="$(mktemp -d)"
server_pid=""

cleanup() {
  if [ -n "$server_pid" ]; then
    kill "$server_pid" 2>/dev/null || true
    wait "$server_pid" 2>/dev/null || true
  fi
  rm -rf -- "$preview_dir"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

latest="$("$repo_root/scripts/latest-release-tag.sh" 2>/dev/null || true)"
args=(--upcoming --output "$preview_dir/site" --serve)
if [ -n "$latest" ]; then
  args+=(--released-through "$latest")
fi

cd "$repo_root/app/backend"
go build -o "$preview_dir/whats-new" ./cmd/whats-new
"$preview_dir/whats-new" "${args[@]}" &
server_pid=$!
wait "$server_pid"
