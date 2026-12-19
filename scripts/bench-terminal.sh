#!/usr/bin/env bash
# Unified terminal-stack benchmark orchestrator (`just bench-terminal`).
# Runs isolated browser workloads (via RK_E2E_LANE=bench in scripts/test-e2e.sh)
# and backend Go microbenchmarks, writes Schema v1 JSON under .bench/, and
# prints a paste-ready PR-body Markdown table. Never touches live `xk serve`
# or user tmux servers.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

usage() {
  cat >&2 <<'EOF'
usage: just bench-terminal [flags]

  --before [<ref>]           Run baseline on <ref> (default: merge-base with active
                             change's base branch, origin/main, or main) in a
                             temporary detached worktree, then on working tree, and
                             print a Before | After | Delta Markdown table
  --compare <base.json>      Compare current run against a previously saved JSON file
  --save <out.json>          Write full Schema v1 JSON snapshot
                             (default: .bench/terminal-<YYYYMMDD-HHMMSS>.json)
  --wan                      Apply WAN link shaping via scripts/gui-perf-link.sh
                             (100ms RTT, 20 Mbit/s). Degrades gracefully to
                             localhost-only if passwordless sudo/tc is unavailable
  --only <list>              Comma-separated subset of: switch,echo,flood,board,go
                             (default: switch,echo,flood,board,go)
  --relay <auto|mux|legacy>  Pass RK_TERMINAL_MUX=<val> to backend (default: auto)
  --enc <zstd|none>          Pass RK_TERMINAL_ENC=<val> to backend (default: zstd)
  --tmux-bin <path>          Use custom tmux binary (prepends dirname to PATH and
                             sets RK_TEST_STOCK_TMUX=1)
  --tmux-rev <sha>           Optional tmux git revision recorded in JSON metadata
  --trace-switch             Enable opt-in switch stage tracing during `switch`
                             workloads (default: off)
  --label <name>             Human label recorded in JSON metadata
  -h, --help                 Show this help text
EOF
}

before=""
before_ref=""
compare_json=""
save_path=""
wan=""
only_raw="switch,echo,flood,board,go"
relay="auto"
enc="zstd"
tmux_bin=""
tmux_rev="${TMUX_REVISION:-}"
trace_switch=0
label=""

need_arg() {
  local flag="$1" count="$2"
  if [[ "$count" -lt 2 ]]; then
    echo "ERROR: $flag requires an argument" >&2
    usage
    exit 2
  fi
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --before)
      before=1
      if [[ $# -ge 2 && "$2" != --* ]]; then
        before_ref="$2"
        shift
      fi
      ;;
    --compare)
      need_arg "$1" "$#"
      compare_json="$2"
      shift
      ;;
    --save)
      need_arg "$1" "$#"
      save_path="$2"
      shift
      ;;
    --wan)
      wan=1
      ;;
    --only)
      need_arg "$1" "$#"
      only_raw="$2"
      shift
      ;;
    --relay)
      need_arg "$1" "$#"
      relay="$2"
      shift
      ;;
    --enc)
      need_arg "$1" "$#"
      enc="$2"
      shift
      ;;
    --tmux-bin)
      need_arg "$1" "$#"
      tmux_bin="$2"
      shift
      ;;
    --tmux-rev)
      need_arg "$1" "$#"
      tmux_rev="$2"
      shift
      ;;
    --trace-switch)
      trace_switch=1
      ;;
    --label)
      need_arg "$1" "$#"
      label="$2"
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "ERROR: unknown argument: $1" >&2
      usage
      exit 2
      ;;
  esac
  shift
done

if [[ -n "$before_ref" && "$before_ref" == -* ]]; then
  echo "ERROR: --before ref must not start with '-': $before_ref" >&2
  exit 2
fi

if [[ -n "$before" && -n "$compare_json" ]]; then
  echo "ERROR: --before and --compare are mutually exclusive" >&2
  exit 2
fi

if [[ -n "$compare_json" && ! -f "$compare_json" ]]; then
  echo "ERROR: --compare file not found: $compare_json" >&2
  exit 2
fi

if [[ -n "$save_path" && "$save_path" == -* ]]; then
  echo "ERROR: --save path must not start with '-': $save_path" >&2
  exit 2
fi

case "$relay" in
  auto|mux|legacy) ;;
  *)
    echo "ERROR: invalid --relay '$relay' (expected auto, mux, or legacy)" >&2
    exit 2
    ;;
esac

case "$enc" in
  zstd|none) ;;
  *)
    echo "ERROR: invalid --enc '$enc' (expected zstd or none)" >&2
    exit 2
    ;;
esac

# Validate and deduplicate --only workloads.
IFS=',' read -r -a _only_tokens <<< "$only_raw"
has_browser=0
has_go=0
browser_workloads=()
seen_tokens=()
for tok in "${_only_tokens[@]}"; do
  tok="${tok//[[:space:]]/}"
  [[ -n "$tok" ]] || { echo "ERROR: empty token in --only '$only_raw'" >&2; exit 2; }
  case "$tok" in
    switch|echo|flood|board)
      has_browser=1
      if [[ " ${seen_tokens[*]+"${seen_tokens[*]}"} " != *" $tok "* ]]; then
        browser_workloads+=("$tok")
        seen_tokens+=("$tok")
      fi
      ;;
    go)
      has_go=1
      if [[ " ${seen_tokens[*]+"${seen_tokens[*]}"} " != *" $tok "* ]]; then
        seen_tokens+=("$tok")
      fi
      ;;
    *)
      echo "ERROR: unknown --only workload '$tok' (valid: switch,echo,flood,board,go)" >&2
      exit 2
      ;;
  esac
done

if [[ ${#seen_tokens[@]} -eq 0 ]]; then
  echo "ERROR: --only must specify at least one workload" >&2
  exit 2
fi

browser_only_csv=""
if [[ ${#browser_workloads[@]} -gt 0 ]]; then
  browser_only_csv="$(IFS=','; echo "${browser_workloads[*]}")"
fi

# Configure tmux binary on PATH.
if [[ -n "$tmux_bin" ]]; then
  if [[ ! -f "$tmux_bin" || ! -x "$tmux_bin" ]]; then
    echo "ERROR: --tmux-bin is not an executable file: $tmux_bin" >&2
    exit 2
  fi
  tmux_bin_dir="$(cd "$(dirname "$tmux_bin")" && pwd)"
  export PATH="$tmux_bin_dir:$PATH"
  export RK_TEST_STOCK_TMUX=1
elif [[ "${RK_TEST_STOCK_TMUX:-}" != "1" ]]; then
  pinned_dir="$("$SCRIPT_DIR/ensure-pinned-tmux.sh")"
  export PATH="$pinned_dir:$PATH"
fi

# Resolve --save default.
if [[ -z "$save_path" ]]; then
  ts_stamp="$(date -u +%Y%m%d-%H%M%S)"
  save_path="$REPO_ROOT/.bench/terminal-${ts_stamp}.json"
fi
mkdir -p "$(dirname "$save_path")"

# Probe --wan prerequisites with graceful localhost-only fallback.
wan_enabled=false
wan_rtt=0
wan_mbit=0
wan_note=""
wan_requested=0
wan_req_rtt=0
wan_req_mbit=0
rk_bench_wan=0
if [[ -n "$wan" ]]; then
  wan_requested=1
  wan_req_rtt=100
  wan_req_mbit=20
  if [[ "$(uname -s)" == "Linux" ]] && command -v tc >/dev/null 2>&1 && sudo -n true 2>/dev/null; then
    wan_enabled=true
    wan_rtt=100
    wan_mbit=20
    rk_bench_wan=1
  else
    echo "WARNING: --wan requested but passwordless sudo/tc is unavailable; degrading cleanly to localhost-only" >&2
    wan_note="degraded: passwordless sudo/tc unavailable"
  fi
fi

resolve_before_ref() {
  if [[ -n "$before_ref" ]]; then
    printf '%s\n' "$before_ref"
    return 0
  fi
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
  echo "ERROR: could not resolve a --before ref (tried merge-base with base branch, origin/main, main)" >&2
  return 1
}

scratch_dir="$(mktemp -d "${TMPDIR:-/tmp}/rk-bench.XXXXXXXX")"
before_wt=""
cleanup() {
  if [[ -n "$before_wt" ]]; then
    if [[ -e "$before_wt/.git" ]]; then
      git -C "$REPO_ROOT" worktree remove --force "$before_wt" >&2 ||
        printf 'WARNING: could not remove temporary worktree %s\n' "$before_wt" >&2
    else
      rmdir "$before_wt" 2>/dev/null || true
    fi
  fi
  rm -rf -- "$scratch_dir"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

collect_metadata() {
  local root="$1" pass_label="$2" meta_out="$3"
  local sha dirty_out git_dirty tmux_ver resolved_tmux feats_raw meta_tmux_dir
  sha="$(git -C "$root" rev-parse HEAD 2>/dev/null || echo "unknown")"
  dirty_out="$(git -C "$root" status --porcelain 2>/dev/null || true)"
  if [[ -n "$dirty_out" ]]; then
    git_dirty="true"
  else
    git_dirty="false"
  fi
  tmux_ver="$(tmux -V 2>/dev/null || echo "unknown")"
  resolved_tmux="$(command -v tmux 2>/dev/null || true)"

  # Probe #{hexokit_features} on a completely isolated ephemeral socket dir.
  meta_tmux_dir="$(mktemp -d "${TMPDIR:-/tmp}/rk-bench-meta.XXXXXXXX")"
  feats_raw=""
  if TMUX_TMPDIR="$meta_tmux_dir" tmux -L "rk-test-bench-meta-$$" new-session -d -s meta >/dev/null 2>&1; then
    feats_raw="$(TMUX_TMPDIR="$meta_tmux_dir" tmux -L "rk-test-bench-meta-$$" display-message -p '#{hexokit_features}' 2>/dev/null || true)"
    TMUX_TMPDIR="$meta_tmux_dir" tmux -L "rk-test-bench-meta-$$" kill-server >/dev/null 2>&1 || true
  fi
  rm -rf -- "$meta_tmux_dir"

  META_LABEL="$pass_label" \
  META_SHA="$sha" \
  META_DIRTY="$git_dirty" \
  META_TMUX_BIN="$resolved_tmux" \
  META_TMUX_REV="$tmux_rev" \
  META_TMUX_VER="$tmux_ver" \
  META_TMUX_FEATS="$feats_raw" \
  META_RELAY="$relay" \
  META_ENC="$enc" \
  META_TRACE_SWITCH="$trace_switch" \
  META_WAN_ENABLED="$wan_enabled" \
  META_WAN_REQ_ENABLED="$([[ "$wan_requested" -eq 1 ]] && echo true || echo false)" \
  META_WAN_REQ_RTT="$wan_req_rtt" \
  META_WAN_REQ_MBIT="$wan_req_mbit" \
  META_WAN_RTT="$wan_rtt" \
  META_WAN_MBIT="$wan_mbit" \
  META_WAN_NOTE="$wan_note" \
  node -e '
    const crypto = require("node:crypto");
    const fs = require("node:fs");
    const os = require("node:os");
    const feats = (process.env.META_TMUX_FEATS || "")
      .split(",")
      .map((s) => s.trim())
      .filter(Boolean);
    let tmuxBin = "";
    let tmuxSha256 = "";
    if (process.env.META_TMUX_BIN) {
      try {
        tmuxBin = fs.realpathSync(process.env.META_TMUX_BIN);
        tmuxSha256 = crypto.createHash("sha256").update(fs.readFileSync(tmuxBin)).digest("hex");
      } catch {
        tmuxBin = process.env.META_TMUX_BIN;
      }
    }
    const wan = {
      enabled: process.env.META_WAN_ENABLED === "true",
      rtt_ms: Number(process.env.META_WAN_RTT || 0),
      mbit: Number(process.env.META_WAN_MBIT || 0),
      requested: {
        enabled: process.env.META_WAN_REQ_ENABLED === "true",
        rtt_ms: Number(process.env.META_WAN_REQ_RTT || 0),
        mbit: Number(process.env.META_WAN_REQ_MBIT || 0),
      },
      ...(process.env.META_WAN_NOTE ? { note: process.env.META_WAN_NOTE } : {}),
    };
    const doc = {
      timestamp: new Date().toISOString().replace(/\.\d{3}Z$/, "Z"),
      label: process.env.META_LABEL || "",
      git_sha: process.env.META_SHA || "unknown",
      git_dirty: process.env.META_DIRTY === "true",
      ...(tmuxBin ? { tmux_bin: tmuxBin } : {}),
      ...(tmuxSha256 ? { tmux_sha256: tmuxSha256 } : {}),
      ...(process.env.META_TMUX_REV ? { tmux_revision: process.env.META_TMUX_REV } : {}),
      tmux_version: process.env.META_TMUX_VER || "unknown",
      tmux_features: feats,
      relay_mode: process.env.META_RELAY || "auto",
      enc_mode: process.env.META_ENC || "zstd",
      trace_switch: process.env.META_TRACE_SWITCH === "1",
      host: { os: os.platform(), arch: os.arch(), cpus: os.cpus().length },
      wan,
    };
    fs.writeFileSync(process.argv[1], JSON.stringify(doc, null, 2) + "\n");
  ' "$meta_out"
}

run_pass() {
  local root="$1" pass_label="$2" out_json="$3" app_root="$4" compare_file="$5"
  local pass_dir
  pass_dir="$(mktemp -d "$scratch_dir/pass.XXXXXXXX")"

  local go_file="$pass_dir/go.txt"
  local browser_file="$pass_dir/browser.json"
  local meta_file="$pass_dir/meta.json"
  local wan_state_file="$pass_dir/wan-state.json"

  collect_metadata "$root" "$pass_label" "$meta_file"

  if [[ "$has_go" -eq 1 ]]; then
    cp "$root/configs/tmux/default.conf" "$root/app/backend/build/tmux.conf"
    echo "bench-terminal: running Go benchmarks ($pass_label)..." >&2
    (
      cd "$root/app/backend"
      go test -run='^$' -bench=. -benchmem -count=3 ./internal/tmux/...
      if [[ -d "$root/app/backend/internal/tmuxmux" ]]; then
        go test -run='^$' -bench=. -benchmem -count=3 ./internal/tmuxmux/...
      fi
    ) > "$go_file" 2>&1 || {
      cat "$go_file" >&2
      echo "ERROR: Go benchmarks failed ($pass_label)" >&2
      return 1
    }
  fi

  if [[ "$has_browser" -eq 1 ]]; then
    if [[ -n "$app_root" && ! -d "$app_root/app/frontend/node_modules" ]]; then
      echo "bench-terminal: installing frontend deps in base worktree..." >&2
      (cd "$app_root/app/frontend" && pnpm install --frozen-lockfile --prefer-offline) >&2
    fi
    echo "bench-terminal: running Playwright benchmarks ($pass_label: $browser_only_csv)..." >&2
    local -a env_args=(
      "RK_E2E_LANE=bench"
      "RK_TERMINAL_MUX=$relay"
      "RK_TERMINAL_ENC=$enc"
      "BENCH_BROWSER_OUT_JSON=$browser_file"
      "BENCH_ONLY=$browser_only_csv"
      "BENCH_RELAY=$relay"
      "BENCH_ENC=$enc"
      "BENCH_TRACE_SWITCH=$trace_switch"
      "BENCH_WAN_STATE_FILE=$wan_state_file"
      "BENCH_WAN_ENABLED=$wan_enabled"
      "BENCH_WAN_REQUESTED=$wan_requested"
      "BENCH_WAN_REQUESTED_RTT=$wan_req_rtt"
      "BENCH_WAN_REQUESTED_MBIT=$wan_req_mbit"
      "BENCH_WAN_RTT=$wan_rtt"
      "BENCH_WAN_MBIT=$wan_mbit"
      "BENCH_WAN_NOTE=$wan_note"
      "BENCH_LABEL=$pass_label"
      "RK_BENCH_WAN=$rk_bench_wan"
      "RK_BENCH_WAN_RTT=$wan_rtt"
      "RK_BENCH_WAN_MBIT=$wan_mbit"
    )
    [[ -n "$app_root" ]] && env_args+=("RK_E2E_APP_ROOT=$app_root")
    env "${env_args[@]}" "$SCRIPT_DIR/test-e2e.sh" >&2
  fi

  local -a report_args=(--meta "$meta_file" --save "$out_json")
  [[ "$has_browser" -eq 1 && -f "$browser_file" ]] && report_args+=(--browser "$browser_file")
  [[ "$has_go" -eq 1 && -f "$go_file" ]] && report_args+=(--go "$go_file")
  [[ -f "$wan_state_file" ]] && report_args+=(--wan-state "$wan_state_file")
  [[ -n "$compare_file" ]] && report_args+=(--compare "$compare_file")

  if [[ -n "$compare_file" || -z "$before" || "$pass_label" != before* ]]; then
    node "$SCRIPT_DIR/bench-terminal-report.mjs" "${report_args[@]}"
  else
    node "$SCRIPT_DIR/bench-terminal-report.mjs" "${report_args[@]}" >/dev/null
  fi
}

if [[ -n "$before" ]]; then
  ref="$(resolve_before_ref)"
  commit="$(git -C "$REPO_ROOT" rev-parse --verify --end-of-options "${ref}^{commit}")"
  before_sha="$(git -C "$REPO_ROOT" rev-parse --short "$commit")"
  before_wt="$(mktemp -d /tmp/rk-bench-before-XXXXXX)"
  git -C "$REPO_ROOT" worktree add --detach "$before_wt" -- "$commit" >&2

  before_json="$scratch_dir/before.json"
  before_label="before-${before_sha}"
  run_pass "$before_wt" "$before_label" "$before_json" "$before_wt" ""

  after_label="${label:-after}"
  run_pass "$REPO_ROOT" "$after_label" "$save_path" "" "$before_json"
else
  after_label="${label:-working-tree}"
  run_pass "$REPO_ROOT" "$after_label" "$save_path" "" "$compare_json"
fi

echo "Saved benchmark JSON: $save_path" >&2
