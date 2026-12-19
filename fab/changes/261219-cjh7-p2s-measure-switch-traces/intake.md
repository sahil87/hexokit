# Intake: P2S Measure — Trustworthy Benchmark Metadata & Opt-In Switch Stage Traces

**Change**: 261219-cjh7-p2s-measure-switch-traces
**Created**: 2026-12-19

## Origin

> Execute only section 1 (p2s-measure) of /home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md. Instrument terminal switch stages and record reproducible benchmark metadata and individual trials. Include the supplied plan verbatim at fab/plans/sahil/perf/26-12-19-phase2-stabilization.md in the PR. Read the common operator contract first. Work in the fresh HexoKit worktree based on hexokit-perf, run just setup, and target hexokit-perf only. Use the pinned experimental tmux build in the plan. For tests, demos and benchmarks only, unset TMUX and TMUX_PANE and set a fresh private TMUX_TMPDIR in a subshell. Save evidence under /home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-measure/. Preserve defaults. Do not queue other work, tag, release or promote. G2 stays human-owned.

One-shot invocation of `/fab-new` executing strictly **Section 1 (`p2s-measure — trustworthy comparisons`)** of `/home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md` on the `hexokit-perf` experimental stabilization track (starting from merged HexoKit commit `b18944e29e1070f8a87826c684bd2134825839b5` and paired experimental tmux commit `b2eb1b7504f97863175de261dd8ead21b8380305` on `shllai/tmux:hexokit-perf`). Sections 2–5 (`p2s-wan`, `p2s-local`, `p2s-render`, `p2s-review`) are out of scope for this change.

## Why

Phase 2 benchmark evidence gathered after B1 (#1487), TM1 (tmux#6), H1 (#1488), and H2 (#1489) exposed three measurement gaps that block trustworthy diagnosis and G2 review:

1. **Unreproducible / incomplete benchmark metadata and missing raw trials**: H2's reference JSON recorded a short pre-commit HEAD (`8b14f3cbb`) with no dirty-tree flag, no `tmux` binary hash or revision, no requested-vs-observed encoding (`zstd` vs `none`) or relay (`mux` vs `legacy`) verification, no fallback detection (e.g., silent missing zstd negotiation), no actual loopback `tc` shaping verification, and only aggregate percentiles (`p50`/`p95`/`p99`) with no sample counts (`n`) or individual trial durations. Without raw trials, pooled percentiles across repeated runs (required by `p2s-review`) cannot be computed without illegally averaging percentiles, and invalid/mismatched comparisons can go undetected.
2. **Opaque switch latency and animation-frame masking**: Local cross-session p50 measured 63.7 ms legacy vs 64.3 ms optimized while WAN mux isolated trial 18 hit a 2742.8 ms outlier (`@7 → @8 → @7` open/close churn). The current harness only records a Node-side CDP 30-frame `/ws/terminals` ring on >500 ms outliers and polls the target terminal buffer on `requestAnimationFrame`. It cannot separate router/overlay/selected-window decisions from stream open/switch/close, backend attach latency, xterm write completion, and the wait for the next animation frame — nor does it distinguish the host tab's terminal from a borrowed `@N/tty` isolated tile on a single aligned monotonic timeline.
3. **Downstream Phase 2 tasks depend on `p2s-measure` first**: Tasks 2–4 (`p2s-wan`, `p2s-local`, `p2s-render`) need correlated switch stage traces to identify the first incorrect selection decision and the dominant local switching cost, and Task 5 (`p2s-review`) requires reproducible metadata, fallback detection, raw trial arrays, and compatibility-checked reporting.

## What Changes

### 1. Commit Supplied Phase 2 Stabilization Plan Verbatim

- Copy `/home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md` **verbatim** (byte-for-byte identical) to `fab/plans/sahil/perf/26-12-19-phase2-stabilization.md` in this PR.

### 2. Reproducible Benchmark Metadata, Fallback Detection & Individual Trials

Extend `scripts/bench-terminal.sh`, `scripts/test-e2e.sh`, `app/frontend/tests/bench/terminal-bench.spec.ts`, and `scripts/bench-terminal-report.mjs` while keeping `schema: 1` strictly backward-compatible with old JSON readers and existing reference snapshots (`/home/ubuntu/.local/share/hexokit/perf/g2-261219/reference/*.json`).

#### 2a. Explicit `RK_TERMINAL_ENC` forwarding & CLI options
- In `scripts/test-e2e.sh`, explicitly pass `RK_TERMINAL_ENC=${RK_TERMINAL_ENC:-zstd}` on every backend `spawn_group` command line alongside `RK_TERMINAL_MUX=${RK_TERMINAL_MUX:-legacy}` so bench and comparison worktree passes never silently diverge on encoding env propagation.
- In `scripts/bench-terminal.sh`:
  - Pass `BENCH_ENC=$enc` (and `BENCH_TRACE_SWITCH` when `--trace-switch` is enabled) to Playwright, and record `enc` in `meta.json`.
  - Support optional `--tmux-rev <sha>` (or auto-detect when available) and optional `--trace-switch` (enables opt-in switch stage tracing during the `switch` workload; disabled by default so ordinary benchmark runs measure untraced performance).
  - Support optional `--strict` in `scripts/bench-terminal-report.mjs` for CI/unit testing of invalid comparisons.

#### 2b. Full revision, dirty-tree, tmux binary digest, and shaping metadata
Extend `collect_metadata()` in `scripts/bench-terminal.sh` and `buildSchemaV1()` in `scripts/bench-terminal-report.mjs` with additive Schema v1 top-level metadata fields (preserving existing `schema`, `timestamp`, `label`, `git_sha`, `tmux_version`, `tmux_features`, `relay_mode`, `host`, `wan`, `metrics`):

```json
{
  "schema": 1,
  "timestamp": "2026-12-19T12:00:00Z",
  "label": "p2s-measure-local-mux-zstd",
  "git_sha": "b18944e29e1070f8a87826c684bd2134825839b5",
  "git_dirty": false,
  "tmux_bin": "/tmp/tmux-b2eb1b75/tmux",
  "tmux_sha256": "<64-char hex sha256 of resolved tmux binary>",
  "tmux_revision": "b2eb1b7504f97863175de261dd8ead21b8380305",
  "tmux_version": "tmux 3.8a-hk7",
  "tmux_features": ["option-notify", "no-target", "no-pty", "stream-mux", "stream-mux-paced"],
  "relay_mode": "mux",
  "relay": {
    "requested": "mux",
    "observed": "mux",
    "fallback": false
  },
  "encoding": {
    "requested": "zstd",
    "observed": "zstd",
    "fallback": false
  },
  "host": { "os": "linux", "arch": "x64", "cpus": 8 },
  "wan": {
    "enabled": false,
    "rtt_ms": 0,
    "mbit": 0,
    "requested": { "enabled": false, "rtt_ms": 0, "mbit": 0 },
    "observed": {
      "enabled": false,
      "rtt_ms": 0,
      "mbit": 0,
      "port": 21102,
      "verified": true,
      "qdisc_before": "qdisc noqueue 0: root ...",
      "qdisc_active": "qdisc noqueue 0: root ...",
      "qdisc_after": "qdisc noqueue 0: root ..."
    }
  }
}
```

- **Full HexoKit HEAD & dirty state**: `git rev-parse HEAD` (40-char full SHA in `git_sha`; old snapshots carrying 7–9 char short SHAs remain valid inputs to `bench-terminal-report.mjs`). `git_dirty` is `true` whenever `git status --porcelain` is non-empty (excluding nothing tracked/untracked in the worktree root).
- **Resolved tmux binary hash & revision**: Resolve `command -v tmux` to its canonical absolute path (`realpath` / `readlink -f`), compute its SHA-256 digest (`sha256sum` / `shasum -a 256`), record `tmux_bin`, `tmux_sha256`, optional `tmux_revision` (from `--tmux-rev`, or `TMUX_REVISION` env, or omitted/null if unknown), `tmux_version`, and `tmux_features` (probed on an isolated ephemeral `TMUX_TMPDIR` socket).
- **Requested vs observed relay & encoding + explicit fallback detection**:
  - In `terminal-bench.spec.ts`, attach a lightweight `/ws/terminals` observer across browser workloads (using CDP `Network.webSocketFrameReceived` / `webSocketFrameSent` or socket inspection) that records:
    - All `{"op":"hello","enc":...}` frames received on `/ws/terminals` and binary frame encoding flags (`0x00` raw vs `0x01` zstd when negotiated).
    - All `{"op":"opened","id":...,"mux":...}` frames received on `/ws/terminals` (`mux === true` vs omitted/false).
  - Derive observed transport summary in browser output JSON:
    - `observed_relay`: `"mux"` (all `opened` had `mux: true`), `"legacy"` (all `opened` had `mux !== true`), `"mixed"` (both observed), or `"unknown"` (no `opened` frames, e.g., `--only go`).
    - `observed_encoding`: `"zstd"` (received `{"op":"hello","enc":"zstd"}` on `/ws/terminals`), `"none"` (connected `/ws/terminals` without `hello(enc=zstd)`), `"mixed"` (some sockets negotiated zstd and others did not), or `"unknown"` (no `/ws/terminals` sockets).
    - Explicit fallback detection in `buildSchemaV1()`:
      - `relay.fallback = true` when:
        - `requested === "mux"` and `observed !== "mux"` (e.g., fell back to `"legacy"` or `"mixed"`), OR
        - `requested === "legacy"` and `observed !== "legacy"` (unexpected mux), OR
        - `requested === "auto"` and `tmux_features` includes `"stream-mux"` yet `observed === "legacy"` (explicitly annotated as fallback from stream-mux capability).
      - `encoding.fallback = true` when:
        - `requested === "zstd"` and `observed !== "zstd"` (missing zstd negotiation — e.g., server omitted `{"op":"hello","enc":"zstd"}` or fell back to uncompressed), OR
        - `requested === "none"` and `observed === "zstd"` (unexpected compression when disabled).
      - Populate `fallback_reason` with a concise diagnostic string whenever `fallback === true`.
- **Actual WAN shaping verification**:
  - In `scripts/test-e2e.sh` (bench lane), capture loopback qdisc state (`tc qdisc show dev lo` and `tc filter show dev lo`, read-only — never altering foreign qdiscs) into a per-run shaping file (`BENCH_WAN_STATE_FILE`) before enabling shaping, while shaping is active (after `gui-perf-link.sh on`), and after `gui-perf-link.sh off` teardown.
  - Parse the active qdisc/filter output to verify that `netem delay <rtt/2>ms` + `rate <mbit>mbit` and TCP `dport`/`sport` filters matching `$BENCH_BACKEND_PORT` are actually installed.
  - Record `wan.requested` and `wan.observed` (with `verified: boolean`, actual parsed `rtt_ms`, `mbit`, `port`, and `qdisc_before`/`qdisc_active`/`qdisc_after` strings) in Schema v1 JSON. If `--wan` was requested but degraded or unverified, keep `wan.enabled: false`, `wan.observed.verified: false`, and populate `wan.note`.

#### 2c. Sample counts & individual trial durations
Preserve all existing metric keys and fields (`switch_same_session_ms`, `switch_cross_session_ms`, `switch_isolated_ms`, `echo_idle_ms`, `echo_baseline_ms`, `echo_tax_ms`, `echo_under_flood_ms`, `flood_cat_20mb`, `flood_tui_5s`, `board_scale`, `outliers`, `go_bench`) and enrich latency distribution objects additively:

```json
"switch_cross_session_ms": {
  "p50": 14.2,
  "p95": 19.8,
  "p99": 22.1,
  "mask_rate": 0,
  "n": 20,
  "min": 9.4,
  "max": 22.1,
  "gt_500ms": 0,
  "gt_1000ms": 0,
  "trials_ms": [12.1, 14.5, ...],
  "write_complete_ms": {
    "p50": 8.1, "p95": 12.3, "p99": 14.0,
    "n": 20, "min": 5.2, "max": 14.0,
    "trials_ms": [7.4, 8.9, ...]
  },
  "raf_wait_ms": {
    "p50": 6.1, "p95": 11.4, "p99": 13.8,
    "n": 20, "min": 0.4, "max": 13.8,
    "trials_ms": [4.7, 5.6, ...]
  }
}
```

- Apply `{ n, min, max, gt_500ms, gt_1000ms, trials_ms }` to `switch_same_session_ms`, `switch_cross_session_ms`, `switch_isolated_ms`, `echo_idle_ms`, and `echo_under_flood_ms` (and preserve `mask_rate` on `switch_same_session_ms` and `switch_cross_session_ms`).
- Existing click-to-target-glyph rAF timing stays the primary `p50`/`p95`/`p99`/`trials_ms` value so old readers and G2 criteria remain directly comparable.
- When switch tracing is active (or per-trial write-complete timing is available), record `write_complete_ms` (click → `xterm_write_complete`) and `raf_wait_ms` (`xterm_write_complete` → `first_raf_observed`) separately as additive nested summaries and report them as separate rows in the Markdown table (omitted for older snapshots that lack them).

#### 2d. Report compatibility & invalid-comparison checks
In `scripts/bench-terminal-report.mjs`:
- **Backward compatibility**: Reading any older Schema v1 JSON (such as `reference/p2h2-*.json`, which has short `git_sha`, no `git_dirty`, no `tmux_sha256`, no `relay`/`encoding` objects, no `n`/`trials_ms`, no `write_complete_ms`/`raf_wait_ms`) succeeds without error, renders existing rows cleanly, and renders `—` (or omits additive rows when both sides lack them) without breaking existing callers.
- **Environment block**: Surface full/short SHA + `(dirty)` badge when `git_dirty`, `tmux_sha256` prefix, requested→observed `relay` and `encoding` (highlighting any `FALLBACK`), sample count `n` where available, and actual WAN verification state.
- **Invalid-comparison validation (`validateComparison(beforeDoc, afterDoc)`)**: Export a pure function returning structured findings (`{ code, severity: "invalid" | "warning", message }[]`) and render a `#### Comparison Validity` block in `renderMarkdownReport(afterDoc, beforeDoc)` whenever findings exist. Detect:
  1. `dirty_tree`: `git_dirty === true` on Before or After.
  2. `unknown_sha`: `git_sha === "unknown"` or empty on either side.
  3. `wan_mismatch`: WAN enabled/disabled mismatch, RTT/Mbit mismatch, or requested WAN degraded / unverified (`wan.observed?.verified === false` or `wan.note` indicating degradation).
  4. `relay_fallback` / `encoding_fallback`: `relay.fallback === true` or `encoding.fallback === true` on either side.
  5. `tmux_mismatch`: `tmux_sha256` (when present on both) or `tmux_version` / `tmux_features` differ between Before and After.
  6. `host_mismatch`: `host.os`, `host.arch`, or `host.cpus` differ between Before and After.
  7. `missing_samples`: compared metric has `n === 0` or mismatched missing workload coverage.
- Add comprehensive unit tests in `scripts/bench-terminal-report.test.mjs` covering:
  - Compatibility with legacy Schema v1 JSON (including real shapes matching `reference/p2h2-wan-mux.json`)
  - New metadata assembly (`git_sha`, `git_dirty`, `tmux_bin`, `tmux_sha256`, `tmux_revision`, `relay`/`encoding` requested vs observed, fallback detection for missing zstd negotiation and unexpected relay mode, verified vs degraded WAN shaping)
  - Individual `trials_ms`, `n`, `min`, `max`, `gt_500ms`, `gt_1000ms`, `write_complete_ms`, and `raf_wait_ms` reporting
  - Every invalid-comparison condition in `validateComparison` and Markdown output (and `--strict` non-zero exit when invalid).

### 3. Opt-In, Low-Overhead Switch Stage Tracing

Add correlated, monotonic, payload-free switch stage tracing across the frontend (`app.tsx`, `relay-mux.ts`, `terminal-client.tsx`, and a new dedicated `app/frontend/src/lib/switch-trace.ts`), the Go backend (`app/backend/api/terminals_ws.go`), and the benchmark harness (`app/frontend/tests/bench/terminal-bench.spec.ts`).

#### 3a. Opt-in enablement & zero-overhead disabled fast path
- New module `app/frontend/src/lib/switch-trace.ts`:
  - Module-level `let switchTraceEnabled = false;` initialized once from `new URLSearchParams(window.location.search).get("trace") === "switch"` (guarded for non-browser/jsdom environments).
  - Exported fast-path check `isSwitchTraceEnabled(): boolean` — returns the single module boolean.
  - Every instrumentation call site guards with `if (isSwitchTraceEnabled()) { ... }` so when tracing is **disabled** (the default in production and ordinary benchmarks):
    - Zero `performance.now()` calls
    - Zero event object allocations
    - Zero `terminal.write(chunk, cb)` completion-callback closure allocations
    - Zero extra `requestAnimationFrame` registrations
    - Zero extra WebSocket query params or control frames on `/ws/terminals`
  - Expose a bounded ring buffer and control API on `window.__rkSwitchTrace` (enabled when `import.meta.env.DEV || import.meta.env.VITE_RK_TEST_TERMINALS === "1"` or when `?trace=switch` is active):
    - `enable()` / `disable()` / `isEnabled()`
    - `clear()`
    - `snapshot()` → returns `{ clockOriginMs, clockAlignment, navigations, events }`
    - `syncBackendClock()` → triggers opt-in backend clock alignment if `/ws/terminals` is traced.

#### 3b. Navigation & target correlation + host vs borrowed window distinction
- Each UI-initiated switch in `app.tsx` (`navigateToWindow` / `beginSwitch`) starts a trace navigation keyed by `{ navId, server, fromWindowId, targetWindowId, clickMonoMs }` (using `overlaySeqRef.current` as the monotonic `navId`).
- Distinguish tile role explicitly on every stream/terminal event:
  - `role: "host"` — primary home-tab terminal tile (`!isolate`, i.e., the route's host window).
  - `role: "borrowed"` — foreign `@N/tty` isolated tile (`isolate === true`, mounted inside the host tab's layout).
- Every trace event carries strictly structural metadata (NO terminal text payloads, NO ANSI escape payloads, NO command/buffer text):
  ```ts
  export type SwitchTraceRole = "host" | "borrowed";

  export type SwitchTraceStage =
    | "click"
    | "route_update"
    | "select_post_start"
    | "select_post_settled"
    | "selected_window_update"
    | "stream_open_send"
    | "stream_switch_send"
    | "stream_close_send"
    | "stream_opened_recv"
    | "stream_closed_recv"
    | "first_matching_data"
    | "xterm_write_start"
    | "xterm_write_complete"
    | "first_raf_observed"
    | "backend_stream_open_start"
    | "backend_stream_open_done"
    | "backend_stream_switch_start"
    | "backend_stream_switch_done"
    | "backend_stream_first_data"
    | "backend_stream_close";

  export interface SwitchTraceEvent {
    readonly navId: number;
    readonly targetWindowId: string;
    readonly windowId: string;
    readonly role?: SwitchTraceRole;
    readonly stage: SwitchTraceStage;
    readonly proc: "browser" | "backend" | "harness";
    /** Process-local monotonic timestamp in ms. */
    readonly monoMs: number;
    /** Timestamp aligned onto the browser monotonic clock (ms), relative to click when correlated. */
    readonly alignedMs: number;
    readonly relMs?: number;
    readonly streamId?: number;
    readonly isolate?: boolean;
    readonly mux?: boolean;
    readonly noSelect?: boolean;
    readonly bytes?: number;
    readonly flushMode?: "immediate" | "coalesced";
    readonly code?: number;
    readonly overlayReason?: string;
    readonly activeWindowId?: string;
    readonly ok?: boolean;
  }
  ```

#### 3c. Correlated instrumentation points
1. **Click (`app.tsx` `navigateToWindow`)**: record `click` at entry with `navId`, `fromWindowId`, `targetWindowId`, `monoMs = performance.now()`.
2. **Route update (`app.tsx`)**: when `windowParam` commits in the render/effect path matching an active navigation, record `route_update` with `windowId: windowParam`, `previousWindowId`.
3. **Select POST & selected-window / SSE updates (`app.tsx`)**:
   - Record `select_post_start` when calling `selectWindow(server, windowId)`.
   - Record `select_post_settled` when `selectWindow` resolves/rejects (`ok`, `activeWindowId`, `overlayReason`).
   - Record `selected_window_update` when an SSE session snapshot changes `activeWindow` or drives `applyOverlayTransition` (`activeWindowId`, `overlayReason`).
4. **Stream lifecycle (`app/frontend/src/lib/relay-mux.ts`)**:
   - Record `stream_open_send`, `stream_switch_send`, `stream_close_send`, `stream_opened_recv`, `stream_closed_recv` with `streamId`, `windowId`, `role: opts.isolate ? "borrowed" : "host"`, `isolate`, `mux`, `noSelect`, `code`.
5. **First matching data, xterm write completion & first animation frame (`app/frontend/src/components/terminal-client.tsx`)**:
   - Track per-navigation/per-stream first-data latch for streams whose `windowId` belongs to the active navigation (either `role: "host"` matching `targetWindowId`, or `role: "borrowed"` mounted on that route).
   - On first inbound binary chunk after open/switch/ride: record `first_matching_data` (`bytes: chunk.length`, `streamId`, `windowId`, `role` — never chunk text!).
   - When tracing is enabled, record `xterm_write_start` (`flushMode: "immediate" | "coalesced"`, `bytes`) and pass xterm's write completion callback `terminal.write(buf, () => { ... })` to record `xterm_write_complete` (exact moment xterm finishes parsing/committing that write into `buffer.active`), then schedule a one-shot `requestAnimationFrame` to record `first_raf_observed` (reporting `raf_wait_ms = t(first_raf_observed) - t(xterm_write_complete)` separately from `click_to_write_complete_ms = t(xterm_write_complete) - t(click)`).
   - When tracing is disabled, call `terminal.write(buf)` with NO callback argument (identical to today).
6. **Backend monotonic trace events & cross-process clock alignment (`app/backend/api/terminals_ws.go`)**:
   - Opt-in per `/ws/terminals` socket via query parameter `?trace=switch` (forwarded by `RelayMux` ONLY when `isSwitchTraceEnabled()` is true; absent by default).
   - Record a process-start `time.Time` anchor (`traceProcessStart = time.Now()`, using Go's monotonic clock component via `float64(time.Since(traceProcessStart).Nanoseconds()) / 1e6`).
   - Support two opt-in control frames when `tc.traceSwitch` is true:
     - Client → server: `{"op":"trace_sync","seq":1,"clientMonoMs":1234.5}`
     - Server → client: `{"op":"trace_sync_ack","seq":1,"clientMonoMs":1234.5,"serverMonoMs":9876.5}` (enqueued via `tc.enqueueControl` with short-frame priority).
     - Server → client stage event: `{"op":"trace","stage":"open_start"|"open_done"|"switch_start"|"switch_done"|"first_data"|"close","id":7,"windowId":"@8","isolate":true,"mux":true,"bytes":305,"serverMonoMs":9880.1}` (strictly metadata — zero PTY bytes/text ever serialized).
   - Client computes explicit clock alignment:
     - `browser_to_backend`: `offsetMs = serverMonoMs - (tSend + tRecv) / 2`, `rttMs = tRecv - tSend`, `uncertaintyMs = rttMs / 2`, aligning every backend event onto the browser monotonic axis (`alignedMs = serverMonoMs - offsetMs`).
     - Harness `node_to_browser`: Playwright harness brackets `page.evaluate(() => performance.now())` with Node `performance.now()` (`t0`, `t1`), computing `offsetMs = browserNow - (t0 + t1) / 2`, `rttMs = t1 - t0`, `uncertaintyMs = rttMs / 2`, aligning harness events onto the browser monotonic axis.
   - Store `clock_alignment` metadata explicitly alongside traces in the benchmark JSON / trace artifact.

#### 3d. Benchmark harness integration (`app/frontend/tests/bench/terminal-bench.spec.ts`)
- Preserve the existing click-to-target-glyph (`requestAnimationFrame` buffer check) and `.rk-window-switch-mask` `mask_rate` measurement.
- For every switch trial (`same_session`, `cross_session`, `isolated`):
  - Record every individual trial duration in `trials_ms` and summary stats (`n`, `min`, `max`, `gt_500ms`, `gt_1000ms`).
  - When `BENCH_TRACE_SWITCH=1` (via `--trace-switch`) is enabled:
    - Activate `?trace=switch` / `window.__rkSwitchTrace.enable()` and run `syncBackendClock()` + Node↔Browser alignment before trials.
    - Collect correlated stage events per trial (distinguishing `host` vs `borrowed` streams on `switch_isolated`), compute per-trial `write_complete_ms` and `raf_wait_ms` (separately from `click_to_raf_ms`), and attach structured `switch_traces` (and enriched `outliers` when >500 ms) with zero terminal text payloads.
  - When `BENCH_TRACE_SWITCH` is unset/0 (default):
    - Leave switch tracing completely disabled so benchmark timings reflect normal production overhead.
    - Still collect requested/observed relay & encoding, individual `trials_ms`, sample counts, and outlier WS frames cleanly.

### 4. Verification, All-4 Localhost Matrix & Disabled-Overhead Check

Per the plan's Operator Contract and Section 1:
- Work exclusively in this fresh worktree targeting `hexokit-perf` (base branch set to `hexokit-perf`). Run `just setup` first.
- Build the pinned experimental `tmux` commit `b2eb1b7504f97863175de261dd8ead21b8380305` from a clean temporary `git archive` of `/home/ubuntu/code/shllai/tmux` (never mutating `/home/ubuntu/code/shllai/tmux`), run `sh autogen.sh && ./configure && make -j4`, verify `stream-mux-paced` on a private test server, and pass its absolute binary via `--tmux-bin`.
- Run all test, demo, and benchmark commands inside a subshell with `unset TMUX TMUX_PANE` and `export TMUX_TMPDIR="$(mktemp -d /tmp/hk-rig.XXXXXXXX)"`.
- Exercise all **four relay/encoding combinations** on localhost with `--tmux-bin <pinned-binary>` and verify requested == observed with zero unexpected fallbacks, plus `--trace-switch` traces showing correlated stages for host and borrowed windows and separate rAF wait:
  1. `--relay legacy --enc none`
  2. `--relay legacy --enc zstd`
  3. `--relay mux --enc none`
  4. `--relay mux --enc zstd`
- Verify instrumentation overhead with tracing disabled (paired localhost run comparing tracing disabled vs baseline / enabled, plus unit tests verifying zero trace allocations/callbacks when disabled).
- Save all raw JSON snapshots, trace artifacts, logs, exact commands, and a revision manifest under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-measure/` (preserving any prior runs, excluding private terminal contents).
- Preserve all production defaults (`RK_TERMINAL_MUX=legacy`, `RK_TERMINAL_ENC=zstd`, switch tracing off). Do NOT queue other work, tag, release, bump versions, update `configs/tmux/pinned-version.env`, or promote. G2 stays human-owned.

## Affected Memory

- `hexokit/architecture/testing`: (modify) Document the extended `just bench-terminal` Schema v1 metadata (full SHA, dirty state, tmux binary SHA-256/revision/features, requested vs observed relay and encoding, fallback detection, verified WAN shaping, sample counts, individual trial durations, `write_complete_ms`/`raf_wait_ms` separation), `validateComparison` invalid-comparison checks, `--trace-switch`, and explicit `RK_TERMINAL_ENC` forwarding in `scripts/test-e2e.sh`.
- `hexokit/ui/terminal`: (modify) Document the opt-in low-overhead switch stage tracer (`src/lib/switch-trace.ts`), correlated stages across `app.tsx` / `RelayMux` / `TerminalClient`, `host` vs `borrowed` role tagging, monotonic clock alignment, separate rAF-wait measurement, zero-overhead disabled fast path, and payload-free invariant.
- `hexokit/api-and-sockets`: (modify) Document opt-in `/ws/terminals?trace=switch` clock-alignment handshake (`trace_sync` / `trace_sync_ack`) and metadata-only server monotonic `trace` control frames (disabled by default, zero overhead when off).

## Impact

- **Plans**: `fab/plans/sahil/perf/26-12-19-phase2-stabilization.md` (new, verbatim copy of `/home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md`).
- **Benchmark scripts & reporter**:
  - `scripts/bench-terminal.sh` (full SHA, dirty state, tmux binary path/SHA-256/revision, `--enc` metadata, `--trace-switch`, `--tmux-rev`, WAN shaping capture wiring)
  - `scripts/test-e2e.sh` (explicit `RK_TERMINAL_ENC` forwarding, read-only loopback qdisc capture before/during/after WAN runs in bench lane)
  - `scripts/bench-terminal-report.mjs` (additive Schema v1 metadata, fallback detection, trial arrays/counts, `write_complete_ms`/`raf_wait_ms` rows, `validateComparison`, `--strict`, full backward compatibility with legacy JSON)
  - `scripts/bench-terminal-report.test.mjs` (unit tests for legacy JSON compatibility, new metadata/trials, fallback detection, invalid comparisons)
- **Benchmark Playwright suite**:
  - `app/frontend/tests/bench/terminal-bench.spec.ts` (observed relay/encoding detection on `/ws/terminals`, per-trial `trials_ms` + `n`/`min`/`max`/`gt_500ms`/`gt_1000ms`, opt-in `--trace-switch` collection with Node↔Browser and Browser↔Backend clock alignment, `write_complete_ms`/`raf_wait_ms` separation, host vs borrowed trace correlation)
- **Frontend switch tracing**:
  - `app/frontend/src/lib/switch-trace.ts` + `app/frontend/src/lib/switch-trace.test.ts` (new opt-in tracer, monotonic alignment, payload-free guard, disabled zero-overhead tests)
  - `app/frontend/src/app.tsx` (opt-in `click`, `route_update`, `select_post_start`/`select_post_settled`, `selected_window_update` hooks)
  - `app/frontend/src/lib/relay-mux.ts` + `app/frontend/src/lib/relay-mux.test.ts` (opt-in `?trace=switch` query forwarding, `trace_sync`/`trace_sync_ack` + `trace` control handling, `stream_*` stage hooks with `host`/`borrowed` role)
  - `app/frontend/src/components/terminal-client.tsx` + `app/frontend/src/components/terminal-client.test.tsx` (opt-in `first_matching_data`, `xterm_write_start`, `xterm_write_complete`, `first_raf_observed` hooks; zero write-callback closure when disabled)
- **Backend `/ws/terminals` opt-in tracing**:
  - `app/backend/api/terminals_ws.go` + `app/backend/api/terminals_ws_test.go` (opt-in `?trace=switch`, `trace_sync` → `trace_sync_ack`, monotonic server stage `trace` control events with zero PTY payload, disabled-by-default tests)
- **Durable evidence (outside git)**: `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-measure/`.
- **Non-goals**: No changes to `shllai/tmux` shared checkout, no changes to production relay/encoding defaults, no selection-reversal fixes (`p2s-wan`), no local switching optimizations (`p2s-local`), no board/TUI rendering optimizations (`p2s-render`), no G2 promotion/tagging/release.

## Open Questions

None — all requirements and operational constraints are explicitly specified in Section 1 and the Operator Contract of `/home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Commit `/home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md` verbatim to `fab/plans/sahil/perf/26-12-19-phase2-stabilization.md`, target `hexokit-perf` only, and preserve current relay (`legacy`) and encoding (`zstd`) defaults | Explicitly mandated by prompt and plan operator contract | S:95 R:95 A:95 D:95 |
| 2 | Certain | Keep `schema: 1` with purely additive metadata and per-trial fields while preserving all existing metric keys (`p50`/`p95`/`p99`, `mask_rate`, `outliers`, `board_scale`, `go_bench`) | Plan explicitly requires preserving old JSON readers and existing click-to-target-glyph and mask metrics | S:95 R:90 A:95 D:95 |
| 3 | Certain | Explicitly forward `RK_TERMINAL_ENC` in `scripts/test-e2e.sh` backend launches and observe negotiated relay (`opened.mux`) and encoding (`hello.enc`) on `/ws/terminals` to detect fallbacks | Mirrors existing `RK_TERMINAL_MUX` forwarding in `scripts/test-e2e.sh` and directly reads the wire negotiation frames defined in `terminals_ws.go` / `relay-mux.ts` | S:85 R:85 A:90 D:85 |
| 4 | Confident | Gate frontend switch tracing behind a single module-level boolean (default `false`), enabled opt-in via `?trace=switch` or `window.__rkSwitchTrace.enable()` | Matches existing `?relay=legacy` / `?enc=none` / `window.__rkTerminals` conventions and guarantees a single-branch zero-allocation disabled fast path | S:75 R:85 A:80 D:70 |
| 5 | Confident | Gate backend monotonic switch stage events and `trace_sync`/`trace_sync_ack` clock-alignment handshake behind `/ws/terminals?trace=switch` (default off) | Keeps non-traced connections byte-identical with zero wire or allocation overhead while providing explicit RTT-midpoint cross-process monotonic clock alignment | S:75 R:85 A:80 D:70 |
| 6 | Certain | Measure `xterm_write_complete` via xterm's `terminal.write(chunk, callback)` callback only when tracing is enabled, and report `raf_wait_ms` (`first_raf_observed - xterm_write_complete`) separately from `click_to_raf_ms` | Directly separates terminal parse/buffer commit from next-rAF wait without altering disabled-mode writes or existing G2 metrics | S:85 R:85 A:85 D:80 |
| 7 | Certain | Surface invalid-comparison findings (dirty tree, unknown SHA, WAN/shaping mismatch or degraded/unverified WAN, relay/encoding fallback, tmux binary/feature mismatch, host mismatch, missing samples) via `validateComparison()` in `bench-terminal-report.mjs` with an opt-in `--strict` non-zero exit | Satisfies plan's requirement to test report compatibility and invalid comparisons while preserving legacy snapshot rendering | S:85 R:85 A:85 D:80 |
| 8 | Certain | Build pinned experimental tmux `b2eb1b7504f97863175de261dd8ead21b8380305` from a temporary `git archive` of `/home/ubuntu/code/shllai/tmux`, verify `stream-mux-paced` on a private `TMUX_TMPDIR`, run all 4 localhost relay×encoding cells + disabled-trace overhead check, and save evidence under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-measure/` | Directly mandated by the plan's operator contract and section 1 handoff criteria | S:95 R:90 A:95 D:90 |

8 assumptions (6 certain, 2 confident, 0 tentative, 0 unresolved).
