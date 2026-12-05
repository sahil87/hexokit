# Intake: Cron one-shot timer (`once` schedule kind)

**Change**: 261205-nq9p-cron-one-shot-timer
**Created**: 2026-12-05

## Origin

One-shot `/fab-new` invocation, no prior conversation. The raw input:

> Execute step G1 (a timer that fires once) of the plan at fab/plans/sahil/26-12-05-conductor-groundwork.md (repo-relative; on main since e731288a). Read the whole plan first: 'Decisions already taken' binds you and is not reopened at intake. The step's 'Proposed design' is a proposal: at intake, confirm or change it, and record in the intake how each 'Settle at intake' point was settled and why. The companion file fab/plans/sahil/26-12-05-conductor.md is a design record for context only, not a plan to execute. Then implement only the G1 section.

The plan is `fab/plans/sahil/26-12-05-conductor-groundwork.md`. Its § "Decisions already taken"
binds this change and is not reopened: MCP over HTTP between machines, no auth, `rk` holds the MCP
connection, **events not polling** (a subscriber is told once when something becomes true), and the
first events are plan-finished, something-needs-you and a timer, with a subscription firing once by
default. This change builds the timer. `fab/plans/sahil/26-12-05-conductor.md` was read as context
only.

**Scope is G1 only.** Not in this change: G2 (the `--once` flag with no time, the `plan-done` wake
event, the events file, anything in `internal/autopilot`), G3 (`internal/mcpclient`, `rk mcp call`),
G4 (`--host`), and everything the plan lists under "Out of scope".

The plan's G1 "Proposed design" was checked against the cron code on this branch (main at
e731288a) and is **confirmed with the refinements recorded below**. The three "Settle at intake"
points are settled in § Settled at intake.

## Why

The Conductor (the agent above the operator, one per machine) is woken by events and messages, never
by a polling loop. One of its three first events is a timer: "wake me in 20 minutes to re-check X".
Cron cannot express that today. Its schedule kinds are `every`, `backoff` and `cron`
(`app/backend/internal/cron/schema.go`), and all three repeat. The closest workaround is an `every`
entry that the woken agent must remember to `rk cron rm` after its first fire; an agent that forgets,
or is reset before it gets there, leaves a repeating wake-up behind, which is the polling loop the
Conductor design rules out.

A one-shot timer is also useful with no Conductor: any agent or person can say "remind this agent
once, at this time".

It is built as a fourth schedule kind inside cron, not as a second system, so it reuses what cron
already has: the durable per-server entry file, target resolution at fire time, the `deliver` and
`if_absent` policies, the delivery log, the entry-file lock (#1271), the HTTP API, the MCP row and
the Cron List. G2 depends on this change: its one-shot event subscription reuses the "fire once, then
remove the entry" behaviour built here.

## What Changes

### 1. Schema: the `once` schedule kind

`app/backend/internal/cron/schema.go`:

- New constant `ScheduleOnce = "once"` beside `ScheduleEvery`, `ScheduleBackoff`, `ScheduleCron`.
- `Schedule` gains `At int64` with tag `yaml:"at,omitempty"`: the absolute fire time in unix
  seconds, the same encoding as `created_by.at` and `muted_until`.

```yaml
entries:
  - id: k7q2
    name: re-check the deploy
    schedule: { kind: once, at: 1796475600 }
    target: { kind: role, role: conductor }
    payload: "re-check the deploy and report"
    deliver: when-idle
    if_absent: skip
    created_by: { pane: "%12", at: 1796474400 }
```

- `validateSchedule`: kind `once` needs `at > 0`. `at` on any other kind is rejected
  (`at only applies to kind once`), the same shape as the existing `catch_up` rule, so `Schedule`
  equality stays meaningful. `validate()` never compares `at` with the clock: an entry whose time
  has passed must keep loading, because that is exactly the late-fire case.
- `validateLoop`: a `run: operator-loop` entry must not use kind `once` (the seeder would re-create
  the loop entry on the next tick after it was removed).
- The entry file stays intent only. No "fired" field is stored; whether a one-shot has fired
  derives from the delivery log.

### 2. Due math (`internal/cron`, a new `once.go` beside `schedule.go` and `cronexpr.go`)

Two pure functions of (entry, log, now), in the style of `everyDue` and `cronScheduleDue`:

- **`onceSpent(e, log)`**: true when the entry's `ScheduleHistory(log, e.ID)` (its own lines newer
  than its newest `rescheduled` line) holds at least one line whose outcome does **not** start with
  `respawned`. A spent one-shot never fires again; it is waiting to be removed.
- **`onceDue(e, log, now)`**: `!onceSpent && !now.Before(time.Unix(e.Schedule.At, 0))`.

`ScheduleHistory` (not `OwnDeliveries`) is the view on purpose: `rk cron edit <id> --in 20m` on an
entry that already has delivery lines (an `every` entry turned into a one-shot, or a one-shot re-armed)
logs `rescheduled`, and the lines before it must not count as this timer's fire.

**The one-fire rule.** The first line the tick logs for a `once` entry is final, and the tick removes
the entry after writing it. That covers every logged outcome: `delivered`, `failed: …`,
`skipped-busy`, `skipped-absent`, `notified-absent`, `respawn-failed: …`, `rate-capped`,
`no-deliverer`. There is one exception: `respawned…`. A successful respawn delivers nothing that tick
by design ("the payload lands on the next resolved fire"), and a one-shot has no next fire unless the
entry is kept, so after `respawned` the entry stays and is due again on the next tick, where the
revived target receives the payload. If the target still does not resolve, `if_absent` runs again;
the respawn command already owns its idempotency (`respawn.go`), and the existing absent-fire rate
cap (30 counted lines an hour per entry) bounds a loop, ending in a final `rate-capped` line.

A held fire (`when-idle` finding the pane busy) writes no line, so it is not a fire: the entry stays
due and is retried on the next tick. This is the existing `Outcome.Held` behaviour.

`Evaluate` (`evaluate.go`):

- A spent `once` entry is skipped before the muted check with a `once-spent` diagnostic. It cannot
  fire through `wake_on` either.
- New case in the schedule switch: `case ScheduleOnce: schedDue = onceDue(...)`, with
  **`dueAt = in.Now`**. `Fire.DueAt` feeds the deliverer's `when-idle` hold bound
  (`DefaultHoldWindow`, 2h). Setting it to now opts a one-shot out of that bound, the same way a
  `catch_up: once` late fire does. Without this, a one-shot that fell due while the daemon was down
  for more than 2h and whose target happens to be busy at the next tick would be logged
  `held-expired` and dropped, never delivered. Update the `Fire.DueAt` comment to list `once`.
- `wake_on` needs no change. `--in 20m --wake-on agent-state-change` means "on the first actionable
  agent-state edge or in 20 minutes, whichever comes first", and the entry is removed after that one
  fire whatever its reason. G2's event subscription relies on removal being independent of the fire
  reason.

### 3. Tick: stamp the line, then remove the entry (`tick.go`)

- **Log line fields.** `LogLine` (`log.go`) gains two optional fields, set only on lines the tick
  writes for a `once` entry:
  - `Name string` (`json:"name,omitempty"`): the entry's name. The entry is gone after the fire, and
    `GET /api/cron` joins a delivery's name from the current entries, so without this the Cron Log
    row of a fired timer would show only its 4-char id.
  - `Late int64` (`json:"late,omitempty"`): whole seconds between the entry's `at` and the tick that
    wrote the line, when positive. This is the plan's "the log line records how late". It covers a
    daemon that was down, a mute, and a `when-idle` hold alike.
  Both are stamped in one place (the `appendLine` path or a small helper it calls), so every outcome
  of a one-shot carries them: delivery, drop and absent dispositions.
- **Removal.** After the fire and absent-fire dispositions, and before the orphan GC pass, a one-shot
  sweep runs over the loaded entries: for each `once` entry with `onceSpent(e, logLines)` (the
  in-tick mirror, so it sees lines written this tick), call the existing
  `remove(dir, slug, e.ID, tickEntryLockWait, canRemove)` with
  `canRemove = stored.Schedule == e.Schedule && stored.CreatedBy == e.CreatedBy`. This is the
  entry-file lock from #1271 and the same call shape as the orphan GC.
  - `ErrEntriesBusy`: debug log, stop the sweep, retry next tick. Safe because a spent entry is
    never due.
  - Other error: a `once-remove-failed` diagnostic; retry next tick.
  - The same sweep is the crash recovery path: a daemon killed between the log append and the removal
    finds the entry spent on its next tick and removes it without firing again (Constitution II).
  - No extra log line is written for the removal. The fire's own line is the record.
- The orphan GC pass needs no change: `remove` returns not-found for an entry the sweep already
  removed.

### 4. CLI: `rk cron add | edit | list`

`app/backend/cmd/rk/cron_add.go`, `cron_edit.go`, `cron_list.go`, `cron.go`:

```sh
rk cron add "re-check the deploy and report" --in 20m --role conductor
rk cron add "standup in five" --at 2026-12-06T09:25:00+05:30 --session 4fe2abc-…
rk cron edit k7q2 --in 45m          # re-arm: replaces the schedule, logs `rescheduled`
```

- Two new schedule flags on `add` and `edit`, parsed in the shared `cronScheduleFromFlags`:
  - `--in <duration>`: a positive Go duration. Resolved to `at = now + duration` when the command
    runs (`cronNowFn()`), so a daemon restart does not move it. Non-positive is a usage error.
  - `--at <time>`: RFC 3339 only (`time.RFC3339`, e.g. `2026-12-06T09:25:00+05:30` or `…Z`). A parse
    failure is a usage error that shows the expected form. A time that is not in the future is a
    usage error (`--at must be in the future, got <t>`): a past `--at` is almost always a wrong date
    or zone, and it would fire on the next tick.
- The exclusion set grows from four flags to six: `--every`, `--idle-every`, `--backoff`, `--cron`,
  `--in`, `--at`. Update the `cronScheduleExactlyOne` message, the `Use:` lines, `Long`, `Example`
  and the parent `rk cron` `Long`.
- **Default `--deliver` for a one-shot is `when-idle`** (settled point 1). The flag's static default
  becomes empty and its usage text states both defaults
  (`immediate|when-idle|skip-if-busy (default immediate; when-idle with --in/--at)`). `add` passes
  `immediate` for the repeating kinds when the flag is unset (stored value unchanged from today) and
  an empty deliver for a one-shot, which `cron.Add` fills in (see § 5). An explicit `--deliver`
  always wins.
- `edit` keeps the stored `deliver` when only the schedule changes ("each flag replaces that field").
  Turning a repeating entry into a one-shot with `edit --in` therefore keeps its old policy; the help
  text says so.
- `--catch-up`, `--min`, `--max` stay usage errors with `--in`/`--at` (existing rules).
- `cronScheduleSummary` gains `once <RFC 3339 local time>`, e.g.
  `once 2026-12-05T18:30:00+05:30`. It appears in the add receipt
  (`k7q2 re-check the deploy [once 2026-12-05T18:30:00+05:30 -> role:conductor]`), the `--json`
  receipt's `schedule` string, the `edit` confirmation and the `list` table.
- `rk cron list --json`: `cronListSchedule` gains `at` (unix seconds, `omitempty`), so a one-shot
  reads `"schedule": {"kind": "once", "at": 1796475600}`.

Before changing help text, check the surface against `shll standards` (Constitution § Toolkit
Standards): `principles`, `help-dump`, and `skill` for the skill topic.

### 5. Store (`store.go`)

- `tx.add`: when `e.Schedule.Kind == ScheduleOnce && e.Deliver == ""`, set
  `e.Deliver = DeliverWhenIdle` before validation. One place, so the CLI, `POST /api/cron/create` and
  the MCP tool (which runs the CLI) agree, and the stored value is explicit. An empty `deliver` keeps
  meaning `immediate` everywhere it is read.
- New exported helper for the two add/edit surfaces, e.g.
  `ValidateOnceTime(at int64, now time.Time) error` ("must be in the future"). It is deliberately not
  part of `validate()`, for the reason given in § 1.

### 6. Derivation and the HTTP API

- `derive.go` `DeriveEntry`: for `once`, `NextFire = time.Unix(at, 0)` and
  `HasNextFire = !onceSpent(e, log)`. A past `NextFire` already means "due now" by the
  `DerivedEntry` contract.
- `app/backend/api/cron.go`:
  - `cronScheduleJSON` gains `At int64` (`json:"at,omitempty"`), filled from the entry.
  - `cronScheduleBody` gains `At int64` (`json:"at"`, unix seconds) and `In string` (`json:"in"`, a Go
    duration). For kind `once`, exactly one of them is required. `in` is resolved on the server to
    `s.now() + in`, so a browser with a skewed clock cannot set the wrong time. Both, neither, a bad
    or non-positive `in`, or an `at` that is not in the future are 400 with the validation text.
    `parseCronSchedule` takes `now` for this. Applies to `POST /api/cron/create` and
    `POST /api/cron/edit` (when the body carries `schedule`).
  - `cronDeliveryJSON` gains `Late int64` (`json:"late,omitempty"`), and `Name` falls back to the log
    line's own `name` when the entry no longer exists.
- No new route. Mutations stay `POST` (Constitution IX).

### 7. MCP `cron_add` row (`internal/mcp/policy.go`)

- Two new args: `in` (`Flag: "--in"`, `ArgString`, `Pattern: goDurationPattern`, "Fire once, this
  long from now") and `at` (`Flag: "--at"`, `ArgString`, an RFC 3339 pattern, "Fire once at this
  RFC 3339 time").
- `cronAddDescription`: "Exactly ONE schedule input (every | idle_every | backoff | cron | in | at)",
  plus one sentence that `in`/`at` fire once and the entry is then removed.
- The drift guards (`cmd/rk/mcp_test.go` `TestMCPTableResolves`, `internal/mcp/policy_test.go`,
  `cmd/rk/mcp_e2e_test.go`) must pass; add a `cron_add` call with `in` to the e2e test. The tool list
  is unchanged (no new tool).
- `docs/specs/mcp.md` line 273 lists the `cron add` schedule flags; add `--in|--at`.

### 8. Frontend: Cron List, dialog, Cron Log

- `app/frontend/src/api/client.ts`: `CronSchedule` gains `at?: number` (and the request-only
  `in?: string`); `CronDelivery` gains `late?: number`.
- `app/frontend/src/lib/cron-schedule.ts`:
  - `describeSchedule`: `once` reads `once at <local date and time>`, formatted from `at` in the
    viewer's zone (a missing `at` reads `once at an unknown time`, never a fabricated one).
    `CronScheduleLike.schedule` gains `at?: number`.
  - `describeDeliver`: `when-idle` on a one-shot reads `held until the agent is idle`, without
    `(up to 2h)`, because a one-shot has no hold bound. The function takes the schedule kind as an
    optional second argument.
- `cron-list.tsx`: no structural change. The schedule column shows the new sentence and the `next`
  column shows `in 12m` or `due` from `nextFire`.
- `cron-create-dialog.tsx`: the kind segment gains a fourth button, **Once**, with one duration input
  (`in`, e.g. `20m`). `ScheduleKind` and `toScheduleKind` learn `once`; today an unknown kind falls
  back to `every`, which would make a one-shot uneditable (the `every` branch requires an interval).
  Create mode: `in` is required and sent as `{kind: "once", in}`. Edit mode on a one-shot: an empty
  `in` keeps the stored time (helper text shows it) and sends no `schedule`; a non-empty `in`
  re-arms. Selecting Once in create mode sets the delivery select to `when-idle` unless the user has
  already changed it.
- `cron-log.tsx`: the outcome cell appends ` · <duration> late` when `late >= 60` (below a minute it
  is tick jitter). The entry column already shows `name || entry`, and the API now supplies the name
  for removed one-shots.
- `cron-entry-detail-sheet.tsx`: passes the kind to `describeDeliver`.
- Tests: Vitest for `cron-schedule.ts`, the dialog (create with Once, edit of a one-shot), the list
  row, and the log suffix. One Playwright e2e in an existing cron spec
  (`app/frontend/tests/e2e/quake-terminal.spec.ts` or `mobile-cron-tabs.spec.ts`) that creates a
  one-shot through the dialog and sees its row, with the intent JSDoc the constitution requires.

### 9. Docs

- `app/backend/cmd/rk/skill/cron.md` and its mirror `docs/site/skill/cron.md` (a drift guard keeps
  them identical apart from the site header): add `--in`/`--at` to the schedule-flag list, the
  one-fire rule, the `when-idle` default, a worked example, and a gotcha ("a one-shot is removed
  after its first logged outcome, even a failure or a drop; the Cron Log keeps the record").
  Also fix the sentence "an occurrence the daemon was down for is logged `missed`, never fired late"
  to name the one-shot as the second exception.
- `docs/specs/cron.md`: § Cron State (schema example), § Schedules (table row and a "One-shot"
  paragraph: due math, one-fire rule, the `respawned` exception, late fire, muted behaviour, no hold
  bound), § Delivery (step 4: the `name` and `late` line fields), § API & CLI.
- `docs/site/cron-schedule-kinds.md`: four mechanisms become five. Title and heading ("Five ways a
  clock can wake an agent"), the intro sentence, a new `once` panel in the page's existing
  canvas-timeline style (a single fire; a "daemon down" toggle showing the late fire; a "busy at fire
  time" toggle showing the hold), and the closing "All four are evaluated…" line. Update the
  `docs/specs/index.md` row that says "four firing mechanisms". Check against
  `shll standards readme-extraction` before editing `docs/site/`.

### 10. Tests (Go)

Alongside the code, per `fab/project/code-quality.md`:

- `schema_test.go`: `once` validation (missing `at`, `at` on another kind, loop entry with `once`).
- A new `once_test.go`: `onceDue` and `onceSpent` tables: before/at/after the time; each outcome
  class; `respawned` keeps the entry; lines before a `rescheduled` line are ignored.
- `evaluate_test.go`: a due one-shot fires with `DueAt == Now`; a spent one never fires (schedule or
  wake); a muted one stays and fires after unmute; a late one fires on the first tick after an
  outage; `once` with `wake_on` fires on the edge before its time.
- `tick_test.go`: fire → line carries `name` and `late` → entry removed; `skipped-busy` removes;
  `held-busy` keeps and logs nothing; `skipped-absent` and `notified-absent` remove; `respawned`
  keeps, the next tick delivers and removes; a spent entry found at tick start is removed without a
  second fire (crash recovery); a busy entry lock defers removal without a second fire.
- `derive_test.go`, `store_test.go` (default deliver), `cmd/rk/cron_add_test.go`,
  `cron_edit_test.go`, `cron_list_test.go`, `api/cron_test.go`, and the MCP tests named in § 7.

Run through `just` recipes only (`just lint`, `just test-backend`, `just test-frontend`,
`just test-e2e`); never invoke `go test` or Playwright directly.

### Settled at intake

The plan's three "Settle at intake" points, and how each was settled.

1. **What a dropped one-shot does.** *Settled as proposed: a `once` entry defaults to
   `deliver: when-idle`, and a `skip-if-busy` drop is final (logged `skipped-busy`, entry removed).*
   Why: a one-shot's whole value is its single delivery. `immediate` would type into whatever the
   agent is doing at that moment, so it should be a choice, not the default; `when-idle` lands the
   text at the first idle moment. An explicit `skip-if-busy` means "only if the agent is free at that
   time", so dropping is what was asked for; making it wait would turn it into a second spelling of
   `when-idle`. Two refinements follow from the code: the default is applied in `cron.Add` so every
   surface agrees, and a one-shot's `when-idle` hold has no 2h expiry (`Fire.DueAt = now`), because
   the existing bound would silently drop a late one-shot whose target is busy.
2. **A muted one-shot.** *Settled as proposed: it stays, and fires when unmuted if its time has
   passed.* Why: mute means "not now", and the evaluator already skips a muted entry before any due
   math, so this needs no new code path. Removing a muted timer when its time passes would lose it
   silently, which the plan rejects ("a timer that silently never fires is worse than a late one").
   The fire after unmute records its lateness like any late fire.
3. **Removed, or kept as a finished row.** *Settled as proposed: removed; the log keeps the record.*
   Why: an entry file holds intent only, and runtime facts derive from the log, so a kept row would
   need either a stored "fired" field (against the schema's rule) or a state derived from a log that
   is trimmed. Kept rows would also count against the 50-entry cap and need their own cleanup. To make
   the log a usable record on its own, the line carries the entry's `name` and its `late` seconds
   (§ 3).

Refinements to the proposed design that go beyond those three points, each grounded above: the
one-fire rule covers every logged outcome, with `respawned` as the single exception (§ 2);
`ScheduleHistory` scopes "has fired" so `edit --in` re-arms cleanly (§ 2); a past `--at` is rejected
at add time while a past stored time still fires (§ 1, § 4); the API takes `in` as well as `at`
(§ 6); the dialog learns the kind so a one-shot stays editable (§ 8).

## Affected Memory

- `run-kit/cron`: (modify) the `once` kind: schema (`at`), due math and the one-fire rule, the
  `respawned` exception, the tick's removal sweep and crash recovery, the `name`/`late` log fields,
  the default `when-idle` and the missing hold bound, `--in`/`--at` on `add`/`edit`, list output
- `run-kit/api-and-sockets`: (modify) `schedule.at` / `schedule.in` on create and edit, `at` on the
  read shape, `late` and the name fallback on deliveries
- `run-kit/mcp`: (modify) the `cron_add` row's `in` and `at` inputs
- `run-kit/ui/cron-console-tabs`: (modify) the Once kind in the create/edit dialog, the one-shot
  sentence in the Cron List, the `late` suffix in the Cron Log

## Impact

- **Backend**: `app/backend/internal/cron/` (`schema.go`, new `once.go`, `evaluate.go`, `tick.go`,
  `log.go`, `derive.go`, `store.go`, tests), `app/backend/cmd/rk/` (`cron.go`, `cron_add.go`,
  `cron_edit.go`, `cron_list.go`, `skill/cron.md`, tests), `app/backend/api/cron.go`,
  `app/backend/internal/mcp/policy.go`.
- **Frontend**: `app/frontend/src/api/client.ts`, `src/lib/cron-schedule.ts`,
  `src/components/cron-create-dialog.tsx`, `cron-log.tsx`, `cron-entry-detail-sheet.tsx`, their
  tests, one e2e spec, and a demo spec under `app/frontend/tests/demo/`.
- **Docs**: `docs/specs/cron.md`, `docs/specs/mcp.md`, `docs/specs/index.md`,
  `docs/site/cron-schedule-kinds.md`, `docs/site/skill/cron.md`.
- **Compatibility**: additive. Existing entry files, log lines and API clients are unaffected; an
  older `rk` reading a file with a `once` entry skips that entry with an `entry-invalid` diagnostic
  (the tolerant load) and loads the rest.
- **No new dependency, route, tmux option or state file.**
- **PR evidence** (Constitution § PR Evidence): the Cron List and the dialog change, so the PR needs
  a `just demo` recording on desktop and mobile, before and after
  (`app/frontend/tests/demo/cron-once.demo.ts`; `operator-loop-cron.demo.ts` is the nearest existing
  example). Before shows the dialog without a Once kind; after shows creating a one-shot, its row
  with `in …`, and the Cron Log line after it fires.

## Open Questions

None blocking. Row 9 in the table below (`failed` and `rate-capped` are final) is the assumption most
worth a second look in review.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope is G1 only: no `--once` flag, no `plan-done` event, no events file, no MCP client, no `--host` | The request says "implement only the G1 section"; the plan gives those to G2–G4 | S:95 R:85 A:95 D:95 |
| 2 | Certain | A fourth schedule kind `once` in `internal/cron/schema.go`, carrying an absolute time; `--in` resolves to it at add time | Plan's proposed design, confirmed; matches how `created_by.at` and `muted_until` are stored | S:90 R:70 A:90 D:90 |
| 3 | Certain | Settle 1: `once` defaults to `deliver: when-idle`; a `skip-if-busy` drop is final | Plan's proposal, confirmed at intake as the request asked; reasoning in § Settled at intake | S:85 R:80 A:80 D:85 |
| 4 | Certain | Settle 2: a muted one-shot stays and fires when unmuted if its time has passed | Plan's proposal, confirmed; the evaluator's existing muted-first order already does this | S:85 R:85 A:85 D:90 |
| 5 | Certain | Settle 3: a fired one-shot is removed; the log keeps the record | Plan's proposal, confirmed; an entry file is intent only, so a kept row has nowhere to store "fired" | S:85 R:75 A:85 D:85 |
| 6 | Confident | `at` is unix seconds in the YAML, the API and `list --json`; `--at` on the CLI is RFC 3339 only | Unix seconds matches every other time in the entry file and API; the plan names RFC 3339 for the flag | S:70 R:65 A:80 D:70 |
| 7 | Confident | A one-shot's `when-idle` hold has no 2h expiry (`Fire.DueAt = now`) | The existing bound would drop a late one-shot whose target is busy, against the plan's "late beats never"; same mechanism as `catch_up: once` | S:60 R:80 A:75 D:65 |
| 8 | Confident | `respawned` is the one logged outcome that does not remove the entry | A successful respawn delivers nothing that tick; removing would make `--if-absent respawn` useless for one-shots. The absent-fire rate cap bounds a loop | S:55 R:75 A:70 D:60 |
| 9 | Confident | Every other logged outcome is final, including `failed: …`, `rate-capped` and `respawn-failed: …` | The plan's wording: due until "the delivery log shows a fire", removed "after the fire is logged". A retry could paste the text twice. The line is visible in the Cron Log. Easy to change later in `onceSpent` | S:55 R:70 A:60 D:50 |
| 10 | Confident | The log line gains `name` and `late`; the Cron Log shows `· <dur> late` from 60 s | The plan asks for the line to record lateness; `name` is needed because the name join breaks once the entry is removed | S:65 R:80 A:75 D:65 |
| 11 | Confident | A past `--at` (and API `at`) is rejected at add/edit time; a stored time in the past still loads and fires | A past `--at` is almost always a wrong date or zone; the store must keep loading passed times for the late-fire case | S:55 R:85 A:70 D:60 |
| 12 | Confident | The API accepts `in` (resolved on the server) as well as `at`; the dialog gains a Once kind with an `in` input | Server-side resolution avoids browser clock skew; without the kind in the dialog a one-shot cannot be edited (unknown kinds fall back to `every`) | S:55 R:80 A:75 D:60 |
| 13 | Confident | `--in`/`--at` may be combined with `--wake-on agent-state-change` (first of the two fires, then removed) | Falls out of the existing OR predicate with no extra code; G2 needs removal to be independent of the fire reason | S:50 R:80 A:70 D:60 |
| 14 | Confident | `rk cron edit <id> --in/--at` is supported and keeps the stored `deliver` | The plan lists `edit` as a surface; `edit` replaces only the fields passed | S:65 R:85 A:80 D:70 |
| 15 | Confident | The explainer gets a fifth panel in its existing canvas style and is retitled "Five ways…" | The plan says "four mechanisms become five"; the panel's exact toggles are a presentation choice | S:60 R:90 A:70 D:60 |

15 assumptions (5 certain, 10 confident, 0 tentative, 0 unresolved).
