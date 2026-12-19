# Intake: Stream-Mux WAN Isolated Switch & Board Pacing Fixes (P2-H1)

**Change**: 261219-a3oo-stream-mux-fix-wan-isolated-pacing
**Created**: 2026-12-19

## Origin

Initiated as one-shot execution of step **P2-H1** from `/home/ubuntu/code/shllai/hexokit/fab/plans/sahil/perf/26-12-19-phase1b-fixes-and-phase2-plan.md` (with Wave 1 prerequisites **P2-B1** `#1487` at `84f88532c` on `hexokit` `hexokit-perf` and **P2-TM1** `shllai/tmux#6` at `b2eb1b75` on `shllai/tmux` `origin/hexokit-perf` already merged).

> Execute only P2-H1 from /home/ubuntu/code/shllai/hexokit/fab/plans/sahil/perf/26-12-19-phase1b-fixes-and-phase2-plan.md including the verification in its brief. Use /home/ubuntu/code/shllai for both repositories in place of /home/sahil/code/shllai. Target hexokit-perf only. Do not tag, release or promote anything. hk8 already exists. Leave promotion and any changes to the default relay for human review at G2. Run just setup in the fresh worktree before testing. Build tmux from a fresh origin/hexokit-perf checkout in a temporary directory and use --tmux-bin for the benchmarks. For test, demo and benchmark subprocesses only, isolate tmux sockets from the host. In a subshell unset TMUX and TMUX_PANE and export TMUX_TMPDIR="$(mktemp -d /tmp/hk-rig.XXXXXXXX)" before running the brief’s commands. Keep normal operator and agent sessions outside that subshell.
>
> After /skill:fab-new creates the change, run `fab status set-base-branch <new-change> hexokit-perf`.

## Why

Phase 1 (`stream-mux`, PRs #1485 / #1486) eliminated 100% of per-stream `tmux attach-session` child processes and kernel PTY FDs, cut daemon flood CPU by 66% (`50% → 17%`), and reduced idle echo p99 by 72% (`136 ms → 38 ms`). However, Phase 1 benchmarking (`fab/plans/sahil/perf/26-12-19-phase1-stream-mux-findings.md`) revealed two blocking regressions that prevent `stream-mux` from replacing legacy PTY attach:

1. **Regression R1 — WAN `Switch isolated` p95/p99 regressed from `571 / 603 ms` (`legacy`) to `3148 / 3165 ms` (`mux`, +451% / +425%)**, with localhost `Switch isolated` p99 also creeping `+50 ms`. Under 100 ms RTT, ≥1 of 20 foreign `isolate: true` tile switches stalled for ~2.5 s.
2. **Regression R2 — Board 4p/9p renderer CPU regressed from `7.0–8.0%` (`legacy`) to `13.0–13.5%` (`mux`)**, and 16p paint-all crept `+102 ms`.

Wave 1 landed the two prerequisites on `hexokit-perf`:
- **P2-B1** (`84f88532c`, PR #1487): unmasked `just bench-terminal` switch latency (`reducedMotion: "reduce"` + in-page click→buffer timestamps), added automatic >500 ms outlier WS frame trace logging (`outliers[]`), extended board settle/sample windows, and added per-board `ws_msg_per_sec` / `ws_kb_per_sec`.
- **P2-TM1** (`b2eb1b75`, `shllai/tmux#6`): fixed C-side isolated switch / board redraw storms in `stream-mux.c`, added adaptive 60 Hz frame pacing + `\x1b[?2026h/l` synchronized-output batching, and advertised `stream-mux-paced` in `#{hexokit_features}`.

Without **P2-H1**, HexoKit neither parses `stream-mux-paced` nor verifies/remediates Go backend and frontend causes of R1 and R2 under real WAN RTT and multi-pane boards before **P2-H2** (streaming zstd) and human Gate **G2**.

## What Changes

### 1. Feature Probe (`app/backend/internal/tmux/features.go` & `features_test.go`)

Add `StreamMuxPaced` capability detection alongside existing custom `shllai/tmux` features:

```go
const (
	featureOptionNotify   = "option-notify"
	featureNoTarget       = "no-target"
	featureNoPTY          = "no-pty"
	featureStreamMux      = "stream-mux"
	featureStreamMuxPaced = "stream-mux-paced"
)

type Features struct {
	OptionNotify   bool
	NoTarget       bool
	NoPTY          bool
	StreamMux      bool
	StreamMuxPaced bool
}
```

- Extend `ParseFeatures(raw string) Features` to set `f.StreamMuxPaced = true` on token `"stream-mux-paced"`.
- Add unit tests in `app/backend/internal/tmux/features_test.go` covering `"option-notify,no-target,no-pty,stream-mux,stream-mux-paced"`, standalone `"stream-mux-paced"`, whitespace/unknown tokens, and empty stock-tmux output.

### 2. End-to-End R1 / R2 Diagnosis & Go/Frontend Fixes

Build `tmux` from a fresh `origin/hexokit-perf` checkout of `/home/ubuntu/code/shllai/tmux` in a temporary directory and run `just bench-terminal --tmux-bin <built-tmux> --relay mux --wan --only switch,board` inside the isolated tmux socket subshell (see § Operational Constraints) to capture P2-B1's outlier WS frame traces (`outliers[]`) and board `ws_msg_per_sec` / `ws_kb_per_sec` / `renderer_cpu_pct`.

Audit and fix every Go/frontend cause surfaced across these surfaces:

- **`app/backend/api/terminals_ws.go`**:
  - Inspect `attachMuxStream` and `switchStream`: check whether pin-session `HasSession` round-trips block hot-path opens/switches when `!op.Isolate`, whether `serverFeatures(ctx, server)` in `useStreamMux` spawns redundant synchronous tmux subprocesses on concurrent board/isolated opens, and whether rapid `close` + `open` or `switch` sequences under 100 ms RTT race placeholder registration / `switchSeq` / `opened` ordering.
  - Inspect `pumpMux` and `runWriter`: verify 16 KiB `OP_DATA` frames from `stream-mux` are forwarded intact without fragmenting back down into tiny WebSocket frames, and verify per-stream queue depth (`streamQueueDepth`) + credit accounting (`AckBytes`) never stall concurrent streams.
- **`app/backend/internal/tmuxmux/` (`pool.go`, `conn.go`, `stream.go`)**:
  - Inspect `Open`, `ensureConn`, `allocStream`, `writeFrame`, `SwitchAsync`, `AckBytes`, and `deliverOpened`/`deliverData` for lock contention, credit starvation, or ordering races when home + `isolate: true` streams open or switch simultaneously under latency.
- **`app/frontend/src/components/terminal-client.tsx` & `app/frontend/src/lib/relay-mux.ts`**:
  - Inspect `TerminalClient`'s `isolate: true` foreign-tile lifecycle during `hostA → hostB` switches (`h(tty, isoA/tty)` → `h(tty, isoB/tty)`): verify whether foreign `TerminalClient` unmounts/remounts (`close` + `open`), rides, or calls `switchWindow`; eliminate any `close`+`open` vs `switchWindow` race, stale `binaryBuffers` / `pendingClear` / `pendingReset` mishandling, or dropped initial paint under 100 ms RTT.

### 3. Tests & Benchmark Verification Gate

- **Go unit & race tests**:
  - `app/backend/internal/tmux/features_test.go`: `StreamMuxPaced` parsing tests.
  - `app/backend/internal/tmuxmux/` and `app/backend/api/terminals_ws_test.go`: concurrent `OP_OPEN` (home + `isolate: true`) and rapid `OP_SWITCH` under artificial latency, passing under `-race`.
- **Frontend unit tests**: update/add tests in `app/frontend/src/components/terminal-client.test.tsx` and/or `app/frontend/src/lib/relay-mux.test.ts` for any frontend changes made.
- **Verification suite** (after `just setup` in the fresh worktree, with test/demo/benchmark subprocesses inside the isolated `TMUX_TMPDIR` subshell):
  1. `just lint`
  2. `just test-backend-race`
  3. `just test-frontend`
  4. Targeted Playwright e2e: `window-switch-*`, `board-*`, `connection-budget`
  5. Benchmarks with `--tmux-bin <built-tmux>` comparing `--relay legacy` vs `--relay mux`:
     - Localhost: `just bench-terminal --tmux-bin <built-tmux> --only switch,echo,board --relay legacy` vs `--relay mux`
     - WAN (100 ms RTT / 20 Mbps): `just bench-terminal --tmux-bin <built-tmux> --wan --only switch,echo,board --relay legacy` vs `--relay mux`
- **Target exit criteria**:
  - **Zero** multi-second stalls on WAN `Switch isolated`: 0 outliers > 1 s, and p95/p99 ≤ `legacy`.
  - **Localhost cross-session switch p50**: strictly beats `legacy` (target `< 15 ms`).
  - **Idle echo**: p50 ≤ `21 ms`, p99 ≤ `40 ms` (adaptive pacing must not regress interactive echo).
  - **Board 4p / 9p / 16p**: renderer CPU ≤ `legacy`, `0` attach procs, `0` PTY FDs.
- **PR contract**: Target **`hexokit-perf`** (NOT `main`), embed full localhost and WAN `### Terminal Benchmark` Markdown tables in the PR body.

### 4. Mandatory Operational & Isolation Constraints

- **Repo paths**: Use `/home/ubuntu/code/shllai/hexokit` and `/home/ubuntu/code/shllai/tmux` (in place of `/home/sahil/code/shllai/...`).
- **Branch & release guardrails**:
  - Target **`hexokit-perf`** only (`fab status set-base-branch <change> hexokit-perf`).
  - Do **NOT** tag, release, or promote anything (`v3.8a-hk8` already exists).
  - Do **NOT** change the `RK_TERMINAL_MUX` default (`legacy`) — leave promotion and default-relay changes for human review at Gate **G2**.
- **Fresh tmux build**: Build `tmux` from a fresh `origin/hexokit-perf` checkout of `/home/ubuntu/code/shllai/tmux` in a temporary directory and pass `--tmux-bin <path>` to `just bench-terminal`.
- **Fresh worktree setup**: Run `just setup` in the worktree before running tests or benchmarks.
- **Subprocess tmux socket isolation**: For test, demo, and benchmark subprocesses **only**, run inside a subshell that isolates tmux sockets from the host while keeping normal operator/agent sessions outside:

```bash
(
  unset TMUX TMUX_PANE
  export TMUX_TMPDIR="$(mktemp -d /tmp/hk-rig.XXXXXXXX)"
  trap 'rm -rf "$TMUX_TMPDIR"' EXIT
  # run test / demo / benchmark command here
)
```

## Affected Memory

- `hexokit/architecture/tmux-runner`: (modify) document `Features.StreamMuxPaced` and `"stream-mux-paced"` token in `ParseFeatures` (`features.go`)
- `hexokit/tmux-sessions`: (modify) document any behavioral changes to `stream-mux` isolated attach/switch, feature caching, or frame pumping in `terminals_ws.go` / `internal/tmuxmux`
- `hexokit/ui/terminal`: (modify) document any changes to `TerminalClient` / `RelayMux` isolated foreign-tile switch or reconnect lifecycle (only if frontend behavior changes)

## Impact

- **Backend**:
  - `app/backend/internal/tmux/features.go`, `features_test.go`
  - `app/backend/api/terminals_ws.go`, `terminals_ws_test.go`
  - `app/backend/internal/tmuxmux/` (`pool.go`, `conn.go`, `stream.go`, `tmuxmux_test.go`, `integration_test.go`)
- **Frontend** (as warranted by R1/R2 diagnosis):
  - `app/frontend/src/components/terminal-client.tsx`, `terminal-client.test.tsx`
  - `app/frontend/src/lib/relay-mux.ts`, `relay-mux.test.ts`
- **External build dependency (read-only temp build)**:
  - `/home/ubuntu/code/shllai/tmux` `origin/hexokit-perf` (`b2eb1b75`) built in `/tmp/` and passed via `--tmux-bin`
- **No changes** to `main`, `shllai/tmux` repo commits, release tags, or `RK_TERMINAL_MUX` default (`legacy`).

## Open Questions

None — all requirements, branch targets, isolation constraints, and verification gates are specified by the P2-H1 brief and user prompt; exact Go/frontend remediation details will be derived empirically from the P2-B1 outlier WS traces and board metrics during apply.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Target `hexokit-perf` only; do not tag, release, promote, or change `RK_TERMINAL_MUX` default (`legacy`) | Explicitly mandated by user prompt and plan Decisions Already Taken; G2 owns promotion | S:95 R:95 A:95 D:95 |
| 2 | Certain | Add `StreamMuxPaced bool` parsed from `"stream-mux-paced"` in `internal/tmux/features.go` | Specified verbatim in P2-H1 brief and matches existing `ParseFeatures` pattern | S:95 R:95 A:95 D:95 |
| 3 | Confident | Scope Go/frontend R1 & R2 fixes empirically from P2-B1 outlier WS frame traces and board WS metrics against freshly built `shllai/tmux` `origin/hexokit-perf` | Brief enumerates candidate areas (`terminals_ws.go`, `internal/tmuxmux`, `terminal-client.tsx`, `relay-mux.ts`) and directs trace-driven remediation | S:80 R:80 A:75 D:75 |
| 4 | Certain | Build `tmux` from a fresh `origin/hexokit-perf` checkout in `/tmp` for `--tmux-bin`, run `just setup` first, and wrap test/demo/benchmark subprocesses only in an isolated `TMUX_TMPDIR` subshell with `TMUX`/`TMUX_PANE` unset | Explicitly mandated in user prompt to protect host tmux servers and operator/agent sessions | S:95 R:95 A:95 D:95 |
| 5 | Certain | Keep all committed changes inside `/home/ubuntu/code/shllai/hexokit` (no commits to `/home/ubuntu/code/shllai/tmux`) | Plan step P2-H1 targets `hexokit` only; P2-TM1 is already merged on `shllai/tmux` `origin/hexokit-perf` (`b2eb1b75`) | S:90 R:90 A:90 D:90 |
| 6 | Certain | Embed localhost and `--wan` `### Terminal Benchmark` tables (`legacy` vs `mux`) and test/e2e verdicts in the PR body targeting `hexokit-perf` | Required by P2-H1 brief and `fab/project/code-quality.md` § Terminal Benchmark PR Contract | S:90 R:90 A:90 D:90 |

6 assumptions (5 certain, 1 confident, 0 tentative, 0 unresolved).
