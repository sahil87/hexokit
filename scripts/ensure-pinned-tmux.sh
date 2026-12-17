#!/usr/bin/env bash
# Download, SHA256-verify (fail-closed), and cache the pinned sahil87/tmux
# release defined in configs/tmux/pinned-version.env, then print the cached
# bin directory path on stdout (suitable for PATH prepending).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
PIN_FILE="${RK_TMUX_PIN_FILE:-$REPO_ROOT/configs/tmux/pinned-version.env}"

if [[ ! -f "$PIN_FILE" ]]; then
  echo "ERROR: pinned tmux manifest not found at $PIN_FILE" >&2
  exit 1
fi

# shellcheck disable=SC1090
source "$PIN_FILE"

if [[ -z "${TMUX_VERSION:-}" || ! "$TMUX_VERSION" =~ ^[A-Za-z0-9._-]+$ ]]; then
  echo "ERROR: invalid or missing TMUX_VERSION in $PIN_FILE" >&2
  exit 1
fi

case "$(uname -s)" in
  Linux)  os="linux";  os_upper="LINUX" ;;
  Darwin) os="darwin"; os_upper="DARWIN" ;;
  *)      echo "ERROR: unsupported OS: $(uname -s)" >&2; exit 1 ;;
esac

case "$(uname -m)" in
  x86_64|amd64)  arch="amd64"; arch_upper="AMD64" ;;
  aarch64|arm64) arch="arm64"; arch_upper="ARM64" ;;
  *)             echo "ERROR: unsupported architecture: $(uname -m)" >&2; exit 1 ;;
esac

checksum_var="SHA256_${os_upper}_${arch_upper}"
expected_sha="${!checksum_var:-}"
if [[ ! "$expected_sha" =~ ^[0-9a-f]{64}$ ]]; then
  echo "ERROR: missing or invalid ${checksum_var} in $PIN_FILE" >&2
  exit 1
fi

cache_root="${RK_TMUX_CACHE_DIR:-${XDG_CACHE_HOME:-$HOME/.cache}/hexokit/tmux}"
bin_dir="$cache_root/$TMUX_VERSION/bin"
target_bin="$bin_dir/tmux"
want_version="tmux $TMUX_VERSION"

if [[ -x "$target_bin" ]] && [[ "$("$target_bin" -V 2>/dev/null || true)" == "$want_version" ]]; then
  printf '%s\n' "$bin_dir"
  exit 0
fi

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    echo "ERROR: neither sha256sum nor shasum found — cannot verify tmux archive" >&2
    return 1
  fi
}

tmp_dir="$(mktemp -d "${TMPDIR:-/tmp}/rk-pinned-tmux.XXXXXXXX")"
staged_bin=""
cleanup() {
  rm -rf -- "$tmp_dir"
  if [[ -n "$staged_bin" ]]; then
    rm -f -- "$staged_bin"
  fi
}
trap cleanup EXIT

base_url="${RK_TMUX_DOWNLOAD_BASE_URL:-https://github.com/sahil87/tmux/releases/download}"
tarball_name="tmux-${TMUX_VERSION}-${os}-${arch}.tar.gz"
url="${base_url%/}/v${TMUX_VERSION}/${tarball_name}"
archive="$tmp_dir/$tarball_name"

echo "ensure-pinned-tmux: downloading $url" >&2
curl -fsSL --retry 3 --connect-timeout 20 --max-time 120 "$url" -o "$archive"

actual_sha="$(sha256_file "$archive")"
if [[ "$actual_sha" != "$expected_sha" ]]; then
  echo "ERROR: SHA256 mismatch for $tarball_name: got $actual_sha, expected $expected_sha" >&2
  exit 1
fi

mkdir -p "$tmp_dir/extract"
tar -xzf "$archive" -C "$tmp_dir/extract"
if [[ -f "$tmp_dir/extract/tmux" ]]; then
  extracted="$tmp_dir/extract/tmux"
elif [[ -f "$tmp_dir/extract/bin/tmux" ]]; then
  extracted="$tmp_dir/extract/bin/tmux"
else
  echo "ERROR: archive $tarball_name does not contain tmux or bin/tmux" >&2
  exit 1
fi

chmod 0755 "$extracted"
got_version="$("$extracted" -V 2>/dev/null || true)"
if [[ "$got_version" != "$want_version" ]]; then
  echo "ERROR: extracted tmux reported '$got_version', expected '$want_version'" >&2
  exit 1
fi

mkdir -p "$bin_dir"
staged_bin="$bin_dir/.tmux.tmp.$$.$RANDOM"
cp "$extracted" "$staged_bin"
chmod 0755 "$staged_bin"
mv -f "$staged_bin" "$target_bin"
staged_bin=""

printf '%s\n' "$bin_dir"
