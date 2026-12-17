#!/usr/bin/env bash
# Offline unit/smoke tests for scripts/ensure-pinned-tmux.sh.
# Exercises: valid tarball download + SHA256 verify + atomic install, cache-hit
# skipping network, fail-closed checksum mismatch, and cached version mismatch
# repair.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ENSURE="$SCRIPT_DIR/ensure-pinned-tmux.sh"

fail() {
  printf 'FAIL: %s\n' "$*" >&2
  exit 1
}

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  else
    shasum -a 256 "$1" | awk '{print $1}'
  fi
}

case "$(uname -s)" in
  Linux)  os="linux";  os_upper="LINUX" ;;
  Darwin) os="darwin"; os_upper="DARWIN" ;;
  *)      fail "unsupported test OS: $(uname -s)" ;;
esac
case "$(uname -m)" in
  x86_64|amd64)  arch="amd64"; arch_upper="AMD64" ;;
  aarch64|arm64) arch="arm64"; arch_upper="ARM64" ;;
  *)             fail "unsupported test arch: $(uname -m)" ;;
esac

work="$(mktemp -d "${TMPDIR:-/tmp}/rk-test-pinned-tmux.XXXXXXXX")"
trap 'rm -rf -- "$work"' EXIT

version="3.8a-test1"
tarball_dir="$work/releases/v${version}"
mkdir -p "$tarball_dir" "$work/pkg" "$work/cache" "$work/nocurl"

cat > "$work/pkg/tmux" <<EOF
#!/bin/sh
if [ "\${1:-}" = "-V" ]; then
  echo "tmux ${version}"
  exit 0
fi
echo "fake pinned tmux"
EOF
chmod 0755 "$work/pkg/tmux"

tarball="$tarball_dir/tmux-${version}-${os}-${arch}.tar.gz"
tar -czf "$tarball" -C "$work/pkg" tmux
good_sha="$(sha256_file "$tarball")"
bad_sha="0000000000000000000000000000000000000000000000000000000000000000"

write_pin() {
  local dest="$1" sha="$2"
  cat > "$dest" <<EOF
TMUX_VERSION=${version}
SHA256_DARWIN_AMD64=${sha}
SHA256_DARWIN_ARM64=${sha}
SHA256_LINUX_AMD64=${sha}
SHA256_LINUX_ARM64=${sha}
EOF
}

write_pin "$work/pin-bad.env" "$bad_sha"
write_pin "$work/pin-good.env" "$good_sha"

# 1. Checksum mismatch fails closed and installs nothing.
if out="$(
  RK_TMUX_PIN_FILE="$work/pin-bad.env" \
  RK_TMUX_CACHE_DIR="$work/cache" \
  RK_TMUX_DOWNLOAD_BASE_URL="file://$work/releases" \
  "$ENSURE" 2>"$work/bad.err"
)"; then
  fail "checksum mismatch unexpectedly succeeded (stdout=$out)"
fi
grep -Fq "SHA256 mismatch" "$work/bad.err" || fail "missing SHA256 mismatch error: $(cat "$work/bad.err")"
[[ ! -e "$work/cache/$version/bin/tmux" ]] || fail "checksum mismatch left binary in cache"

# 2. Valid tarball downloads, verifies SHA256, installs atomically, and prints bin dir.
bin_dir="$(
  RK_TMUX_PIN_FILE="$work/pin-good.env" \
  RK_TMUX_CACHE_DIR="$work/cache" \
  RK_TMUX_DOWNLOAD_BASE_URL="file://$work/releases" \
  "$ENSURE"
)"
[[ "$bin_dir" == "$work/cache/$version/bin" ]] || fail "unexpected bin_dir: $bin_dir"
[[ -x "$bin_dir/tmux" ]] || fail "installed tmux is not executable"
[[ "$("$bin_dir/tmux" -V)" == "tmux ${version}" ]] || fail "installed tmux -V mismatch"

# 3. Cache hit skips network completely (stub curl fails if invoked).
cat > "$work/nocurl/curl" <<'EOF'
#!/bin/sh
echo "curl must not be called on cache hit" >&2
exit 99
EOF
chmod 0755 "$work/nocurl/curl"

cached_dir="$(
  PATH="$work/nocurl:$PATH" \
  RK_TMUX_PIN_FILE="$work/pin-good.env" \
  RK_TMUX_CACHE_DIR="$work/cache" \
  RK_TMUX_DOWNLOAD_BASE_URL="http://127.0.0.1:1/unreachable" \
  "$ENSURE"
)"
[[ "$cached_dir" == "$bin_dir" ]] || fail "cache hit returned unexpected dir: $cached_dir"

# 4. Stale/mismatched cached binary triggers re-download and repair.
cat > "$bin_dir/tmux" <<'EOF'
#!/bin/sh
echo "tmux 3.4"
EOF
chmod 0755 "$bin_dir/tmux"

repaired_dir="$(
  RK_TMUX_PIN_FILE="$work/pin-good.env" \
  RK_TMUX_CACHE_DIR="$work/cache" \
  RK_TMUX_DOWNLOAD_BASE_URL="file://$work/releases" \
  "$ENSURE"
)"
[[ "$repaired_dir" == "$bin_dir" ]] || fail "repair returned unexpected dir: $repaired_dir"
[[ "$("$repaired_dir/tmux" -V)" == "tmux ${version}" ]] || fail "repair did not overwrite stale tmux binary"

echo "Pinned tmux script tests passed"
