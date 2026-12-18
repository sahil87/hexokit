# Intake: Terminal Benchmark Harness (`just bench-terminal`) & PR-Body Contract

**Change**: 261218-tc4i-bench-terminal-harness
**Created**: 2026-12-18

## Origin

> Execute step H1 (Add just bench-terminal harness (scripts/bench-terminal.sh, Playwright + Go benchmark runners, --before <ref> A/B diff, --wan, Markdown PR-body table), document benchmark PR contract in fab/project/{context,code-quality}.md, and capture baseline JSON) of the plan at /home/sahil/code/shllai/hexokit/fab/plans/sahil/26-12-18-bench-terminal-and-stream-mux.md. Read the whole plan first (Decisions and Rules bind you), then implement only the H1 Brief.

Initiated as Wave 1 (Step **H1**) of the Phase 1 plan `fab/plans/sahil/26-12-18-bench-terminal-and-stream-mux.md` (which feeds into `H2` binary `stream-mux` backend, `H3` frontend cross-session `switch`, and `H4` pinned `3.8a-hk7` enforcement). All architectural decisions and Frozen Contract B are settled by the plan and bind this change; implementation scope is strictly limited to the **H1 Brief**.

## Why

1. **Problem**: HexoKit has piecemeal performance probes (`app/frontend/tests/e2e/echo-latency.spec.ts`, `sync-latency.spec.ts`, `just perf-idle-cpu`, `scripts/gui-perf-link.sh`), but no unified, repeatable command that benchmarks tab-switch time-to-first-paint, interactive echo (idle and under sibling flood), output floods (bulk cat and 60 fps TUI), multi-pane board scaling, WAN link behavior, and backend Go microbenchmarks together — nor any standard Markdown `Before | After | Delta` PR-body format.
2. **Consequence of inaction**: Upcoming Phase 1–5 terminal and `shllai/tmux` changes (`H2`, `H3`, `H4`, and future mux/renderer optimizations) would rely on ad-hoc manual runs with inconsistent methodologies, making regressions easy to miss and A/B gains impossible to compare across PRs.
3. **Why this approach**: Reusing the existing isolated worktree rig (`scripts/test-e2e.sh`, `RK_E2E_APP_ROOT` detached-worktree pattern from `scripts/demo.sh`, `scripts/gui-perf-link.sh` loopback `tc netem` shaping, and `scripts/perf-idle-cpu.mjs`'s full-Chromium CDP instrumentation) delivers deterministic, safe-by-construction benchmarks that never touch live `xk serve` or the user's tmux servers, while exposing `--relay <auto|mux|legacy>` and `--tmux-bin <path>` so `H2`–`H4` can run apples-to-apples legacy-PTY vs `stream-mux` comparisons on both released and locally built tmux binaries.

## What Changes

### 1. Justfile Recipe & Gitignore

- Add `bench-terminal *args:` to `justfile` as a one-liner delegating to `scripts/bench-terminal.sh {{args}}` (Constitution VIII Thin Justfile):
  ```just
  # Run unified terminal-stack benchmarks and emit a PR-body Markdown table (JSON saved in .bench/)
  bench-terminal *args:
      scripts/bench-terminal.sh {{args}}
  ```
- Add `.bench/` and `app/frontend/test-results-bench/` to `.gitignore`.

### 2. Isolated Bench Lane in `scripts/test-e2e.sh`

Extend `scripts/test-e2e.sh` minimally so `scripts/bench-terminal.sh` reuses the single isolated rig (derived port triple, `rk-test-e2e-<token>-*` tmux socket family, per-worktree flock, temp `XDG_STATE_HOME`/`RK_CONFIG_DIR`, PGID cleanup) without duplicating rig orchestration:

- Add `bench` arm to the `RK_E2E_LANE` `case` statement:
  ```bash
  bench)
    E2E_WORKERS=1
    PLAYWRIGHT_DIR="app/frontend"
    PLAYWRIGHT_CONFIG_ARGS=(--config playwright.bench.config.ts)
    ;;
  ```
- Preserve `RK_TERMINAL_MUX` (when set) into the backend launch environment for both the default prebuilt-binary path and the `RK_E2E_APP_ROOT` path.
- Export `BENCH_BACKEND_PID_FILE` (pointing to a file under `$E2E_STATE_HOME/backend.pid`, written when the rig's backend starts — or resolved from listener PID on `RIG_PORT[0] + 1` in the `RK_E2E_APP_ROOT` / `just dev` path) and `BENCH_BACKEND_PORT=$(( RIG_PORT[0] + 1 ))` to the Playwright process so the benchmark runner can accurately sample the rig's Go daemon RSS/CPU, child `tmux` attach process count, and open PTY FD count without scanning unrelated host daemons.
- When `RK_BENCH_WAN=1` is set:
  - Right before `run_playwright`, invoke `"$SCRIPT_DIR/gui-perf-link.sh" on "$(( RIG_PORT[0] + 1 ))" "${RK_BENCH_WAN_RTT:-100}" "${RK_BENCH_WAN_MBIT:-20}"`.
  - In `cleanup()` (EXIT trap), if `RK_BENCH_WAN=1` was activated, invoke `"$SCRIPT_DIR/gui-perf-link.sh" off 2>/dev/null || true` so loopback traffic control is always restored even on SIGINT or failure.
- Forward `BENCH_*` env vars (`BENCH_OUT_JSON`, `BENCH_ONLY`, `BENCH_RELAY`, `BENCH_WAN_ENABLED`, `BENCH_WAN_RTT`, `BENCH_WAN_MBIT`, `BENCH_WAN_NOTE`, `BENCH_LABEL`, `BENCH_BACKEND_PORT`, `BENCH_BACKEND_PID_FILE`) to `run_playwright`.

### 3. Benchmark Orchestrator (`scripts/bench-terminal.sh`)

Implement `scripts/bench-terminal.sh` conforming to **Frozen Contract B**:

```bash
scripts/bench-terminal.sh [flags]
  --before [<ref>]           Run baseline on <ref> (default: merge-base with active change's base
                             branch, else origin/main, else main — matching scripts/demo.sh's
                             resolve_before_ref) in a temporary detached git worktree, then run
                             on the working tree, and print a Before | After | Delta Markdown table
  --compare <base.json>      Compare current run against a previously saved JSON file
  --save <out.json>          Write full Schema v1 JSON snapshot
                             (default: .bench/terminal-<YYYYMMDD-HHMMSS>.json)
  --wan                      Also apply WAN link shaping via scripts/gui-perf-link.sh (100ms RTT,
                             20 Mbit/s on rig backend port, EXIT-trap off). Degrades gracefully
                             with a clear stderr warning to localhost-only if passwordless sudo/tc
                             is unavailable or host is non-Linux — never fails the run
  --only <list>              Comma-separated subset of workloads: switch,echo,flood,board,go
                             (default: switch,echo,flood,board,go). Reject unknown values (exit 2)
  --relay <auto|mux|legacy>  Pass RK_TERMINAL_MUX=<val> to backend for same-build A/B comparison
                             (default: auto). Reject unknown values (exit 2)
  --tmux-bin <path>          Validate executable <path>, prepend dirname(<path>) to PATH, and set
                             RK_TEST_STOCK_TMUX=1 so ensure-pinned-tmux.sh does not override it
  --label <name>             Human label recorded in JSON metadata
  -h, --help                 Usage help
```

Key behaviors:
- **Never touches live `xk serve` or user tmux servers**: all browser runs execute via `RK_E2E_LANE=bench "$SCRIPT_DIR/test-e2e.sh"`. Metadata probing (`tmux -V`, `#{hexokit_features}`) starts a short-lived ephemeral `tmux -L rk-test-bench-meta-$$` server and kills + unlinks its socket immediately (or reads it from the rig's isolated tmux server).
- **`--before [<ref>]` detached worktree**:
  - Creates a temp worktree via `git worktree add --detach` (cleaned up via EXIT trap, failure included, mirroring `scripts/demo.sh`).
  - Prepares the temp worktree's `app/frontend/node_modules` symlink/install if needed for `just dev` (same pattern as `scripts/demo.sh`) and stages `configs/tmux/default.conf` → `app/backend/build/tmux.conf`.
  - Runs the before pass with `RK_E2E_APP_ROOT="$before_wt"` (current tree's harness + Playwright bench spec driving the base ref's backend/frontend) and Go benchmarks inside `"$before_wt/app/backend"`, saving baseline JSON to a temp file (or `.bench/terminal-<ts>-before.json`).
  - Then runs the after pass against the working tree, saves the after JSON to `--save` path, and prints the `Before | After | Delta` comparison table.
- **`--wan` graceful degradation**:
  - Before launching the rig, checks `[[ "$(uname -s)" == "Linux" ]] && command -v tc >/dev/null 2>&1 && sudo -n true 2>/dev/null`.
  - If available: exports `RK_BENCH_WAN=1`, `RK_BENCH_WAN_RTT=100`, `RK_BENCH_WAN_MBIT=20`.
  - If unavailable: prints a clear stderr warning (`WARNING: --wan requested but passwordless sudo/tc is unavailable; degrading cleanly to localhost-only`), keeps `RK_BENCH_WAN=0`, records `wan: { enabled: false, rtt_ms: 0, mbit: 0, note: "degraded: passwordless sudo/tc unavailable" }` in JSON, and proceeds with exit code 0 on a passing localhost run.
- **Backend Go microbenchmarks (`go` workload)**:
  - When `go` is enabled in `--only`: stages `configs/tmux/default.conf` → `app/backend/build/tmux.conf` in the target root (`$REPO_ROOT` or `$before_wt`), runs:
    ```bash
    go test -run=^$ -bench=. -benchmem -count=3 ./internal/tmux/...
    ```
    and, when `app/backend/internal/tmuxmux` exists, also runs `./internal/tmuxmux/...`.
  - Captures stdout to a temp file and passes it to `scripts/bench-terminal-report.mjs` to parse `ns/op` and `allocs/op` (and `B/op`) per benchmark (computing median across `-count=3`) and merge into `metrics.go_bench`.
- **Single-workload `--only go` optimization**: when `--only go` excludes all browser workloads (`switch,echo,flood,board`), skip launching the Playwright/Vite/daemon rig entirely so Go-only runs finish in seconds.

### 4. Playwright Benchmark Suite (`app/frontend/playwright.bench.config.ts` & `app/frontend/tests/bench/`)

#### Configuration (`app/frontend/playwright.bench.config.ts`)
- `testDir: "./tests/bench"`, `testMatch: "*.spec.ts"`, `outputDir: "test-results-bench"`.
- Completely separate from `app/frontend/playwright.config.ts` (`testDir: "./tests/e2e"`) so `just test-e2e` and CI never execute benchmarks.
- `workers: 1`, `fullyParallel: false`, `retries: 0`, `timeout: 300_000`, `globalTeardown: "./tests/e2e/global-teardown.ts"`.
- `use`: `baseURL: http://localhost:${port}` (via `harnessPort()` from `./tests/e2e/_harness`), `viewport: { width: 1440, height: 900 }`, `contextOptions: { reducedMotion: "no-preference" }`, `launchOptions: { channel: "chromium" }` (full Chromium build required for CDP `SystemInfo.getProcessInfo` and software WebGL, mirroring `scripts/perf-idle-cpu.mjs`).

#### Shared Pure Helpers (`app/frontend/tests/e2e/_perf.ts`)
- Extract shared pure benchmark helpers from `app/frontend/tests/e2e/echo-latency.spec.ts` into `app/frontend/tests/e2e/_perf.ts` (avoiding duplicated utilities per `code-quality.md` and H1 Brief):
  - `percentile(values: number[], p: number): number`
  - `percentiles(values: number[]): { p50: number; p95: number; p99: number }`
  - `INSTALL_SEND_STAMP` and `INSTALL_RECV_STAMP` init scripts
  - Buffer-polling / xterm text inspection helpers (`waitForMarkerInTerminal`, `bufferContains`)
- Update `app/frontend/tests/e2e/echo-latency.spec.ts` to import these shared helpers without altering its behavior or assertions.

#### Benchmark Spec (`app/frontend/tests/bench/terminal-bench.spec.ts`)
Implements all browser workloads from **Frozen Contract B** gated by `BENCH_ONLY`:

- **Shared instrumentation helpers**:
  - CDP session via `page.context().newCDPSession(page)`:
    - `SystemInfo.getProcessInfo` delta → `renderer_cpu_pct` (`(deltaCpuSec / wallSec) * 100`).
    - `Performance.enable` + `Performance.getMetrics` `TaskDuration` delta → `main_thread_pct`.
    - `Network.enable` + `Network.webSocketFrameReceived` (filtered to `/ws/terminals` request IDs) → `ws_kb` and `ws_msg_per_sec`.
  - Page-injected `PerformanceObserver({ type: "longtask", buffered: true })` → `long_tasks` count (>50 ms).
  - Page-injected `requestAnimationFrame` delta ring → `raf_p99_ms`.
  - OS-level backend & tmux sampling (from Node via `/proc/<pid>/stat`, `/proc/<pid>/status`, `/proc/<pid>/fd` on Linux, with `ps` / `lsof` fallback on macOS):
    - `daemon_rss_mb` (VmRSS of the rig backend PID)
    - `daemon_cpu_pct` (CPU delta over sampling window for rig backend PID)
    - `tmux_cpu_pct` (CPU delta over sampling window for the rig's `tmux -L $TMUX_SERVER` server PID)
    - `attach_procs` (count of child `tmux` processes of the rig backend PID running `attach-session` or attached client children)
    - `pty_fds` (count of open PTY master/slave FDs — `/dev/ptmx` or `/dev/pts/*` — owned by the rig backend PID)
  - Renderer count from `window.__rkRenderer`: `webgl_count` (entries `=== "webgl"`) and `dom_fallback_count` (entries `=== "canvas"`).

- **Workload 1: `switch`**
  - `switch_same_session_ms`: `{ p50, p95, p99, mask_rate }` — 1 session with 2 windows (`sw-a`, `sw-b`), each pre-seeded with a distinct marker (`BENCH_SW_A`, `BENCH_SW_B`). Warm up once, then perform 20 alternating sidebar clicks between `sw-a` and `sw-b`. Per trial: record `t0 = performance.now()` on click, observe whether `.rk-window-switch-mask` appears during the switch (`MutationObserver` / poll), and stop clock when target window's `window.__rkTerminals[targetId]` buffer contains its sentinel marker. `mask_rate` = masked trials / 20.
  - `switch_cross_session_ms`: `{ p50, p95, p99, mask_rate }` — 2 separate sessions (`bench-cs-1`, `bench-cs-2`), each with a pre-seeded marker window. Perform 20 alternating sidebar switches across the two sessions with the same click → buffer sentinel clock and `.rk-window-switch-mask` tracking.
  - `switch_isolated_ms`: `{ p50, p95, p99 }` — 20 trials opening/switching a borrowed/isolated foreign terminal tile (`isolate: true` via `?layout=h(tty,@foreignId/tty)` alternating between two distinct foreign windows `@isoA` and `@isoB` from a separate session), measuring navigation start → foreign sentinel glyph painted in `window.__rkTerminals[foreignId]`.

- **Workload 2: `echo`**
  - `echo_idle_ms`: `{ p50, p95, p99 }`, `echo_baseline_ms` (p50), `echo_tax_ms` (`echo_idle_ms.p50 - echo_baseline_ms`) — reuses `echo-latency.spec.ts` methodology (`cat` pane, `INSTALL_SEND_STAMP`, alternating `x`/`o` + Enter, 30–40 trials + pure tmux `send-keys` → `capture-pane` baseline loop).
  - `echo_under_flood_ms`: `{ p50, p95, p99 }` — pins an interactive `cat` pane alongside a sibling flood pane (continuously outputting ANSI lines) onto a bench board so both share the single `/ws/terminals` WebSocket, focuses the `cat` pane, and runs 20–30 keystroke-to-xterm-buffer echo trials while the sibling floods.

- **Workload 3: `flood`**
  - `flood_cat_20mb`: `{ wall_ms, ws_kb, long_tasks, raf_p99_ms, daemon_cpu_pct, tmux_cpu_pct }` — runs a deterministic script inside the active pane that writes ~20 MB of ANSI-styled lines followed by a unique end sentinel (`BENCH_CAT_20MB_DONE`), measuring wall time from command start/first output until the end sentinel renders in the xterm buffer, alongside WS KB, long tasks, rAF p99, and daemon + tmux server CPU %.
  - `flood_tui_5s`: `{ ws_kb, ws_msg_per_sec, renderer_cpu_pct, main_thread_pct, long_tasks, raf_p99_ms }` — runs a deterministic 60 fps full-screen ANSI TUI redraw generator (e.g. a small inline `node` or `python3` script emitting `\x1b[H` + 24 lines of colored frame bars/counters at 60 Hz for 5 seconds), capturing WS KB, WS msg/s, CDP renderer CPU %, main-thread %, long tasks >50 ms, and rAF p99 ms.

- **Workload 4: `board`**
  - `board_scale`: array for pane counts `[1, 4, 9, 16]`, each entry `{ panes, paint_all_ms, daemon_rss_mb, attach_procs, pty_fds, renderer_cpu_pct, webgl_count, dom_fallback_count }`:
    - Creates 16 lightweight windows with unique markers (`BENCH_BOARD_01` .. `BENCH_BOARD_16`), pins the first `N` windows onto a dedicated bench board (`bench-scale-<ts>`) using `pinWindow`/`trackPin` from `_boards.ts`.
    - Navigates to `/board/<bench-board>` and records `paint_all_ms` until all `N` windows have their sentinel visible in `window.__rkTerminals`.
    - Settles briefly (~1 s), samples CDP `renderer_cpu_pct` over a 2 s window, samples backend `daemon_rss_mb`, `attach_procs`, `pty_fds`, and reads `window.__rkRenderer` for `webgl_count` and `dom_fallback_count`.
    - Unpins all pins and cleans up sessions in `afterAll` (via `unpinAll` + `killSession`).

- Writes raw browser results JSON to `${BENCH_BROWSER_OUT_JSON}` (consumed by `scripts/bench-terminal-report.mjs`).

### 5. JSON Schema v1 & Report Formatter (`scripts/bench-terminal-report.mjs` + Unit Tests)

- Implement `scripts/bench-terminal-report.mjs` (pure ESM Node script, zero extra npm deps) with two modes:
  1. **Assemble & report**: reads `--browser <file>` (optional if `--only go`), `--go <file>` (raw `go test -bench` output, optional), `--meta <file-or-json>`, writes Schema v1 JSON to `--save <out.json>`, and prints Markdown to stdout (optionally comparing against `--compare <base.json>`).
  2. **Pure compare**: `--compare <base.json> --after <after.json>` prints the `Before | After | Delta` Markdown table directly from two saved Schema v1 JSON files.
- **Schema v1 shape** (verbatim from Frozen Contract B):
  ```json
  {
    "schema": 1,
    "timestamp": "2026-12-18T16:30:00Z",
    "label": "baseline-main",
    "git_sha": "abc1234",
    "tmux_version": "tmux 3.8a-hk5",
    "tmux_features": ["option-notify", "no-target", "no-pty"],
    "relay_mode": "auto",
    "host": { "os": "linux", "arch": "x64", "cpus": 16 },
    "wan": { "enabled": false, "rtt_ms": 0, "mbit": 0 },
    "metrics": {
      "switch_same_session_ms": { "p50": 0, "p95": 0, "p99": 0, "mask_rate": 0 },
      "switch_cross_session_ms": { "p50": 0, "p95": 0, "p99": 0, "mask_rate": 0 },
      "switch_isolated_ms": { "p50": 0, "p95": 0, "p99": 0 },
      "echo_idle_ms": { "p50": 0, "p95": 0, "p99": 0 },
      "echo_baseline_ms": 0,
      "echo_tax_ms": 0,
      "echo_under_flood_ms": { "p50": 0, "p95": 0, "p99": 0 },
      "flood_cat_20mb": { "wall_ms": 0, "ws_kb": 0, "long_tasks": 0, "raf_p99_ms": 0, "daemon_cpu_pct": 0, "tmux_cpu_pct": 0 },
      "flood_tui_5s": { "ws_kb": 0, "ws_msg_per_sec": 0, "renderer_cpu_pct": 0, "main_thread_pct": 0, "long_tasks": 0, "raf_p99_ms": 0 },
      "board_scale": [
        { "panes": 1, "paint_all_ms": 0, "daemon_rss_mb": 0, "attach_procs": 0, "pty_fds": 0, "renderer_cpu_pct": 0, "webgl_count": 0, "dom_fallback_count": 0 }
      ],
      "go_bench": [
        { "pkg": "internal/tmux", "name": "BenchmarkFetchSessions_SubprocessVsGlobalCmdPipe", "ns_op": 0, "b_op": 0, "allocs_op": 0 }
      ]
    }
  }
  ```
- **Markdown PR-body output**:
  ```markdown
  ### Terminal Benchmark (`just bench-terminal`)

  - **Environment**: `tmux 3.8a-hk5` (`option-notify,no-target,no-pty`) · relay: `auto` · WAN: `off` · host: `linux/x64 (16 CPUs)` · ref: `abc1234` (`baseline-main`)

  | Metric | Before | After | Delta |
  |---|---:|---:|---:|
  | Switch same-session p50 / p95 (ms) | ... | ... | ... |
  ...
  ```
  (Single-column `| Metric | Value |` when no `--before` / `--compare` baseline is passed.)
- **Unit tests (`scripts/bench-terminal-report.test.mjs`)**: runnable via `node --test scripts/bench-terminal-report.test.mjs` covering:
  - Go benchmark text parsing (multi-iteration `-count=3` aggregation to median `ns/op`, `B/op`, `allocs/op`, package attribution, empty/missing output).
  - Delta formatting (signed absolute delta + percentage change, zero-baseline handling, improvement/regression readability).
  - Missing-field / partial `--only` workload tolerance (omits or marks `—` without crashing).
  - Single-run baseline Markdown rendering vs `--compare` Before/After/Delta table rendering.
  - Schema v1 validation and round-trip JSON output.

### 6. Documentation of PR-Body Benchmark Contract

- **`fab/project/context.md` (§ Testing)**:
  - Add `just bench-terminal` to the testing recipe list and briefly explain its isolated rig (`RK_E2E_LANE=bench`), flags (`--before`, `--compare`, `--save`, `--wan`, `--only`, `--relay`, `--tmux-bin`, `--label`), `.bench/` JSON output, and graceful `--wan` fallback.
- **`fab/project/code-quality.md` (§ Verification)**:
  - Add a **Terminal Benchmark PR Contract** note: any change touching `shllai/tmux` integration, `app/backend/api/terminals_ws.go`, `app/backend/internal/tmux*`, or `app/frontend/src/components/terminal-client.tsx` / `app/frontend/src/lib/relay-mux.ts` SHOULD run `just bench-terminal --before main` and paste the resulting `### Terminal Benchmark (just bench-terminal)` table into the PR body.

### 7. Verification & Baseline Capture

- Run `node --test scripts/bench-terminal-report.test.mjs` and verify all unit tests pass.
- Run `just bench-terminal --label baseline-main` end-to-end on the isolated rig, confirming every workload (`switch`, `echo`, `flood`, `board`, `go`) succeeds, writes valid Schema v1 JSON under `.bench/`, and prints a clean `### Terminal Benchmark (just bench-terminal)` table.
- Run `just lint`, `just test-backend`, `just test-frontend` (and verify `just test-e2e` still excludes `tests/bench/` and `echo-latency.spec.ts` remains valid).
- PR body embeds the captured baseline `### Terminal Benchmark (just bench-terminal)` Markdown table and states `No evidence: benchmark harness and baseline tooling only — no observable UI or CLI output change`.

## Affected Memory

- `hexokit/architecture/testing`: (modify) Document `just bench-terminal` (`scripts/bench-terminal.sh`, `scripts/bench-terminal-report.mjs`, `RK_E2E_LANE=bench`, `app/frontend/playwright.bench.config.ts`, `app/frontend/tests/bench/`, shared `tests/e2e/_perf.ts` helpers, Schema v1 JSON output in `.bench/`, `--wan` degradation, and the PR-body benchmark convention)

## Impact

- `justfile` — adds `bench-terminal *args` recipe
- `.gitignore` — ignores `.bench/` and `app/frontend/test-results-bench/`
- `scripts/test-e2e.sh` — adds `RK_E2E_LANE=bench`, `BENCH_*` / `RK_TERMINAL_MUX` env propagation, backend PID file export, and `RK_BENCH_WAN=1` lifecycle hook over `scripts/gui-perf-link.sh`
- `scripts/bench-terminal.sh` *(new)* — CLI orchestrator, `--before` detached worktree, Go benchmark collector, `--wan` probe/degradation, report invocation
- `scripts/bench-terminal-report.mjs` *(new)* & `scripts/bench-terminal-report.test.mjs` *(new)* — Schema v1 JSON assembler, Go bench parser, Markdown table formatter, and `node --test` unit suite
- `app/frontend/playwright.bench.config.ts` *(new)* — isolated Playwright config for `tests/bench/` (full Chromium, single worker, motion on)
- `app/frontend/tests/e2e/_perf.ts` *(new)* & `app/frontend/tests/e2e/echo-latency.spec.ts` *(modify)* — shared pure echo-latency/percentile helpers extracted to prevent duplication
- `app/frontend/tests/bench/terminal-bench.spec.ts` *(new)* — 4 browser benchmark suites (`switch`, `echo`, `flood`, `board`) with CDP + `/proc`/`ps` instrumentation
- `fab/project/context.md` & `fab/project/code-quality.md` — documents `just bench-terminal` and the PR-body benchmark contract
- Zero production runtime code changes to `app/backend/` or `app/frontend/src/`

## Open Questions

None — all CLI flags, Schema v1 fields, workloads, isolated rig rules, `--wan` fallback behavior, and PR-body format are specified by `fab/plans/sahil/26-12-18-bench-terminal-and-stream-mux.md` (Decisions Already Taken, Frozen Contract B, Rules 6–8, and H1 Brief).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Thin `just bench-terminal *args` one-liner delegating to `scripts/bench-terminal.sh`, `.bench/` gitignored, and separate `app/frontend/playwright.bench.config.ts` + `tests/bench/` excluded from `just test-e2e` and CI | Specified directly in H1 Brief and Constitution VIII (Thin Justfile) | S:95 R:95 A:95 D:95 |
| 2 | Certain | CLI flags (`--before`, `--compare`, `--save`, `--wan`, `--only`, `--relay`, `--tmux-bin`, `--label`), Schema v1 JSON fields, and `### Terminal Benchmark (just bench-terminal)` Markdown table format follow Frozen Contract B verbatim | Frozen Contract B in `fab/plans/sahil/26-12-18-bench-terminal-and-stream-mux.md` binds H1–H4 | S:95 R:90 A:95 D:95 |
| 3 | Certain | Browser benchmarks run strictly on the isolated worktree rig (`scripts/test-e2e.sh` with `RK_E2E_LANE=bench` and `RK_E2E_APP_ROOT` for `--before`); `--wan` degrades gracefully to localhost-only with a warning if passwordless `sudo tc` is unavailable | Plan Rules 6 & 8 and H1 Brief mandate isolated rig reuse and non-fatal `--wan` fallback | S:95 R:95 A:95 D:95 |
| 4 | Confident | `scripts/test-e2e.sh` activates `scripts/gui-perf-link.sh` when `RK_BENCH_WAN=1` right before `run_playwright` (with EXIT-trap `off` in `cleanup()`) and exports `BENCH_BACKEND_PID_FILE` + `BENCH_BACKEND_PORT` | Guarantees WAN shaping targets the exact final backend port even if `E2E_PORT` steps forward, avoids slowing `wait_ready`, and gives accurate `/proc` sampling of the rig daemon | S:70 R:80 A:75 D:70 |
| 5 | Confident | Extract pure echo-latency helpers (`percentile`, `INSTALL_SEND_STAMP`, `INSTALL_RECV_STAMP`, xterm buffer wait) into `app/frontend/tests/e2e/_perf.ts` shared by `echo-latency.spec.ts` and `tests/bench/terminal-bench.spec.ts` | H1 Brief explicitly calls for sharing pure helper logic with `echo-latency.spec.ts` to avoid duplicating utilities (`code-quality.md`) | S:75 R:80 A:75 D:70 |
| 6 | Confident | `switch_isolated_ms` exercises borrowed/isolated tiles via `?layout=h(tty,@foreignId/tty)` (foreign tile `isolate` prop in `surface-layout.tsx`), and `echo_under_flood_ms` pins an interactive `cat` pane beside a flooding sibling pane on a bench board so both share one `/ws/terminals` socket | Matches how HexoKit triggers `isolate: true` in production and exercises the real shared `/ws/terminals` HOL path | S:65 R:80 A:75 D:65 |
| 7 | Confident | `--tmux-bin <path>` sets `RK_TEST_STOCK_TMUX=1` alongside prepending `dirname(<path>)` to `PATH` | Prevents `scripts/test-e2e.sh`'s `ensure-pinned-tmux.sh` prepend from shadowing the explicitly supplied local `shllai/tmux` binary | S:75 R:85 A:75 D:70 |
| 8 | Certain | PR body includes the baseline `### Terminal Benchmark (just bench-terminal)` table and `No evidence: benchmark harness and baseline tooling only — no observable UI or CLI output change` | Specified verbatim in Plan Rule 7 and compliant with Constitution § PR Evidence | S:95 R:95 A:95 D:95 |

8 assumptions (4 certain, 4 confident, 0 tentative, 0 unresolved).
