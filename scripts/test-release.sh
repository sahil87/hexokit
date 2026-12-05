#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
test_root="$(mktemp -d)"
trap 'rm -rf -- "$test_root"' EXIT
mkdir -p "$test_root"/{scripts,bin,without-go,app,docs/whats-new}
cp "$repo_root/scripts/release.sh" "$test_root/scripts/"
ln -s "$repo_root/app/backend" "$test_root/app/backend"
cp -R "$repo_root/docs/whats-new/_shared" "$test_root/docs/whats-new/"
export RELEASE_TEST_ROOT="$test_root"
export PATH="$test_root/bin:$PATH"

# All release git operations stay in this fixture, including the simulated tag and push.
cat > "$test_root/bin/git" <<'STUB'
#!/usr/bin/env bash
set -euo pipefail
[[ "$1" == "-C" && "$2" == "$RELEASE_TEST_ROOT"* ]]
shift 2
case "$1" in
  rev-parse) echo "$RELEASE_TEST_ROOT" ;;
  status) ;;
  branch) echo main ;;
  tag)
    if [[ "$2" == "-l" ]]; then
      echo v3.25.4
    else
      echo "$*" >> "$RELEASE_TEST_ROOT/git-calls"
    fi
    ;;
  push) echo "$*" >> "$RELEASE_TEST_ROOT/git-calls" ;;
  *) exit 1 ;;
esac
STUB
cat > "$test_root/without-go/go" <<'STUB'
#!/usr/bin/env bash
echo "go called" >> "$RELEASE_TEST_ROOT/go-calls"
echo "go unavailable" >&2
exit 127
STUB
chmod +x "$test_root/bin/git" "$test_root/without-go/go"

fail() {
  echo "$*" >&2
  exit 1
}

run_case() {
  local bump="$1" version="$2" warning="$3" output warnings
  : > "$test_root/git-calls"
  output="$("$test_root/scripts/release.sh" "$bump" 2>&1)" || fail "$bump release failed: $output"
  warnings="$(sed -n '/^warning:/p' <<< "$output")"
  [[ "$warnings" == "$warning" ]] || fail "$bump release expected warning '${warning}', got: $output"
  [[ "$(cat "$test_root/git-calls")" == "$(printf 'tag v%s\npush origin v%s' "$version" "$version")" ]] ||
    fail "$bump release did not tag and push v$version"
  echo "Verified $bump release v$version${warning:+ with warning}"
}

write_post() {
  local id="$1" status="$2"
  local post_dir="$test_root/docs/whats-new/$id"
  mkdir -p "$post_dir"
  cat > "$post_dir/index.html" <<HTML
<!doctype html><html><head>
<title>Test post</title>
<meta name="description" content="A teaser">
<meta name="hexokit:status" content="$status">
<meta name="robots" content="noindex">
<link rel="stylesheet" href="../_shared/banner.css">
<script src="../_shared/banner.js" defer></script>
</head><body></body></html>
HTML
}

minor_warning="warning: no published what's-new post for 3.26 (docs/whats-new/3.26/). Releasing anyway."
major_warning="warning: no published what's-new post for 4.0 (docs/whats-new/4.0/). Releasing anyway."
check_warning="warning: could not check for a what's-new post for 3.26 (docs/whats-new/3.26/). Releasing anyway."

run_case minor 3.26.0 "$minor_warning"
run_case major 4.0.0 "$major_warning"
write_post 3.26 draft
write_post 4.0 draft
run_case minor 3.26.0 "$minor_warning"
run_case major 4.0.0 "$major_warning"
write_post 3.26 published
write_post 4.0 published
run_case minor 3.26.0 ""
run_case major 4.0.0 ""

write_post 3.25 published
PATH="$test_root/without-go:$PATH" run_case patch 3.25.5 ""
[[ ! -e "$test_root/go-calls" ]] || fail "patch release called the post checker"
PATH="$test_root/without-go:$PATH" run_case minor 3.26.0 "$check_warning"
[[ -s "$test_root/go-calls" ]] || fail "minor release did not exercise the unavailable checker"

write_post 3.26 unknown
run_case minor 3.26.0 "$check_warning"
