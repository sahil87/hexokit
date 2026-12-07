# Intake: Operator Loop — Tolerant Outcome Line, Idle-Floor Recheck, Failures That Don't Climb the Ladder

**Change**: 261206-g5vb-operator-loop-outcome-idle-recheck
**Created**: 2026-12-06

## Origin

Synthesized from a debugging conversation (promptless `/fab-proceed` dispatch). The user investigated a stalled queue item on the `gig` tmux server and approved three fixes **in one change**:

> Operator loop: tolerant outcome line, idle-floor recheck, failures that don't climb the backoff ladder.
>
> 1. **Tolerant outcome parsing** — accept the `outcome:` line behind a bullet / markdown list marker and recover the split form; keep "last outcome line wins".
> 2. **Idle-floor recheck** — when a check sees a tracked pane idle but below `idleFloor`, the loop must be re-evaluated once the floor has elapsed, as a pure function of durable inputs.
> 3. **Failures that don't climb the ladder** — only genuine launcher failures climb the loop backoff ladder; an exit-0 run with no parseable outcome line does not.

### Incident evidence (2026-12-06, `gig` server, agent preset `opus-nexus-kimi` — operator-loop runs launch Kimi)

Queue item `sx-ka` (pane `%224`, window `riff-sx-ka`) finished intake and went idle at **14:38:43Z**. It was never nudged to continue (`/fab-fff`) for 20+ minutes. The chain:

1. **An operator-loop run fired at 14:38:44Z**, one second after the idle. `trackAgent` (`app/backend/internal/operator/check_pane.go`) saw `idle`, but `idleStopped` returned false because held (1 s) < `idleFloor` (3 m, `app/backend/internal/operator/check_conditions.go:73`). By design that path only moves `scope.agent` to `idle` with no condition, so `sx-ka` appeared only under the brief's "Other tracked items"; the run (told "act only on changed items") left it alone. The only `sx-ka` change that run saw was `changed change` (null → `261206-2f3x-...`), which `reasonNeedsJudgment` (`internal/operatorloop/judgment.go`) filtered out.
2. **Nothing re-checked afterwards.** The cron entry `xlad` (operator loop, `backoff 3m→24m`, `wake_on: agent-state-change, scope server, debounce 1m`) wakes only on agent-state edges; all panes stayed idle, so the wake fingerprint never changed. Crossing the idle floor is not a state edge. The ladder was pinned at the 24 m max because `climbsLoopLadder` (`internal/cron/loop.go:126`) climbs a rung on every failure outcome, and every run had failed. Next fire would have been ~15:03:44Z.
3. **Every run fails with `run-failed: no outcome line`** — 176/176 runs on `gig` since 2026-12-05 (also 366/458 on `fab_kit`, 92/422 on `hexokit`). The run's exit contract is the last line matching `^outcome: (.*)$` (`outcomeLine`, `internal/operatorloop/exec.go:62`, captured by `outcomeCapture`). Kimi prints the line either with a bullet prefix or split across the stream. Real log tails from `~/.local/state/hexokit/operator/runs/tmp-tmux--1002-gig/*.log`:

   ```text
   …Ensure nothing after.• out

   come: verified all seven failed items and recorded retry notes; …
   ```

   ```text
   • outcome: verified GA/GB/GC merged and RG released; …
   ```

   The runs exited 0 and did real work (wrote `rk operator track note` notes); only the contract line failed to parse. Side effect: each failure gives every briefed item a `failed` reason (the `failed@<at>` condition from the `run failed:` note), so the next run retries everything and notes fill with "retried after failure: … no action".

## Why

**Problem.** Three independent defects compound into a stalled fleet:

- The outcome scraper is strict (`^outcome: (.*)$`), so a harness that decorates its final line (Kimi's `• ` bullet, or a stream split mid-word) turns every successful run into a failure. That writes `run failed:` notes on every changed item, re-offers them all as `failed` next run (wasted runs, noisy notes), suppresses the clean-run bookkeeping (`noteCleanRun` / `operator.RecordRunEnd`: answered-instruction marks and the quiet streak never advance), and feeds defect 3.
- An idle agent first seen *under* the 3 m idle floor is absorbed silently into the baseline, and nothing durable schedules a look once the floor passes. Today the recheck only happens by coincidence: ladder `min` (3 m) equals `idleFloor` (3 m), and only while runs succeed (so the ladder sits at rung 0).
- Every failure class climbs the backoff ladder, including a parse failure from a launcher that ran fine — so a cosmetic contract miss pushes the next clock fire out to the 24 m max.

**Consequence if unfixed.** On any server whose operator preset launches Kimi (or any harness that bullets its output), the loop's clock backstop degrades to once every 24 m, idle agents past the floor wait up to ~24 m (sx-ka: 25 m) for the next nudge, and every run is a "failure" that re-offers all items and pushes a failure notification at the start of each streak.

**Why this approach.** Each fix targets one link of the chain, and all three are needed: (1) removes the common cause of spurious failures; (2) closes the idle-floor gap independently of the ladder rung or of whether runs succeed; (3) stops a non-launcher failure from throttling the clock while keeping the "dead launcher backs off" protection (a dead OAuth token once produced 62 failing runs in 12 h — `docs/memory/run-kit/cron.md` Design Decisions). A sturdier alternative for (1) — having the run report its outcome through an `rk operator …` verb instead of scraping stdout — was noted in the conversation but is **out of scope**; the agreed scope is a tolerant parser (see Open Questions for the follow-up note).

## What Changes

### 1. Tolerant outcome-line parsing (`app/backend/internal/operatorloop/exec.go`)

The run's exit-contract capture (`outcomeCapture`, regex `outcomeLine`) becomes tolerant of decoration while keeping **"the LAST outcome line wins"** and the existing exit-0 + non-empty-outcome = clean-run contract (`res.Failed = exit != 0 || outcome == ""` is unchanged).

**Accepted forms** (each MUST yield the outcome text shown after `→`):

| Run stdout (tail) | Captured outcome |
|---|---|
| `outcome: stub acted` | `stub acted` (unchanged) |
| `• outcome: verified GA/GB/GC merged and RG released; …` | `verified GA/GB/GC merged and RG released; …` |
| `  outcome: indented` (leading whitespace) | `indented` |
| `- outcome: dash bullet` / `* outcome: star bullet` / `> outcome: quoted` | the text after `outcome:` |
| `**outcome:** bold label` / `**outcome: bold all**` | `bold label` / `bold all` (surrounding `**`/`__` stripped) |
| `` `outcome: in backticks` `` | `in backticks` (surrounding backticks stripped) |
| `…Ensure nothing after.• out` + blank line + `come: verified all seven failed items…` | `verified all seven failed items…` (split form recovered) |
| `noise\nout` then `come: spl` then `it\r\n` across `Write` calls | `split` (existing cross-write behavior keeps working) |

**Rules:**

- **Line-start markers.** Before `outcome:` a line may carry any run of whitespace and list/quote markers — `•`, `-`, `*`, `>` (each optionally followed by whitespace) — and an opening `**`, `__`, or `` ` ``.
- **Mid-line bullet.** The `•` bullet MAY appear mid-line glued to preceding text (Kimi streams `…after.• out`); the other markers count only at line start, so prose like `the expected outcome: X` is not captured.
- **Split recovery.** A line whose (marker-stripped) tail ends in `out` followed by zero or more blank/whitespace-only lines and then a line beginning (after optional whitespace) with `come:` is read as one `outcome:` line. Equivalent formulation: match against the run's trailing stdout with the newline/whitespace run between `out` and `come:` collapsed — last match wins.
- **Trailing decoration.** Strip trailing `**`, `__`, `` ` `` and whitespace from the captured text; an outcome that is empty after stripping is no outcome.
- **Still rejected:** `xoutcome: no` (a word character immediately before `outcome`), and `outcome:` with nothing after it. The existing `TestOutcomeCaptureAcrossWrites` assertion that `"  outcome: not at line start"` is rejected flips — leading whitespace is now accepted; the `xoutcome:` negative stays.
- **Streaming bound.** Capture stays streaming and bounded (it must not buffer the whole run output); carrying the previous line's state (e.g., "previous non-blank line ended in `out`") or a small bounded tail window are both fine — plan's choice.
- The header line (`run-exec: …`) still takes no part in capture. The `^outcome: (.*)$` text in `docs/memory` and the cmd help (`cmd/rk/operator_run_exec.go` long help mentions "no outcome line") should describe the tolerant rule where they state the regex.

No change to the brief's exit contract text (`briefExitContract` in `internal/operator/brief.go` still asks for a plain `outcome: <one-line summary>` line).

**Effect:** the incident's runs become clean runs → `noteCleanRun` + `operator.RecordRunEnd` run, no `run failed:` notes, no `failed@` re-offers, transcription logs `ran · <outcome> · <duration>` (which resets the ladder).

### 2. Idle-floor recheck (cron loop due math + operator ledger read)

When a tracked pane is idle but its idle has not yet held `idleFloor` (the baseline-only path in `trackAgent` / `idleStopped`), the loop entry MUST become due again once `epoch + idleFloor` has passed, if no check has run since that crossing.

**Durable inputs only (Constitution II).** The pending-crossing time is a pure function of:
- the operator ledger on disk (`internal/operator` state file: tracked items, each item's `scope.pane`, and the top-level `last_check_at`, which `operator.Check` writes on every check — `internal/operator/check.go:322`),
- tmux `@rk_pane_agent_state` + its epoch for those panes (`tmux.PaneInfo.AgentState` / `AgentStateEpoch`),
- the cron delivery log (already the ladder's input), and `now`.

No in-memory timer is the only copy; a daemon restart recomputes the same crossing and fires at most once for it.

**Computation** (owned by `internal/operator`, which owns `idleFloor`; `internal/cron` cannot import `internal/operator` — `operator/store.go` already imports `cron`):

```text
pendingIdleRecheck(state, panes, now) -> (at time.Time, ok bool)
  lastCheck := parse(state.LastCheckAt)          // empty/unparseable ⇒ zero time (pending)
  for each tracked item the check would pane-diff (has scope.pane, not done, not paused — mirror the check's own eligibility):
      row := panes[scope.pane]; skip if absent or row.AgentState != idle or row.AgentEpoch <= 0
      skip if another pane in row.WindowID is active      // mirror idleStopped's sibling rule (share it)
      crossing := time.Unix(row.AgentEpoch,0) + idleFloor
      if crossing.After(lastCheck): candidate
  return earliest candidate crossing
```

- Settling is by `last_check_at`, **not** by the newest cron log line: a run launched before the crossing and transcribed after it writes a log line dated *after* the crossing even though its check saw the pane under the floor. `last_check_at` is the time a check actually observed the panes.
- A crossing already in the past (e.g., daemon was down) is due immediately, once: the resulting check sets `last_check_at` past the crossing and settles it.
- An idle with no epoch never enters (the check already treats a missing epoch as held, so it reports the idle on the next check).

**Cron side** (`internal/cron`): add the crossing as a cap on the loop ladder's next fire — one shared rule used by both the evaluator (`evaluate.go`, the `ScheduleBackoff` + `e.IsLoop()` branch) and `DeriveEntry` (`derive.go`), so `rk cron list` / the cron API show the earlier next fire:

```text
next := ladder.NextFire(min, max)
if recheckAt non-zero && recheckAt.Before(next): next = recheckAt
schedDue = !now.Before(next)
```

- The value reaches the evaluator through a new optional seam on `cron.Deps` (alongside `LoopRunner` / `LoopTranscribe` / `LoopSeed`, wired in `cmd/rk/cron_operator_loop.go`) — e.g. `LoopIdleRecheck func(ctx, server string) (time.Time, bool)` — computed per live server per tick and passed as a new `EvalInput` field (e.g. `LoopRecheckAt time.Time`). Nil seam ⇒ zero ⇒ today's behavior exactly. The evaluator stays pure (the time is an input).
- The fire uses reason `schedule` and the ladder's current rung (no new `FireReason`, so the Activity view's `schedule · rung n` label and the cron log schema are unchanged).
- The existing suppressions still win: muted entry, `RunInFlight` (a run window alive) — the crossing stays pending and fires once the run ends (its check `last_check_at` predates the crossing).
- `DeriveEntry` callers: `api/cron.go` (cron list) should receive the recheck time for loop entries (e.g. via the loop entry's `TargetFacts` or an extra argument — plan's choice); `internal/sessions/operatorstate.go` `operatorLoopLiveness` MAY keep passing none (no cap ⇒ later next fire ⇒ never *more* stale-looking than today).
- The resulting fire runs an ordinary check: past the floor, `trackAgent` now reports `agent:idle` (an `agent_state` delta) → judgment → run. If nothing changed after all (e.g., the agent went active again), it logs `no change` as usual.

**Worked timeline (the incident, fixed):** idle at 14:38:43 → wake fire + check at 14:38:44 (`last_check_at` = 14:38:44, `sx-ka` under floor, baseline only) → pending crossing 14:41:43 → loop due at 14:41:43 (or the next tick after it) regardless of ladder rung → check reports `agent_state idle` for `sx-ka` → run nudges it.

### 3. Failures that don't climb the ladder (`app/backend/internal/cron/loop.go`)

Only genuine launcher failures climb the loop backoff ladder:

| Outcome line | Climbs ladder? | `IsLoopFailureOutcome` (push streak, failure semantics) | Rate cap |
|---|---|---|---|
| `no change` | yes (unchanged) | no | no |
| `run-failed: exit <n> · <d>` (non-zero exit) | **yes** | yes | yes |
| `run-lost: <reason>` | **yes** | yes | yes |
| `check-failed: <detail>` (probe failure) | **yes** | yes | yes |
| `run-failed: no outcome line · <d>` (exit 0, no parseable outcome) | **no — resets like a finished run (rung 0, next gap = min)** | **yes (unchanged)** | yes (unchanged) |
| `ran · …`, `skipped-busy`, `rate-capped`, `rescheduled`, … | no (resets, unchanged) | no | per existing rules |

- Change `climbsLoopLadder` so a `run-failed: no outcome line …` line does **not** climb (and ends the climbing count, like `ran`). `LoopLadder` and `LoopRungs` both go through `climbsLoopLadder`, so the evaluator, `DeriveEntry`, and the Activity rung read (`api/operator_activity.go`) all follow. Add a small classifier (e.g. `isNoOutcomeLineFailure(outcome)` keyed on `outcomeRunFailedPrefix + outcomeNoOutcomeLine`) rather than string-matching inline.
- `IsLoopFailureOutcome` keeps its meaning (all `run-failed:`, `run-lost:`, `check-failed:` prefixes): the failed-run push dedupe (`inFailureStreak` in `exec.go`) still treats a no-outcome run as a failure. Its doc comment ("the single owner of the failure test the ladder and the failed-run push both key on") must be updated — the ladder now refines it.
- The exec wrapper's failure path is unchanged for no-outcome runs: `res.Failed` stays true, `reportFailure` still writes `run failed:` notes (→ `failed@<at>` retry reasons) and the streak-deduped push. Only the cron ladder changes.
- Keep the rationale "a dead launcher backs off like a quiet server" — scoped now to real launcher death (non-zero exit, lost run, probe failure).

**Known consequence (accepted with decision 3):** if a harness persistently prints no parseable outcome line, the loop no longer backs off for it: each failed run writes fresh `failed@` conditions, the next check sees them as changes, and a run can launch every `min` (3 m ≈ 20 runs/h, under the 30/h `DefaultTargetRatePerHour` cap). Decision 1 removes the observed cause; the push stays once-per-streak.

### Tests (Go unit tests, colocated; run only via `just test-backend`)

- `internal/operatorloop/exec_test.go`: table test over `outcomeCapture` for every accepted/rejected form above, including both real incident tails verbatim, cross-`Write` splits of the bullet and split forms, last-match-wins when a decorated line is followed by a plain one (and vice versa), and an `Exec` test where a launcher prints `• outcome: …` and exits 0 → clean run (no failure note, `Outcome` recorded). Update the flipped leading-whitespace assertion in `TestOutcomeCaptureAcrossWrites`.
- `internal/cron/loop_test.go`: `LoopLadder` / `LoopRungs` — a `run-failed: no outcome line` line resets (rung 0) while `run-failed: exit 1`, `run-lost`, `check-failed` still climb (`TestLoopLadderFailureStreakClimbs` keeps its non-zero-exit cases); `IsLoopFailureOutcome` still true for the no-outcome class; `DeriveEntry` next fire after a no-outcome line = line TS + min.
- `internal/cron` evaluator tests: loop entry not due by ladder but due at/after `LoopRecheckAt`; not due before it; zero `LoopRecheckAt` = today's behavior; muted / `RunInFlight` still suppress; `DeriveEntry` next fire = min(ladder next, recheck).
- `internal/operator` tests (e.g. `check_pane_test.go` or a new colocated test for the pending-recheck function): idle under floor with `last_check_at` before the crossing → crossing returned; `last_check_at` after the crossing → none; active sibling in the window → none; no epoch → none; earliest of several; done/paused/untracked panes ignored.
- Tick-level test (`internal/cron/tick_test.go` or `loop_test.go`) that a wired `LoopIdleRecheck` seam makes the loop fire with the ladder at max.

## Affected Memory

- `run-kit/cron`: (modify) § Operator Loop Entry — log-derived ladder: `run-failed: no outcome line` resets instead of climbing; the idle-floor recheck caps the loop's next fire (new `EvalInput`/`Deps` seam); amend the Design Decision "Consecutive `no change` and failure lines climb" (scope the dead-launcher rationale to real launcher failures).
- `run-kit/operator-loop`: (modify) § The `rk operator run-exec` wrapper step 5 — tolerant outcome capture rules; failure handling notes that a no-outcome failure still notes/pushes but no longer climbs the ladder; the new idle-recheck seam wiring.
- `run-kit/operator-state`: (modify) § Conditions / agent state + the idle-floor Design Decision — an under-floor idle now schedules a recheck at `epoch + idleFloor` settled by `last_check_at`; the pending-recheck function.
- `run-kit/operator-triggers`: (modify) § Triggers — the clock backstop row also covers the idle-floor crossing (the ladder's next fire is capped at a pending crossing).
- `run-kit/operator-brief`: (modify) § exit contract paragraph — the wrapper's tolerant reading of the `outcome:` line (brief wording itself unchanged).

## Impact

- **Code:** `app/backend/internal/operatorloop/exec.go` (`outcomeLine`, `outcomeCapture`), `app/backend/internal/cron/loop.go` (`climbsLoopLadder`, classifier, `IsLoopFailureOutcome` doc), `app/backend/internal/cron/evaluate.go` (`EvalInput` field, loop backoff branch), `app/backend/internal/cron/derive.go` (`DeriveEntry` cap), `app/backend/internal/cron/tick.go` (`Deps` seam, `loopSeams`, per-server read before `Evaluate`), `app/backend/internal/operator/` (new pending-recheck function next to `idleStopped` / `idleFloor`), `app/backend/internal/operatorloop/` (production seam: load ledger via `operator.StatePathForServer` + `operator.Load`, read panes through `internal/tmux`), `app/backend/cmd/rk/cron_operator_loop.go` (wire the seam), `app/backend/api/cron.go` (pass recheck to `DeriveEntry` for the loop entry), possibly `cmd/rk/operator_run_exec.go` help text.
- **Specs:** `docs/specs/cron.md` § Operator Loop "Schedule" paragraph is already stale (it says `run-failed`/`run-lost`/`check-failed` reset; memory and code say they climb). Bring it in line: genuine launcher failures climb, `run-failed: no outcome line` resets, and a pending idle-floor crossing caps the next check.
- **CLI / UI:** no output format change. `rk cron list` (LAST-FIRED / next fire) and the Activity rung may show different timing because the ladder resets more often and the next fire can be capped at an idle-floor crossing. Backend-only loop behavior visible in the cron log outcomes — no Playwright/UI recording or CLI transcript is required by Constitution § PR Evidence (no printed-output or exit-code change, no UI change); the PR should state `No evidence: backend-only operator-loop scheduling and outcome parsing; covered by Go unit tests`.
- **Constitution:** II (durable inputs, restart fires at most one due tick) satisfied by deriving the crossing from tmux epoch + ledger `last_check_at`; I unaffected (any tmux read goes through `internal/tmux` with timeouts).
- **Behavior on other servers:** `hexokit` (92/422) and `fab_kit` (366/458) no-outcome failures also become clean runs where the line is merely decorated.

## Open Questions

- (Follow-up, not this change) Should the run report its outcome through an `rk operator …` verb (e.g. writing to the run record) instead of stdout scraping? Recorded as the sturdier alternative; agreed scope here is the tolerant parser.
- (Follow-up, not this change) Should a persistent no-outcome streak eventually back off (e.g., climb after N consecutive no-outcome lines) to bound cost if a future harness defeats the tolerant parser? Decision 3 as approved says it does not climb; the 30/h rate cap is the bound.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | All three fixes ship in one change | Discussed — user approved all three in one change | S:95 R:85 A:95 D:95 |
| 2 | Certain | Outcome capture keeps "last outcome line wins" and the exit-0 + non-empty outcome = clean contract | Discussed — explicitly kept; `res.Failed` formula unchanged | S:90 R:85 A:90 D:90 |
| 3 | Confident | Tolerant parser accepts leading whitespace and line-start `•`/`-`/`*`/`>` markers plus `**`/`__`/backtick wrapping, and recovers `out` + blank lines + `come:` | Discussed — user listed these markers and the split form; exact regex is plan-level | S:85 R:80 A:75 D:70 |
| 4 | Confident | Only `•` is accepted mid-line (glued to prior text); other markers only at line start | The observed Kimi tail glues `•` mid-line; accepting `-`/`*`/`>` mid-line would capture ordinary prose | S:55 R:80 A:60 D:50 |
| 5 | Confident | Stdout scraping stays; the `rk operator …` outcome verb is noted as an alternative only | Discussed — "agreed scope is making the parser tolerant (choose and record; don't block)" | S:85 R:70 A:85 D:80 |
| 6 | Confident | Brief exit-contract wording (`briefExitContract`) unchanged | Scope is the parser; prompt tightening was not discussed | S:45 R:85 A:60 D:60 |
| 7 | Confident | Idle-floor recheck is a cap on the loop ladder's next fire at the earliest pending crossing, shared by `Evaluate` and `DeriveEntry` | Discussed — user offered "wake/due condition" or "cap the ladder's next fire" as examples; the cap keeps evaluator and `rk cron list` consistent from one rule | S:70 R:75 A:70 D:55 |
| 8 | Confident | A crossing is settled by the ledger's `last_check_at` (crossing > last_check_at ⇒ pending), not by the newest cron log line | A run launched before the crossing and transcribed after it would otherwise hide the crossing; `last_check_at` is written on every `operator.Check` and is durable (Constitution II) | S:65 R:80 A:80 D:70 |
| 9 | Confident | Pending-recheck computation lives in `internal/operator` (owner of `idleFloor`) and reaches cron through a nil-safe `Deps` seam → `EvalInput` field | `internal/cron` cannot import `internal/operator` (operator imports cron); existing loop seams follow this pattern | S:60 R:80 A:85 D:75 |
| 10 | Confident | Recheck mirrors `idleStopped`'s sibling rule (skip a pane whose window has another active pane) and the check's item eligibility (not done, not paused) | Avoids a guaranteed no-op check; the sibling going idle is itself a wake edge | S:50 R:85 A:65 D:55 |
| 11 | Confident | A recheck fire logs reason `schedule` with the ladder's current rung — no new `FireReason` | Avoids teaching the Activity UI and log readers a new reason; observability trade-off acceptable | S:40 R:80 A:55 D:50 |
| 12 | Confident | `operatorLoopLiveness` (sessions) keeps the uncapped ladder next fire; `api/cron.go` passes the recheck time | Uncapped next fire can only look less stale than capped; cron list should show the real next fire | S:45 R:85 A:60 D:55 |
| 13 | Certain | Only `run-failed: no outcome line` stops climbing; non-zero exit, `run-lost`, `check-failed` still climb | Discussed — user decision 3 verbatim; dead-launcher rationale kept | S:95 R:85 A:90 D:90 |
| 14 | Certain | A no-outcome run still counts as failed for `failed` retry notes and the failed-run push (`IsLoopFailureOutcome` unchanged) | Discussed — "`IsLoopFailureOutcome` keeps its meaning there" | S:95 R:85 A:90 D:90 |
| 15 | Confident | A no-outcome line resets the ladder (rung 0, next gap = min), like a finished run | Discussed — "treated like a finished run for ladder purposes (resets to rung 0 / min gap)"; accepted cost bounded by the 30/h rate cap | S:85 R:80 A:75 D:80 |
| 16 | Confident | No PR evidence recording; state a `No evidence:` reason — backend-only scheduling/parsing, no CLI output or exit-code change | Constitution § PR Evidence requires recordings only for UI-visible or CLI-printed changes; discussed — "no output format change is intended" | S:75 R:85 A:80 D:75 |
| 17 | Confident | Update stale `docs/specs/cron.md` § Operator Loop Schedule alongside memory | Spec already disagrees with code on failure climbing; this change touches the same rule | S:70 R:90 A:75 D:70 |
| 18 | Certain | Tests via `just test-backend` only, colocated Go unit tests per behavior | Constitution/context.md: tests only through `just`; code-quality: new behavior needs tests | S:90 R:90 A:95 D:95 |

18 assumptions (5 certain, 13 confident, 0 tentative, 0 unresolved).
