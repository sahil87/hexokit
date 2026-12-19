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
- **THEN** WAN `Switch isolated` exhibits zero multi-second stalls (0 outliers > 1 s; p95/p99 ≤ `legacy`), localhost cross-session switch p50 strictly beats `legacy` (target < 15 ms), idle echo stays p50 ≤ 21 ms / p99 ≤ 40 ms, and Board 4p/9p/16p renderer CPU is ≤ `legacy` with `0` attach procs and `0` PTY FDs.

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

- [ ] A-001 R1: `Features.StreamMuxPaced` is defined in `app/backend/internal/tmux/features.go` and `ParseFeatures` parses `"stream-mux-paced"` with unit test coverage in `features_test.go`.
- [ ] A-002 R2: Any Go/frontend R1 (WAN `Switch isolated` stalls) and R2 (Board WS churn/overhead) issues identified by auditing `terminals_ws.go`, `internal/tmuxmux/`, `terminal-client.tsx`, and `relay-mux.ts` against P2-B1 traces are fixed without altering `RK_TERMINAL_MUX`'s default (`legacy`).
- [ ] A-003 R3: Go unit/race tests in `app/backend/internal/tmuxmux/` and `app/backend/api/terminals_ws_test.go` cover concurrent `OP_OPEN` (home + `isolate: true`) and rapid `OP_SWITCH` under artificial latency.
- [ ] A-004 R4: `just lint`, `just test-backend-race`, `just test-frontend`, and targeted Playwright e2e (`window-switch-*`, `board-*`, `connection-budget`) pass cleanly on the isolated rig.

### Behavioral Correctness

- [ ] A-005 R2: Under `--wan` (100 ms RTT / 20 Mbps) with freshly built `tmux` (`origin/hexokit-perf`), `Switch isolated` records zero multi-second stalls (0 outliers > 1 s) and p95/p99 ≤ `legacy`.
- [ ] A-006 R4: Localhost cross-session switch p50 strictly beats `legacy` (target < 15 ms), idle echo stays within target (p50 ≤ 21 ms, p99 ≤ 40 ms), and Board 4p/9p/16p renderer CPU is ≤ `legacy` with `0` attach procs and `0` PTY FDs.

### Scenario Coverage

- [ ] A-007 R1: `TestParseFeatures` exercises full 5-token `#{hexokit_features}`, standalone `"stream-mux-paced"`, partial/whitespace tokens, unknown tokens, and empty stock-tmux output.
- [ ] A-008 R3: Concurrent isolated + home `OP_OPEN` and rapid `OP_SWITCH` latency tests pass under `go test -race` without dropped frames, stale `opened` events, or leaked goroutines/streams.

### Edge Cases & Error Handling

- [ ] A-009 R2: Stream open/switch failure paths, disconnect cleanup, and server-feature cache invalidation (e.g. on server eviction/kill or binary change) handle errors and teardown cleanly without orphaned streams or stale capabilities.

### Code Quality

- [ ] A-010 Pattern consistency: New code follows naming, locking, error handling, and structural patterns of surrounding Go/TypeScript code.
- [ ] A-011 No unnecessary duplication: Existing utilities in `internal/tmux/`, `internal/tmuxmux/`, and `api/` are reused where applicable.
- [ ] A-012 Process execution safety: Any subprocess calls use `exec.CommandContext` with bounded timeouts and explicit argument slices (Constitution I & Process Execution).
- [ ] A-013 Disposable daemon & non-goals preserved: `RK_TERMINAL_MUX` default stays `legacy`, no tags/releases/promotions are created, and base branch targets `hexokit-perf`.

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Five-task plan (≤ 5 tasks) runs in the light lane for apply/hydrate/ship with an independent pane review worker | Natural 1:1 mapping to P2-H1 brief steps; keeps iterative benchmark diagnosis and PR benchmark table embedding cohesive while preserving independent subagent review | S:90 R:90 A:90 D:90 |
| 2 | Confident | Audit both `useStreamMux`'s per-open `ServerFeatures` subprocess cost and `attachMuxStream`/`switchStream` pin checks alongside P2-B1's WAN outlier traces | High-leverage hot-path candidates directly visible in `terminals_ws.go` that affect concurrent board opens (4p/9p/16p) and isolated switches | S:80 R:85 A:80 D:80 |
| 3 | Certain | Build `tmux` from `/home/ubuntu/code/shllai/tmux` `origin/hexokit-perf` in `/tmp` and isolate all test/demo/benchmark subprocesses with `unset TMUX TMUX_PANE` and a fresh `TMUX_TMPDIR` | Explicitly required by prompt to avoid touching host tmux servers or operator/agent sessions | S:95 R:95 A:95 D:95 |

3 assumptions (2 certain, 1 confident, 0 tentative).
