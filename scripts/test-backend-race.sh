#!/usr/bin/env bash
# Run the full Go backend suite under -race with pinned sahil87/tmux prepended
# to PATH (skipped when RK_TEST_STOCK_TMUX=1).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

if [[ "${RK_TEST_STOCK_TMUX:-}" != "1" ]]; then
  PATH="$("$SCRIPT_DIR/ensure-pinned-tmux.sh"):$PATH"
  export PATH
fi

cd "$REPO_ROOT/app/backend"
if [[ $# -eq 0 ]]; then
  set -- ./...
fi
env -u TMUX -u TMUX_PANE go test -race -json "$@" | node ../../scripts/go-test-progress.mjs
