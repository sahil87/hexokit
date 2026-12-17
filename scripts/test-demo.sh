#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
pinned_tmux_dir="$("$repo_root/scripts/ensure-pinned-tmux.sh")"
export PATH="$pinned_tmux_dir:$PATH"
fixture="$(mktemp -d /tmp/rk-test-demo.XXXXXXXX)"
trap 'rm -rf -- "$fixture"' EXIT
mkdir -p "$fixture"/{scripts,bin,.demo,configs/tmux,app/{frontend,desktop}/tests/demo}
cp -R "$repo_root/app/backend" "$fixture/app/"
cp "$repo_root/scripts/"{demo,e2e-env,ensure-pinned-tmux}.sh "$fixture/scripts/"
cp "$repo_root/configs/tmux/"{default.conf,pinned-version.env} "$fixture/configs/tmux/"
cp "$repo_root/"{.gitignore,justfile} "$fixture/"
cd "$fixture"

export GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE
git init -q -b main
git add app/backend configs/tmux
tree="$(git write-tree)"
empty_tree="$(git mktree </dev/null)"
commit_fixture() {
  local tree="$1" message="$2"
  shift 2
  git -c user.name='Demo Test' -c user.email='demo-test@example.invalid' commit-tree "$tree" -m "$message" "$@"
}
base="$(commit_fixture "$tree" 'Buildable base')"
broken="$(commit_fixture "$empty_tree" 'Base without a backend')"
fork="$(commit_fixture "$tree" 'Newer base' -p "$base")"
head="$(commit_fixture "$tree" 'Feature head' -p "$fork")"
remote="$(commit_fixture "$tree" 'Updated remote base' -p "$fork")"
git update-ref refs/heads/main "$head"
git update-ref refs/heads/release/demo "$base"
git update-ref refs/remotes/origin/main "$base"
git update-ref refs/remotes/origin/release/demo "$remote"
base_sha="$(git rev-parse --short "$base")"
fork_sha="$(git rev-parse --short "$fork")"

cat > .fab-status.yaml <<'STATUS'
id: demo
STATUS
cat > bin/fab <<'STUB'
#!/bin/sh
[ "$*" = 'status get-base-branch demo' ] || exit 1
printf '%s\n' 'release/demo'
STUB

# Exercise teardown through a wrapper that needs a non-system PATH entry.
ln -s "$(type -P tmux)" bin/demo-real-tmux
cat > bin/tmux <<'STUB'
#!/bin/sh
# managed-by: rk agent-setup (tmux guard shim)
exec demo-real-tmux "$@"
STUB

cat > bin/pnpm <<'STUB'
#!/bin/sh
printf 'pnpm was invoked\n' >> "$DEMO_TEST_FIXTURE/pnpm-calls"
exit 1
STUB
chmod +x bin/{fab,pnpm,tmux}
export PATH="$fixture/bin:$PATH" DEMO_TEST_FIXTURE="$fixture"
export GH_TOKEN=fixture-credential RK_PORT=42001 RK_HOST=fixture-host RK_CONFIG_DIR="$fixture/config"
export TMUX_TMPDIR="$fixture/ambient-tmux" TMUX=fixture-socket TMUX_PANE=%9
export E2E_TMUX_FAMILY=fixture-family E2E_TMUX_SERVER=fixture-server

touch app/frontend/tests/demo/test-web.demo.ts app/desktop/tests/demo/test-shell.demo.ts
cat > app/backend/tests/demo/test-cli.demo <<'DEMO'
   # Indented comments and blank lines are ignored.

printf 'out'; printf 'err' >&2; exit 3
printf 'plain\n'
printf 'home=%s\nconfig=%s\nstate=%s\ndata=%s\ncache=%s\ntmux=%s\nwork=%s\n' "$HOME" "$XDG_CONFIG_HOME" "$XDG_STATE_HOME" "$XDG_DATA_HOME" "$XDG_CACHE_HOME" "$TMUX_TMPDIR" "$PWD"
printf 'port=%s\nhost=%s\nfamily=%s\nserver=%s\n' "$RK_PORT" "$RK_HOST" "$E2E_TMUX_FAMILY" "$DEMO_TMUX_SERVER"
printf 'inherited=%s,%s,%s,%s\n' "${TMUX-unset}" "${TMUX_PANE-unset}" "${GH_TOKEN-unset}" "${RK_CONFIG_DIR-unset}"
printf 'settings=%s,%s,%s\n' "$TERM" "$LANG" "$NO_COLOR"
printf 'path=%s\n' "$PATH"
if read -r value; then echo 'stdin was open'; else echo 'stdin was closed'; fi
test "$(command -v rk)" = "${HOME%/home}/bin/rk" && test "$(readlink "$(command -v rk)")" = hexokit && rk completion --help
gh pr view && gig roster && fab status && wt list && code-server --help && claude --help && codex --help
command -v launchctl systemctl
rk daemon start && tmux -L rk-daemon show-environment -g PATH
printf '```\n'
tmux -f /dev/null -L "$DEMO_TMUX_SERVER" new-session -d -s demo 'sleep 60' && tmux -L "$DEMO_TMUX_SERVER" display-message -p 'pid=#{pid}'
tmux -f /dev/null -S "$TMUX_TMPDIR/extra" new-session -d -s demo 'sleep 60' && tmux -S "$TMUX_TMPDIR/extra" display-message -p 'pid=#{pid}'
DEMO
printf '%s' "printf 'last'" >> app/backend/tests/demo/test-cli.demo

fail() {
  printf '%s\n' "$*" >&2
  exit 1
}

assert_line() {
  grep -Fxq -- "$2" "$1" || fail "Missing line in $1: $2"
}

assert_cleanup() {
  local transcript="$1" home_path rig pid stat tries
  local -a pids=()
  home_path="$(sed -n 's/^home=//p' "$transcript")"
  [[ "$home_path" == /tmp/rk-demo-cli.*/*/home ]] || fail "Missing CLI scratch path in $transcript"
  rig="${home_path%/home}"
  [[ ! -e "${rig%/*}" ]] || fail "CLI scratch root remains after $transcript"
  while IFS= read -r pid; do pids+=("$pid"); done < <(sed -n 's/^pid=//p' "$transcript")
  [[ ${#pids[@]} -eq 2 ]] || fail "Expected two private tmux servers in $transcript"
  for pid in "${pids[@]}"; do
    for (( tries=0; tries<20; tries++ )); do
      stat="$(ps -o stat= -p "$pid" || true)"
      [[ -z "$stat" || "$stat" == Z* ]] && break
      sleep 0.05
    done
    [[ -z "$stat" || "$stat" == Z* ]] || fail "Private tmux server $pid survived cleanup"
  done
}

if just demo missing > listing.out 2> listing.err; then
  fail "Unknown demo was accepted"
fi
for entry in 'test-cli (cli)' 'test-web (web)' 'test-shell (shell)'; do
  assert_line listing.err "  $entry"
done
for flag in --desktop-only --mobile-only; do
  if just demo test-cli "$flag" > flags.out 2> flags.err; then
    fail "CLI-only demo accepted $flag"
  fi
  grep -Fq 'require a web spec' flags.err || fail "Missing web-only flag diagnostic"
done

# Verify default demo.sh invocation prepends the pinned sahil87/tmux bin dir
# ahead of /usr/bin:/bin (overriding both /usr/bin/tmux and any ambient shim).
env -u RK_TEST_STOCK_TMUX just demo test-cli > pinned.out
transcript=.demo/test-cli-cli.md
pinned_home="$(sed -n 's/^home=//p' "$transcript")"
pinned_rig="${pinned_home%/home}"
git_bin="$(type -P git)"
assert_line "$transcript" "path=$pinned_rig/bin:${pinned_tmux_dir}:/usr/bin:/bin:${git_bin%/*}"
assert_line "$transcript" "PATH=$pinned_rig/bin:${pinned_tmux_dir}:/usr/bin:/bin:${git_bin%/*}"
assert_cleanup "$transcript"

# Opt out of pinned-tmux prepending for the remaining fixture passes so the
# fake bin/tmux guard-shim wrapper stays first on PATH and exercises teardown
# through a non-system PATH entry.
export RK_TEST_STOCK_TMUX=1

just demo test-cli > after.out
transcript=.demo/test-cli-cli.md
head -8 "$transcript" > shape.out
diff -u - shape.out <<'SHAPE'
$ printf 'out'; printf 'err' >&2; exit 3
out
[stderr]
err
[exit 3]
$ printf 'plain\n'
plain
[exit 0]
SHAPE
[[ "$(tail -3 "$transcript")" == "$(printf '%s\n' "\$ printf 'last'" last '[exit 0]')" ]] ||
  fail "The final command without a newline was not transcribed"
home_path="$(sed -n 's/^home=//p' "$transcript")"
[[ "$home_path" == /tmp/rk-demo-cli.*/after/home ]] || fail "Unexpected CLI HOME: $home_path"
rig="${home_path%/home}"
assert_line "$transcript" "config=$home_path/.config"
assert_line "$transcript" "state=$home_path/.local/state"
assert_line "$transcript" "data=$home_path/.local/share"
assert_line "$transcript" "cache=$home_path/.cache"
assert_line "$transcript" "tmux=$rig/tmux"
assert_line "$transcript" "work=$rig/work"
assert_line "$transcript" "port=$(sed -n 's/^PORTPOLICY_SENTINEL=//p' app/backend/internal/portpolicy/ports.env)"
assert_line "$transcript" 'host=127.0.0.1'
assert_line "$transcript" 'inherited=unset,unset,unset,unset'
assert_line "$transcript" 'settings=xterm-256color,C.UTF-8,1'
assert_line "$transcript" 'stdin was closed'
family="$(sed -n 's/^family=//p' "$transcript")"
[[ "$family" =~ ^rk-test-e2e-[a-z0-9]+-$ ]] || fail "Unexpected tmux family: $family"
assert_line "$transcript" "server=${family}0"
tmux_bin="$(type -P tmux)"
assert_line "$transcript" "path=$rig/bin:${tmux_bin%/*}:/usr/bin:/bin:${git_bin%/*}"
# A rig `rk daemon start` keeps the rig's stub PATH in the rk-daemon server's
# global env: the rig's HOME is not the account home, so no login shell
# replaces it with the host's PATH.
assert_line "$transcript" "PATH=$rig/bin:${tmux_bin%/*}:/usr/bin:/bin:${git_bin%/*}"
grep -Fq 'Generate the autocompletion script' "$transcript" || fail "Built rk command failed"
for stub in 'gh: pr view' 'gig: roster' 'fab: status' 'wt: list' 'code-server: --help' 'claude: --help' 'codex: --help'; do
  assert_line "$transcript" "fake $stub"
done
assert_line "$transcript" "$rig/bin/launchctl"
assert_line "$transcript" "$rig/bin/systemctl"
assert_line after.out '### After (working tree)'
assert_line after.out '  (nothing to attach)'
assert_cleanup "$transcript"

just demo test-cli --before "$base" > compare.out
before_md=.demo/test-cli-before-cli.md
after_md=.demo/test-cli-after-cli.md
[[ -f "$before_md" && -f "$after_md" ]] || fail "Expected two transcript files"
assert_line compare.out "### Before ($base_sha)"
assert_line compare.out '### After (working tree)'
assert_line compare.out '  (nothing to attach)'
[[ "$(grep -Fxc '````console' compare.out)" -eq 2 ]] || fail "Expected a console block for each pass"
[[ -f "$transcript" ]] || fail "Compare removed the After-only file"
assert_cleanup "$before_md"
assert_cleanup "$after_md"

just demo test-cli --before > default.out
assert_line default.out "### Before ($fork_sha)"
assert_cleanup "$before_md"
assert_cleanup "$after_md"

printf '%s\n' 'stale transcript' > "$before_md"
just demo test-cli --before "$broken" > broken.out 2> broken.err
assert_line broken.out 'Before was not produced.'
assert_line broken.out '- Before: the CLI build failed.'
assert_line broken.out '### After (working tree)'
[[ ! -e "$before_md" && -f "$after_md" ]] || fail "A broken base left a stale transcript or stopped After"
assert_cleanup "$after_md"

touch app/frontend/tests/demo/test-cli.demo.ts
cat > scripts/test-e2e.sh <<'STUB'
#!/bin/sh
[ "$RK_E2E_LANE" != shell-demo ] || exit 8
printf 'partial recording\n' > "$DEMO_OUT_DIR/$DEMO_NAME-desktop.webm"
exit 7
STUB
chmod +x scripts/test-e2e.sh
if [[ "$(uname -s)" == Linux ]]; then
  touch app/desktop/tests/demo/test-cli.demo.ts
  printf '#!/bin/sh\nexit 0\n' > scripts/compile-desktop.sh
  cp scripts/compile-desktop.sh bin/Xvfb
  cp scripts/compile-desktop.sh bin/ffmpeg
  printf '#!/bin/sh\nshift 3\nexec "$@"\n' > bin/xvfb-run
  chmod +x scripts/compile-desktop.sh bin/{Xvfb,ffmpeg,xvfb-run}
fi
if just demo test-cli > mixed.out 2> mixed.err; then
  fail "Failed visual passes returned success"
fi
assert_line mixed.out '### After (working tree)'
assert_line mixed.out 'After web recording is missing or incomplete: the web pass failed.'
if [[ -f app/desktop/tests/demo/test-cli.demo.ts ]]; then
  assert_line mixed.out 'After shell recording is missing or incomplete: the shell pass failed.'
  rm app/desktop/tests/demo/test-cli.demo.ts
fi
assert_line mixed.out '  gh pr edit --attach .demo/test-cli-desktop.webm'
assert_cleanup "$transcript"
rm app/frontend/tests/demo/test-cli.demo.ts

mv app/backend/cmd/xk/main.go app/backend/cmd/xk/main.go.disabled
if just demo test-cli --before "$base" > failure.out 2> failure.err; then
  fail "After build failure returned success"
fi
assert_line failure.out 'After CLI transcript was not produced: the CLI build failed.'
[[ -f "$before_md" && ! -e "$after_md" ]] || fail "Failed After left stale output or lost Before"
assert_cleanup "$before_md"
[[ "$(git worktree list --porcelain | grep -c '^worktree ')" -eq 1 ]] || fail "A temporary worktree remains"
[[ ! -e pnpm-calls ]] || fail "A CLI-only run invoked pnpm"

echo "CLI demo tests passed"
