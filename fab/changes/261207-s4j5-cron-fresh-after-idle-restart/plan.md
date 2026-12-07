# Plan: Restart a cron target that has sat idle (`--fresh-after`)

**Change**: 261207-s4j5-cron-fresh-after-idle-restart
**Intake**: `intake.md`

## Requirements

### Cron: Entry schema

#### R1: `fresh_after` intent field and its validity rule
The cron entry schema SHALL carry an optional `fresh_after` duration (`Entry.FreshAfter Duration`,
YAML key `fresh_after`, omitted when zero). A typed entry with `fresh_after` set MUST be a one-shot
(`schedule.kind: once`, timed or plan subscription), MUST have a `role` target (with or without
`target.server`), and MUST have `if_absent: respawn` with a non-empty `respawn` argv. A negative value
MUST fail validation. A `run: operator-loop` entry MUST reject `fresh_after`. The rule SHALL be
exposed as `cron.ValidateFreshIntent(e Entry) error` (in `store.go`, beside `ValidateRespawnIntent`)
and enforced by per-entry validation, so tolerant load skips a violating entry and strict mutations
error. Error texts:

| Condition | Error |
|---|---|
| `FreshAfter < 0` | `fresh_after must be positive` |
| not `once` | `fresh_after only applies to a one-shot (kind once), got kind %q` |
| not `role` | `fresh_after only applies to a role target, got %q` |
| no respawn policy/argv | `fresh_after needs if_absent respawn with a respawn command` |
| loop entry | `run %q entry must not carry fresh_after` |

- **GIVEN** an entry `{schedule: {kind: once, at: T}, target: {kind: role, role: conductor}, if_absent: respawn, respawn: [rk, conductor], fresh_after: 1h}`
- **WHEN** it is validated and marshalled
- **THEN** it passes and the YAML carries `fresh_after: 1h0m0s`
- **AND** an entry without the field marshals with no `fresh_after` key

- **GIVEN** the same entry with `schedule.kind: every`, or a `session` target, or `if_absent: notify`
- **WHEN** it is validated
- **THEN** validation fails with the matching error above

### Cron: Fact gathering

#### R2: Role target facts carry the window and its pane count
`TargetFacts` SHALL gain `WindowID string` and `WindowPanes int`, filled for role targets from the
already-enumerated `tmux.WindowInfo` (`w.WindowID`, `len(w.Panes)`) with no additional tmux calls.

- **GIVEN** a role window `@3` with one pane resolved as the target
- **WHEN** facts are gathered
- **THEN** the entry's `TargetFacts` has `WindowID: "@3"`, `WindowPanes: 1`

### Cron: Evaluation

#### R3: A due fire to a target idle past `fresh_after` is classified stale
`Evaluate` SHALL route a due, resolved fire of an entry with `FreshAfter > 0` to a new
`EvalResult.Stale []Fire` (instead of `Fires`) exactly when: the target's `AgentState` is
`tmux.AgentStateIdle`; `StateEpoch > 0`; `now − epoch ≥ FreshAfter`; and the log holds no pending
receipt for this one-shot (`onceReceipt(e, l) && l.Pending`). Active, waiting and unknown states, a
zero epoch, an under-threshold idle, or a prior pending receipt keep the fire in `Fires`. An
unresolved target stays in `Absent`. `Fire` SHALL gain `IdleFor time.Duration` (now − epoch) set on
stale fires. Evaluate stays pure.

- **GIVEN** a due one-shot with `fresh_after: 1h` whose role target is `idle` with epoch now−2h
- **WHEN** Evaluate runs
- **THEN** the fire is in `Stale` with `IdleFor = 2h` and not in `Fires`

- **GIVEN** the same with state `active` / `waiting` / unknown, or epoch now−30m, or a pending receipt already logged
- **WHEN** Evaluate runs
- **THEN** the fire is in `Fires`

### Cron: Tick

#### R4: A stale fire retires the window, runs the respawn argv, and logs a pending receipt
For each `eval.Stale` fire (after the per-pane rate-cap check, before the Deliverer), the tick SHALL:
(1) re-read the target pane via `seam.PaneFacts(ctx, pane, targetServer)` and proceed only if the
state is still `idle` and the epoch equals the gathered epoch; (2) proceed only if
`WindowPanes == 1`; (3) kill the window via a new `TmuxSeam.KillWindow(ctx, windowID, server)`
backed by a new context-bound `tmux.KillWindowCtx`; (4) run `RespawnArgv(fire)` through
`Deps.RunRespawn` using the same helper as the absent path (`DefaultRespawnTimeout`, home dir cwd);
(5) append ONE line via `appendFireLine` with `Target` = the old pane, `Reason` = the fire reason,
`Pending: true`, and outcome `respawned (fresh: idle <d>)` — or
`respawned (fresh: idle <d>; kickoff undelivered: <reason>)` when the output carries the
`kickoff: undelivered reason=<r>` line — where `<d>` is `IdleFor.Truncate(time.Second).String()`.
The entry SHALL be marked in `respawnedThisTick`. The one-shot is NOT removed.

- **GIVEN** a stale fire whose re-check still reads idle with the same epoch and whose window has one pane
- **WHEN** the tick handles it
- **THEN** `KillWindow` is called with the window id and the target server, the respawn argv runs with `{server}` substituted, and one pending `respawned (fresh: idle 2h0m0s)` line is appended
- **AND** the Deliverer is not called for that fire and the entry remains in the file

#### R5: The revived agent gets the payload on a later tick, at most one restart per fire
After a fresh restart, the next tick SHALL treat the one-shot as still due (its only receipt is
pending), resolve the role to the new window, NOT restart again (pending receipt guard, R3), and
deliver through the Deliverer under the entry's `deliver` policy; the delivered line spends the
one-shot and the tick removes it.

- **GIVEN** a pending fresh `respawned` line and a new role window whose agent is idle
- **WHEN** the next tick runs
- **THEN** the fire is delivered to the new pane and the entry is removed

#### R6: A declined restart delivers normally in the same tick
When the re-check read errors, the state is no longer `idle`, the epoch moved, the window has other
panes, or `KillWindow` errors, the tick SHALL NOT respawn and SHALL pass the fire to the Deliverer
in the same tick, recording a debug diagnostic with reason `fresh-declined` and the cause as detail
(e.g. `window @3 has other panes`). No extra log line beyond the delivery's own.

- **GIVEN** a stale fire whose window has two panes
- **WHEN** the tick handles it
- **THEN** no window is killed, no argv runs, the Deliverer delivers the payload, and a `fresh-declined` diagnostic is recorded

#### R7: A respawn failure after retire stays owed
When the window was killed but the respawn argv fails, the tick SHALL append
`respawn-failed: <respawnDetail>` with `Pending: true`, so the next tick sees the target absent and the
entry's `if_absent: respawn` path runs (a second failure there is non-pending and spends the one-shot,
as today).

- **GIVEN** a stale fire whose respawn argv exits non-zero after the window was killed
- **WHEN** the tick handles it
- **THEN** a pending `respawn-failed: …` line is appended and the entry remains

#### R8: Foreign target servers are honoured
Re-check, kill and respawn SHALL address `fire.TargetServer()`; the logged line carries
`target_server` for a foreign target (via `appendFireLine`).

- **GIVEN** an entry on server `work` targeting `role:conductor@home`
- **WHEN** a fresh restart happens
- **THEN** `PaneFacts` and `KillWindow` use `home`, `{server}` renders `home`, and the line has `target_server: home`

### Cron: CLI

#### R9: `rk cron add --fresh-after <dur>`
`rk cron add` SHALL accept `--fresh-after <duration>` (positive Go duration). Violations of R1 MUST
be usage errors (exit 2) before any write, via `cron.ValidateFreshIntent`. A non-positive value is a
usage error (`--fresh-after must be a positive duration`). The flag help names the rule and that
`1h` matches Claude Code's prompt-cache lifetime. The `add` help gains the example
`rk cron add "The auth plan finished." --once --wake-on plan-done --group auth --role conductor --target-server rk-daemon --if-absent respawn --respawn rk --respawn conductor --fresh-after 1h -L work`.
The four-field receipt is unchanged.

- **GIVEN** `rk cron add "x" --in 10m --role conductor --if-absent respawn --respawn rk --respawn conductor --fresh-after 1h`
- **WHEN** it runs
- **THEN** the entry is stored with `fresh_after: 1h0m0s`
- **AND** the same with `--every 1h` instead of `--in 10m` exits 2 with the one-shot error and writes nothing

#### R10: `rk cron edit --fresh-after`
`rk cron edit <id> --fresh-after <dur>` SHALL replace the value; `--fresh-after 0` SHALL clear it. A
non-respawn `--if-absent` SHALL also clear `fresh_after` (with the respawn argv). A merged result
violating R1 SHALL be a usage error whose message points to `--fresh-after 0`. `--fresh-after` joins
the "nothing to edit" flag list and the `Use` string. A `fresh_after`-only edit appends no
`rescheduled` line. The same rules apply to `POST /api/cron/edit` (R12) through the shared
`cron.Edit` path.

- **GIVEN** an entry with `fresh_after: 1h`
- **WHEN** `rk cron edit <id> --if-absent notify` runs
- **THEN** both `respawn` and `fresh_after` are cleared

#### R11: `rk cron list` shows `fresh_after`
The table FLAGS column SHALL render `fresh(<short>)` (via `cronDurationShort`, e.g. `fresh(1h)`)
when set, comma-joined with the other flags. `--json` records SHALL carry `fresh_after`: the
`time.Duration.String()` form (`"1h0m0s"`), `""` when unset, always present.

- **GIVEN** an entry with `fresh_after: 1h`
- **WHEN** `rk cron list` and `rk cron list --json` run
- **THEN** FLAGS shows `fresh(1h)` and the record has `"fresh_after": "1h0m0s"`; an unset entry has `"fresh_after": ""`

### Cron: HTTP API

#### R12: API create, edit and projection carry `freshAfter`
`GET /api/cron` entries SHALL carry `freshAfter` (duration string, omitted when zero).
`POST /api/cron/create` SHALL accept `freshAfter` (duration string); a parse error or R1 violation is
400 with the message. `POST /api/cron/edit` SHALL accept `freshAfter *string` (`""` or `"0s"` clears);
a merged non-respawn `ifAbsent` clears it with `respawn`. MCP is unchanged (it exposes no respawn
argv). `app/frontend/src/api/client.ts` MAY gain the optional field; no UI change.

- **GIVEN** `POST /api/cron/create` with a valid one-shot role respawn entry and `"freshAfter": "1h"`
- **WHEN** handled
- **THEN** 200 and the stored entry has `fresh_after: 1h0m0s`; the same with an `every` schedule is 400

### Docs

#### R13: Skill, spec and help describe `--fresh-after`
`docs/site/skill/cron.md` and its embedded copy `app/backend/cmd/rk/skill/cron.md` SHALL gain a short
"Restart a stale target" paragraph (rule, example, outcome, decline-to-deliver, recommended `1h`);
`docs/specs/cron.md` SHALL describe the schema field, the stale classification, retire rules,
outcomes, pending receipt and CLI/API surfaces; the `cron` parent Long SHALL gain one sentence.

- **GIVEN** the change is applied
- **WHEN** a reader runs `rk skill cron` or opens the spec
- **THEN** `--fresh-after` and its rule are described consistently with R1–R12

### Evidence

#### R14: CLI transcripts
A command list `app/backend/tests/demo/cron-fresh-after.demo` SHALL drive `just demo cron-fresh-after`
(and `--before`) showing: setup of a role-marked window whose agent state is idle two hours ago; the
add; list and list `--json`; a tick producing the pending fresh `respawned` line and the new window;
and rejections (repeating schedule, pane target, no respawn). The Before run shows the unknown-flag
error.

- **GIVEN** the rig
- **WHEN** `just demo cron-fresh-after` runs
- **THEN** the transcript shows the old window gone, a new role window, and the pending fresh line

### Non-Goals

- Repeating schedules, session targets and pane targets — rejected by R1 (intake § Settled 4).
- An implicit default duration or a settings key (intake § Settled 2).
- MCP input (intake § Settled 6); frontend UI.
- The agent's note-writing (M6) and the 100k-token backstop.

### Design Decisions

#### Retire kills the window, only when the agent is its only pane
**Decision**: A stale target is retired by killing its role window when the agent pane is the window's only pane; otherwise the restart is declined and the payload delivered to the existing agent.
**Why**: Other panes are user work; a pane-only kill would leave a role-marked window that find-or-create launchers (`rk conductor`, `rk operator`) re-find, so the next delivery would land in a shell.
**Rejected**: Killing only the agent pane (breaks launcher idempotency); killing the window regardless (destroys user work).
*Introduced by*: 261207-s4j5-cron-fresh-after-idle-restart

#### One-shot role targets only
**Decision**: `fresh_after` is valid only on a one-shot with a role target and a respawn argv.
**Why**: The pending one-shot receipt carries the owed payload across the restart; repeating schedules would advance their anchor and drop the period's payload; session and pane targets lose identity after a kill.
**Rejected**: Any entry (payload loss on repeating entries, respawn loops on session targets).
*Introduced by*: 261207-s4j5-cron-fresh-after-idle-restart

#### No implicit default threshold
**Decision**: The entry states its threshold; `1h` is documented as the value matching Claude Code's prompt-cache lifetime.
**Why**: Only the creator knows the target harness; a cron-wide default or setting would apply one harness's number everywhere and add a settings surface for one consumer.
**Rejected**: A settings key; a hard-coded default.
*Introduced by*: 261207-s4j5-cron-fresh-after-idle-restart

## Tasks

### Phase 1: Setup

- [x] T001 Add `KillWindowCtx(ctx, windowID, server)` in `app/backend/internal/tmux/tmux.go` (beside `KillWindow`, the `KillPaneCtx` precedent; `KillWindow` may delegate), and add `KillWindow(ctx, windowID, server)` to `TmuxSeam` + `realTmux` in `app/backend/internal/cron/facts.go`; update every fake `TmuxSeam` in `app/backend/internal/cron/*_test.go` (and any other package implementing it) <!-- R4 -->

### Phase 2: Core Implementation

- [x] T002 Add `Entry.FreshAfter` in `app/backend/internal/cron/schema.go`, `cron.ValidateFreshIntent` in `app/backend/internal/cron/store.go`, wire it into `validateDelivery`, reject it in `validateLoop`; tests in `schema_test.go`/`store_test.go` (validation table, YAML round-trip omits when unset) <!-- R1 -->
- [x] T003 Add `TargetFacts.WindowID`/`WindowPanes` in `app/backend/internal/cron/evaluate.go`, fill them for role targets in `app/backend/internal/cron/facts.go` (`resolveTargetPane`/`resolveTargetFacts`); test in `facts_test.go` <!-- R2 -->
- [x] T004 Add `EvalResult.Stale`, `Fire.IdleFor` and the stale classification (idle, epoch>0, threshold, no pending receipt) in `app/backend/internal/cron/evaluate.go`; truth-table tests in `evaluate_test.go` <!-- R3 -->
- [x] T005 In `app/backend/internal/cron/tick.go` + `respawn.go`: factor the absent-path argv exec into a shared helper; extend `respawnSuccessOutcome` to take a note while keeping the `respawned` prefix; implement the stale handling (re-check, pane-count check, kill, respawn, pending line, `respawnedThisTick`) and the same-tick decline-to-deliver with a `fresh-declined` diagnostic, and the pending `respawn-failed` after retire <!-- R4 --> <!-- rework: hold later fires for a pane retired this tick; decline retirement for a pane delivered to this tick -->
- [x] T006 Tick tests in `app/backend/internal/cron/tick_test.go`: success path; next tick delivers to the new window and removes the entry; each decline path (state moved, epoch moved, other panes, kill error, re-check error) delivers same tick with no respawn; respawn failure after retire is pending and next tick runs the absent path; foreign target server; kickoff-undelivered note <!-- R5 --> <!-- rework: add tick tests for two stale one-shots on one pane and a delivery-then-stale on one pane -->

### Phase 3: Integration & Edge Cases

- [x] T007 `rk cron add --fresh-after` in `app/backend/cmd/rk/cron_add.go` (flag, positive check, `ValidateFreshIntent` usage error, help text + example) and one sentence in the `cron` parent Long in `app/backend/cmd/rk/cron.go`; tests in `cron_add_test.go` <!-- R9 -->
- [x] T008 `rk cron edit --fresh-after` in `app/backend/cmd/rk/cron_edit.go` and the shared merge in `app/backend/internal/cron/edit.go` (replace, `0` clears, non-respawn `--if-absent` clears, violation → usage error naming `--fresh-after 0`, no `rescheduled` line for a fresh-only edit, Use string and nothing-to-edit list); tests in `cron_edit_test.go`/`edit_test.go` <!-- R10 --> <!-- rework: cron.Edit is the single owner of the non-respawn clearing rule; drop the CLI and API copies -->
- [x] T009 [P] `rk cron list` FLAGS `fresh(<short>)` and `--json` `fresh_after` in `app/backend/cmd/rk/cron_list.go`; tests in `cron_list_test.go` <!-- R11 -->
- [x] T010 [P] API `freshAfter` on projection, create and edit in `app/backend/api/cron.go` (edit clears with a non-respawn `ifAbsent`); tests in `app/backend/api/cron_test.go`; optional `freshAfter?: string` in `app/frontend/src/api/client.ts` <!-- R12 -->

### Phase 4: Polish

- [x] T011 Docs: "Restart a stale target" in `docs/site/skill/cron.md` and the embedded `app/backend/cmd/rk/skill/cron.md` (keep them identical — check the repo's sync/test that compares them); `docs/specs/cron.md` schema, delivery and CLI/API sections <!-- R13 -->
- [x] T012 Demo command list `app/backend/tests/demo/cron-fresh-after.demo` modelled on `cron-target-server.demo`; verify it runs under `just demo cron-fresh-after` (the respawn stand-in must open a new window carrying `@rk_win_role conductor`, argv-only; check the agent-state reconcile accepts the stand-in's state value) <!-- R14 -->
- [x] T013 Run the gates: `just lint`, `cd app/backend && go test ./internal/cron/... ./internal/tmux/... ./cmd/rk/... ./api/...` (the full backend suite is 8–10 min and load-flaky on the shared box — run the targeted packages, then the full suite once without editing source mid-run), `cd app/frontend && npx tsc --noEmit` if `client.ts` changed <!-- R1 -->

## Execution Order

- T001 blocks T005 (seam method); T002 blocks T007–T010; T003 blocks T004 blocks T005 blocks T006.
- T009 and T010 are independent of each other.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `Entry.FreshAfter` exists with YAML key `fresh_after`, `ValidateFreshIntent` enforces the four rules with the stated messages, and loop entries reject it
- [x] A-002 R2: role-target `TargetFacts` carry `WindowID` and `WindowPanes` with no new tmux calls
- [x] A-003 R3: `EvalResult.Stale` receives exactly the due, resolved, idle-past-threshold fires without a prior pending receipt
- [x] A-004 R4: a stale fire kills the window on the target server, runs the respawn argv, and logs one pending `respawned (fresh: idle <d>)` line
- [x] A-005 R9: `rk cron add --fresh-after` stores the field and rejects invalid combinations with exit 2 before writing
- [x] A-006 R10: `rk cron edit --fresh-after` replaces, `0` clears, and a non-respawn `--if-absent` clears it
- [x] A-007 R11: list FLAGS shows `fresh(<short>)` and `--json` always carries `fresh_after`
- [x] A-008 R12: API projection, create and edit carry `freshAfter` with 400 on violations
- [x] A-009 R13: skill (both copies), spec and help describe `--fresh-after` consistently
- [x] A-010 R14: `app/backend/tests/demo/cron-fresh-after.demo` exists and runs under `just demo`

### Behavioral Correctness

- [x] A-011 R5: after a fresh restart the next tick delivers to the new window under the entry's deliver policy and removes the one-shot; no second restart happens
- [x] A-012 R6: every decline cause delivers the payload in the same tick with a `fresh-declined` diagnostic and no respawn <!-- re-review: verified for all five original causes (TestTickFreshDeclined) and the new prior-delivery-attempt cause (TestTickFreshRestartDeclinesAfterDeliveryAttempt, same and cross entry file) -->

### Scenario Coverage

- [x] A-013 R3: evaluate tests cover idle-past, idle-under, active, waiting, unknown, epoch 0, pending receipt, unresolved, and no `fresh_after`
- [x] A-014 R4: tick tests cover the success path including the kickoff-undelivered note
- [x] A-015 R8: a tick test covers a foreign target server (PaneFacts, KillWindow and `{server}` use the target server; line has `target_server`)

### Edge Cases & Error Handling

- [x] A-016 R7: respawn failure after retire logs a pending `respawn-failed` and the next tick takes the absent path
- [x] A-017 R1: existing entry files without `fresh_after` round-trip unchanged (no `fresh_after: 0s`)
- [x] A-018 R6: a `KillWindow` error or a re-check read error never leaves the payload undelivered <!-- re-review: a sibling fire for a pane retired this tick is now held without a log line and re-resolves next tick (TestTickFreshRestartHoldsOtherOneShotForRetiredPane; the initial-pass scratch reproduction now delivers both payloads to the new pane); a KillWindow error or a re-check error on a live pane declines to normal delivery -->

### Code Quality

- [x] A-019 Pattern consistency: new code follows the surrounding cron package patterns (seams, diagnostics, outcome strings, log stamping)
- [x] A-020 No unnecessary duplication: the absent and fresh paths share one respawn exec helper and one outcome renderer
- [x] A-021 Process execution: all tmux calls go through `internal/tmux` with context-bound timeouts; the argv runs via `exec.CommandContext` slices (no shell strings)
- [x] A-022 Closed sets: no new bare-string enums; any new switch over a typed enum satisfies `exhaustive`
- [x] A-023 Comments state constraints only — no narration, no change IDs or PR numbers
- [x] A-024 Tests: new behavior is covered by tests alongside the code; `just lint` and the targeted Go packages pass <!-- re-review: just lint 0 issues; go test ./internal/cron/... ./cmd/rk/... ./api/... pass; the two internal/tmux TestLaunchConductorWindow* failures are pre-existing on the merge-base and unrelated -->

### Security

- [x] A-025 R4: the respawn argv executes only from the entry's stored argv, never via a shell, and MCP gains no path to set `fresh_after` or a respawn argv

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/backend/internal/cron/store.go:318` (`Update`) — `Edit` now goes through `updateEntry`, so the exported `Update` wrapper has no production callers left (only `store_test.go` and `entries_lock_test.go`); the tests could call `updateEntry`, or the wrapper could go

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | The fresh check lives in Evaluate (`EvalResult.Stale`) and the side effects in the tick | Keeps Evaluate pure and mirrors the `Absent` split | S:70 R:85 A:80 D:70 |
| 2 | Confident | `IdleFor` is rendered truncated to seconds (`2h0m0s`) | Matches the duration encoding used elsewhere in the cron log/list JSON | S:55 R:90 A:75 D:60 |
| 3 | Confident | `--fresh-after 0` clears on edit; on add a non-positive value is a usage error | Mirrors existing clear-by-value conventions; add has nothing to clear | S:60 R:85 A:75 D:65 |
| 4 | Confident | `KillWindowCtx` is added rather than calling the context-less `KillWindow` | Constitution: context-bound tmux calls; `KillPaneCtx` precedent | S:70 R:90 A:85 D:80 |
| 5 | Confident | Check the current pane count in the same tmux command queue as retirement | A split made after fact gathering must survive | S:85 R:90 A:90 D:85 |
| 6 | Confident | Preserve HTTP 201 Created on successful create, including when `freshAfter` is set | The existing create status is a tested API contract and the new field is additive | S:80 R:90 A:85 D:85 |
| 7 | Confident | Keep ordinary resolved fires before stale candidates within each entry file and share pane actions across the tick | An attempted delivery protects the pane across entry files even before the next agent hook updates its state | S:65 R:85 A:80 D:70 |
| 8 | Confident | Validate the new or merged entry on Add or Edit and preserve unrelated decoded entries on write | The existing transaction contract keeps unrelated intent and supports repair of a semantically invalid entry | S:80 R:85 A:85 D:80 |
| 9 | Confident | Use a tmux command list with a `cat -u` stand-in and an anchor window in the demo | It exercises the real role resolution and preserves the target session across retirement with argv only | S:85 R:90 A:90 D:85 |

9 assumptions (0 certain, 9 confident, 0 tentative).
