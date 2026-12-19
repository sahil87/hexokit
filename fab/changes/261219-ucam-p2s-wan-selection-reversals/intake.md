# Intake: P2S WAN — Prevent Stale Tab Selection & Stream Reversals

**Change**: 261219-ucam-p2s-wan-selection-reversals
**Created**: 2026-12-19

## Origin

> Execute only section 2 (p2s-wan) of /home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md. Reproduce and fix stale tab selection or stream reversals causing multi-second WAN stalls. Cover borrowed tiles and same-session navigation. Read the common operator contract first. Work in the fresh HexoKit worktree based on hexokit-perf, run just setup, and target hexokit-perf only. Use the pinned experimental tmux build in the plan. For tests, demos and benchmarks only, unset TMUX and TMUX_PANE and set a fresh private TMUX_TMPDIR in a subshell. Save evidence under /home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-wan/. Preserve defaults. Do not queue other work, tag, release or promote. G2 stays human-owned.

One-shot invocation of `/fab-new` executing strictly **Section 2 (`p2s-wan — prevent selection reversals`)** of `/home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md` (committed verbatim at `fab/plans/sahil/perf/26-12-19-phase2-stabilization.md`) on the `hexokit-perf` experimental stabilization branch, stacked on merged `p2s-measure` (`17eb96afec789a6fd09b4187721abd3eb93f3438`, PR #1490). Sections 3–5 (`p2s-local`, `p2s-render`, `p2s-review`) are out of scope for this change.

## Why

Phase 2 WAN benchmarks (100 ms RTT / 20 Mbit/s loopback shaping) exposed multi-second tab-switching stalls caused by selection and stream reversals that directly threaten the G2 WAN isolated exit criterion (`p95 and p99 ≤ A, zero trials above 1 s`):

1. **Observed 2.7 s WAN isolated/borrowed-tile reversal**: In H2 reference run `p2h2-wan-mux.json`, `switch_isolated` trial 18 (target `@7`) stalled for **2742.8 ms**. The `/ws/terminals` frame log shows:
   - `+88.0 ms`: `send close#21` (previous `@8` isolated stream)
   - `+116.5 ms`: `send open(@7,iso)#22`
   - `+233.7 ms`: `send close#22` (abruptly closing the target `@7` stream!)
   - `+259.5 ms` / `+259.7 ms`: `recv opened#22` and `recv data(307B)#22` (the right data arrived right after the client closed `#22`)
   - `+260.1 ms`: `send open(@8,iso)#23` (client reversed back to `@8`!)
   - `+2581.4 ms`: `send close#23` → `+2617.9 ms`: `send open(@7,iso)#24` → `+2722.4 ms`: target data finally arrived on `#24`
   A nearly identical **2688.8 ms** H1 outlier predates streaming zstd, confirming this is a selection/stream-ownership state race rather than a compression artifact.
2. **Observed 2.5 s WAN same-session outlier on legacy**: Reference run `p2h2-wan-legacy.json` also exhibited a **2542.7 ms** `switch_same_session` outlier (trial 17, target `@2`), showing that delayed or reordered selection confirmations / SSE snapshots can bounce both borrowed-tile and same-session navigation across relay modes.
3. **Why diagnose-first with `p2s-measure` traces before coding**: `p2s-measure` (#1490) landed opt-in, monotonic-clock-aligned switch stage traces (`--trace-switch`, `app/frontend/src/lib/switch-trace.ts`, backend `terminals_ws.go` stage events) correlating click, route updates, `selected_window_update`, `select_post_start`/`settled`, stream open/switch/close, first matching data, xterm write completion, and rAF observation across both host and borrowed tiles. Using those traces to pinpoint the **first incorrect decision** prevents speculative patches that mask one symptom while breaking legitimate external tmux changes, browser history navigation, close/reconnect recovery, or borrowed-tile ownership.

## What Changes

### 1. Reproduce & Identify First Incorrect Decision (Before Code Changes)

Using the fresh `hexokit-perf` worktree (`just setup`), the pinned experimental tmux binary built from commit `b2eb1b7504f97863175de261dd8ead21b8380305` on `shllai/tmux:hexokit-perf` (clean temporary checkout or `git archive`, `sh autogen.sh && ./configure && make -j4`, verified for `stream-mux-paced` on a throwaway server, passed via `--tmux-bin`), and isolated subshells (`unset TMUX TMUX_PANE; export TMUX_TMPDIR="$(mktemp -d /tmp/hk-rig.XXXXXXXX)"`):

- Reproduce the `@7 → @8 → @7` borrowed/isolated-tile reversal and same-session reversal under WAN shaping (`--wan`) and/or controlled delayed/reordered selection confirmations using `p2s-measure`'s `--trace-switch` instrumentation.
- Inspect every stage along the selection and stream lifecycle to identify the **first incorrect decision**:
  - **Router writeback & mount-time alignment** (`app/frontend/src/app.tsx`): URL writeback effect (`overlayRef.current?.server === server`, `activeWindow.windowId !== windowParam`), mount-time alignment effect (`hasAlignedToUrlRef`, `crossGroupHistory`), `navigateToWindow`, `teardownSwitch`, and `applyOverlayTransition`.
  - **Switch overlay state machine** (`app/frontend/src/lib/switch-overlay.ts`): `startOverlay`, `onPostSettled`, `onSnapshot`, `onDeadline`, handling of `previousActiveWindowId` / `previousUrlWindowId`, `initialSnapshotToken` / `snapshotAtSettle`, and whether stale SSE snapshots arriving around POST settlement or across rapid switches (`A → B → A` or `A → B → C`) end the overlay prematurely and allow URL writeback to revert the route.
  - **State snapshots & SSE delivery** (`app/frontend/src/context/` / session store & `app/backend/api/windows.go` / SSE broadcast): snapshot ordering, `activeWindow` derivation per server/session, and whether a pre-POST or intermediate snapshot arrives with a newer object token after `selectWindow` settles.
  - **Reused terminal instances & isolated-tile ownership** (`app/frontend/src/components/surface-layout.tsx`, `app/frontend/src/components/terminal-client.tsx`, `app/frontend/src/lib/relay-mux.ts`, `app/backend/api/terminals_ws.go`): how host vs. borrowed `@N/tty` isolated tiles mount/re-key/switch streams, how `TerminalClient` reacts to transient `windowId` / `session` prop churn or layout transitions, and whether stream close/reopen or `RelayMux` switch sequencing can revert or tear down an in-flight target stream.
- Capture and save the "Before" timeline(s) under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-wan/`.
- If investigation proves a tmux-side defect is required, do NOT modify `/home/ubuntu/code/shllai/tmux` — document the minimal reproducer and flag a scoped paired follow-up for G2.

### 2. Prevent Stale Tab Selection & Stream Reversals

Implement a targeted fix rooted in the reproduced first incorrect decision so that **delayed or reordered selection evidence can never roll back a newer user selection**, covering both:

- **Borrowed / isolated tiles** (`@N/tty` foreign tiles in split/surface layouts, including host + borrowed tile combinations).
- **Same-session navigation** (and cross-session navigation where the same overlay/writeback/stream-ownership path applies).

While strictly preserving all existing legitimate behaviors:
- **Legitimate external tmux changes**: when tmux's active window changes externally (e.g., `tmux select-window` from CLI or another client) without a superseding in-flight local selection, the UI and URL still follow tmux truth per Constitution Principle II ("External writes win").
- **Browser history navigation**: Back/Forward (`popstate` / history traversal) continues to align tmux to the traversed route cleanly with its existing grace-mask behavior.
- **Close / reconnect behavior**: WebSocket reconnects, SSE reconnects, `teardownSwitch`, and closed/killed windows recover cleanly without leaving stuck overlays, stuck masks, or leaked streams.
- **Same-session switching & reused `TerminalClient` instances**: same-session ride (reusing xterm + relay stream without unnecessary teardown) remains intact and fast.
- **Real marker assertions & defaults**: preserve `RK_TERMINAL_MUX=legacy` and `RK_TERMINAL_ENC=zstd` defaults; never weaken test assertions, skip slow trials, or relax thresholds.

### 3. Deterministic Regression Tests

Add deterministic unit and/or integration/Playwright regression tests (keeping the real terminal marker assertion intact) covering:
1. **Stale and reordered events**: delayed SSE snapshots carrying prior window selections arriving before, during, or after `selectWindow` POST settlement, and reordered POST responses (`seq` out of order).
2. **Rapid `A → B → A` switching**: back-and-forth user switches while earlier POSTs and SSE snapshots are still in flight, ensuring no bounce back to `B` or spurious stream close/reopen.
3. **Home plus borrowed tiles**: switching tabs that contain borrowed `@N/tty` isolated tiles (including switching between home tabs with borrowed tiles and switching borrowed tile ownership) without triggering `@7 → @8 → @7` stream churn.
4. **Same-session switching**: delayed/reordered snapshots during same-session switches do not roll back the route or stall xterm output.
5. **Genuine external tmux changes**: an authentic external `select-window` (with no newer local user intent superseding it) still updates the active tab and URL normally; history Back/Forward and reconnect recovery still pass.

### 4. WAN Verification & Durable Evidence Collection

Run one timing workload at a time (no concurrent builds or tests) on the isolated throwaway rig (`unset TMUX TMUX_PANE; export TMUX_TMPDIR="$(mktemp -d /tmp/hk-rig.XXXXXXXX)"`), checking loopback `tc` qdisc state before and after every WAN run (100 ms RTT / 20 Mbit/s port-scoped shaping; reject degraded runs as WAN evidence; leave any foreign shaping untouched):

- Run repeated WAN switch benchmarks with the pinned experimental tmux binary (`--tmux-bin <abs-path> --wan`) across all three required configurations:
  1. `--relay legacy --enc none`
  2. `--relay mux --enc none`
  3. `--relay mux --enc zstd` (candidate)
- For the candidate (`--relay mux --enc zstd`), collect **at least 100 isolated switches across fresh runs** (using repeated switch runs so each run starts fresh).
- Report **every stall over 500 ms** and **investigate all stalls over 1 s** (recording full traces/timelines; never retry-until-green or drop slow trials).
- Save all raw JSON outputs, logs, executed commands, revision manifest (HexoKit SHA + dirty state + pinned tmux commit & binary SHA-256 + features), and **Before and After timelines** under:
  `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-wan/`
  (keeping prior runs including any failures, excluding private terminal contents).
- Link summaries, Before/After timelines, and evidence paths in the PR body. Run project test suites (`just test-backend`, `just test-frontend`, `just test-e2e` as applicable) and satisfy PR evidence / CI checks.

## Affected Memory

- `hexokit/ui/terminal`: (modify) Document the strengthened selection-confirmation / stream-ownership invariants for home and borrowed (`isolated`) tiles and same-session switching that prevent delayed/reordered snapshots from rolling back user selections.
- `hexokit/ui/routes-and-shell`: (modify) Document any updated URL writeback / switch-overlay / mount-alignment precedence rules for preserving newer user selections while honoring legitimate external tmux changes and history navigation.
- `hexokit/ui/lenses-and-layout`: (modify) *(if touched by root-cause fix)* Document any borrowed `@N/tty` tile lifecycle / isolated-stream ownership invariants updated to prevent stream reversals.

## Impact

- **Frontend selection & routing**: `app/frontend/src/app.tsx`, `app/frontend/src/lib/switch-overlay.ts`, `app/frontend/src/lib/switch-overlay.test.ts`, `app/frontend/src/app.test.tsx`, session SSE store/hooks.
- **Frontend terminal & layout**: `app/frontend/src/components/terminal-client.tsx`, `app/frontend/src/components/terminal-client.test.tsx`, `app/frontend/src/components/surface-layout.tsx`, `app/frontend/src/lib/relay-mux.ts`, `app/frontend/src/lib/relay-mux.test.ts`.
- **Backend (if implicated by trace)**: `app/backend/api/windows.go`, `app/backend/api/terminals_ws.go`, `app/backend/api/sse.go` (or equivalent snapshot publisher).
- **Benchmarks & evidence**: `app/frontend/tests/bench/terminal-bench.spec.ts` (read/run, extend only if needed for deterministic reproduction without weakening assertions), durable artifacts under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-wan/`.
- **Explicit non-impacts**: Default `RK_TERMINAL_MUX=legacy` and `RK_TERMINAL_ENC=zstd` unchanged; `/home/ubuntu/code/shllai/tmux` checkout untouched; no tags, releases, version bumps, pins, promotions, or queueing of other tasks (`p2s-local`, `p2s-render`, `p2s-review`).

## Open Questions

- None blocking intake — the exact first incorrect decision in the `@7 → @8 → @7` and same-session reversal traces will be determined empirically during reproduction at the start of `apply` before modifying production code.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Execute strictly Section 2 (`p2s-wan`) of `/home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md`, targeting `hexokit-perf` only, preserving defaults (`legacy` relay / `zstd` enc) and leaving G2 human-owned. | Explicitly specified in the user prompt and operator contract. | S:95 R:95 A:95 D:95 |
| 2 | Certain | Reproduce the `@7 → @8 → @7` borrowed-tile and same-session reversal using `p2s-measure` switch traces (`--trace-switch`) and identify the first incorrect decision before editing production code. | Explicitly mandated by Section 2 of the plan ("Identify the first incorrect decision before changing code"). | S:95 R:95 A:90 D:95 |
| 3 | Certain | Build pinned experimental tmux commit `b2eb1b7504f97863175de261dd8ead21b8380305` from a clean temporary checkout/archive without modifying `/home/ubuntu/code/shllai/tmux`, verify `stream-mux-paced` on a throwaway server, and pass it via `--tmux-bin` inside isolated `unset TMUX TMUX_PANE` + private `TMUX_TMPDIR` subshells for tests/demos/benchmarks only. | Explicitly mandated by the operator contract and user prompt. | S:95 R:95 A:95 D:95 |
| 4 | Certain | Collect WAN evidence across `legacy/none`, `mux/none`, and `mux/zstd` with at least 100 isolated switches across fresh runs for `mux/zstd`, reporting all >500 ms stalls and investigating all >1 s stalls, saving raw JSON, logs, commands, revision manifest, and before/after timelines under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-wan/`. | Explicitly mandated by Section 2 and the operator contract. | S:95 R:95 A:95 D:95 |
| 5 | Confident | Scope the production fix strictly to the confirmed root cause (expected in `switch-overlay.ts`, `app.tsx` URL writeback / alignment, SSE snapshot ordering, `surface-layout.tsx` / `terminal-client.tsx` borrowed-tile ownership, or `relay-mux.ts` / `terminals_ws.go`) while preserving external tmux changes, history navigation, reconnects, and same-session switching. | Plan enumerates these exact inspection surfaces and invariants; exact code change awaits empirical trace reproduction during apply. | S:80 R:85 A:75 D:70 |
| 6 | Certain | If root-cause reproduction exposes a tmux-side requirement, do not modify the shared tmux checkout — document the reproducer and request a scoped paired follow-up at G2. | Explicitly mandated by the operator contract. | S:95 R:95 A:95 D:95 |

6 assumptions (5 certain, 1 confident, 0 tentative, 0 unresolved).
