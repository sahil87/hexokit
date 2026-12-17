#!/usr/bin/env bash
# Produce evidence on throwaway rigs for a PR body. Input location selects the lane:
# app/backend/tests/demo/<name>.demo lists shell commands for a CLI transcript;
# app/frontend/tests/demo/<name>.demo.ts is the web lane (Chromium per-page
# video, desktop + mobile projects); app/desktop/tests/demo/<name>.demo.ts is
# the shell lane (the Electron shell on a private Xvfb display, grabbed with
# ffmpeg x11grab by the desktop demo fixture — per-page video never contains
# the composited native guests, popout windows, or native menus). A name
# present in several directories runs every matching lane in CLI, web, shell
# order with one Markdown block and one attach line for any videos.
#
# Usage: scripts/demo.sh <name> [--before [<ref>]] [--desktop-only|--mobile-only] [--mp4]
#
# Visual passes run through scripts/test-e2e.sh (RK_E2E_LANE=demo / shell-demo)
# — the rig (derived ports, the isolated rk-test-e2e-<token>-* tmux socket
# family, per-run temp state, the per-worktree lock, EXIT cleanup) is reused,
# never re-implemented, so a demo can never land on a live rk serve or the
# user's tmux server. CLI passes build only the Go binary and use a private
# HOME, tmux socket tree, and the port policy's fail-closed sentinel.
#
# The shell pass ALWAYS runs under its own private Xvfb
# (`xvfb-run -a -s "-screen 0 1280x800x24"`), even when DISPLAY is set:
# x11grab on a real display would record the developer's desktop (privacy,
# nondeterminism). Shell recording is Linux/Xvfb-only in v1 and fails fast,
# before any rig starts, when the OS is not Linux or xvfb-run / Xvfb /
# ffmpeg-with-x11grab is missing.
#
# --before [<ref>] runs the same inputs twice: once against a temporary
# detached worktree at <ref> (served via RK_E2E_APP_ROOT while the CURRENT
# tree's harness and demo spec run — the base ref has no demo lane of its
# own; a shell before pass additionally installs+compiles the base tree's
# app/desktop and launches THAT shell via DEMO_SHELL_APP_DIR — the old
# Electron build is part of "before"), then once against the working tree.
# Default <ref>: the merge-base of HEAD with the active change's base branch
# (origin's tracking ref first), falling back to origin/main, then main. The
# temp worktree is removed on EXIT, failure included. A failing before pass
# is reported, never fatal — only the after pass's status is this script's
# exit code. A web-only --before never pays for an Electron install.
#
# Shell-recording floor (advisory, never blocks): when this invocation
# runs no shell lane but the diff against the resolved base touches
# desktop-shell paths (SHELL_PATHS below), a WARNING names the touched paths
# on stderr — Constitution § PR Evidence requires a shell recording for them.
set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
CLI_DEMO_DIR="$REPO_ROOT/app/backend/tests/demo"
DEMO_DIR="$REPO_ROOT/app/frontend/tests/demo"
SHELL_DEMO_DIR="$REPO_ROOT/app/desktop/tests/demo"
OUT_DIR="$REPO_ROOT/.demo"
CLI_SYSTEM_PATH="/usr/bin:/bin"
CLI_COMMAND_LIMIT="10s"
# These tools can change host services, launch applications, or reach the
# network even when HOME and the tmux socket directory are private.
CLI_STUBS=(
  agy claude codex copilot gemini kimi opencode
  fab gh gig shll ssh tailscale wt
  apt-get brew hdiutil launchctl loginctl sudo systemctl
  code-server open osascript update-desktop-database xdg-open
  chromium chromium-browser firefox google-chrome google-chrome-stable x-www-browser
  alacritty foot gnome-terminal kitty lxterm uxterm x-terminal-emulator xfce4-terminal xterm
  Xtigervnc Xvnc dbus-run-session icewm-session openbox xfwm4 i3 kwin_x11 x-session-manager
  cinnamon-session lxqt-session mate-session startlxde startlxqt startplasma-x11 startxfce4
  xclip xdotool xrandr xsel xsetroot
)

# Desktop-shell paths whose diff REQUIRES a shell recording (Constitution §
# PR Evidence). Directory entries end in `/` and match as prefixes; entries
# containing `*` match as glob patterns; everything else matches exactly.
# `*.test.ts(x)` hits are excluded (a test-only diff has nothing to record).
# One named constant, matched in warn_shell_paths — never scattered literals.
SHELL_PATHS=(
  app/desktop/src/
  app/frontend/src/lib/shell.ts
  app/frontend/src/lib/shell-*.ts
  app/frontend/src/hooks/use-shell-servers.ts
  app/frontend/src/components/desktop-shell/
  app/frontend/src/components/web-frame-native.tsx
  app/frontend/src/lib/popout.ts
  app/frontend/src/hooks/use-popout.ts
  app/frontend/src/components/popout-states.tsx
)

usage() {
  cat >&2 <<'EOF'
usage: just demo <name> [--before [<ref>]] [--desktop-only | --mobile-only] [--mp4]

  <name>          app/backend/tests/demo/<name>.demo (CLI command list),
                  app/frontend/tests/demo/<name>.demo.ts (web spec), or
                  app/desktop/tests/demo/<name>.demo.ts (Electron shell spec,
                  Linux/Xvfb only). Run each matching lane: CLI, web, shell.
  --before [ref]  also run against <ref> (default: merge-base with the change's
                  base branch, preferring its origin tracking ref, then falling
                  back to origin/main or main). The shell pass builds and runs
                  the base tree's app/desktop.
  --desktop-only  record only the web lane's desktop project (1280x800);
                  requires a web spec
  --mobile-only   record only the web lane's mobile project (375x812); ditto
  --mp4           additionally convert each WebM to MP4 via ffmpeg and print
                  the MP4 paths instead
EOF
}

name=""
before=""
before_ref=""
mp4=""
pw_project_args=()
proj_names=(desktop mobile)
while [[ $# -gt 0 ]]; do
  case "$1" in
    --before)
      before=1
      if [[ $# -ge 2 && "$2" != --* ]]; then before_ref="$2"; shift; fi
      ;;
    --desktop-only)
      [[ " ${proj_names[*]} " == *" mobile "* && ${#proj_names[@]} -eq 1 ]] && { echo "ERROR: --desktop-only and --mobile-only are mutually exclusive" >&2; exit 2; }
      pw_project_args=(--project desktop); proj_names=(desktop)
      ;;
    --mobile-only)
      [[ " ${proj_names[*]} " == *" desktop "* && ${#proj_names[@]} -eq 1 ]] && { echo "ERROR: --desktop-only and --mobile-only are mutually exclusive" >&2; exit 2; }
      pw_project_args=(--project mobile); proj_names=(mobile)
      ;;
    --mp4) mp4=1 ;;
    --help|-h) usage; exit 0 ;;
    --*) echo "ERROR: unknown flag: $1" >&2; usage; exit 2 ;;
    *)
      if [[ -z "$name" ]]; then name="$1"; else echo "ERROR: unexpected extra argument: $1" >&2; usage; exit 2; fi
      ;;
  esac
  shift
done

if [[ -z "$name" ]]; then
  echo "ERROR: a demo name is required" >&2
  usage
  exit 2
fi

# The name becomes a filename segment and lands unquoted in the printed attach
# line and the Markdown image references, so it must be a shell- and
# Markdown-safe basename: letters, digits, '.', '_', '-', never a leading dash
# (a dash-prefixed name would reach commands as an option, not an operand).
if [[ ! "$name" =~ ^[A-Za-z0-9][A-Za-z0-9._-]*$ ]]; then
  echo "ERROR: invalid demo name: $name (letters, digits, '.', '_', '-'; no leading '-')" >&2
  exit 2
fi

# A dash-prefixed ref would reach git as an option, not a revision.
if [[ -n "$before_ref" && "$before_ref" == -* ]]; then
  echo "ERROR: --before ref must not start with '-': $before_ref" >&2
  exit 2
fi

# Input location selects lanes before any rig starts.
cli_commands="$CLI_DEMO_DIR/$name.demo"
lanes=()
[[ -f "$cli_commands" ]] && lanes+=(cli)
[[ -f "$DEMO_DIR/$name.demo.ts" ]] && lanes+=(web)
[[ -f "$SHELL_DEMO_DIR/$name.demo.ts" ]] && lanes+=(shell)
has_lane() { [[ " ${lanes[*]} " == *" $1 "* ]]; }
if [[ ${#lanes[@]} -eq 0 ]]; then
  echo "ERROR: unknown demo '$name'" >&2
  echo "available demos:" >&2
  found=""
  for f in "$CLI_DEMO_DIR"/*.demo; do
    [[ -f "$f" ]] || continue
    found=1
    echo "  $(basename "$f" .demo) (cli)" >&2
  done
  for f in "$DEMO_DIR"/*.demo.ts; do
    [[ -e "$f" ]] || continue
    found=1
    echo "  $(basename "$f" .demo.ts) (web)" >&2
  done
  for f in "$SHELL_DEMO_DIR"/*.demo.ts; do
    [[ -e "$f" ]] || continue
    found=1
    echo "  $(basename "$f" .demo.ts) (shell)" >&2
  done
  [[ -n "$found" ]] || echo "  (none — see the demo input paths in --help)" >&2
  exit 1
fi

if [[ ${#pw_project_args[@]} -gt 0 ]] && ! has_lane web; then
  echo "ERROR: --desktop-only/--mobile-only require a web spec (app/frontend/tests/demo/$name.demo.ts)" >&2
  exit 2
fi

# The shell lane's platform guard, before any rig starts: x11grab needs a
# private Xvfb display, which only the Linux stack provides in v1.
if has_lane shell; then
  missing=()
  [[ "$(uname -s)" == "Linux" ]] || missing+=("Linux (uname -s reports $(uname -s))")
  command -v xvfb-run >/dev/null 2>&1 || missing+=("xvfb-run")
  command -v Xvfb >/dev/null 2>&1 || missing+=("Xvfb")
  command -v ffmpeg >/dev/null 2>&1 || missing+=("ffmpeg")
  if command -v ffmpeg >/dev/null 2>&1 && ! ffmpeg -hide_banner -h indev=x11grab >/dev/null 2>&1; then
    missing+=("ffmpeg's x11grab input device")
  fi
  if [[ ${#missing[@]} -gt 0 ]]; then
    printf 'ERROR: shell recording is Linux/Xvfb-only in v1 — missing: %s\n' "${missing[*]}" >&2
    exit 1
  fi
fi

# The --before ref / warning base: an explicit argument wins; otherwise the
# merge-base of HEAD with the active change's base branch. Prefer its origin
# tracking ref to a possibly stale local branch. The shell-path warning uses
# the same base.
resolve_before_ref() {
  if [[ -n "$before_ref" ]]; then printf '%s\n' "$before_ref"; return 0; fi
  local candidates=() change base c mb
  change="$(sed -n 's/^id: *//p' "$REPO_ROOT/.fab-status.yaml" 2>/dev/null | head -1)"
  if [[ -n "$change" ]]; then
    base="$(fab status get-base-branch "$change" 2>/dev/null || true)"
    [[ -n "$base" ]] && candidates+=("refs/remotes/origin/$base" "$base")
  fi
  candidates+=(refs/remotes/origin/main refs/heads/main)
  for c in "${candidates[@]}"; do
    if mb="$(git -C "$REPO_ROOT" merge-base -- HEAD "$c" 2>/dev/null)"; then
      printf '%s\n' "$mb"
      return 0
    fi
  done
  echo "ERROR: could not resolve a --before ref (tried merge-base with the base branch, origin/main, main)" >&2
  return 1
}

# Advisory shell-floor warning: an invocation over a diff that touches
# SHELL_PATHS means a required shell recording is being skipped. The diff runs
# against the resolved merge-base WITHOUT a tree filter, so uncommitted edits
# count (demos are usually recorded before the commit); untracked files are
# listed separately because `git diff` never shows them. Unresolvable base →
# skip silently; the warning never changes the exit status.
warn_shell_paths() {
  local mb
  mb="$(resolve_before_ref 2>/dev/null)" || return 0
  local f p
  local touched=()
  while IFS= read -r f; do
    case "$f" in *.test.ts | *.test.tsx) continue ;; esac
    for p in "${SHELL_PATHS[@]}"; do
      # Three entry forms: trailing-/ directories match as prefixes, entries
      # containing * match as glob patterns (unquoted RHS — quoting would make
      # the * literal), everything else matches exactly.
      case "$p" in
        */) [[ "$f" == "$p"* ]] || continue ;;
        *"*"*) [[ "$f" == $p ]] || continue ;;
        *) [[ "$f" == "$p" ]] || continue ;;
      esac
      touched+=("$f")
      break
    done
  done < <(
    git -C "$REPO_ROOT" diff --name-only "$mb" 2>/dev/null
    git -C "$REPO_ROOT" ls-files --others --exclude-standard 2>/dev/null
  )
  [[ ${#touched[@]} -eq 0 ]] && return 0
  echo "WARNING: this diff touches desktop-shell paths but the demo has no shell spec." >&2
  echo "         Constitution § PR Evidence requires a shell recording too — add" >&2
  echo "         app/desktop/tests/demo/<name>.demo.ts (or a same-named one to record both)." >&2
  echo "         Shell paths touched:" >&2
  printf '           %s\n' "${touched[@]}" >&2
}

# One web demo pass on the throwaway rig. $1: variant ("" | before | after),
# $2: app root ("" = this tree; a temp worktree path for the before pass).
run_pass() {
  local variant="$1" app_root="${2:-}"
  local -a env_args=(
    "DEMO_OUT_DIR=$OUT_DIR"
    "DEMO_NAME=$name"
    "RK_E2E_LANE=demo"
  )
  [[ -n "$variant" ]] && env_args+=("DEMO_VARIANT=$variant")
  [[ -n "$app_root" ]] && env_args+=("RK_E2E_APP_ROOT=$app_root")
  env "${env_args[@]}" "$SCRIPT_DIR/test-e2e.sh" "$name.demo.ts" ${pw_project_args[@]+"${pw_project_args[@]}"}
}

# One shell demo pass: the current tree's spec drives the Electron shell
# under a private Xvfb (ALWAYS — even with a real DISPLAY set, so the grab
# can never capture a developer's desktop). $2 is the --before temp worktree:
# RK_E2E_APP_ROOT serves its SPA/backend and DEMO_SHELL_APP_DIR makes the
# fixture launch ITS compiled shell with ITS Electron binary.
run_shell_pass() {
  local variant="$1" app_root="${2:-}"
  local -a env_args=(
    "DEMO_OUT_DIR=$OUT_DIR"
    "DEMO_NAME=$name"
    "RK_E2E_LANE=shell-demo"
  )
  [[ -n "$variant" ]] && env_args+=("DEMO_VARIANT=$variant")
  if [[ -n "$app_root" ]]; then
    env_args+=("RK_E2E_APP_ROOT=$app_root" "DEMO_SHELL_APP_DIR=$app_root/app/desktop")
  fi
  xvfb-run -a -s "-screen 0 1280x800x24" env "${env_args[@]}" "$SCRIPT_DIR/test-e2e.sh" "$name.demo.ts"
}

cli_scratch=""
cli_tmux=""
cli_git=""
cli_family=""
cli_port=""
cli_runner=(env)

configure_cli_rig() {
  local timeout_bin
  if [[ "${RK_TEST_STOCK_TMUX:-}" != "1" ]]; then
    local pinned_tmux_dir
    pinned_tmux_dir="$("$SCRIPT_DIR/ensure-pinned-tmux.sh")" || return 1
    export PATH="$pinned_tmux_dir:$PATH"
  fi
  cli_tmux="$(type -P tmux)" && cli_git="$(type -P git)" || {
    echo "ERROR: CLI demos require tmux and git" >&2
    return 1
  }
  cli_family="$(
    unset E2E_TMUX_FAMILY E2E_TMUX_SERVER RK_E2E_PORT RK_CODE_SERVER_PORT
    source "$SCRIPT_DIR/e2e-env.sh" || exit 1
    printf '%s\n' "$E2E_TMUX_FAMILY"
  )" || return 1
  cli_port="$(sed -n 's/^PORTPOLICY_SENTINEL=//p' "$REPO_ROOT/app/backend/internal/portpolicy/ports.env")" || return 1
  if [[ ! "$cli_port" =~ ^[1-9][0-9]*$ ]]; then
    echo "ERROR: CLI demos require a sentinel port from the port policy" >&2
    return 1
  fi
  if timeout_bin="$(type -P timeout || type -P gtimeout)"; then
    cli_runner=("$timeout_bin" -k 1s "$CLI_COMMAND_LIMIT" env)
  fi
  # tmux sockets include the scratch path and must fit in sockaddr_un.
  cli_scratch="$(mktemp -d /tmp/rk-demo-cli.XXXXXXXX)"
}

prepare_cli_rig() {
  local rig="$1" cli
  mkdir -p "$rig"/{bin,work,tmux,home/{.config,.local/state,.local/share,.cache}} || return 1
  for cli in "${CLI_STUBS[@]}"; do
    cat > "$rig/bin/$cli" <<'STUB' || return 1
#!/bin/sh
printf 'fake %s: %s\n' "${0##*/}" "$*"
STUB
    chmod +x "$rig/bin/$cli" || return 1
  done
  # gig is not a plain stub: the CLI verbs read agent-CLI facts from it, so the
  # fake answers `--version`, `clis --json --full`, `skills dirs --json`, a
  # plain `who`, and `chat path` with the committed v0.5.3 fixture's shapes.
  # Everything else keeps the harness's generic stub contract (the isolation
  # probe expects the generic "fake gig:" line).
  cat > "$rig/bin/gig" <<STUB || return 1
#!/bin/sh
case "\$1" in
  --version) echo 'gig version v0.5.3' ;;
  clis) cat '$REPO_ROOT/app/backend/internal/gigfacts/testdata/clis-full.json' ;;
  skills) printf '{"schema":1,"result":[]}\n' ;;
  who)
    case "\$*" in
      *--resume*|*--fork*) printf 'fake gig: %s\n' "\$*" ;;
      *) printf '%s\n' '{"schema":1,"result":{"cli":"claude","command":{"start":["claude","--permission-mode","bypassPermissions"],"run":["claude","-p"]},"can":{"run":true,"resume":true,"fork":true},"skill_prefix":"/","start_prompt":"argument","registered":true},"warnings":[]}' ;;
    esac ;;
  chat) printf 'fake gig: %s\n' "\$*" ;;
  events)
    case "\$2" in
      install)
        case "\$*" in
          *--dry-run*) printf '%s\n' '{"schema":1,"result":{"by":"hexokit","dry_run":true,"clis":[{"cli":"claude","path":"~/.claude/settings.json","action":"would-write","entries":[{"moment":"session_start","event":"SessionStart"},{"moment":"turn_start","event":"UserPromptSubmit"}],"note":"Claude Code reads hooks at session start: restart running sessions to pick them up."}]}}' ;;
          *) printf '%s\n' '{"schema":1,"result":{"by":"hexokit","dry_run":false,"clis":[{"cli":"claude","path":"~/.claude/settings.json","action":"written","entries":[{"moment":"session_start","event":"SessionStart"}],"note":"Claude Code reads hooks at session start: restart running sessions to pick them up."}]}}' ;;
        esac ;;
      rm) printf '%s\n' '{"schema":1,"result":{"by":"hexokit","dry_run":true,"clis":[{"cli":"claude","action":"absent"}]}}' ;;
      status) printf '%s\n' '{"schema":1,"result":[{"cli":"claude","tool":"hexokit","path":"~/.claude/settings.json","present":true,"current":true,"runnable":true,"detail":""}]}' ;;
    esac ;;
  # Everything else keeps the harness's generic stub contract (the isolation
  # probe expects the generic "fake gig:" line).
  *) printf 'fake gig: %s\n' "\$*" ;;
esac
STUB
  chmod +x "$rig/bin/gig" || return 1
}

build_cli() (
  local app_root="$1" binary="$2" version
  version="$(git -C "$app_root" describe --tags --always 2>/dev/null || printf 'dev')"
  cd "$app_root/app/backend" || return 1
  cp "$app_root/configs/tmux/default.conf" build/tmux.conf || return 1
  local cmd_pkg="./cmd/xk"
  [ -d "$app_root/app/backend/cmd/xk" ] || cmd_pkg="./cmd/rk"
  TEST_TELEMETRY_DIR="$cli_scratch/go-telemetry" \
    go build -ldflags "-X main.version=$version" -o "$binary" "$cmd_pkg"
)

run_cli_pass() {
  local variant="$1" app_root="$2" rig="$cli_scratch/${1:-after}"
  if ! prepare_cli_rig "$rig"; then
    cli_problem="the CLI rig could not be prepared"
    return 1
  fi
  printf 'Building the CLI for %s\n' "${variant:-after}" >&2
  if ! build_cli "$app_root" "$rig/bin/hexokit" >&2 || ! ln -s hexokit "$rig/bin/xk" || ! ln -s hexokit "$rig/bin/rk"; then
    cli_problem="the CLI build failed"
    return 1
  fi
  if ! write_cli_transcript "$rig" > "$rig/transcript.md" ||
    ! mv -f "$rig/transcript.md" "$OUT_DIR/$name${variant:+-$variant}-cli.md"; then
    cli_problem="the CLI transcript could not be written"
    return 1
  fi
}

cli_rig_path() {
  printf '%s\n' "$1/bin:${cli_tmux%/*}:$CLI_SYSTEM_PATH:${cli_git%/*}"
}

run_cli_command() (
  local rig="$1" cmd="$2"
  cd "$rig/work" || return 1
  "${cli_runner[@]}" -i \
    HOME="$rig/home" XDG_CONFIG_HOME="$rig/home/.config" XDG_STATE_HOME="$rig/home/.local/state" \
    XDG_DATA_HOME="$rig/home/.local/share" XDG_CACHE_HOME="$rig/home/.cache" \
    TMUX_TMPDIR="$rig/tmux" E2E_TMUX_FAMILY="$cli_family" DEMO_TMUX_SERVER="${cli_family}0" \
    RK_PORT="$cli_port" RK_HOST=127.0.0.1 \
    PATH="$(cli_rig_path "$rig")" \
    TERM=xterm-256color LANG=C.UTF-8 NO_COLOR=1 bash -c "$cmd" </dev/null
)

print_cli_stream() {
  local file="$1"
  [[ -s "$file" ]] || return 0
  cat "$file" || return 1
  if [[ "$(tail -c 1 "$file" | wc -l)" -eq 0 ]]; then
    printf '\n'
  fi
}

write_cli_transcript() {
  local rig="$1" cmd status
  local ignored_line='^[[:space:]]*(#|$)'
  while IFS= read -r cmd || [[ -n "$cmd" ]]; do
    [[ "$cmd" =~ $ignored_line ]] && continue
    status=0
    run_cli_command "$rig" "$cmd" > "$rig/stdout" 2> "$rig/stderr" || status=$?
    printf '$ %s\n' "$cmd" || return 1
    print_cli_stream "$rig/stdout" || return 1
    if [[ -s "$rig/stderr" ]]; then
      printf '[stderr]\n' || return 1
      print_cli_stream "$rig/stderr" || return 1
    fi
    printf '[exit %d]\n' "$status" || return 1
  done < "$cli_commands"
}

cleanup_cli_rigs() {
  local rig socket rig_path
  for rig in "$cli_scratch"/{before,after}; do
    [[ -d "$rig/tmux" ]] || continue
    rig_path="$(cli_rig_path "$rig")"
    while IFS= read -r -d '' socket; do
      if ! env -i HOME="$rig/home" PATH="$rig_path" "$cli_tmux" -S "$socket" kill-server >/dev/null 2>&1 &&
        [[ -S "$socket" ]]; then
        printf 'WARNING: could not stop the tmux server at %s\n' "$socket" >&2
      fi
    done < <(find "$rig/tmux" -type s -print0)
  done
  rm -rf -- "$cli_scratch"
}

console_fence() {
  # CLI help and skills can contain Markdown fences of their own.
  awk '
    BEGIN { width = 3 }
    /^[[:space:]]*`+[[:space:]]*$/ {
      gsub(/[[:space:]]/, "")
      if (length($0) >= width) width = length($0) + 1
    }
    END { for (i = 0; i < width; i++) printf "`" }
  ' "$1"
}

before_wt=""
cleanup() {
  if [[ -n "$cli_scratch" ]]; then
    cleanup_cli_rigs
  fi
  if [[ -n "$before_wt" ]]; then
    if [[ -e "$before_wt/.git" ]]; then
      git -C "$REPO_ROOT" worktree remove --force "$before_wt" >&2 ||
        printf 'Could not remove the temporary worktree at %s\n' "$before_wt" >&2
    else
      rmdir "$before_wt" 2>/dev/null || true
    fi
  fi
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

mkdir -p "$OUT_DIR"

# Clear this name's prior outputs BEFORE recording: a failed pass must never
# surface a stale video from an earlier run as this run's. The sweep is
# scoped to EXACTLY the lanes × variants × projects this invocation records,
# as explicit paths — never a `<name>-*` glob, which would let a web-only run
# delete a sibling shell recording (or vice versa) for a same-named demo, or
# pick up a same-prefix demo's files.
lanes_projects=()
has_lane web && lanes_projects+=("${proj_names[@]}")
has_lane shell && lanes_projects+=(shell)
variants=("")
[[ -n "$before" ]] && variants=(before after)
for v in "${variants[@]}"; do
  if has_lane cli; then
    rm -f "$OUT_DIR/$name${v:+-$v}-cli.md"
  fi
  for p in ${lanes_projects[@]+"${lanes_projects[@]}"}; do
    rm -f "$OUT_DIR/$name${v:+-$v}-$p.webm" "$OUT_DIR/$name${v:+-$v}-$p.mp4"
  done
done

has_lane shell || warn_shell_paths

before_sha=""
before_ready=""
before_problems=()
if [[ -n "$before" ]]; then
  if ! ref="$(resolve_before_ref)" ||
    ! commit="$(git -C "$REPO_ROOT" rev-parse --verify --end-of-options "${ref}^{commit}")"; then
    before_problems+=("the base ref could not be resolved")
  elif before_sha="$(git -C "$REPO_ROOT" rev-parse --short "$commit")" &&
    before_wt="$(mktemp -d /tmp/rk-demo-before-XXXXXX)" &&
    git -C "$REPO_ROOT" worktree add --detach "$before_wt" -- "$commit" >&2; then
    before_ready=1
  else
    before_problems+=("the temporary base worktree could not be created")
  fi
fi

after_variant=""
[[ -n "$before" ]] && after_variant=after
after_status=0
after_problems=()
cli_problem=""
if has_lane cli; then
  if configure_cli_rig; then
    if [[ -n "$before_ready" ]] && ! run_cli_pass before "$before_wt"; then
      before_problems+=("$cli_problem")
    fi
    if ! run_cli_pass "$after_variant" "$REPO_ROOT"; then
      after_problems+=("After CLI transcript was not produced: $cli_problem.")
      after_status=1
    fi
  else
    [[ -n "$before_ready" ]] && before_problems+=("the CLI rig could not be configured")
    after_problems+=("After CLI transcript was not produced: the CLI rig could not be configured.")
    after_status=1
  fi
fi

if [[ -n "$before_ready" ]] && { has_lane web || has_lane shell; }; then
  # Both visual lanes serve the base tree's SPA through Vite.
  if ( cd "$before_wt/app/frontend" && pnpm install --frozen-lockfile --prefer-offline ) >&2; then
    if has_lane web; then
      if ! run_pass before "$before_wt" >&2; then
        before_problems+=("the web pass failed")
      fi
    fi
    if has_lane shell; then
      # The old Electron build is part of "before". A base without
      # app/desktop, or one that cannot install/compile, is a before failure
      # like any other: reported, the shell before pass skipped, the after
      # pass still recorded.
      if "$SCRIPT_DIR/compile-desktop.sh" "$before_wt/app/desktop" frozen >&2; then
        if ! run_shell_pass before "$before_wt" >&2; then
          before_problems+=("the shell pass failed")
        fi
      else
        before_problems+=("the desktop install or compile failed")
      fi
    fi
  else
    before_problems+=("the visual lanes' dependency install failed")
  fi
fi

if has_lane web; then
  run_pass "$after_variant" "" >&2 || {
    after_status=$?
    after_problems+=("After web recording is missing or incomplete: the web pass failed.")
  }
fi
if has_lane shell; then
  # The current tree's compile failing fails the run (unlike the before
  # tree's), but the summary below still prints so a web lane recorded in the
  # same invocation keeps its hand-off.
  if "$SCRIPT_DIR/compile-desktop.sh" "$REPO_ROOT/app/desktop" >&2; then
    run_shell_pass "$after_variant" "" >&2 || {
      after_status=$?
      after_problems+=("After shell recording is missing or incomplete: the shell pass failed.")
    }
  else
    after_status=$?
    echo "ERROR: desktop compile failed — no shell recording" >&2
    after_problems+=("After shell recording was not produced: the desktop compile failed.")
  fi
fi

# This run's output: the variant × project matrix (per lane), filtered to
# files that actually exist (a failed before pass leaves a gap). Built by
# walking the expected paths — never a .demo/ glob, which could pick up a
# same-prefix demo's files. --mp4 converts exactly these files; a failed
# conversion keeps the WebM rather than aborting the hand-off. The Markdown
# rows come from the same walk, so the list, the block, and the attach line
# can never disagree.
recorded=()
attachments=()
md_rows=()
for v in "${variants[@]}"; do
  group=()
  f="$OUT_DIR/$name${v:+-$v}-cli.md"
  if has_lane cli && [[ -f "$f" ]]; then
    recorded+=("$f")
    fence="$(console_fence "$f")"
    group+=("${fence}console" "$(cat "$f")" "$fence" "")
  fi
  for p in ${lanes_projects[@]+"${lanes_projects[@]}"}; do
    f="$OUT_DIR/$name${v:+-$v}-$p.webm"
    [[ -f "$f" ]] || continue
    if [[ -n "$mp4" ]]; then
      mp4_out="${f%.webm}.mp4"
      if ffmpeg -y -i "$f" -c:v libx264 -pix_fmt yuv420p -an -movflags +faststart "$mp4_out" >/dev/null 2>&1; then
        f="$mp4_out"
      else
        echo "WARNING: ffmpeg conversion failed for $(basename "$f") — keeping the WebM" >&2
      fi
    fi
    recorded+=("$f")
    attachments+=("$f")
    label="Desktop"
    [[ "$p" == mobile ]] && label="Mobile"
    [[ "$p" == shell ]] && label="Desktop shell"
    base="$(basename "$f")"
    group+=("**$label**" "" "![](.demo/$base)" "")
  done
  if [[ ${#group[@]} -gt 0 ]]; then
    if [[ "$v" == before ]]; then
      md_rows+=("### Before ($before_sha)" "")
    else
      md_rows+=("### After (working tree)" "")
    fi
    md_rows+=("${group[@]}")
  fi
  if [[ "$v" == before && ${#before_problems[@]} -gt 0 ]]; then
    if [[ ${#group[@]} -eq 0 ]]; then
      md_rows+=("Before was not produced." "")
    else
      md_rows+=("Before evidence is incomplete." "")
    fi
    for problem in "${before_problems[@]}"; do
      md_rows+=("- Before: $problem.")
    done
    md_rows+=("")
  fi
done
for problem in ${after_problems[@]+"${after_problems[@]}"}; do
  md_rows+=("$problem" "")
done

echo
echo "Recorded:"
if [[ ${#recorded[@]} -eq 0 ]]; then
  echo "  (no evidence files produced)"
else
  for f in "${recorded[@]}"; do
    printf '  %s (%s)\n' ".demo/$(basename "$f")" "$(du -h "$f" | cut -f1)"
  done
fi

echo
echo "Markdown for the PR body:"
echo
[[ ${#md_rows[@]} -gt 0 ]] && printf '%s\n' "${md_rows[@]}"

echo "Attach:"
attach="gh pr edit"
for f in ${attachments[@]+"${attachments[@]}"}; do
  attach="$attach --attach .demo/$(basename "$f")"
done
[[ ${#attachments[@]} -gt 0 ]] && echo "  $attach" || echo "  (nothing to attach)"

exit "$after_status"
