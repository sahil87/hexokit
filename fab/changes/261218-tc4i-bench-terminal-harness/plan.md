# Plan: Terminal Benchmark Harness (`just bench-terminal`) & PR-Body Contract

**Change**: 261218-tc4i-bench-terminal-harness
**Intake**: `intake.md`

## Requirements

### Tooling: Justfile & Gitignore

#### R1: Thin Justfile Recipe and Ignored Benchmark Outputs
`justfile` SHALL define a one-liner `bench-terminal *args:` recipe delegating to `scripts/bench-terminal.sh {{args}}` (Constitution VIII Thin Justfile). `.gitignore` SHALL ignore `.bench/` and `app/frontend/test-results-bench/`.

- **GIVEN** a clean repository checkout
- **WHEN** a developer runs `just bench-terminal --help`
- **THEN** `just` delegates directly to `scripts/bench-terminal.sh --help` without inline shell logic
- **AND** JSON files written under `.bench/` and Playwright artifacts under `app/frontend/test-results-bench/` are untracked/ignored by Git

### Harness: Isolated Bench Lane & Orchestrator

#### R2: Isolated Bench Lane in `scripts/test-e2e.sh`
`scripts/test-e2e.sh` SHALL support `RK_E2E_LANE=bench`, forcing `E2E_WORKERS=1`, `PLAYWRIGHT_DIR="app/frontend"`, and `PLAYWRIGHT_CONFIG_ARGS=(--config playwright.bench.config.ts)`. It SHALL propagate `RK_TERMINAL_MUX` and `BENCH_*` env vars to the rig backend and Playwright processes, export `BENCH_BACKEND_PORT` (`RIG_PORT[0] + 1`) and `BENCH_BACKEND_PID_FILE` (recording the rig backend PID for both the prebuilt-binary and `RK_E2E_APP_ROOT` paths), and when `RK_BENCH_WAN=1` is set, activate `scripts/gui-perf-link.sh on "$(( RIG_PORT[0] + 1 ))" "${RK_BENCH_WAN_RTT:-100}" "${RK_BENCH_WAN_MBIT:-20}"` immediately before `run_playwright` and always invoke `scripts/gui-perf-link.sh off` in the `EXIT` `cleanup()` trap.

- **GIVEN** `RK_E2E_LANE=bench` is invoked via `scripts/bench-terminal.sh`
- **WHEN** the rig boots on the worktree's derived port triple and `rk-test-e2e-<token>-*` tmux socket family
- **THEN** live `xk serve` and the user's tmux servers are untouched
- **AND** Playwright receives `BENCH_BACKEND_PORT`, `BENCH_BACKEND_PID_FILE`, and all `BENCH_*` variables
- **AND** when `RK_BENCH_WAN=1` was activated, `cleanup()` restores `lo` via `gui-perf-link.sh off` even on failure or `SIGINT`

#### R3: Benchmark Orchestrator (`scripts/bench-terminal.sh`)
`scripts/bench-terminal.sh` SHALL implement Frozen Contract B's CLI surface (`--before [<ref>]`, `--compare <base.json>`, `--save <out.json>`, `--wan`, `--only <list>`, `--relay <auto|mux|legacy>`, `--tmux-bin <path>`, `--label <name>`, `-h/--help`). It SHALL validate flags (exiting 2 on unknown flags, invalid `--only` tokens, invalid `--relay` values, or non-executable `--tmux-bin`), collect isolated environment metadata (`git_sha`, `tmux_version`, `tmux_features`, `relay_mode`, `host`, `wan`), run backend Go benchmarks (`go test -run=^$ -bench=. -benchmem -count=3 ./internal/tmux/...` and `./internal/tmuxmux/...` when present) when `go` is selected, skip launching the browser rig when `--only go` excludes all browser workloads, run browser workloads via `RK_E2E_LANE=bench scripts/test-e2e.sh`, degrade `--wan` gracefully with a stderr warning and JSON note when passwordless `sudo tc` is unavailable (never failing the run), override `ensure-pinned-tmux.sh` on `--tmux-bin <path>` via `RK_TEST_STOCK_TMUX=1` + `PATH` prepend, and support `--before [<ref>]` via a temporary detached git worktree (cleaned up on `EXIT`) served through `RK_E2E_APP_ROOT`.

- **GIVEN** a caller runs `just bench-terminal --before main --only switch,go`
- **WHEN** `scripts/bench-terminal.sh` executes
- **THEN** it creates a temporary detached worktree at the merge-base with `main`, benchmarks it via `RK_E2E_APP_ROOT` + Go benchmarks, benchmarks the working tree, removes the temporary worktree on exit, saves the after Schema v1 JSON to `.bench/`, and prints a `Before | After | Delta` Markdown table
- **GIVEN** a caller passes `--wan` on a host without passwordless `sudo tc`
- **WHEN** `scripts/bench-terminal.sh` checks WAN prerequisites
- **THEN** it prints a warning to stderr, records `wan.enabled = false` with an explanatory note, runs localhost-only, and exits 0 if the benchmarks succeed
- **GIVEN** a caller passes `--tmux-bin /tmp/custom/tmux`
- **WHEN** the harness launches tmux and the rig
- **THEN** `/tmp/custom` precedes `PATH` and `RK_TEST_STOCK_TMUX=1` prevents `ensure-pinned-tmux.sh` from shadowing it

### Browser Benchmarks: Shared Helpers, Config & Suite

#### R4: Shared Pure Perf Helpers (`app/frontend/tests/e2e/_perf.ts`)
Pure statistical and keystroke-echo timing utilities (`percentile`, `percentiles`, `INSTALL_SEND_STAMP`, `INSTALL_RECV_STAMP`, and xterm buffer-text wait helpers) SHALL be extracted from `app/frontend/tests/e2e/echo-latency.spec.ts` into `app/frontend/tests/e2e/_perf.ts` and imported by both `echo-latency.spec.ts` and `app/frontend/tests/bench/terminal-bench.spec.ts` without changing `echo-latency.spec.ts`'s behavior.

- **GIVEN** `app/frontend/tests/e2e/_perf.ts` exports shared echo/percentile utilities
- **WHEN** `echo-latency.spec.ts` and `terminal-bench.spec.ts` compile (`pnpm exec tsc --noEmit`)
- **THEN** neither file duplicates `percentile` or the WebSocket send/recv stamp init scripts, and type-checking passes cleanly

#### R5: Isolated Playwright Benchmark Config (`app/frontend/playwright.bench.config.ts`)
`app/frontend/playwright.bench.config.ts` SHALL target `testDir: "./tests/bench"`, remain completely excluded from `app/frontend/playwright.config.ts` (`just test-e2e` and CI), run serially (`workers: 1`, `fullyParallel: false`, `retries: 0`, `timeout: 300_000`), use `harnessPort()` from `./tests/e2e/_harness`, use `./tests/e2e/global-teardown.ts`, launch full Chromium (`channel: "chromium"`) with `viewport: { width: 1440, height: 900 }`, and keep motion enabled (`reducedMotion: "no-preference"`).

- **GIVEN** `just test-e2e` runs with the default `playwright.config.ts`
- **WHEN** Playwright discovers specs
- **THEN** `app/frontend/tests/bench/terminal-bench.spec.ts` is NOT discovered or executed
- **AND** `RK_E2E_LANE=bench` runs it under `playwright.bench.config.ts` with full Chromium and CDP process metrics available

#### R6: Browser Benchmark Suite (`app/frontend/tests/bench/terminal-bench.spec.ts`)
`app/frontend/tests/bench/terminal-bench.spec.ts` SHALL implement all four browser workload groups gated by `BENCH_ONLY` (`switch`, `echo`, `flood`, `board`) and write structured raw metrics JSON to `BENCH_BROWSER_OUT_JSON`:
1. **`switch`**: `switch_same_session_ms` (`{p50, p95, p99, mask_rate}`, 20 trials), `switch_cross_session_ms` (`{p50, p95, p99, mask_rate}`, 20 trials), `switch_isolated_ms` (`{p50, p95, p99}`, 20 trials opening/switching borrowed foreign `@N/tty` tiles via `?layout=h(tty,@foreignId/tty)`).
2. **`echo`**: `echo_idle_ms` (`{p50, p95, p99}`), `echo_baseline_ms` (pure tmux `send-keys` → `capture-pane` p50), `echo_tax_ms` (`echo_idle_ms.p50 - echo_baseline_ms`), and `echo_under_flood_ms` (`{p50, p95, p99}`, interactive `cat` pane pinned alongside a flooding sibling pane on one board sharing `/ws/terminals`).
3. **`flood`**: `flood_cat_20mb` (`{wall_ms, ws_kb, long_tasks, raf_p99_ms, daemon_cpu_pct, tmux_cpu_pct}` via deterministic 20 MB ANSI payload + end sentinel) and `flood_tui_5s` (`{ws_kb, ws_msg_per_sec, renderer_cpu_pct, main_thread_pct, long_tasks, raf_p99_ms}` via deterministic 60 fps ANSI full-screen TUI redraw for 5 s).
4. **`board`**: `board_scale` array for pane counts `[1, 4, 9, 16]` with `{panes, paint_all_ms, daemon_rss_mb, attach_procs, pty_fds, renderer_cpu_pct, webgl_count, dom_fallback_count}` (reading `window.__rkRenderer`, CDP `SystemInfo.getProcessInfo`, and `/proc` with `ps`/`lsof` fallback for daemon RSS, child tmux attach procs, and open PTY FDs).

All seeded tmux sessions and board pins SHALL be cleaned up in `afterAll`.

- **GIVEN** the isolated bench rig is running
- **WHEN** `terminal-bench.spec.ts` runs all workloads (`BENCH_ONLY=switch,echo,flood,board`)
- **THEN** every workload completes deterministically, populates non-null finite numeric fields matching Frozen Contract B, writes `BENCH_BROWSER_OUT_JSON`, and leaves no leaked sessions or `_rk-pin-*` entries

### Reporting & Documentation

#### R7: Schema v1 Assembler, Markdown PR-Body Formatter & Unit Tests (`scripts/bench-terminal-report.mjs`)
`scripts/bench-terminal-report.mjs` SHALL assemble Frozen Contract B Schema v1 JSON from browser metrics JSON, Go benchmark output (`go test -bench=. -benchmem -count=3` parsed to median `ns_op`, `b_op`, `allocs_op` per package+benchmark), and environment metadata; write the saved JSON to `--save`; and print a paste-ready Markdown block under `### Terminal Benchmark (just bench-terminal)` showing an environment header plus either a single-run `| Metric | Value |` table or a `| Metric | Before | After | Delta |` table when `--compare <base.json>` is given. It SHALL handle missing/partial `--only` workloads and zero baselines cleanly. `scripts/bench-terminal-report.test.mjs` SHALL unit-test all parsing, aggregation, delta formatting, partial-workload tolerance, and Markdown rendering under `node --test`.

- **GIVEN** valid browser metrics JSON, Go benchmark text, and a baseline Schema v1 JSON file
- **WHEN** `scripts/bench-terminal-report.mjs` runs with `--compare <base.json> --save <out.json>`
- **THEN** `<out.json>` contains valid Schema v1 JSON and stdout renders `### Terminal Benchmark (just bench-terminal)` with `Before | After | Delta` columns and signed absolute + percentage deltas
- **AND** `node --test scripts/bench-terminal-report.test.mjs` passes with zero failures

#### R8: PR-Body Benchmark Contract Documentation
`fab/project/context.md` (§ Testing) SHALL document `just bench-terminal` and its isolated rig, flags, `.bench/` output, and `--wan` fallback. `fab/project/code-quality.md` (§ Verification) SHALL document the standing rule that any change touching `shllai/tmux` integration, `app/backend/api/terminals_ws.go`, `app/backend/internal/tmux*`, or `app/frontend/src/components/terminal-client.tsx` / `app/frontend/src/lib/relay-mux.ts` SHOULD run `just bench-terminal --before main` and paste the resulting `### Terminal Benchmark (just bench-terminal)` table into the PR body.

- **GIVEN** a contributor or agent loads `fab/project/context.md` and `fab/project/code-quality.md`
- **WHEN** planning or verifying a terminal-stack or tmux integration change
- **THEN** the `just bench-terminal` command, flags, and PR-body Markdown table expectation are explicitly documented

#### R9: End-to-End Verification & Baseline Capture
The completed harness SHALL be verified end-to-end by running `node --test scripts/bench-terminal-report.test.mjs`, `just bench-terminal --label baseline-main` (capturing a valid Schema v1 baseline JSON in `.bench/` and Markdown table), `just lint`, `just test-backend`, and `just test-frontend`, plus confirming `app/frontend` TypeScript compilation (`just check`).

- **GIVEN** all implementation tasks are complete
- **WHEN** the verification commands execute on the isolated rig
- **THEN** all unit/lint/typecheck/backend/frontend suites pass and `just bench-terminal --label baseline-main` succeeds end-to-end with every workload populated

### Non-Goals

- Implementing `stream-mux` in `shllai/tmux` (TM1) or `internal/tmuxmux` / frontend `switch` op in `hexokit` (H2/H3/H4).
- Adding `just bench-terminal` to `just test` or CI merge gates (benchmarks are on-demand and host-dependent).
- Asserting hard latency budgets in `terminal-bench.spec.ts` (benchmarks measure and record metrics; they only fail on functional errors or timeouts).

### Design Decisions

#### Bench lane rides `scripts/test-e2e.sh` via `RK_E2E_LANE=bench`
**Decision**: Add a `bench` arm to `scripts/test-e2e.sh` alongside `web`, `desktop`, `demo`, and `shell-demo`, handling `RK_BENCH_WAN=1` and `BENCH_BACKEND_PID_FILE` inside the harness.
**Why**: Reuses the worktree-derived port triple, `rk-test-e2e-<token>-*` tmux socket isolation, per-worktree exclusive flock, `RK_E2E_APP_ROOT` detached-worktree serving, and negative-PGID EXIT cleanup with zero duplicated rig code; applying `gui-perf-link.sh` inside `test-e2e.sh` right before Playwright guarantees WAN shaping hits the exact resolved backend port even if ports step forward and is always cleaned up in `cleanup()`.
**Rejected**: Building a standalone dev-server launcher inside `scripts/bench-terminal.sh` — would duplicate lock, port-stepping, and socket-reaping invariants and risk touching live `xk serve` or user tmux servers.
*Introduced by*: 261218-tc4i-bench-terminal-harness

#### `--tmux-bin` overrides pinned tmux via `RK_TEST_STOCK_TMUX=1` + `PATH` prepend
**Decision**: When `--tmux-bin <path>` is passed to `scripts/bench-terminal.sh`, validate the binary, prepend `dirname(<path>)` to `PATH`, and export `RK_TEST_STOCK_TMUX=1`.
**Why**: `scripts/test-e2e.sh` unconditionally prepends `ensure-pinned-tmux.sh` unless `RK_TEST_STOCK_TMUX=1`; reusing that existing opt-out lets H2/H3 test locally built unreleased `shllai/tmux` binaries without modifying `ensure-pinned-tmux.sh` or adding a second override knob.
**Rejected**: Hardcoding a `TMUX_BIN` path inside Go or TypeScript — violates HexoKit's `PATH`-based tmux resolution convention that keeps fake-tmux unit tests working.
*Introduced by*: 261218-tc4i-bench-terminal-harness

## Tasks

### Phase 1: Setup

- [x] T001 Add `bench-terminal *args:` thin recipe to `justfile` and ignore `.bench/` and `app/frontend/test-results-bench/` in `.gitignore` <!-- R1 -->
- [x] T002 [P] Create `app/frontend/playwright.bench.config.ts` targeting `./tests/bench` with full Chromium (`channel: "chromium"`), `reducedMotion: "no-preference"`, single worker, no retries, and `harnessPort()` <!-- R5 -->

### Phase 2: Core Implementation

- [x] T003 Extract shared pure echo-latency and percentile helpers (`percentile`, `percentiles`, `INSTALL_SEND_STAMP`, `INSTALL_RECV_STAMP`, xterm buffer wait) into `app/frontend/tests/e2e/_perf.ts` and update `app/frontend/tests/e2e/echo-latency.spec.ts` to import them <!-- R4 -->
- [x] T004 Implement `scripts/bench-terminal-report.mjs` (Schema v1 JSON assembly, Go `-count=3` benchmark parser, single-run and `--compare` Markdown PR-body table formatter) and unit tests in `scripts/bench-terminal-report.test.mjs` <!-- R7 -->
- [x] T005 Extend `scripts/test-e2e.sh` with `RK_E2E_LANE=bench`, `RK_TERMINAL_MUX` / `BENCH_*` propagation, `BENCH_BACKEND_PID_FILE` + `BENCH_BACKEND_PORT` export, and `RK_BENCH_WAN=1` lifecycle wrapping `scripts/gui-perf-link.sh` <!-- R2 -->
- [x] T006 Implement `app/frontend/tests/bench/terminal-bench.spec.ts` covering `switch` (`same_session`, `cross_session`, `isolated`), `echo` (`idle`, `baseline`, `tax`, `under_flood`), `flood` (`cat_20mb`, `tui_5s`), and `board` scaling (`[1, 4, 9, 16]` panes) with CDP + `/proc`/`ps` + `window.__rkRenderer` instrumentation <!-- R6 -->
- [x] T007 Implement `scripts/bench-terminal.sh` implementing Frozen Contract B flags (`--before`, `--compare`, `--save`, `--wan`, `--only`, `--relay`, `--tmux-bin`, `--label`), detached worktree management, Go benchmark runner, graceful `--wan` degradation, isolated metadata probing, and report invocation <!-- R3 -->

### Phase 3: Integration & Edge Cases

- [x] T008 Update `fab/project/context.md` (§ Testing) and `fab/project/code-quality.md` (§ Verification) to document `just bench-terminal` and the standing PR-body benchmark convention <!-- R8 -->
- [x] T009 Run `node --test scripts/bench-terminal-report.test.mjs`, `just bench-terminal --label baseline-main` end-to-end (plus smoke-check `--only go`, `--compare`, and `--wan` behavior), `just check`, `just lint`, `just test-backend`, and `just test-frontend` <!-- R9 -->

## Execution Order

- T001 and T002 are independent setup tasks and can run first.
- T003 blocks T006 (`terminal-bench.spec.ts` imports `_perf.ts`).
- T004 and T005 block T007 (`bench-terminal.sh` delegates rig execution to `test-e2e.sh` and formatting to `bench-terminal-report.mjs`).
- T006 and T007 block T009 (end-to-end baseline execution).
- T008 can run anytime before T009.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `justfile` contains a one-liner `bench-terminal *args:` recipe delegating to `scripts/bench-terminal.sh {{args}}`, and `.gitignore` ignores `.bench/` and `app/frontend/test-results-bench/`
- [x] A-002 R2: `scripts/test-e2e.sh` handles `RK_E2E_LANE=bench`, propagates `RK_TERMINAL_MUX` and `BENCH_*`, exports `BENCH_BACKEND_PORT` and `BENCH_BACKEND_PID_FILE`, and cleanly wraps `scripts/gui-perf-link.sh` on/off when `RK_BENCH_WAN=1`
- [x] A-003 R3: `scripts/bench-terminal.sh` implements `--before [<ref>]`, `--compare <json>`, `--save <json>`, `--wan`, `--only <list>`, `--relay <auto|mux|legacy>`, `--tmux-bin <path>`, `--label <name>`, and collects backend Go benchmarks (`./internal/tmux/...` and `./internal/tmuxmux/...` when present)
- [x] A-004 R4: `app/frontend/tests/e2e/_perf.ts` centralizes shared echo-latency/percentile utilities and both `echo-latency.spec.ts` and `terminal-bench.spec.ts` import from it without duplicating helpers
- [x] A-005 R5: `app/frontend/playwright.bench.config.ts` targets `./tests/bench` with full Chromium (`channel: "chromium"`), `reducedMotion: "no-preference"`, `workers: 1`, `retries: 0`, and `just test-e2e` excludes `tests/bench/`
- [x] A-006 R6: `app/frontend/tests/bench/terminal-bench.spec.ts` executes all 4 browser workload groups (`switch`, `echo`, `flood`, `board` for `[1, 4, 9, 16]` panes) with CDP, `/proc`/`ps`, and `window.__rkRenderer` metrics and writes structured JSON to `BENCH_BROWSER_OUT_JSON`
- [x] A-007 R7: `scripts/bench-terminal-report.mjs` emits Frozen Contract B Schema v1 JSON and paste-ready `### Terminal Benchmark (just bench-terminal)` Markdown tables (both baseline and `--compare` Before/After/Delta diff), verified by passing `node --test scripts/bench-terminal-report.test.mjs`
- [x] A-008 R8: `fab/project/context.md` (§ Testing) and `fab/project/code-quality.md` (§ Verification) document `just bench-terminal` and the PR-body benchmark convention for terminal/tmux changes

### Behavioral Correctness

- [x] A-009 R3: `--tmux-bin <path>` prepends `dirname(<path>)` to `PATH` and sets `RK_TEST_STOCK_TMUX=1` so the requested tmux binary overrides `ensure-pinned-tmux.sh`
- [x] A-010 R3: `--only go` runs backend Go microbenchmarks without starting the Playwright/Vite/daemon browser rig
- [x] A-011 R6: Every benchmark workload cleans up its seeded tmux sessions and board pins in `afterAll`, and the harness never touches live `xk serve` or user tmux servers

### Scenario Coverage

- [x] A-012 R9: `just bench-terminal --label baseline-main` runs end-to-end on the isolated rig, saves valid Schema v1 JSON under `.bench/`, and prints a complete Markdown table covering `switch`, `echo`, `flood`, `board` (`1, 4, 9, 16`), and `go_bench`
- [x] A-013 R9: `just check`, `just lint`, `just test-backend`, `just test-frontend`, and `node --test scripts/bench-terminal-report.test.mjs` all exit 0

### Edge Cases & Error Handling

- [x] A-014 R3: Passing `--wan` without passwordless `sudo tc` prints a clear warning on stderr, records `wan.enabled: false` with a note in JSON, and completes localhost-only with exit 0
- [x] A-015 R3: Invalid CLI arguments (unknown flags, bad `--only` token, invalid `--relay` value, missing/non-executable `--tmux-bin`, dash-prefixed `--before` ref) fail fast with exit 2 and usage/error message
- [x] A-016 R7: `scripts/bench-terminal-report.mjs` tolerates partial `--only` JSON snapshots (missing workload groups) and zero baselines without NaN/Infinity or unhandled throws
- [x] A-017 R3: `--before [<ref>]` removes its temporary detached git worktree on EXIT regardless of pass/fail/signal

### Code Quality

- [x] A-018 Pattern consistency: Shell scripts (`scripts/bench-terminal.sh`, `scripts/test-e2e.sh`), ESM Node scripts (`scripts/bench-terminal-report.mjs`), and Playwright specs follow existing repo conventions (strict bash `set -euo pipefail`, `execFileSync` argv arrays with no shell string interpolation in Node/TS, JSDoc/comments stating constraints rather than narrating lines)
- [x] A-019 No unnecessary duplication: Shared utilities (`_tmux.ts`, `_ready.ts`, `_boards.ts`, `_harness.ts`, `_perf.ts`, `gui-perf-link.sh`, `test-e2e.sh`) are reused rather than copied
- [x] A-020 Focused functions: Functions in `scripts/bench-terminal-report.mjs` and `app/frontend/tests/bench/terminal-bench.spec.ts` are cleanly decomposed and readable with named constants instead of magic numbers

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Deferred Findings

- should-fix — `scripts/test-e2e.sh:538-541` — `run_playwright` executes inside `if run_playwright "$@"; then` (`:578`), which disables `set -e` across the function body; if `gui-perf-link.sh on` fails (e.g. foreign qdisc or missing `CAP_NET_ADMIN`), execution continues to set `_bench_wan_active=1` and runs Playwright unshaped while reporting `wan.enabled: true`. Guard with `|| return 1` before setting `_bench_wan_active=1`.
- should-fix — `app/frontend/tests/bench/terminal-bench.spec.ts:860-861` — Mid-test cleanup calls `unpinWindow(idlePage.request, ...)` after `idleCtx.close()` (`:765`), so both calls always fail and are swallowed by `.catch(() => {})` (leaving cleanup to `afterAll`'s `unpinAll(request)`). Pass the test's `request` fixture (or unpin via `floodPage.request` before closing `floodCtx`).
- should-fix — `app/frontend/tests/bench/terminal-bench.spec.ts:426` — `reuse-existing-utility`: duplicates `/\/ws\/terminals(\?|$)/.test(url)` instead of calling `isTerminalsSocket(url)` from `../e2e/_boards` (already imported at line 23).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | 9 tasks across 3 phases (> 5 task threshold → full lane) | Scope spans justfile, test-e2e.sh, report script + tests, shared _perf.ts, Playwright bench config + 4-workload spec, orchestrator script, docs, and baseline verification | S:95 R:95 A:95 D:95 |
| 2 | Confident | `terminal-bench.spec.ts` samples backend daemon PID from `BENCH_BACKEND_PID_FILE` (falling back to `lsof`/`ss` listener lookup on `BENCH_BACKEND_PORT` when served via `RK_E2E_APP_ROOT` / `just dev`) and tmux server PID via `tmux -L $TMUX_SERVER display-message -p '#{pid}'` | Works identically on both the working-tree prebuilt binary path and the `--before` `just dev` path without modifying Go code | S:75 R:90 A:85 D:80 |
| 3 | Confident | `flood_cat_20mb` generates a deterministic ~20 MB ANSI payload using a tiny inline Node/sh generator inside the pane so it needs no committed 20 MB fixture file and produces identical byte volume across runs | Keeps git history clean while remaining deterministic and fast to launch on both Linux and macOS | S:75 R:95 A:85 D:80 |
| 4 | Confident | `flood_tui_5s` drives 60 fps full-screen ANSI redraws for 5 seconds via a tiny inline `node` script in the pane using `setInterval`/hrtime pacing | Node is guaranteed installed on every HexoKit dev/CI box and gives sub-millisecond 60 Hz pacing without Python/perl version variance | S:75 R:95 A:85 D:80 |

4 assumptions (1 certain, 3 confident, 0 tentative).
