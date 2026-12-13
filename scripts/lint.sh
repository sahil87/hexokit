#!/usr/bin/env bash
set -euo pipefail

# Backend lint gate: golangci-lint v2 with the config at app/backend/.golangci.yml.
# The pinned version is built from source into a repo-local, gitignored dir —
# never a global install, never the PATH copy.
GOLANGCI_LINT_VERSION=v2.15.0
# The install builds with a pinned toolchain, which must be at least the
# module's `go` version: a linter built by an older Go cannot type-check the
# module. It is pinned rather than left to Go's automatic switch because the
# switch follows the proxy's version list, which can name a patch release
# before its checksums are published (go1.26.12, 2026-12-08) and fail the gate
# for reasons that have nothing to do with the code. Pin a published patch;
# bump it with the module's `go` line.
GOLANGCI_LINT_TOOLCHAIN=go1.27.4

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
TOOL_DIR="$REPO_ROOT/.cache/bin"
BIN="$TOOL_DIR/golangci-lint"

installed_version() {
  [ -x "$BIN" ] || return 1
  # "golangci-lint has version 2.15.0 built with ..." — pin carries a "v" prefix.
  "$BIN" version 2>/dev/null | sed -n 's/^golangci-lint has version \([^ ]*\) .*/v\1/p'
}

if [ "$(installed_version || true)" != "$GOLANGCI_LINT_VERSION" ]; then
  echo "Installing golangci-lint $GOLANGCI_LINT_VERSION into $TOOL_DIR"
  mkdir -p "$TOOL_DIR"
  (cd "$REPO_ROOT/app/backend" && GOTOOLCHAIN="$GOLANGCI_LINT_TOOLCHAIN" GOBIN="$TOOL_DIR" go install \
    "github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$GOLANGCI_LINT_VERSION")
fi

cd "$REPO_ROOT/app/backend"
exec "$BIN" run ./...
