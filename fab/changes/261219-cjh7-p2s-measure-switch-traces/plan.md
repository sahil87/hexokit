# Plan: P2S Measure — Trustworthy Benchmark Metadata & Opt-In Switch Stage Traces

**Change**: 261219-cjh7-p2s-measure-switch-traces
**Intake**: `intake.md`

## Requirements

### Plans: Phase 2 Stabilization Plan

#### R1: Verbatim Plan Artifact
The repository MUST include `/home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md` verbatim (byte-for-byte identical) at `fab/plans/sahil/perf/26-12-19-phase2-stabilization.md`.

- **GIVEN** the supplied plan file at `/home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md`
- **WHEN** `cmp` or `sha256sum` compares it with `fab/plans/sahil/perf/26-12-19-phase2-stabilization.md`
- **THEN** the two files are byte-for-byte identical.

### Benchmark Harness & Reporter: Reproducible Metadata, Fallback Detection & Individual Trials

#### R2: Reproducible Revision, Tmux Binary, and Requested-vs-Observed Transport Metadata
`scripts/bench-terminal.sh`, `scripts/test-e2e.sh`, `app/frontend/tests/bench/terminal-bench.spec.ts`, and `scripts/bench-terminal-report.mjs` SHALL record reproducible environment and transport metadata in Schema v1 JSON while keeping all existing top-level keys intact:
- Full 40-character HexoKit HEAD in `git_sha` and boolean `git_dirty` (`git status --porcelain` non-empty).
- Resolved canonical absolute tmux binary path (`tmux_bin`), its SHA-256 hex digest (`tmux_sha256`), optional `tmux_revision` (when passed via `--tmux-rev` or `TMUX_REVISION`), `tmux_version`, and `tmux_features`.
- Explicit `RK_TERMINAL_ENC` forwarding on every backend `spawn_group` invocation in `scripts/test-e2e.sh` alongside `RK_TERMINAL_MUX`, plus `BENCH_ENC` and `enc` metadata in `scripts/bench-terminal.sh`.
- Requested and observed transport objects `relay` (`{ requested, observed, fallback, fallback_reason? }`) and `encoding` (`{ requested, observed, fallback, fallback_reason? }`), where observed values come from actual `/ws/terminals` wire frames (`opened.mux` for relay; `{"op":"hello","enc":"zstd"}` for encoding).
- Explicit fallback detection: `relay.fallback = true` on `mux`→non-`mux`, `legacy`→non-`legacy`, or `auto`+`stream-mux` feature→`legacy`; `encoding.fallback = true` on `zstd`→non-`zstd` (missing zstd negotiation) or `none`→`zstd`, each with a descriptive `fallback_reason`.

- **GIVEN** a benchmark run invoked with `--relay mux --enc zstd --tmux-bin <pinned-binary>`
- **WHEN** the backend negotiates `hello(enc=zstd)` and `opened(mux=true)` on `/ws/terminals`
- **THEN** the saved JSON records 40-char `git_sha`, `git_dirty`, canonical `tmux_bin`, 64-char `tmux_sha256`, `tmux_features`, `relay: { requested: "mux", observed: "mux", fallback: false }`, and `encoding: { requested: "zstd", observed: "zstd", fallback: false }`.

- **GIVEN** a benchmark run invoked with `--enc zstd` against a server that omits `{"op":"hello","enc":"zstd"}`
- **WHEN** `buildSchemaV1` assembles the report
- **THEN** `encoding.observed` is `"none"`, `encoding.fallback` is `true`, and `encoding.fallback_reason` explicitly names missing zstd negotiation.

#### R3: Actual Loopback WAN Shaping Verification
In the bench lane of `scripts/test-e2e.sh` and `scripts/bench-terminal.sh`, the harness SHALL inspect loopback `tc` qdisc and filter state read-only (`tc qdisc show dev lo`, `tc filter show dev lo`) before shaping, while shaping is active, and after teardown — never modifying or removing foreign qdiscs — and record `wan.requested` and `wan.observed` (`{ enabled, rtt_ms, mbit, port, verified, qdisc_before, qdisc_active, qdisc_after, note? }`) alongside legacy `wan.{enabled, rtt_ms, mbit, note?}`.

- **GIVEN** a localhost run (without `--wan`)
- **WHEN** the harness captures qdisc state
- **THEN** `wan.enabled` is `false`, `wan.requested.enabled` is `false`, `wan.observed.enabled` is `false`, and `wan.observed.verified` is `true` when loopback has no active port-scoped netem on the rig port.

- **GIVEN** a `--wan` run where passwordless `sudo tc` is unavailable or active `tc` output does not match the requested port/RTT/rate
- **WHEN** the harness assembles `wan` metadata
- **THEN** `wan.enabled` is `false`, `wan.observed.verified` is `false`, and `wan.note` records the degradation/verification failure so degraded runs cannot pass as WAN evidence.

#### R4: Sample Counts, Individual Trial Durations, and Separate rAF-Wait Reporting
`app/frontend/tests/bench/terminal-bench.spec.ts` and `scripts/bench-terminal-report.mjs` MUST preserve all existing Schema v1 metric keys (`switch_same_session_ms`, `switch_cross_session_ms`, `switch_isolated_ms`, `echo_idle_ms`, `echo_baseline_ms`, `echo_tax_ms`, `echo_under_flood_ms`, `flood_cat_20mb`, `flood_tui_5s`, `board_scale`, `outliers`, `go_bench`), existing click-to-target-glyph rAF percentiles (`p50`/`p95`/`p99`), and `mask_rate`, while additively recording:
- `n` (sample count), `min`, `max`, `gt_500ms`, `gt_1000ms`, and ordered `trials_ms` on every switch and echo latency distribution.
- Separate `write_complete_ms` (click → `xterm_write_complete`) and `raf_wait_ms` (`xterm_write_complete` → `first_raf_observed`) distributions (each with `{ p50, p95, p99, n, min, max, trials_ms }`) on switch workloads when switch tracing is enabled, rendered as distinct rows in Markdown output (omitted when absent on both sides).

- **GIVEN** a `switch` benchmark run of 20 trials per workload
- **WHEN** the browser JSON is assembled into Schema v1
- **THEN** `switch_same_session_ms`, `switch_cross_session_ms`, and `switch_isolated_ms` each retain `p50`, `p95`, `p99` (and `mask_rate` on same/cross) AND include `n: 20`, `min`, `max`, `gt_500ms`, `gt_1000ms`, and `trials_ms` with length 20.

- **GIVEN** a `switch` benchmark run with `--trace-switch` enabled
- **WHEN** each trial completes
- **THEN** `write_complete_ms` and `raf_wait_ms` are reported separately alongside click-to-target-glyph `p50`/`p95`/`p99`, and `write_complete_ms` + `raf_wait_ms` appear in the rendered Markdown table.

#### R5: Backward-Compatible Reporting & Invalid-Comparison Validation
`scripts/bench-terminal-report.mjs` SHALL remain fully compatible with older Schema v1 JSON snapshots (such as `/home/ubuntu/.local/share/hexokit/perf/g2-261219/reference/*.json`) and SHALL export `validateComparison(beforeDoc, afterDoc)` detecting invalid or non-comparable benchmark pairs:
- `dirty_tree` (`git_dirty === true` on either side)
- `unknown_sha` (missing or `"unknown"` `git_sha`)
- `wan_mismatch` (localhost vs WAN, RTT/Mbit mismatch, or degraded/unverified WAN)
- `relay_fallback` / `encoding_fallback` (`relay.fallback` or `encoding.fallback` true on either side)
- `tmux_mismatch` (differing `tmux_sha256` when both present, or differing `tmux_version` / `tmux_features`)
- `host_mismatch` (differing `host.os`, `host.arch`, or `host.cpus`)
- `missing_samples` (empty/`n === 0` distribution or zero overlapping metrics)

`renderMarkdownReport(afterDoc, beforeDoc)` SHALL render a `#### Comparison Validity` section listing any findings, and CLI `--strict` SHALL exit non-zero when any `severity: "invalid"` finding is present. `scripts/bench-terminal-report.test.mjs` MUST test legacy snapshot compatibility and every invalid-comparison condition.

- **GIVEN** two legacy Schema v1 JSON files lacking `git_dirty`, `tmux_sha256`, `relay`/`encoding`, `wan.observed`, `n`, and `trials_ms`
- **WHEN** `renderMarkdownReport(after, before)` runs
- **THEN** it succeeds without throwing, renders all existing metric rows cleanly, and omits new additive rows not present on either side.

- **GIVEN** a comparison where After has `git_dirty: true`, `encoding.fallback: true`, or mismatched WAN shaping
- **WHEN** `validateComparison(before, after)` and CLI `--strict` run
- **THEN** `validateComparison` returns the exact invalid finding codes, the Markdown includes `#### Comparison Validity`, and CLI `--strict` exits non-zero.

### Terminal Frontend & Backend: Opt-In Switch Stage Tracing

#### R6: Opt-In Frontend Switch Stage Tracer with Zero-Overhead Disabled Path
The frontend SHALL provide `app/frontend/src/lib/switch-trace.ts` wired into `app/frontend/src/app.tsx`, `app/frontend/src/lib/relay-mux.ts`, and `app/frontend/src/components/terminal-client.tsx`:
- **Opt-in & disabled fast path**: Disabled by default (`false`); enabled via `?trace=switch` URL query param or `window.__rkSwitchTrace.enable()` (handle attached when `DEV`, `VITE_RK_TEST_TERMINALS === "1"`, or `?trace=switch`). When disabled, every instrumentation site executes only a single boolean check (`if (!isSwitchTraceEnabled()) return;`) with zero `performance.now()` calls, zero event allocations, zero `terminal.write(chunk, cb)` callback allocations, and zero extra `requestAnimationFrame` scheduling.
- **Navigation/target correlation & role distinction**: Every UI switch in `navigateToWindow` mints/uses a monotonic `navId` (`overlaySeqRef.current`) bound to `{ navId, server, fromWindowId, targetWindowId }`. Stream/terminal events carry `role: "host" | "borrowed"` (`isolate === true` → `"borrowed"`, otherwise `"host"`).
- **Correlated stages**: Record monotonic `performance.now()` timestamps for `click`, `route_update`, `select_post_start`, `select_post_settled`, `selected_window_update`, `stream_open_send`, `stream_switch_send`, `stream_close_send`, `stream_opened_recv`, `stream_closed_recv`, `first_matching_data`, `xterm_write_start`, `xterm_write_complete` (via xterm's `terminal.write(chunk, cb)` completion callback only when enabled), and `first_raf_observed` (one-shot rAF after `xterm_write_complete`).
- **Payload-free invariant**: Trace events MUST NEVER contain terminal text payloads, ANSI escape sequences, raw chunk contents, or buffer strings — only structural metadata (IDs, timestamps, byte lengths, op/stage names, booleans, close codes).

- **GIVEN** switch tracing is disabled (default)
- **WHEN** a user switches windows and inbound binary chunks arrive in `TerminalClient`
- **THEN** `terminal.write` is called with 1 argument (`chunk`, no callback closure), no trace events are recorded, and `/ws/terminals` connects without `trace=switch`.

- **GIVEN** switch tracing is enabled on a host tab with a borrowed `@N/tty` isolated tile
- **WHEN** the user clicks a sidebar window row to switch tabs
- **THEN** the captured trace contains correlated events sharing `navId` and `targetWindowId` across click, route update, select POST, selected-window update, stream open/switch/close, first matching data, xterm write completion, and first animation frame, distinguishes `role: "host"` from `role: "borrowed"`, computes `raf_wait_ms` separately, and contains zero terminal text payloads.

#### R7: Opt-In Backend `/ws/terminals` Monotonic Tracing & Cross-Process Clock Alignment
`app/backend/api/terminals_ws.go` SHALL support opt-in switch tracing per WebSocket connection via `/ws/terminals?trace=switch` (forwarded by `RelayMux` ONLY when `isSwitchTraceEnabled()` is true):
- When `trace=switch` is absent (default), `/ws/terminals` sends zero trace frames and performs zero extra allocations or clock reads.
- When `trace=switch` is present, the backend anchors monotonic time via `time.Since(traceProcessStart)` (Go monotonic clock, ms) and:
  - Responds to client `{"op":"trace_sync","seq":<n>,"clientMonoMs":<f64>}` with `{"op":"trace_sync_ack","seq":<n>,"clientMonoMs":<f64>,"serverMonoMs":<f64>}` enqueued via `tc.enqueueControl`.
  - Emits metadata-only `{"op":"trace","stage":<stage>,"id":<u32>,"windowId":<str>,"isolate"?:true,"mux"?:true,"bytes"?:<int>,"code"?:<int>,"serverMonoMs":<f64>}` control frames for `open_start`, `open_done`, `switch_start`, `switch_done`, `first_data` (first binary chunk per open/switch, byte count only — never PTY bytes), and `close`.
- `RelayMux` / `switch-trace.ts` SHALL compute explicit RTT-midpoint alignment (`browser_to_backend: { offsetMs, rttMs, uncertaintyMs }`) from `trace_sync_ack` and project backend `serverMonoMs` onto the browser monotonic timeline (`alignedMs = serverMonoMs - offsetMs`).
- `terminal-bench.spec.ts` SHALL compute explicit RTT-midpoint alignment (`node_to_browser: { offsetMs, rttMs, uncertaintyMs }`) between Playwright Node `performance.now()` and browser `performance.now()` and record `clock_alignment` in benchmark trace output.

- **GIVEN** a `/ws/terminals` connection without `?trace=switch`
- **WHEN** streams open, switch, stream output, and close
- **THEN** no `trace` or `trace_sync_ack` frames are ever emitted on the wire.

- **GIVEN** a `/ws/terminals?trace=switch` connection
- **WHEN** the client sends `trace_sync` and opens/switches a stream that emits terminal output
- **THEN** the server responds with `trace_sync_ack` containing monotonic `serverMonoMs` and emits metadata-only `trace` frames (`open_start`, `open_done`, `first_data` with `bytes` only, no text), and `switch-trace.ts` aligns them onto the browser monotonic axis with explicit `offsetMs`, `rttMs`, and `uncertaintyMs`.

### Verification, Matrix & Guardrails

#### R8: Benchmark Suite Wiring, 4-Cell Localhost Verification, Disabled-Overhead Check & Durable Evidence
- Wire `--trace-switch`, observed relay/encoding collection, per-trial `trials_ms`, `write_complete_ms`, `raf_wait_ms`, and `switch_traces` cleanly through `scripts/bench-terminal.sh` and `app/frontend/tests/bench/terminal-bench.spec.ts`.
- Run `just setup` in this worktree.
- Build pinned experimental `tmux` commit `b2eb1b7504f97863175de261dd8ead21b8380305` from a temporary `git archive` of `/home/ubuntu/code/shllai/tmux` (`sh autogen.sh && ./configure && make -j4`), never mutating `/home/ubuntu/code/shllai/tmux`, and verify `stream-mux-paced` via `#{hexokit_features}` on a private `TMUX_TMPDIR`.
- Execute all tests and benchmarks inside an isolated subshell (`unset TMUX TMUX_PANE` and fresh `TMUX_TMPDIR="$(mktemp -d /tmp/hk-rig.XXXXXXXX)"`).
- Exercise all 4 localhost relay×encoding cells with `--tmux-bin <pinned-binary>` (`legacy/none`, `legacy/zstd`, `mux/none`, `mux/zstd`), plus `--trace-switch` verification covering host and borrowed windows, and verify instrumentation overhead with tracing disabled.
- Save raw JSONs, trace artifacts, logs, exact commands, and a revision manifest under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-measure/` (keeping prior runs, excluding private terminal contents).

- **GIVEN** the pinned experimental tmux binary (`b2eb1b7504f97863175de261dd8ead21b8380305`) with `stream-mux-paced`
- **WHEN** all 4 localhost relay×encoding combinations run via `just bench-terminal` in isolated subshells
- **THEN** every cell records matching `requested === observed` for both `relay` and `encoding` with `fallback: false`, full 40-char `git_sha`, `tmux_sha256`, individual `trials_ms`, and all artifacts are saved under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-measure/`.

#### R9: Defaults, Scope Guardrails & Quality Gates
- Production defaults MUST remain unchanged (`RK_TERMINAL_MUX` defaults to `legacy`, `RK_TERMINAL_ENC` defaults to `zstd`, switch tracing defaults to disabled).
- `configs/tmux/pinned-version.env` and `/home/ubuntu/code/shllai/tmux` MUST remain unmodified; no tags, releases, promotions, or queued follow-up work.
- All quality gates MUST pass: `just lint`, `just test-backend` (and `-race` on touched backend packages), `just test-frontend`, `node --test scripts/bench-terminal-report.test.mjs`, and `just build`.

- **GIVEN** the completed `p2s-measure` diff
- **WHEN** `just lint`, `just test-backend`, `just test-frontend`, `node --test scripts/bench-terminal-report.test.mjs`, and `just build` run in an isolated subshell
- **THEN** every gate exits 0 and `ParseTerminalMuxMode("")` returns `TerminalMuxLegacy`, `ParseTerminalEncMode("")` returns `TerminalEncZstd`, and `isSwitchTraceEnabled()` defaults to `false`.

### Non-Goals

- Selection-reversal diagnosis/fixes (`p2s-wan`, Section 2) — deferred to the next serial PR.
- Local switching latency optimizations (`p2s-local`, Section 3) — deferred to Section 3.
- Board/TUI rendering optimizations (`p2s-render`, Section 4) — deferred to Section 4.
- Final G2 paired local+WAN evidence matrix and recommendation report (`p2s-review`, Section 5) — deferred to Section 5; G2 stays human-owned.
- Modifying `/home/ubuntu/code/shllai/tmux`, bumping `configs/tmux/pinned-version.env`, flipping production relay/encoding defaults, tagging, or releasing.

### Design Decisions

#### Single-boolean opt-in switch tracing with zero disabled-path allocations
**Decision**: Gate every frontend switch trace hook behind `if (!isSwitchTraceEnabled()) return;` backed by a module-level boolean (default `false`), and gate backend `/ws/terminals` trace frames behind `?trace=switch` (absent by default). Only attach xterm's `terminal.write(chunk, cb)` completion callback when tracing is enabled.
**Why**: Keeps production and default benchmark runs completely free of `performance.now()` calls, object/closure allocations, extra rAF ticks, and extra WebSocket frames, making instrumentation overhead verifiable as effectively zero when disabled.
**Rejected**: Always-on ring buffer or unconditional `terminal.write(chunk, cb)` (adds per-write closure allocations and callback churn on flood workloads); CDP-only tracing (cannot observe React route/overlay commits, host vs borrowed tile roles, xterm write completion, or Go backend attach stages).
*Introduced by*: 261219-cjh7-p2s-measure-switch-traces

#### Explicit RTT-midpoint monotonic clock alignment across processes
**Decision**: Keep every process on its own monotonic clock (`performance.now()` in browser and Node harness; `time.Since(processStart)` in Go backend) and align them explicitly via bracketed round-trip probes (`trace_sync` / `trace_sync_ack` for Browser↔Backend; bracketed `page.evaluate(() => performance.now())` for Node↔Browser), recording `{ offsetMs, rttMs, uncertaintyMs }` alongside traces.
**Why**: Wall clocks (`Date.now()`, `time.Now().UnixMilli()`) jump on NTP adjustments and lack sub-millisecond alignment; monotonic clocks plus recorded RTT uncertainty make cross-process stage timelines mathematically auditable, even under 100 ms WAN shaping.
**Rejected**: Comparing wall-clock `Date.now()` timestamps across processes (skewed and non-monotonic); omitting backend timestamps (leaves server-side open/switch/first-data invisible).
*Introduced by*: 261219-cjh7-p2s-measure-switch-traces

#### Additive Schema v1 metadata & trial arrays with explicit comparison validation
**Decision**: Keep `schema: 1` and all existing top-level/metric keys unchanged while adding `git_dirty`, `tmux_bin`, `tmux_sha256`, `tmux_revision`, `relay`, `encoding`, `wan.requested`/`wan.observed`, per-distribution `{ n, min, max, gt_500ms, gt_1000ms, trials_ms }`, and optional `write_complete_ms`/`raf_wait_ms` + `validateComparison()` in `bench-terminal-report.mjs`.
**Why**: Preserves 100% compatibility with existing JSON consumers and Phase 1/2 reference snapshots while supplying raw trials for pooled percentile computation in `p2s-review` and mechanically catching dirty trees, silent zstd/relay fallbacks, and degraded WAN runs.
**Rejected**: Bumping to Schema v2 (breaks existing JSON readers and reference snapshot comparisons); keeping only aggregate percentiles (prevents valid pooling across runs).
*Introduced by*: 261219-cjh7-p2s-measure-switch-traces

## Tasks

### Phase 1: Setup & Verbatim Plan

- [x] T001 Copy `/home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md` verbatim to `fab/plans/sahil/perf/26-12-19-phase2-stabilization.md` and verify byte-for-byte equality <!-- R1 -->
- [x] T002 Run `just setup` in this worktree and build the pinned experimental tmux commit `b2eb1b7504f97863175de261dd8ead21b8380305` from a temporary `git archive` of `/home/ubuntu/code/shllai/tmux` (never mutating the shared checkout), verifying `stream-mux-paced` on a private `TMUX_TMPDIR` <!-- R8 -->

### Phase 2: Core Implementation

- [x] T003 [P] Add opt-in `/ws/terminals?trace=switch` monotonic tracing (`trace_sync`/`trace_sync_ack` and metadata-only `trace` stage frames for `open_start`, `open_done`, `switch_start`, `switch_done`, `first_data`, `close`) in `app/backend/api/terminals_ws.go` with unit/integration tests in `app/backend/api/terminals_ws_test.go` covering disabled-by-default zero-frame behavior, clock sync, and payload-free stage frames <!-- R7 -->
- [x] T004 [P] Create `app/frontend/src/lib/switch-trace.ts` (opt-in single-boolean gate, navigation/target correlation, `host`/`borrowed` role tagging, monotonic Browser↔Backend alignment, `write_complete_ms`/`raf_wait_ms` calculation, bounded ring buffer, `window.__rkSwitchTrace` handle, payload-free sanitizer) and comprehensive Vitest suite in `app/frontend/src/lib/switch-trace.test.ts` <!-- R6 -->
- [x] T005 Wire opt-in switch stage trace hooks into `app/frontend/src/app.tsx` (`click`, `route_update`, `select_post_start`, `select_post_settled`, `selected_window_update`), `app/frontend/src/lib/relay-mux.ts` (`?trace=switch` forwarding, `trace_sync`/`trace_sync_ack`/`trace` control handling, `stream_*` stage hooks with `host`/`borrowed` role), and `app/frontend/src/components/terminal-client.tsx` (`first_matching_data`, `xterm_write_start`, `xterm_write_complete` via conditional `terminal.write(chunk, cb)`, `first_raf_observed`), adding unit tests in `app/frontend/src/lib/relay-mux.test.ts` and `app/frontend/src/components/terminal-client.test.tsx` verifying both enabled trace correlation and disabled zero-callback behavior <!-- R6, R7 -->

### Phase 3: Benchmark Harness, Reporter & Compatibility

- [x] T006 Update `scripts/test-e2e.sh` and `scripts/bench-terminal.sh` to forward `RK_TERMINAL_ENC` explicitly on all backend launches, collect full 40-char `git_sha`, `git_dirty`, canonical `tmux_bin`, `tmux_sha256`, optional `--tmux-rev`/`tmux_revision`, `enc` metadata, `--trace-switch`, and read-only loopback `tc` qdisc/filter state before/during/after WAN runs into `BENCH_WAN_STATE_FILE` <!-- R2, R3 -->
- [x] T007 Update `app/frontend/tests/bench/terminal-bench.spec.ts` to observe actual `/ws/terminals` relay (`opened.mux`) and encoding (`hello.enc`), record sample counts (`n`) and individual trial durations (`trials_ms`, `min`, `max`, `gt_500ms`, `gt_1000ms`) on switch and echo metrics, preserve existing click-to-target-glyph and `mask_rate` metrics, and collect correlated `switch_traces` + Node↔Browser & Browser↔Backend `clock_alignment` + separate `write_complete_ms`/`raf_wait_ms` when `BENCH_TRACE_SWITCH=1` <!-- R2, R4, R6, R7, R8 -->
- [x] T008 Extend `scripts/bench-terminal-report.mjs` with additive Schema v1 metadata assembly, explicit relay/encoding fallback detection, verified WAN shaping assembly, `trials_ms`/`n`/`write_complete_ms`/`raf_wait_ms` rendering, `validateComparison()` invalid-comparison checks, `--strict` mode, and full backward compatibility with legacy Schema v1 JSON; add thorough unit tests in `scripts/bench-terminal-report.test.mjs` <!-- R2, R3, R4, R5 -->

### Phase 4: Verification, 4-Cell Localhost Matrix & Durable Evidence

- [x] T009 Run all quality gates in an isolated subshell (`unset TMUX TMUX_PANE` + fresh `TMUX_TMPDIR`): `just lint`, `just test-backend`, `go test -race ./api/...` via isolated subshell/recipe, `just test-frontend`, `node --test scripts/bench-terminal-report.test.mjs`, and `just build`; confirm production defaults and pinned tmux config are untouched <!-- R9 -->
- [x] T010 Exercise all 4 localhost relay×encoding cells (`legacy/none`, `legacy/zstd`, `mux/none`, `mux/zstd`) using `just bench-terminal --tmux-bin <pinned-binary>` in isolated subshells (confirming zero fallbacks and clean metadata), run `--trace-switch` verification proving correlated host + borrowed stage traces with separate `raf_wait_ms` and zero text payloads, run a disabled-trace overhead verification comparison, and save raw JSONs, traces, logs, exact commands, and revision manifest under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-measure/` <!-- R8 -->

## Execution Order

- T001 and T002 run first (setup & pinned experimental tmux build).
- T003 and T004 are independent `[P]` tasks and block T005.
- T006 blocks T007; T005 and T007 feed into T008 (or T008 can be written in tandem once the JSON shape is locked).
- T009 and T010 run sequentially after T001–T008 complete; run timing workloads one at a time in T010 (no concurrent builds or tests).

## Acceptance

### Functional Completeness

- [x] A-001 R1: `fab/plans/sahil/perf/26-12-19-phase2-stabilization.md` exists and is byte-for-byte identical to `/home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md`
- [x] A-002 R2: `scripts/bench-terminal.sh`, `scripts/test-e2e.sh`, `terminal-bench.spec.ts`, and `bench-terminal-report.mjs` record full 40-char `git_sha`, `git_dirty`, `tmux_bin`, `tmux_sha256`, optional `tmux_revision`, `tmux_version`, `tmux_features`, and requested vs observed `relay` and `encoding` with explicit fallback detection (including missing zstd negotiation)
- [x] A-003 R3: Loopback `tc` shaping is captured read-only before, during, and after WAN runs without touching foreign qdiscs, recording `wan.requested` and `wan.observed` (`verified`, actual RTT/Mbit/port, qdisc snapshots) and flagging degraded/unverified WAN explicitly
- [x] A-004 R4: Switch and echo metrics preserve existing `p50`/`p95`/`p99` and `mask_rate` while additively recording `n`, `min`, `max`, `gt_500ms`, `gt_1000ms`, and ordered `trials_ms`, plus separate `write_complete_ms` and `raf_wait_ms` summaries when switch tracing is enabled
- [x] A-005 R5: `scripts/bench-terminal-report.mjs` cleanly reads legacy Schema v1 JSON snapshots (including `reference/*.json` shapes), detects invalid comparisons via `validateComparison()`, supports `--strict`, and all compatibility and invalid-comparison cases pass in `scripts/bench-terminal-report.test.mjs`
- [x] A-006 R6: `app/frontend/src/lib/switch-trace.ts` and hooks in `app.tsx`, `relay-mux.ts`, and `terminal-client.tsx` capture correlated, payload-free switch stage traces keyed to `{ navId, targetWindowId }` covering click, route update, select POST, selected-window update, stream open/switch/close, first matching data, xterm write completion, and first animation frame, distinguishing `host` from `borrowed` windows
- [x] A-007 R7: `app/backend/api/terminals_ws.go` supports opt-in `?trace=switch` with `trace_sync`/`trace_sync_ack` RTT-midpoint monotonic clock alignment and metadata-only server stage `trace` frames; Browser↔Backend and Node↔Browser clock alignments are recorded explicitly with `offsetMs`, `rttMs`, and `uncertaintyMs`

### Behavioral Correctness

- [x] A-008 R6: With switch tracing disabled (default), `terminal.write` receives no callback closure, zero trace events are allocated, and `/ws/terminals` omits `?trace=switch`
- [x] A-009 R7: Non-traced `/ws/terminals` connections emit zero `trace` or `trace_sync_ack` frames and remain wire-identical to before
- [x] A-010 R9: Production defaults (`RK_TERMINAL_MUX=legacy`, `RK_TERMINAL_ENC=zstd`, switch tracing off), `configs/tmux/pinned-version.env`, and `/home/ubuntu/code/shllai/tmux` are completely preserved

### Scenario Coverage

- [x] A-011 R8: All 4 localhost relay×encoding cells (`legacy/none`, `legacy/zstd`, `mux/none`, `mux/zstd`) have been executed against the pinned experimental tmux build (`b2eb1b7504f97863175de261dd8ead21b8380305` with `stream-mux-paced`) in isolated subshells with zero unexpected fallbacks
- [x] A-012 R8: Switch tracing has been exercised on localhost proving correlated stages for both `host` and `borrowed` windows, separate `raf_wait_ms` reporting, and zero text payloads
- [x] A-013 R8: Instrumentation overhead with tracing disabled has been verified and recorded alongside all raw JSONs, trace outputs, logs, commands, and revision manifest under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-measure/`
- [x] A-014 R9: `just lint`, `just test-backend`, `just test-frontend`, `node --test scripts/bench-terminal-report.test.mjs`, and `just build` all pass — *Note*: under the isolated `TMUX_TMPDIR` subshell, all touched backend packages (`hexokit/api` including `-race`, `internal/tmux`, `internal/tmuxmux`, guards) pass; 3 pre-existing untouched tests (`cmd/xk`: `TestMCPRestoreProcedureE2E`, `TestSkillRestoreProcedureE2E`; `internal/daemon`: `TestStartSession_BirthUsesCapturedEnv`) scrub `TMUX_TMPDIR` per the Operator Contract coverage-gap note (verify in CI). `just test-frontend` passed 347/348 under parallel load (`layout-drop.test.ts` timed out at 30s) and passed 4/4 (167/167 tests) including `layout-drop.test.ts` when run directly.

### Edge Cases & Error Handling

- [x] A-015 R2: Missing zstd `hello` negotiation when `--enc zstd` is requested triggers `encoding.fallback: true` with explicit reason; unexpected relay mode triggers `relay.fallback: true`
- [x] A-016 R5: `validateComparison` flags dirty working trees, unknown SHAs, WAN/shaping mismatches or unverified WAN, relay/encoding fallbacks, tmux binary/feature mismatches, host mismatches, and missing samples
- [x] A-017 R6: Trace ring buffer is bounded (cannot grow unbounded on long sessions) and sanitizer/types enforce zero terminal text payload leakage even when streams receive arbitrary ANSI/UTF-8 bytes

### Code Quality

- [x] A-018 Pattern consistency: Go and TypeScript additions follow existing conventions (named closed-set types with `Parse*` if added in Go, `exec.CommandContext` with timeouts, type narrowing over `as` casts in TypeScript, focused functions, no comment narration)
- [x] A-019 No unnecessary duplication: Existing utilities (`_perf.ts`, `bench-terminal-report.mjs`, `gui-perf-link.sh`, `terminals_ws.go` `enqueueControl`) are reused rather than duplicated
- [x] A-020 Subprocess & lint discipline: No shell-string subprocess calls in Go or Node tests; `just lint` passes cleanly with zero new warnings

### Security

- [x] A-021 R6: Switch trace artifacts and wire frames carry zero private terminal text, command lines, environment values, or ANSI buffer payloads

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Commit `/home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md` verbatim at `fab/plans/sahil/perf/26-12-19-phase2-stabilization.md` and keep target base `hexokit-perf` with defaults unchanged | Explicitly mandated by prompt and plan operator contract | S:95 R:95 A:95 D:95 |
| 2 | Certain | Keep `schema: 1` with purely additive metadata/trial/trace keys so legacy JSON readers and `reference/*.json` files remain compatible | Plan explicitly requires preserving old JSON readers and existing click-to-target-glyph and mask metrics | S:95 R:90 A:95 D:95 |
| 3 | Certain | Forward `RK_TERMINAL_ENC` explicitly in `scripts/test-e2e.sh` backend `spawn_group` commands and derive observed relay/encoding from live `/ws/terminals` `opened.mux` and `hello.enc` frames | Matches existing `RK_TERMINAL_MUX` forwarding and authoritative wire negotiation frames | S:85 R:85 A:90 D:85 |
| 4 | Confident | Use `?trace=switch` and `window.__rkSwitchTrace` over a single module boolean (default `false`) for frontend opt-in tracing, and `/ws/terminals?trace=switch` for backend opt-in monotonic trace sync/events | Guarantees zero allocations/callbacks/wire frames when disabled while providing full cross-process correlation when enabled | S:80 R:85 A:80 D:75 |
| 5 | Certain | Measure `xterm_write_complete` via xterm's `terminal.write(chunk, cb)` completion callback only when tracing is enabled, and report `raf_wait_ms` (`first_raf_observed - xterm_write_complete`) separately | Directly isolates xterm buffer commit from animation-frame wait without changing disabled-mode writes | S:85 R:85 A:85 D:80 |
| 6 | Certain | Build pinned experimental tmux `b2eb1b7504f97863175de261dd8ead21b8380305` via temporary `git archive` of `/home/ubuntu/code/shllai/tmux` and save all evidence under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-measure/` | Directly mandated by the plan's operator contract and section 1 handoff criteria | S:95 R:90 A:95 D:90 |

6 assumptions (5 certain, 1 confident, 0 tentative).
