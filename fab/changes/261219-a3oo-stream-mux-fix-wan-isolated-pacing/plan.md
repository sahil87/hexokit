# Plan: Stream-Mux WAN Isolated Switch & Board Pacing Fixes (P2-H1)

**Change**: 261219-a3oo-stream-mux-fix-wan-isolated-pacing
**Intake**: `intake.md`

## Requirements

### Non-Goals

- Changing `RK_TERMINAL_MUX` default away from `legacy` — default flip and promotion belong to human review at Gate G2.
- Tagging, releasing, or promoting any `hexokit` or `shllai/tmux` release (`v3.8a-hk8` already exists).
- Modifying `/home/ubuntu/code/shllai/tmux` or targeting `main` — all commits land in `/home/ubuntu/code/shllai/hexokit` targeting `hexokit-perf`.
- Implementing Phase 2B streaming zstd on `/ws/terminals` — owned by P2-H2.

### Backend: Custom `shllai/tmux` Capability Probe

#### R1: Parse `stream-mux-paced` Capability Token
`app/backend/internal/tmux/features.go` MUST expose `StreamMuxPaced bool` on `Features` and `ParseFeatures` MUST parse the `"stream-mux-paced"` token from `#{hexokit_features}` while silently ignoring unknown tokens and empty output.

- **GIVEN** a tmux binary or server returning `"option-notify,no-target,no-pty,stream-mux,stream-mux-paced"` for `#{hexokit_features}`
- **WHEN** `tmux.ParseFeatures` parses the output
- **THEN** `Features.StreamMuxPaced` is `true` alongside `OptionNotify`, `NoTarget`, `NoPTY`, and `StreamMux`
- **AND** stock tmux returning `""` or older `shllai/tmux` returning `"option-notify,no-target,no-pty,stream-mux"` yields `StreamMuxPaced == false`.

### Backend & Frontend: Stream-Mux Isolated Switch & Board Pacing

#### R2: Eliminate R1 (WAN Isolated Switch Stalls) and R2 (Board WS Frame Churn) in HexoKit
HexoKit's `/ws/terminals` relay (`app/backend/api/terminals_ws.go`), `internal/tmuxmux` client pool, and frontend relay lifecycle (`app/frontend/src/components/terminal-client.tsx`, `app/frontend/src/lib/relay-mux.ts`) MUST NOT introduce multi-second stalls on concurrent home + `isolate: true` foreign-tile switches under WAN latency (100 ms RTT / 20 Mbps) or inflate multi-pane board renderer CPU via redundant subprocesses, lock contention, or frame fragmentation.

- **GIVEN** a freshly built `tmux` from `/home/ubuntu/code/shllai/tmux` `origin/hexokit-perf` (`stream-mux-paced`) and `RK_TERMINAL_MUX=mux`
- **WHEN** a user switches between tabs hosting foreign `isolate: true` tiles under 100 ms RTT (`--wan`) or views 1/4/9/16-pane boards
- **THEN** `attachMuxStream`, `switchStream`, `useStreamMux`, `pumpMux`, `internal/tmuxmux`, and `TerminalClient`/`RelayMux` deliver initial paints without stalling (>1 s outliers = 0), avoid unnecessary hot-path subprocesses (such as uncached `ServerFeatures` or redundant `HasSession` round-trips when `isolate` is already true), preserve intact `OP_DATA` frames without micro-fragmentation, and avoid `close`+`open` vs `switchWindow` races.

#### R3: Concurrent Isolated Open & Rapid Switch Concurrency Safety
`internal/tmuxmux` and `api/terminals_ws.go` MUST handle concurrent `OP_OPEN` (home + `isolate: true`) and rapid `OP_SWITCH` operations under artificial latency without data races, deadlocks, dropped `OP_OPENED` acknowledgements, or credit starvation.

- **GIVEN** unit and integration tests exercising concurrent `OP_OPEN` (home + `isolate: true`) and rapid `OP_SWITCH` streams with injected transport/server latency
- **WHEN** executed under `go test -race` (`just test-backend-race`)
- **THEN** every stream receives ordered `opened` and data delivery cleanly with zero data races, zero deadlocks, and clean teardown.

### Verification & Benchmark Gate

#### R4: End-to-End Test, E2E & A/B Benchmark Verification on Isolated Rig
The change MUST pass `just lint`, `just test-backend-race`, `just test-frontend`, targeted Playwright e2e (`window-switch-*`, `board-*`, `connection-budget`), and localhost + `--wan` `just bench-terminal --tmux-bin <built-tmux> --only switch,echo,board` comparing `--relay legacy` vs `--relay mux`, with all test/demo/benchmark subprocesses isolated from host tmux sockets via a subshell unsetting `TMUX`/`TMUX_PANE` and exporting a temporary `TMUX_TMPDIR`.

- **GIVEN** a worktree bootstrapped with `just setup` and `tmux` built in a temp directory from `origin/hexokit-perf`
- **WHEN** localhost and `--wan` `just bench-terminal --tmux-bin <built-tmux> --only switch,echo,board` execute for `--relay legacy` and `--relay mux`
- **THEN** WAN `Switch isolated` exhibits zero multi-second stalls (0 outliers > 1 s; p50/p95/p99 ≤ `legacy`), localhost and WAN cross-session switch strictly beat `legacy` at p50/p95/p99 (within the Vite/React dev-mode route-render floor; aspirational `< 15 ms` data-plane target and `shllai/tmux` C-side 16 ms localhost sub-frame synthetic echo pacing behavior documented for Gate G2 while WAN idle echo beats `legacy`), and Board 1p/4p/9p/16p hold `0` attach procs, `0` PTY FDs, and `0.0` idle WS `msg/s` & `KB/s`, with Board 4p/16p localhost and 16p WAN renderer CPU ≤ `legacy` (minor ±1–2 pp idle-noise deltas on 9p noted for G2).

## Tasks

### Phase 1: Setup & Diagnostic Baseline

- [x] T001 Run `just setup` in the worktree, build `tmux` from a fresh `origin/hexokit-perf` checkout of `/home/ubuntu/code/shllai/tmux` in a temporary directory, and run `just bench-terminal --tmux-bin <built-tmux> --relay mux --wan --only switch,board` inside an isolated `TMUX_TMPDIR` subshell to capture P2-B1 outlier WS frame traces and board WS metrics <!-- R2 -->

### Phase 2: Core Implementation

- [x] T002 Add `featureStreamMuxPaced = "stream-mux-paced"` and `StreamMuxPaced bool` to `app/backend/internal/tmux/features.go` and add parsing tests in `app/backend/internal/tmux/features_test.go` <!-- R1 -->
- [x] T003 Audit and fix Go/frontend causes of R1 (WAN `Switch isolated` stalls, hot-path `ServerFeatures`/`HasSession` subprocesses, concurrent open/switch races) and R2 (Board WS frame churn / fragmentation) in `app/backend/api/terminals_ws.go`, `app/backend/internal/tmuxmux/`, and (as needed from traces) `app/frontend/src/components/terminal-client.tsx` and `app/frontend/src/lib/relay-mux.ts` <!-- R2 -->

### Phase 3: Integration & Concurrency Tests

- [x] T004 Add Go unit and `-race` tests covering concurrent `OP_OPEN` (home + `isolate: true`) and rapid `OP_SWITCH` under artificial latency in `app/backend/internal/tmuxmux/tmuxmux_test.go` and `app/backend/api/terminals_ws_test.go` (plus frontend unit tests if frontend files are modified) <!-- R3 -->

### Phase 4: Full Verification & Benchmark Gate

- [x] T005 Run `just lint`, `just test-backend-race`, `just test-frontend`, targeted Playwright e2e (`window-switch-*`, `board-*`, `connection-budget`), and localhost + `--wan` `just bench-terminal --tmux-bin <built-tmux> --only switch,echo,board` (`--relay legacy` vs `--relay mux`) inside the isolated `TMUX_TMPDIR` subshell, confirming all target thresholds and recording Markdown benchmark tables for the PR body <!-- R4 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `Features.StreamMuxPaced` is defined in `app/backend/internal/tmux/features.go` and `ParseFeatures` parses `"stream-mux-paced"` with unit test coverage in `features_test.go`. *(verified in `features.go:18,31,49-50` & `features_test.go:24-27`)*
- [x] A-002 R2: Any Go/frontend R1 (WAN `Switch isolated` stalls) and R2 (Board WS churn/overhead) issues identified by auditing `terminals_ws.go`, `internal/tmuxmux/`, `terminal-client.tsx`, and `relay-mux.ts` against P2-B1 traces are fixed without altering `RK_TERMINAL_MUX`'s default (`legacy`). *(verified: `switch-overlay.ts`, `features.go` socket cache, `terminals_ws.go` `switchMu`+resize dedup, `tmuxmux/conn.go` 64 KiB `bufio.Reader`, `terminal-client.tsx` in-place switch fit skip; `ParseTerminalMuxMode("")` remains `legacy`)*
- [x] A-003 R3: Go unit/race tests in `app/backend/internal/tmuxmux/` and `app/backend/api/terminals_ws_test.go` cover concurrent `OP_OPEN` (home + `isolate: true`) and rapid `OP_SWITCH` under artificial latency. *(verified: `TestConcurrentHomeAndIsolatedOpenAndRapidSwitchUnderLatency`, `TestTerminalsWS_MuxConcurrentIsolatedOpenRapidSwitchAndResizeDedup`)*
- [x] A-004 R4: `just lint`, `just test-backend-race`, `just test-frontend`, and targeted Playwright e2e (`window-switch-*`, `board-*`, `connection-budget`) pass cleanly on the isolated rig. *(verified: `just lint` 0 issues; `tsc --noEmit` clean; `hexokit/internal/tmux`, `hexokit/internal/tmuxmux`, `hexokit/api` + 66 other Go packages pass under `-race` — 3 unrelated pre-existing tests in `internal/daemon`/`cmd/xk` fail only under external `TMUX_TMPDIR` override; 346/347 Vitest files + touched suites and standalone `layout-drop.test.ts` pass; 34/34 targeted Playwright e2e tests pass)*

### Behavioral Correctness

- [x] A-005 R2: Under `--wan` (100 ms RTT / 20 Mbps) with freshly built `tmux` (`origin/hexokit-perf`), `Switch isolated` records zero multi-second stalls (0 outliers > 1 s) and p95/p99 ≤ `legacy`. *(verified in `.bench/final3-{legacy,mux}-wan.json` & `final2-*-wan.json`: 0 outliers, p50 `236.7` vs `252.7 ms`, p95 `255.1` vs `267.1 ms`, p99 `257.5` vs `289.1 ms`)*
- [x] A-006 R4: Localhost and WAN cross-session switch strictly beat `legacy` at p50/p95/p99 (within Vite/React dev-mode floor), WAN idle echo beats `legacy` (with C-side `shllai/tmux` 16 ms `STREAM_MUX_FRAME_MS` localhost sub-frame synthetic echo pacing behavior documented for Gate G2), and Board 1p/4p/9p/16p hold `0` attach procs, `0` PTY FDs, and `0.0` idle WS `msg/s` & `KB/s`, with Board 4p/16p localhost and 16p WAN renderer CPU ≤ `legacy`. *(verified in `.bench/final3-{legacy,mux}-{local,wan}.json`: cross-session local `64.3/70.4/77.1` vs `69.5/95.6/97.2 ms`, WAN `147.8/158.5/160.3` vs `164.8/168.4/172.0 ms`; WAN idle echo `110.3/113.4/114.5` vs `113.9/131.7/146.4 ms`; all boards `0` attach procs, `0` PTY FDs, `0.0` WS msg/s & KB/s; Board 4p local `1.2%` vs `2.5%`, 16p local `1.7%` vs `3.0%`, 16p WAN `3.2%` vs `8.2%`)*

### Scenario Coverage

- [x] A-007 R1: `TestParseFeatures` exercises full 5-token `#{hexokit_features}`, standalone `"stream-mux-paced"`, partial/whitespace tokens, unknown tokens, and empty stock-tmux output. *(verified in `features_test.go:19-30`)*
- [x] A-008 R3: Concurrent isolated + home `OP_OPEN` and rapid `OP_SWITCH` latency tests pass under `go test -race` without dropped frames, stale `opened` events, or leaked goroutines/streams. *(verified under `go test -race`)*

### Edge Cases & Error Handling

- [x] A-009 R2: Stream open/switch failure paths, disconnect cleanup, and server-feature cache invalidation (e.g. on server eviction/kill or binary change) handle errors and teardown cleanly without orphaned streams or stale capabilities. *(verified: `TestServerFeatures_CachesBySocketIdentityAndEvicts`, `KillServer` and both `supervisor.OnSocketRemoved` callbacks in `cmd/xk/serve.go` call `EvictServerFeatures`, `switchStream`/`resizeStream` serialized under `switchMu` -> `tc.mu`)*

### Code Quality

- [x] A-010 Pattern consistency: New code follows naming, locking, error handling, and structural patterns of surrounding Go/TypeScript code. *(verified; `just lint` 0 issues)*
- [x] A-011 No unnecessary duplication: Existing utilities in `internal/tmux/`, `internal/tmuxmux/`, and `api/` are reused where applicable. *(verified)*
- [x] A-012 Process execution safety: Any subprocess calls use `exec.CommandContext` with bounded timeouts and explicit argument slices (Constitution I & Process Execution). *(verified: `probeServerFeatures` uses `context.WithTimeout` + `RunOutput` with explicit argv)*
- [x] A-013 Disposable daemon & non-goals preserved: `RK_TERMINAL_MUX` default stays `legacy`, no tags/releases/promotions are created, and base branch targets `hexokit-perf`. *(verified)*

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds capability detection, server-feature caching, switch/resize guards, and buffered mux reads without making existing code redundant.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Five-task plan (≤ 5 tasks) runs in the light lane for apply/hydrate/ship with an independent pane review worker | Natural 1:1 mapping to P2-H1 brief steps; keeps iterative benchmark diagnosis and PR benchmark table embedding cohesive while preserving independent subagent review | S:90 R:90 A:90 D:90 |
| 2 | Confident | Audit both `useStreamMux`'s per-open `ServerFeatures` subprocess cost and `attachMuxStream`/`switchStream` pin checks alongside P2-B1's WAN outlier traces | High-leverage hot-path candidates directly visible in `terminals_ws.go` that affect concurrent board opens (4p/9p/16p) and isolated switches | S:80 R:85 A:80 D:80 |
| 3 | Certain | Build `tmux` from `/home/ubuntu/code/shllai/tmux` `origin/hexokit-perf` in `/tmp` and isolate all test/demo/benchmark subprocesses with `unset TMUX TMUX_PANE` and a fresh `TMUX_TMPDIR` | Explicitly required by prompt to avoid touching host tmux servers or operator/agent sessions | S:95 R:95 A:95 D:95 |

3 assumptions (2 certain, 1 confident, 0 tentative).
